# shellcheck shell=bash
# limit_lib.sh — usage and rate limits of the agents (sourced by lib.sh, and by
# test_requeue.py on its own: no side effect when sourced). Bash 3.2-safe.
#
# A run that hits the Claude usage limit or GitHub's rate limit records it; no
# new Claude run starts until the limit resets when its message says when
# (#943), else for 30 min, then one at a time for an hour, then the
# configured parallelism again (tick.sh). The numbers adapt instead of being
# tuned by hand (product owner, 2026-10-19: "find the optimum value, like 3
# parallel, 5 or 2").
#
# Needs LIMIT_FILE and a log function (lib.sh sets both).

# The wordings seen so far. Claude's weekly limit reads "You've hit your weekly
# limit · resets 11pm (America/Sao_Paulo)" (#237: unrecognised, it blocked 28
# cards); the generic forms catch the next variant. requeue.py reads this line.
LIMIT_PATTERN="session limit|usage limit|weekly limit|hit your .*limit|limit · resets|rate limit|secondary rate|HTTP 429|overloaded"

# When the limit's message says when it resets ("resets 11pm (America/Sao_Paulo)",
# limit_reset.py), that time (epoch) is kept in LIMIT_UNTIL_FILE and no Claude
# run starts before it, then one at a time for an hour (#943: a ~7 h limit
# was probed by one Reviewer run every ~34 min, 15 skipped_limit runs).
LIMIT_UNTIL_FILE="${LIMIT_UNTIL_FILE:-${LIMIT_FILE}_until}"
LIMIT_LIB_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# note_limit <output file> — true (and recorded) when the output shows a limit.
note_limit() {
  grep -qiE "$LIMIT_PATTERN" "$1" 2>/dev/null || return 1
  local now until
  now="$(date -u +%s)"
  echo "$now" > "$LIMIT_FILE"
  until="$(python3 "$LIMIT_LIB_DIR/limit_reset.py" "$1" 2>/dev/null || true)"
  if [[ "$until" =~ ^[0-9]+$ && "$until" -gt "$now" ]]; then
    echo "$until" > "$LIMIT_UNTIL_FILE"
    log "a usage/rate limit was hit: it resets in $(( (until - now + 59) / 60 )) min — no new agent run until then, then one at a time for an hour"
  else
    log "a usage/rate limit was hit: new agent runs pause 30 min, then run one at a time for an hour"
  fi
}

# FAST_FAILURE_SEC: a run that fails sooner never did any work.
FAST_FAILURE_SEC=60

# note_stop <exit code> <seconds run> <output file> — true (and recorded like a
# limit) when the run stopped for the infrastructure, not for the card: the
# output shows a limit, or the run exited non-zero in under FAST_FAILURE_SEC
# with no answer block (RESULT:, REVIEW-JSON, PM-*) — a limit worded in a way
# LIMIT_PATTERN does not know yet, a CLI that cannot start. Such a stop never
# labels a card agent:needs-human.
note_stop() {
  note_limit "$3" && return 0
  [[ "$1" -ne 0 && "$2" -lt "$FAST_FAILURE_SEC" ]] || return 1
  grep -qE '^RESULT:|<!-- (REVIEW-JSON|PM-[A-Z]+)' "$3" 2>/dev/null && return 1
  date -u +%s > "$LIMIT_FILE"
  log "a run failed in $2 s (exit $1) with no answer: treated as a limit — new agent runs pause 30 min"
}

# ── Budget: how much of the person's Claude plan the agents may use ─────────
# The agents share the plan with the person's own Claude use (Desktop, chat):
# product owner 2026-10-23, "slow down … I can't even use Claude Desktop".
# <envs>/agents.env (outside both clones, so a deploy never resets it; read by
# tick.sh and lib.sh, example: scripts/agents/agents.env.example) sets:
#   AGENTS_PAUSED=1            no new Claude run at all
#   AGENT_HOURS=20-8           local hours a run may start in (from-to, wraps
#                              midnight; empty or 0-24 = any hour)
#   AGENT_MAX_RUNS_PER_DAY=20  Claude runs started per local day, all agents
#   DEV_PARALLEL, REVIEW_PARALLEL, PM_ANSWER_PARALLEL (1 each by default)
#   DEV_MODEL, REVIEW_MODEL, PM_MODEL, SME_MODEL (e.g. sonnet: cheaper runs)
#   DEV_LIGHT_MODEL (sonnet), DEV_LIGHT_EPICS (E5,E11): the Dev model for
#                              documents/research cards when DEV_MODEL is unset
#   AUTO_RELEASE=0             no automatic release of stable (release.sh, #471)
#   REQUESTS_FILE=0            the tick does not run requests.sh (assistant requests, #852)
#   REQUESTS_FILE_LIVE=1       requests.sh also files a DERIBIT_ENV=live environment's requests
#   USAGE_PAIN_ISSUES=1        usage.sh files repeated survey pains as Triage issues (#1031; off: a local notification only)
# A variable already set in the environment wins over the file.
AGENTS_ENV_FILE="${AGENTS_ENV_FILE:-${ENVS_DIR:-}/agents.env}"
load_budget() {
  [[ -f "$AGENTS_ENV_FILE" ]] || return 0
  local line key
  while IFS= read -r line || [[ -n "$line" ]]; do
    line="${line%%#*}"; line="${line//[[:space:]]/}"
    [[ "$line" == *=* ]] || continue
    key="${line%%=*}"
    case "$key" in
      AGENTS_PAUSED|AGENT_HOURS|AGENT_MAX_RUNS_PER_DAY|DEV_PARALLEL|REVIEW_PARALLEL|PM_ANSWER_PARALLEL|DEV_MODEL|DEV_LIGHT_MODEL|DEV_LIGHT_EPICS|REVIEW_MODEL|PM_MODEL|SME_MODEL|AUTO_RELEASE|REQUESTS_FILE|REQUESTS_FILE_LIVE|USAGE_PAIN_ISSUES)
        [[ -n "${!key+x}" ]] || export "$key=${line#*=}" ;;
    esac
  done < "$AGENTS_ENV_FILE"
}
load_budget

# The Claude runs started, one "<epoch> <agent>" line each (budget_take).
BUDGET_FILE="${BUDGET_FILE:-$(dirname "$LIMIT_FILE")/claude_runs}"

# runs_today → Claude runs started since local midnight.
runs_today() {
  local midnight
  midnight="$(python3 -c 'import datetime as d; print(int(d.datetime.combine(d.date.today(), d.time()).timestamp()))')"
  awk -v m="$midnight" '$1 >= m { n++ } END { print n + 0 }' "$BUDGET_FILE" 2>/dev/null || echo 0
}

# budget_reason → why no Claude run may start now (empty: it may).
budget_reason() {
  [[ "${AGENTS_PAUSED:-0}" != "1" ]] || { echo "paused (AGENTS_PAUSED=1)"; return; }
  local hours="${AGENT_HOURS:-}" from to h
  if [[ -n "$hours" && "$hours" == *-* ]]; then
    from=$((10#${hours%-*})); to=$((10#${hours#*-})); h=$((10#$(date +%H)))
    if [[ $from -lt $to ]]; then
      [[ $h -ge $from && $h -lt $to ]] || { echo "outside agent hours $hours"; return; }
    elif [[ $from -gt $to ]]; then
      [[ $h -ge $from || $h -lt $to ]] || { echo "outside agent hours $hours"; return; }
    fi
  fi
  local max="${AGENT_MAX_RUNS_PER_DAY:-30}" n
  n="$(runs_today)"
  [[ "$n" -lt "$max" ]] || echo "daily budget used ($n of $max Claude runs)"
}

# budget_take <agent> — records a Claude run, just before `claude -p`.
budget_take() {
  mkdir -p "$(dirname "$BUDGET_FILE")" 2>/dev/null || true
  echo "$(date -u +%s) $1" >> "$BUDGET_FILE"
}

# parallel_max <configured> → how many instances may run now: 0 outside the
# budget (budget_reason), 0 before a known reset (LIMIT_UNTIL_FILE) or within
# 30 min of a limit hit, 1 within an hour after that reset or 90 min of the
# hit, else <configured>.
parallel_max() {
  local t u now age why
  why="$(budget_reason)"
  if [[ -n "$why" ]]; then log "agents: no new Claude run — $why" >&2; echo 0; return; fi
  now="$(date -u +%s)"
  t="$(cat "$LIMIT_FILE" 2>/dev/null || echo 0)"; [[ "$t" =~ ^[0-9]+$ ]] || t=0
  u="$(cat "$LIMIT_UNTIL_FILE" 2>/dev/null || echo 0)"; [[ "$u" =~ ^[0-9]+$ ]] || u=0
  # A reset older than the last hit belongs to an earlier limit.
  [[ $u -ge $t ]] || u=0
  if [[ $now -lt $u ]]; then
    log "agents: no new Claude run — the usage limit resets in $(( (u - now + 59) / 60 )) min" >&2; echo 0; return
  fi
  age=$(( now - t ))
  if [[ $age -lt 1800 ]]; then echo 0
  elif [[ $age -lt 5400 || $now -lt $(( u + 3600 )) ]]; then echo 1
  else echo "$1"; fi
}
