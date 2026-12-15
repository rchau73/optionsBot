#!/usr/bin/env bash
# deploy.sh — continuous deployment of main to the MVP environment.
#
# When origin/main has moved past the commit mvp runs:
#   1. refuses unless mvp is set up (scripts/envctl.sh mvp check: its own
#      Deribit account and port), its bots run on testnet, and its clone is
#      on main with no local changes;
#   2. fast-forwards the mvp clone, rebuilds and restarts its stack (the bots
#      reconcile with Deribit on every start, so a restart is safe); the
#      images are built one service at a time, and a build the Docker VM killed
#      for memory is built once more before it counts as failed (#892,
#      deploy_issue.py oom), then started without building again (#903);
#   3. waits for every bot's decision loop to report again (health check) and
#      records the deploy in <envs>/history/deploys.tsv — the soak
#      clock scripts/promote.sh reads;
#      on a failed compose or health check (#204): resets the clone to the
#      commit that last passed (mvp.deployed), rebuilds and health-checks it,
#      records it as a `rollback` line in deploys.tsv, keeps the bad commit in
#      mvp.failed (not retried until main moves) and files one `bug` issue on
#      the board's Triage — the failed step, the last 80 log lines (secrets
#      redacted, deploy_issue.py) and the commit range; deduplicated by the
#      commit in its title, re-tried each tick until filed. A rollback that
#      fails too is reported loudly and stops: nothing retries it;
#      a health check whose log shows only Deribit refusing the connection
#      (5xx handshake, refused/timed-out dial; deploy_issue.py outage, #631)
#      waits DEPLOY_OUTAGE_WAIT_SEC more, and if Deribit is still down it is an
#      exchange outage: no rollback, no mvp.failed, no issue — one notify, and
#      the next tick deploys the commit again;
#   3b. after a healthy deploy, prunes untagged images and build cache older
#      than 72 h (never volumes) and warns — log, notify, one open `bug`
#      ticket — when the Docker disk is over 85 % full (#548, deploy_disk.py);
#   4. moves every card whose issue is now closed (the PR said "Closes #n",
#      or a person closed it) to Done; a card that was In review or In
#      progress gets a comment naming the deployed commit; first, an open
#      issue In review or In progress whose closing PR merged into main is
#      closed here (GitHub's auto-close missed it, #958: merged_close.py).
#   5. deletes the mvp clone's local branches already in main (the Dev agent's
#      agent/issue-<n>; GitHub deletes the remote one at merge).
# With mvp up to date, a tick still moves closed cards to Done (no comment):
# the board's "Item closed" workflow is off, and an issue closed by hand
# would otherwise stay in its column (2026-10-17: #131, #133 In progress).
# Stable is never touched here: a person promotes it (scripts/promote.sh).
# The agents run from the mvp clone, so this also keeps their scripts current.
#
# Env: DEPLOY_ENABLED (1), DEPLOY_HEALTH_TIMEOUT_SEC (300),
# DEPLOY_OUTAGE_WAIT_SEC (600), AGENT_NOTIFY.
set -euo pipefail
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
[[ "${DEPLOY_ENABLED:-1}" == "1" ]] || { log "deploy: disabled"; exit 0; }
take_lock deploy || exit 0

# close_out [commit] — every closed issue whose card is not in Done moves to
# Done. With a commit (just deployed), cards that were In review or In
# progress are told where it runs. Epics carry no Status and are left alone.
close_out() {
  local commit="${1:-}" slug item issue status
  slug="$(repo_slug)" || return 0
  close_merged "$slug"
  board_json | py 'import json,sys
for c in json.load(sys.stdin):
    if c["state"] == "CLOSED" and c["status"] not in ("Done", "-"):
        print(c["item"], c["number"], c["status"].replace(" ", "_"))' |
    while read -r item issue status; do
      set_status "$item" "Done" || continue
      if [[ -n "$commit" && ( "$status" == "In_review" || "$status" == "In_progress" ) ]]; then
        gh issue comment "$issue" -R "$slug" --body "🚀 Deployed to **mvp** (testnet) in $(git -C "$dir" log -1 --format='%h (%s)' "$commit"). The SME agent verifies it there in its next daily review; it reaches **stable** when a person promotes a release containing it (scripts/promote.sh)." >/dev/null
      fi
      log "deploy: #$issue (${status//_/ }, closed) → Done"
    done || true
}

# close_merged <slug> — GitHub's auto-close sometimes misses (#958: #620 sat
# In review 27 days after its PR #626 merged). Every open issue In review or
# In progress whose closing PR merged into main (merged_close.py) is closed
# here as completed, with a comment naming the PR; close_out then moves its
# card to Done like any closed issue. Never fails the sweep.
close_merged() {
  local slug="$1" num issue pr
  num="$(project_info | cut -d' ' -f1)" || return 0
  gh api graphql -f query="$(python3 "$AGENT_REPO_DIR/scripts/agents/merged_close.py" query)" \
    -f owner="${slug%/*}" -f name="${slug#*/}" 2>/dev/null |
    python3 "$AGENT_REPO_DIR/scripts/agents/merged_close.py" pick "$num" "$slug" 2>/dev/null |
    while read -r issue pr; do
      [[ -n "$pr" ]] || continue
      if gh issue close "$issue" -R "$slug" --reason completed \
        --comment "$(python3 "$AGENT_REPO_DIR/scripts/agents/merged_close.py" comment "$pr")" >/dev/null; then
        log "deploy: #$issue open although PR #$pr merged — closed (#958)"
      else
        log "deploy: could not close #$issue (PR #$pr merged) — retried next tick"
      fi
    done || true
}

# file_issue <sha> — the bug issue for a failed deploy of <sha>, once: the
# step, rollback and log tail saved by fail() are in $faildir/<sha>.*; an
# issue whose title already names <sha> (open or closed) is reused.
file_issue() {
  local sha="$1" slug found url subject f="$faildir/$1"
  [[ -f "$f.meta" && ! -f "$f.issue" ]] || return 0
  slug="$(repo_slug)" || { log "deploy: GitHub unreachable — the issue for ${sha:0:7} is filed next tick"; return 0; }
  found="$(gh issue list -R "$slug" --state all --search "${sha:0:7} in:title" --json number,title -L 20 |
    python3 "$AGENT_REPO_DIR/scripts/agents/deploy_issue.py" find "$sha")" ||
    { log "deploy: could not search the issues — the issue for ${sha:0:7} is filed next tick"; return 0; }
  if [[ -n "$found" ]]; then
    echo "$found" > "$f.issue"; log "deploy: #$found already reports ${sha:0:7} — nothing filed"; return 0
  fi
  subject="$(git -C "$dir" log -1 --format=%s "$sha" 2>/dev/null || echo unknown)"
  python3 "$AGENT_REPO_DIR/scripts/agents/deploy_issue.py" body "$sha" "$f.meta" "$f.tail" "$f.range" "$dir/.env" "$dir/deploy.env" > "$f.body"
  url="$(gh issue create -R "$slug" --label bug --body-file "$f.body" \
    --title "$(python3 "$AGENT_REPO_DIR/scripts/agents/deploy_issue.py" title "$sha" "$subject")")" ||
    { log "deploy: could not file the issue for ${sha:0:7} — retried next tick"; return 0; }
  echo "${url##*/}" > "$f.issue"
  add_to_board "$url" "Triage" >/dev/null || log "deploy: $url filed but not put on the board"
  log "deploy: filed $url"
}

# fail <step> <log of the step> — the target failed: keep it in mvp.failed,
# roll mvp back to the last healthy commit, file the bug issue, stop.
fail() {
  local step="$1" f="$faildir/$target" rollback outcome
  echo "$target" > "$failed"
  tail -n 200 "$2" > "$f.tail" 2>/dev/null || true
  git -C "$dir" log --oneline "${deployed:+$deployed..}$target" 2>/dev/null | head -30 > "$f.range" || true
  log "deploy: mvp ${target:0:7} failed ($step)"
  if [[ -z "$deployed" ]]; then
    rollback="none: mvp has no earlier healthy deploy"
    outcome=failed
    notify "Deploy FAILED" "mvp ${target:0:7}: $step; nothing to roll back to"
  elif log "deploy: rolling mvp back to ${deployed:0:7}" && git -C "$dir" reset -q --hard "$deployed" &&
    build_images && start_images && wait_healthy "$url" "${DEPLOY_HEALTH_TIMEOUT_SEC:-300}" "$token"; then
    rollback="mvp rolled back to \`${deployed:0:7}\`, healthy"
    outcome=rolled_back
    env_record deploys.tsv mvp "$deployed" rollback
    log "deploy: mvp rolled back to ${deployed:0:7}, healthy"
    notify "Deploy FAILED, rolled back to ${deployed:0:7}" "mvp ${target:0:7}: $step"
  else
    rollback="**FAILED**: the rollback to \`${deployed:0:7}\` did not come back healthy, mvp is down (scripts/envctl.sh mvp logs)"
    outcome=failed
    log "deploy: ROLLBACK to ${deployed:0:7} FAILED — mvp is down; scripts/envctl.sh mvp logs"
    notify "Deploy FAILED, ROLLBACK FAILED" "mvp is down: ${target:0:7} and ${deployed:0:7} both unhealthy"
  fi
  printf '%s\n%s\n' "$step" "$rollback" > "$f.meta"
  if [[ "$outcome" == "rolled_back" ]]; then run_end rolled_back "$step failed: back to ${deployed:0:7}"
  else run_end failed "$step failed; rollback: ${deployed:+failed}${deployed:-none}"; fi
  file_issue "$target"
  exit 1
}

# healthy <timeout sec> — wait_healthy on mvp; when it fails, the last 80
# log lines are in $step_log for outage_reason and fail.
healthy() {
  wait_healthy "$url" "$1" "$token" && return 0
  env_compose mvp logs --no-color --tail 80 > "$step_log" 2>&1 || true
  return 1
}

# outage_reason — prints why $step_log reads as a Deribit outage (every bot
# exit a connect the exchange or the network refused, deploy_issue.py
# outage); fails when it does not.
outage_reason() { python3 "$AGENT_REPO_DIR/scripts/agents/deploy_issue.py" outage < "$step_log"; }

# exchange_outage <why> — still unhealthy, but only because Deribit is
# unreachable (#631: testnet answered 502 to every connect): not the commit's
# fault and a rollback could not come up either. mvp stays on the target, which
# is not marked failed, so the next tick deploys it again; notified once per
# commit, no issue filed, no rollback line (cmd/dora counts none).
exchange_outage() {
  log "deploy: mvp ${target:0:7} not healthy: $1 — exchange outage, not a bad commit; no rollback, retried next tick"
  if [[ ! -f "$faildir/$target.outage" ]]; then
    echo "$1" > "$faildir/$target.outage"
    notify "Deploy waiting: Deribit unreachable" "mvp ${target:0:7}: $1; retried each tick"
  fi
  rm -f "$step_log"
  run_end exchange_outage "$1"
  exit 1
}

# docker_housekeeping — after a healthy deploy (#548): every rebuild leaves the
# old image untagged and adds to the build cache, and nothing else prunes them
# (2026-10-30: the Docker disk full, the monitors' writes failed with ENOSPC).
# Removes untagged images and build cache older than 72 h — never volumes: a
# monitor's data lives in one. Then warns (log, notify, one open ticket) when
# the disk, as the monitor's volume sees it, is over 85 % full. Never fails
# the deploy.
docker_housekeeping() {
  local f="$AGENT_STATE_DIR/deploy/disk" pct slug found url
  docker image prune -f 2>&1 | tail -1 | sed 's/^/deploy: image prune: /' || log "deploy: docker image prune failed"
  docker builder prune -f --filter until=72h 2>&1 | tail -1 | sed 's/^/deploy: builder prune: /' || log "deploy: docker builder prune failed"
  env_compose mvp exec -T monitor df -P /app/data/monitor > "$f.df" 2>/dev/null || true
  pct="$(python3 "$AGENT_REPO_DIR/scripts/agents/deploy_disk.py" check < "$f.df")" || pct=""
  [[ -n "$pct" ]] || return 0
  log "deploy: WARNING the Docker disk is $pct % full — see docker system df"
  notify "Docker disk $pct % full" "mvp deploy ${target:0:7}: prune volumes or grow the disk"
  slug="$(repo_slug)" || { log "deploy: GitHub unreachable — no disk ticket"; return 0; }
  found="$(gh issue list -R "$slug" --state open --search "Docker disk in:title" --json number,title -L 20 |
    python3 "$AGENT_REPO_DIR/scripts/agents/deploy_disk.py" find)" || { log "deploy: could not search the issues — no disk ticket"; return 0; }
  if [[ -n "$found" ]]; then log "deploy: #$found already warns about the disk"; return 0; fi
  docker system df > "$f.sysdf" 2>&1 || true
  python3 "$AGENT_REPO_DIR/scripts/agents/deploy_disk.py" body "$pct" "$f.df" "$f.sysdf" > "$f.body"
  url="$(gh issue create -R "$slug" --label bug --body-file "$f.body" \
    --title "$(python3 "$AGENT_REPO_DIR/scripts/agents/deploy_disk.py" title "$pct")")" ||
    { log "deploy: could not file the disk ticket"; return 0; }
  add_to_board "$url" "Triage" >/dev/null || log "deploy: $url filed but not put on the board"
  log "deploy: filed $url"
}

# build_images — builds mvp's images one service at a time (#892): compose
# builds them all at once, and the monitor's `next build` beside the bots' Go
# builds, on a Docker VM that also runs stable, was killed for memory
# (2026-11-26, 2eaf8e9). The bots share one image context, so the second is
# cached. With no service listed, one plain build.
build_images() {
  local services svc
  services="$(env_compose mvp config --services 2>/dev/null)" || services=""
  [[ -n "$services" ]] || { env_compose mvp build; return; }
  for svc in $services; do
    log "deploy: building $svc"
    env_compose mvp build "$svc" || return
  done
}

# start_images — (re)starts mvp's stack on the images build_images just built,
# never building again (#903): `up --build` after build_images built every
# image once more, all at once — the parallel build #892 removed came back in
# the next step, and the monitor's `next build` beside the bots' Go builds took
# 38 min to compile and then timed out on its static pages (2026-11-27, c3e6335).
start_images() { env_compose mvp up -d --no-build; }

dir="$(env_dir mvp)"
faildir="$AGENT_STATE_DIR/deploy/failed"
if ! why="$(env_check mvp)"; then
  log "deploy: mvp is not ready ($why) — nothing deployed"; exit 0
fi
mkdir -p "$ENV_HISTORY"
state="$ENV_HISTORY/mvp.deployed"
failed="$ENV_HISTORY/mvp.failed"
git -C "$dir" fetch -q origin main
target="$(git -C "$dir" rev-parse origin/main)"
deployed="$(cat "$state" 2>/dev/null || true)"
if [[ "$target" == "$deployed" ]]; then
  log "deploy: mvp up to date (${target:0:7})"; close_out; exit 0
fi
if [[ "$target" == "$(cat "$failed" 2>/dev/null || true)" ]]; then
  log "deploy: ${target:0:7} failed before; waiting for a new commit"
  file_issue "$target" # when GitHub was unreachable at the failure
  exit 0
fi

mkdir -p "$AGENT_STATE_DIR/deploy" "$faildir"
deploy_log="$AGENT_STATE_DIR/deploy/$(date +%Y%m%d-%H%M%S)-${target:0:7}.log"
exec > >(tee -a "$deploy_log") 2>&1
# The run ledger (lib.sh): only a tick that tries a new commit is a run.
run_begin deploy "" "" "$deploy_log"
RUN_COMMIT="${target:0:7}"
log "deploy: mvp ${deployed:0:7} → ${target:0:7}"

url="$(env_monitor_url mvp)"
token="$(env_monitor_token mvp)"
env="$(bots_environment "$url" "$token")"
if [[ "$env" == "live" ]]; then
  log "deploy: mvp bots are live — automatic deploy is testnet-only"
  notify "Deploy skipped" "mvp bots are live: deploy ${target:0:7} by hand"
  run_end skipped "mvp bots are live: deploy by hand"
  exit 0
fi
branch="$(git -C "$dir" rev-parse --abbrev-ref HEAD)"
if [[ "$branch" != "main" || -n "$(git -C "$dir" status --porcelain --untracked-files=no)" ]]; then
  log "deploy: $dir is on '$branch' or has local changes — not touching it"
  notify "Deploy waiting" "the mvp clone must be a clean main to deploy ${target:0:7}"
  run_end skipped "mvp clone not a clean main"
  exit 0
fi

git -C "$dir" merge -q --ff-only origin/main
log "deploy: building and restarting mvp ($(env_version mvp))"
step_log="$faildir/$target.step.log"
: > "$step_log"
step="docker compose build"
rc=0; build_images >> "$step_log" 2>&1 || rc=$?
if [[ $rc -ne 0 ]] && oom="$(python3 "$AGENT_REPO_DIR/scripts/agents/deploy_issue.py" oom < "$step_log")"; then
  # The Docker VM ran out of memory (#892): the host's state, not the commit's.
  # Once more, one image at a time, before the rollback.
  log "deploy: the build was killed for memory ($oom) — building once more, one image at a time"
  echo "--- killed for memory; building once more, one image at a time (#892) ---" >> "$step_log"
  rc=0; build_images >> "$step_log" 2>&1 || rc=$?
  [[ $rc -ne 0 ]] || log "deploy: the second build passed"
fi
if [[ $rc -eq 0 ]]; then
  step="docker compose up"
  start_images >> "$step_log" 2>&1 || rc=$?
fi
cat "$step_log"
[[ $rc -eq 0 ]] || fail "$step" "$step_log"
if ! healthy "${DEPLOY_HEALTH_TIMEOUT_SEC:-300}"; then
  if why="$(outage_reason)"; then
    log "deploy: $why — not the commit; waiting up to ${DEPLOY_OUTAGE_WAIT_SEC:-600} s more"
    if ! healthy "${DEPLOY_OUTAGE_WAIT_SEC:-600}"; then
      why="$(outage_reason)" && exchange_outage "$why"
      fail "health check (no fresh decision loop within ${DEPLOY_HEALTH_TIMEOUT_SEC:-300} s + ${DEPLOY_OUTAGE_WAIT_SEC:-600} s)" "$step_log"
    fi
  else
    fail "health check (no fresh decision loop within ${DEPLOY_HEALTH_TIMEOUT_SEC:-300} s)" "$step_log"
  fi
fi
rm -f "$step_log" "$faildir/$target.outage"
echo "$target" > "$state"
env_record deploys.tsv mvp "$target"
log "deploy: mvp ${target:0:7} healthy"
run_end deployed "healthy on mvp"

docker_housekeeping || true
close_out "$target"
"$AGENT_REPO_DIR/scripts/prune_branches.sh" "$dir" | tail -1 || true # merged agent branches
notify "Deployed to mvp" "${target:0:7}: $(git -C "$dir" log -1 --format=%s "$target")"
