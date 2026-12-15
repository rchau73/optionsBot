#!/usr/bin/env bash
# backup_data.sh — the nightly backup of the bots' history, with a restore
# check (#328). tick.sh starts it every tick; it does nothing once today's
# (UTC) done-marker exists, so the first tick after 00:00 UTC runs it:
#   for each environment (stable, mvp) and bot it runs (env_bots: btc eth,
#   plus sol xrp with BOT_LINEAR=1, #1004; BACKUP_BOTS overrides it) whose
#   folder <clone>/data/<bot> exists, copy orders.log, data/pnl_history.jsonl,
#   data/regime_history.jsonl, data/direction_history.jsonl, data/shadow_legs.jsonl and data/archive/
#   to <envs>/history/backups/<date>/<env>/<bot>/ (orders.log, the four
#   .jsonl files, archive/) — named files only: no .env, no secret; and each
#   environment's monitor files to <date>/<env>/monitor/ (#650): users
#   (auth.db), analytics events, the assistant's review log (#438), request
#   queue (#409) and audit trail with its archives (#619), read from the
#   running monitor's monitor-auth volume (envctl.sh … cp, read-only), else —
#   the container not running, logged — from the clone's data/monitor;
#   then go run ./cmd/backupcheck on each copy: the journal must replay
#   (orders.ReplayFile) and hold no fewer events than the previous good copy;
#   every monitor .jsonl must parse and the audit chain must hold — damage the
#   newest copy before today (good or failed) that holds the same file (the
#   audit trail: the env's trail) already held at the same place is logged as
#   known and passes (#942, #1044); new damage fails. An env whose monitor
#   files an earlier copy has and tonight's has none is logged (#1044).
#   The users database auth.db is opened read-only and checked
#   (authdb_check.py, #1047), even on a night another check failed: SQLite
#   integrity, the monitor's tables, an admin, and against the newest earlier
#   copy whose auth.db is sound no fall to zero users and no admin gone (an
#   admin = id, username and creation time); counts per role logged, never a
#   name. No auth.db passes, said — unless the running monitor's volume lost
#   the one an earlier copy has: that fails.
# The copy is built in <backups>/.<date>.partial and becomes <date> only when
# every check passes; then the newest BACKUP_KEEP_DAYS (14) are kept. A failed
# check keeps the copy as <date>.failed, notifies the person, files one bug
# `[E6] Backup failed: <date>` in Triage (none while one is open), ends the run
# failed, prunes nothing (the previous good backups stay) and is retried once on
# a later tick; after the second attempt the day is marked done whatever
# happened: data/agents/backup/<date>.done. A bot folder that the previous good
# backup had and is now gone fails the check too.
# Reads the live files only (cp, docker compose cp out of the container): never
# writes to them or to the volume, never deletes anything in a clone's data/.
# No Claude call, no git, no Deribit call; gh only to file a failure.
set -euo pipefail
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
cd "$AGENT_REPO_DIR"
BOTS="${BACKUP_BOTS:-}" # empty: each environment's own bots (env_bots, #1004)
KEEP="${BACKUP_KEEP_DAYS:-14}"
day="$(date -u +%Y-%m-%d)"
state="$AGENT_STATE_DIR/backup"
done_marker="$state/$day.done"
[[ -f "$done_marker" ]] && exit 0
check="${BACKUP_CHECK_BIN:-}" # tests pass a prebuilt cmd/backupcheck
[[ -n "$check" ]] || require_tools go || exit 0
take_lock backup || exit 0
mkdir -p "$state"
backups="$ENV_HISTORY/backups"
DATED='[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'

# The newest good backup before today: what each copy is compared with.
prev=""
for d in "$backups"/$DATED; do
  if [[ -d "$d" && "${d##*/}" < "$day" ]]; then prev="$d"; fi
done
# Every copy before today, good or failed, newest first: what the monitor
# files' damage is compared with (#942). Damage the newest copy that holds the
# same file already held at the same place is the live file's past (logged as
# known=), not a new failure: one torn line of 2026-10-29 and one unchained
# audit line of a 2026-11-04 rollback failed every night for weeks. New damage
# fails its night, and is known the next. Per file and per environment (#1044):
# a night whose copy has no monitor files (the monitor down, the clone empty)
# does not make the older damage new again.
copies=()
while IFS= read -r n; do
  [[ -n "$n" ]] && copies+=("$backups/$n")
done < <(for d in "$backups"/$DATED "$backups"/$DATED.failed; do
  [[ -d "$d" ]] || continue
  n="${d##*/}"
  if [[ "${n%.failed}" < "$day" ]]; then echo "$n"; fi
done | LC_ALL=C sort -r)

# seen_file <env> <file> — the newest earlier copy holding <env>/monitor/<file>, else nothing.
seen_file() {
  local c
  for c in ${copies[@]+"${copies[@]}"}; do
    if [[ -f "$c/$1/monitor/$2" ]]; then echo "$c"; return 0; fi
  done
}
# seen_audit <env> — the newest earlier copy holding <env>'s audit trail or one of its archives.
seen_audit() {
  local c
  for c in ${copies[@]+"${copies[@]}"}; do
    if [[ -f "$c/$1/monitor/audit.jsonl" ]] || compgen -G "$c/$1/monitor/$AUDIT_ARCHIVE" > /dev/null; then
      echo "$c"; return 0
    fi
  done
}
# seen_monitor <env> — the newest earlier copy holding any monitor file of <env>.
seen_monitor() {
  local c
  for c in ${copies[@]+"${copies[@]}"}; do
    if [[ -d "$c/$1/monitor" ]]; then echo "$c"; return 0; fi
  done
}
# good_authdb <env> — the newest earlier copy whose <env> auth.db passes
# authdb_check.py on its own (#1047 review): a torn or admin-less copy kept in a
# .failed night is never the baseline, so an admin gone since the last good
# users database is still found. A copy that failed for another reason but
# whose auth.db is sound is one (its auth.db was checked that night too).
AUTHDB_CHECK="$AGENT_REPO_DIR/scripts/agents/authdb_check.py"
good_authdb() {
  local c
  for c in ${copies[@]+"${copies[@]}"}; do
    if [[ -f "$c/$1/monitor/auth.db" ]] && python3 "$AUTHDB_CHECK" "$c/$1/monitor/auth.db" > /dev/null 2>&1; then
      echo "$c"; return 0
    fi
  done
}

# What there is to copy: "env bot" lines. Nothing at all → no backup, no run.
sources=""
for env in $ENV_NAMES; do
  for bot in ${BOTS:-$(env_bots "$env")}; do
    if [[ -d "$(env_dir "$env")/data/$bot" ]] || [[ -n "$prev" && -d "$prev/$env/$bot" ]]; then
      sources="$sources$env $bot"$'\n'
    fi
  done
done
if [[ -z "$sources" ]]; then
  log "backup: no bot folder in any environment, nothing to back up"
  date -u +%Y-%m-%dT%H:%M:%SZ > "$done_marker"; exit 0
fi

attempts="$(cat "$state/$day.attempts" 2>/dev/null || echo 0)"
if [[ $attempts -ge 2 ]]; then # the second attempt died before its end
  log "backup: $day already tried twice, giving up"; date -u +%Y-%m-%dT%H:%M:%SZ > "$done_marker"; exit 0
fi
attempt=$((attempts + 1))
echo "$attempt" > "$state/$day.attempts"
run_begin backup "" "" "$state/$day.log"
log "backup: $day, attempt $attempt${prev:+, compared with ${prev##*/}}"

work="$backups/.$day.partial"
rm -rf "$work"
mkdir -p "$work"
: > "$state/$day.log"
failed=""
fail() { # env, bot, reason
  failed="$failed $1/$2"
  printf '%s %s: %s\n' "$1" "$2" "$3" >> "$state/$day.log"
  log "backup: $1 $2 failed: $3"
}
# known_note <env> <what> <check output> <unit> <compared copy> — logs the
# damage a passing check let through because that copy already held it (#942).
known_note() {
  local k
  k="$(printf '%s' "$3" | sed -n 's/.* known=\([0-9][0-9]*\).*/\1/p')"
  [[ -n "$k" && "$k" != 0 ]] || return 0
  printf '%s monitor: %s has %s %s already in %s (known, not a new failure)\n' "$1" "$2" "$k" "$4" "${5##*/}" >> "$state/$day.log"
  log "backup: $1 $2 has $k $4 already in the ${5##*/} copy — kept, not a new failure (#942)"
}

if [[ -z "$check" ]]; then
  check="$state/backupcheck"
  go build -o "$check" ./cmd/backupcheck >> "$state/$day.log" 2>&1 || fail - - "go build ./cmd/backupcheck"
fi

copied=0
if [[ -n "$failed" ]]; then sources=""; fi # no checker: nothing can be checked
while read -r env bot; do
  [[ -n "$env" ]] || continue
  src="$(env_dir "$env")/data/$bot"
  dst="$work/$env/$bot"
  if [[ ! -d "$src" ]]; then
    fail "$env" "$bot" "folder $src is gone (the previous backup had it)"; continue
  fi
  mkdir -p "$dst"
  [[ ! -f "$src/orders.log" ]] || cp -p "$src/orders.log" "$dst/"
  for f in pnl_history.jsonl regime_history.jsonl direction_history.jsonl shadow_legs.jsonl; do
    [[ ! -f "$src/data/$f" ]] || cp -p "$src/data/$f" "$dst/"
  done
  [[ ! -d "$src/data/archive" ]] || cp -Rp "$src/data/archive" "$dst/archive"
  # The archive holds journals and histories only; never carry an env file.
  find "$dst" -name '.env*' -exec rm -rf {} + 2>/dev/null || true
  prev_args=()
  [[ -z "$prev" ]] || prev_args=(-previous "$prev/$env/$bot")
  if out="$("$check" -dir "$dst" ${prev_args[@]+"${prev_args[@]}"} 2>&1)"; then
    log "backup: $env $bot ok — ${out#RESULT }"; copied=$((copied + 1))
  else
    fail "$env" "$bot" "restore check: $(printf '%s' "$out" | grep -v '^[[:space:]]*$' | tail -1)"
  fi
done <<< "$sources"

# The monitor's own files (#650), read from where the deployed monitor keeps
# them — its monitor-auth volume, /app/data/monitor — through the running
# container (envctl.sh … cp, read-only), else from the clone's data/monitor.
# Only these names are copied (never a key, token or env file):
#   auth.db                users, sign-in lockouts and survey answers (password and token hashes only)
#   events.jsonl           analytics events (#193)
#   assistant.jsonl        the assistant's review log (#438, L11/L12)
#   requests.jsonl, requests_status.jsonl   the assistant's request queue (#409)
#   audit.jsonl, audit.<UTC time>.jsonl     the audit trail and its rotated archives (#619)
# Every .jsonl copied must parse (backupcheck -lines; a torn last line is
# allowed) and the audit trail's hash chain must hold on the copy (-audit).
MONITOR_FILES="auth.db events.jsonl assistant.jsonl requests.jsonl requests_status.jsonl audit.jsonl"
AUDIT_ARCHIVE='audit.[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]T[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]Z.jsonl'
envctl="$AGENT_REPO_DIR/scripts/envctl.sh"

# monitor_volume <env> <dir> — copies the running monitor's /app/data/monitor
# into <dir>; fails (nothing copied) when the stack is not set up or the
# monitor container is not running.
monitor_volume() {
  local edir; edir="$(env_dir "$1")"
  [[ -f "$edir/.env" && -f "$edir/deploy.env" ]] || return 1
  [[ -n "$(bash "$envctl" "$1" ps -q --status running monitor 2>/dev/null)" ]] || return 1
  bash "$envctl" "$1" cp monitor:/app/data/monitor/. "$2" >> "$state/$day.log" 2>&1
}

for env in $ENV_NAMES; do
  vol="$state/.volume-$env"
  rm -rf "$vol"; mkdir -p "$vol"
  from_volume=""
  if monitor_volume "$env" "$vol"; then
    msrc="$vol"; from_volume=1; log "backup: $env monitor files from the monitor-auth volume"
  else
    msrc="$(env_dir "$env")/data/monitor"
    log "backup: $env monitor not running, monitor files from the clone's $msrc"
  fi
  mdst="$work/$env/monitor"
  for f in $MONITOR_FILES "$msrc"/$AUDIT_ARCHIVE; do
    f="${f##*/}"
    # A plain file only: a link could point anywhere.
    if [[ -f "$msrc/$f" && ! -L "$msrc/$f" ]]; then
      mkdir -p "$mdst"
      cp -p "$msrc/$f" "$mdst/"
    fi
  done
  rm -rf "$vol"
  # The review's closures (#704) are a person's record, kept only in the clone
  # beside the review files: the weekly job cannot rebuild them.
  closures="$(env_dir "$env")/data/monitor/assistant_reviews/closures.jsonl"
  if [[ -f "$closures" && ! -L "$closures" ]]; then
    mkdir -p "$mdst"
    cp -p "$closures" "$mdst/"
  fi
  # The users database (#1047), checked for every environment that has it, even
  # when an earlier check failed tonight (#1057 review: an unchecked copy kept in
  # a .failed night hid an admin removed that day). The copy opens read-only as
  # SQLite, passes the integrity check, has the monitor's tables and an admin;
  # compared with the newest earlier copy whose auth.db is sound (good_authdb),
  # users falling to zero or an admin gone fails. Counts only, never a name,
  # email or hash (authdb_check.py).
  if [[ -f "$mdst/auth.db" ]]; then
    dprev=(); dseen="$(good_authdb "$env")"
    [[ -z "$dseen" ]] || dprev=(--previous "$dseen/$env/monitor/auth.db")
    if out="$(python3 "$AUTHDB_CHECK" "$mdst/auth.db" ${dprev[@]+"${dprev[@]}"} 2>&1)"; then
      log "backup: $env users database (auth.db) intact — ${out#RESULT }${dseen:+ (compared with ${dseen##*/})}"
    else
      fail "$env" monitor "auth.db check: $(printf '%s' "$out" | grep -v '^[[:space:]]*$' | tail -1)"
    fi
  else
    dhad="$(seen_file "$env" auth.db)"
    if [[ -n "$dhad" && -n "$from_volume" ]]; then
      # The running monitor's volume holds no users database an earlier copy
      # had: everyone is locked out of a restore (#1057 review), it fails.
      fail "$env" monitor "auth.db check: the running monitor's volume holds no auth.db (the ${dhad##*/} copy has one)"
    elif [[ -n "$dhad" ]]; then
      # Not copied while an earlier copy has one (the monitor down, read from
      # the clone, #1044): said, not failed.
      printf '%s monitor: no auth.db backed up (none in %s; the %s copy has one)\n' "$env" "$msrc" "${dhad##*/}" >> "$state/$day.log"
      log "backup: $env no users database (auth.db) backed up — none in $msrc, the ${dhad##*/} copy has one"
    else
      log "backup: $env no users database (auth.db) — the monitor was never set up, nothing to check"
    fi
  fi
  if [[ ! -d "$mdst" ]]; then
    # Not a failure (the monitor may be down, #650), but said: a night without
    # them is no baseline for the next (#1044).
    had="$(seen_monitor "$env")"
    if [[ -n "$had" ]]; then
      printf '%s monitor: no monitor files backed up (none in %s; the %s copy has them)\n' "$env" "$msrc" "${had##*/}" >> "$state/$day.log"
      log "backup: $env no monitor files backed up — none in $msrc, the ${had##*/} copy has them"
    fi
    continue
  fi
  [[ -z "$failed" ]] || continue
  for f in "$mdst"/*.jsonl; do
    [[ -f "$f" ]] || continue
    fprev=(); fseen="$(seen_file "$env" "${f##*/}")"
    [[ -z "$fseen" ]] || fprev=(-previous "$fseen/$env/monitor/${f##*/}")
    if out="$("$check" -lines "$f" ${fprev[@]+"${fprev[@]}"} 2>&1)"; then
      log "backup: $env ${f##*/} ok — ${out#RESULT }${fseen:+ (compared with ${fseen##*/})}"
      known_note "$env" "${f##*/}" "$out" "damaged line(s)" "$fseen"
    else
      fail "$env" monitor "${f##*/} check: $(printf '%s' "$out" | grep -v '^[[:space:]]*$' | tail -1)"
    fi
  done
  if [[ -f "$mdst/audit.jsonl" ]] || compgen -G "$mdst/$AUDIT_ARCHIVE" > /dev/null; then
    mprev=(); aseen="$(seen_audit "$env")"
    [[ -z "$aseen" ]] || mprev=(-previous "$aseen/$env/monitor")
    if out="$("$check" -audit "$mdst" ${mprev[@]+"${mprev[@]}"} 2>&1)"; then
      log "backup: $env audit chain intact — ${out#RESULT }${aseen:+ (compared with ${aseen##*/})}"
      known_note "$env" "audit trail" "$out" "chain break(s)" "$aseen"
    else
      fail "$env" monitor "audit chain check: $(printf '%s' "$out" | grep -v '^[[:space:]]*$' | tail -1)"
    fi
  fi
done

# file_failure <failed list> — a failed run also files one bug in Triage
# (#942: the desktop notification alone went unseen for 24 nights), as lab.sh
# files a stalled queue: none while one is open, never a path, a line of a
# file or a secret — the date, the attempt and the env/bot names only.
file_failure() {
  local title="[E6] Backup failed: $day" body="$state/$day.issue.md" slug open url
  {
    echo "🗄️ **Nightly backup** — the restore check failed on $day (attempt $attempt of 2) for:"
    echo
    for x in $1; do echo "- \`$x\`"; done
    echo
    echo "Nothing of that night was kept as a good backup; the earlier ones are untouched and nothing was pruned."
    echo "The reasons are in \`data/agents/backup/$day.log\` and the copy in \`<envs>/history/backups/$day.failed\` on the runner."
    echo "Damage already in the newest earlier copy of the same file is not a failure (#942, #1044): this is new damage, or a check that could not run."
    echo
    echo "Filed by \`scripts/agents/backup_data.sh\`. Names only."
    echo "<!-- backup-failed: $day -->"
  } > "$body"
  if ! command -v gh >/dev/null; then
    log "backup: no gh on PATH, the failure is not filed"
  elif ! slug="$(repo_slug)" || ! open="$(gh issue list -R "$slug" --state open -L 50 \
    --search '"Backup failed" in:title' --json title -q '.[].title')"; then
    log "backup: could not list issues, the failure is not filed"
  elif grep -qF "[E6] Backup failed" <<< "$open"; then
    log "backup: a backup-failed issue is already open, none filed"
  elif url="$(gh issue create -R "$slug" --label bug --label E6 --title "$title" --body-file "$body")"; then
    log "backup: filed $url"
    add_to_board "$url" "Triage" >/dev/null || log "backup: $url filed but not put on the board"
  else
    log "backup: could not file \"$title\""
  fi
}

if [[ -n "$failed" ]]; then
  rm -rf "$backups/$day.failed"
  mv "$work" "$backups/$day.failed"
  log "backup: restore check failed for$failed — copy kept in $backups/$day.failed, earlier backups untouched"
  notify "optionsBot backup failed" "Restore check failed for$failed ($day). See $state/$day.log"
  file_failure "$failed"
  [[ $attempt -lt 2 ]] || date -u +%Y-%m-%dT%H:%M:%SZ > "$done_marker"
  run_end failed "restore check"
  exit 1
fi

rm -rf "${backups:?}/$day"
mv "$work" "$backups/$day"
rm -rf "$backups/$day.failed"

# prune_oldest <dir>... (sorted, oldest first) — keep the newest KEEP.
prune_oldest() {
  local n=0 d
  for d in "$@"; do if [[ -d "$d" ]]; then n=$((n + 1)); fi; done
  for d in "$@"; do
    [[ -d "$d" ]] || continue
    [[ $n -gt $KEEP ]] || break
    rm -rf "$d"; log "backup: pruned ${d##*/}"; n=$((n - 1))
  done
}
prune_oldest "$backups"/$DATED
prune_oldest "$backups"/$DATED.failed

date -u +%Y-%m-%dT%H:%M:%SZ > "$done_marker"
log "backup: $day done, $copied bot(s) in $backups/$day"
run_end backed_up "$copied bot(s)"
