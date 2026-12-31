#!/usr/bin/env bash
# host_deploy.sh — runs ON a cloud host (as root, through scripts/cd/remote.sh
# deploy), from a release folder that remote.sh unpacked (docs/cloud.md):
#
#   host_deploy.sh <stable|mvp> <release dir> <commit> <version> <tag|-> <trigger> <why|-> <bot image> <monitor image>
#
# The host holds one environment under $OPTIONSBOT_ROOT (/opt/optionsbot):
#   <env>/deploy.env   written once by `remote.sh <env> init`
#   <env>/.env         the Deribit keys and monitor secrets: placed by hand, or
#                      fetched from GCP Secret Manager on every deploy (SECRETS_SOURCE=gcp)
#   <env>/data/        the bots' journals and history (persistent disk)
#   releases/<env>/    the unpacked releases and `current` (the running one)
#   history/deploys.tsv  the same lines as the local environments (env_record)
#
# It copies the release's compose files and configs into <env>, pulls the
# images (pinned by digest), restarts what changed — compose stops a bot
# before starting its new container, so a bot never runs twice on its
# account — and waits for every bot's decision loop to report again. Not
# healthy in DEPLOY_HEALTH_TIMEOUT_SEC (300): it goes back to the previous
# release and fails.
set -euo pipefail

ROOT="${OPTIONSBOT_ROOT:-/opt/optionsbot}"
die() { echo "host_deploy: $*" >&2; exit 1; }
log() { echo "host_deploy: $*"; }

[[ $# -eq 9 ]] || die "usage: host_deploy.sh <env> <release dir> <commit> <version> <tag|-> <trigger> <why|-> <bot image> <monitor image>"
env="$1" rel="$2" commit="$3" version="$4" tag="$5" trigger="$6" why="$7" bot_image="$8" monitor_image="$9"
case "$env" in stable | mvp) ;; *) die "unknown environment '$env' (stable | mvp)" ;; esac
[[ -f "$rel/docker-compose.yml" && -f "$rel/docker-compose.cloud.yml" ]] || die "$rel is not a release folder"

export OPTIONSBOT_ENVS="$ROOT"
# shellcheck source=scripts/env_lib.sh
source "$rel/scripts/env_lib.sh"
dir="$(env_dir "$env")"
releases="$ROOT/releases/$env"
mkdir -p "$releases"

# One deploy at a time per environment.
exec 9>"$releases/.lock"
flock -n 9 || die "another deploy of $env is running"

[[ -f "$dir/deploy.env" ]] || die "$dir/deploy.env is missing: run scripts/cd/remote.sh $env init"
[[ "$(env_file_var "$dir/deploy.env" OPTIONSBOT_ENV)" == "$env" ]] || die "$dir/deploy.env must say OPTIONSBOT_ENV=$env"
[[ -n "$(env_port "$env")" ]] || die "$dir/deploy.env has no MONITOR_PORT"

# .env: from Secret Manager (one secret holding the whole file), or placed by hand.
if [[ "$(env_file_var "$dir/deploy.env" SECRETS_SOURCE)" == "gcp" ]]; then
  secret="$(env_file_var "$dir/deploy.env" GCP_DOTENV_SECRET)"
  umask 077
  gcloud secrets versions access latest --secret="${secret:-optionsbot-dotenv}" > "$dir/.env.new" ||
    die "could not read the secret ${secret:-optionsbot-dotenv} (docs/cloud.md \"Secrets\")"
  mv "$dir/.env.new" "$dir/.env"
fi
[[ -s "$dir/.env" ]] || die "$dir/.env is missing: this environment's own Deribit keys (docs/cloud.md \"Secrets\")"
# The bots run as uid 10001 and read the .env mounted read-only.
chown 10001:10001 "$dir/.env"
chmod 0400 "$dir/.env"
[[ -n "$(env_file_var "$dir/.env" DERIBIT_CLIENT_ID)" ]] || die "$dir/.env has no DERIBIT_CLIENT_ID"
env_linear_check "$env" || exit 1
env_accounts_distinct "$dir" || exit 1

for d in btc eth sol xrp monitor/reports; do
  mkdir -p "$dir/data/$d"
done
chown 10001:10001 "$dir/data/btc" "$dir/data/eth" "$dir/data/sol" "$dir/data/xrp"

# install <release dir>: the release's compose files and configs become the environment's.
install() {
  cp "$1/docker-compose.yml" "$1/docker-compose.cloud.yml" "$dir/"
  cp "$1"/config_*.yaml "$dir/"
}

# compose <version> <bot image> <monitor image> <docker compose args...>
compose() {
  local ver="$1" bot="$2" mon="$3" line
  shift 3
  (cd "$dir" &&
    while IFS= read -r line; do export "${line?}"; done < <(env_compose_vars "$env" "${1:-}") &&
    BOT_VERSION="$ver" BOT_IMAGE="$bot" MONITOR_IMAGE="$mon" \
      docker compose -f docker-compose.yml -f docker-compose.cloud.yml --env-file .env --env-file deploy.env "$@")
}

# start <release dir> <version> <bot image> <monitor image> — and wait for health.
start() {
  install "$1"
  compose "$2" "$3" "$4" pull --quiet &&
    compose "$2" "$3" "$4" up -d --no-build &&
    wait_healthy "$(env_monitor_url "$env")" "${DEPLOY_HEALTH_TIMEOUT_SEC:-300}" "$(env_monitor_token "$env")"
}

prev=""
[[ -f "$releases/current" ]] && prev="$(cat "$releases/current")"

log "$env → ${version} (${commit:0:7})"
if start "$rel" "$version" "$bot_image" "$monitor_image"; then
  printf '%s %s %s %s %s\n' "$commit" "$version" "$rel" "$bot_image" "$monitor_image" > "$releases/current"
  if [[ "$env" == stable ]]; then
    env_record deploys.tsv stable "$commit" release "$tag" "$trigger" cd "$why"
  else
    env_record deploys.tsv mvp "$commit"
  fi
  # Keep the five newest releases; images older than two weeks and unused go
  # (a rollback pulls its image again).
  find "$releases" -mindepth 1 -maxdepth 1 -type d -printf '%T@ %p\n' | sort -rn | tail -n +6 | cut -d' ' -f2- |
    while IFS= read -r old; do [[ "$old" == "$rel" ]] || rm -rf "$old"; done
  docker image prune -af --filter "until=336h" >/dev/null || true
  log "$env healthy on ${version}"
  exit 0
fi

log "$env not healthy on ${version}"
if [[ -z "$prev" ]]; then
  die "first deploy of $env is not healthy and there is nothing to go back to: read scripts/cd/remote.sh $env logs"
fi
read -r pcommit pversion prel pbot pmon <<< "$prev"
log "going back to ${pversion} (${pcommit:0:7})"
if start "$prel" "$pversion" "$pbot" "$pmon"; then
  env_record deploys.tsv "$env" "$pcommit" rollback "$pversion"
  die "rolled back to ${pversion}: ${version} was not healthy"
fi
die "the rollback to ${pversion} is not healthy either: read scripts/cd/remote.sh $env logs"
