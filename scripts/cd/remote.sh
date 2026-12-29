#!/usr/bin/env bash
# remote.sh — one command for a cloud environment, from your checkout or from
# the CD workflow (docs/cloud.md). The environment is stable (Production) or
# mvp (Staging); production and staging are accepted as their names.
#
#   remote.sh <env> init                 write the host's deploy.env (once)
#   remote.sh <env> deploy <commit> <version> <tag|-> <trigger> <why|-> <bot image> <monitor image>
#   remote.sh <env> status               containers and the running release
#   remote.sh <env> logs [compose logs args]   e.g. logs -f --tail 100 bot-btc
#   remote.sh <env> kill <bot>           the kill switch (SIGUSR1): flatten and stay idle
#   remote.sh <env> restart <service>    e.g. resume trading after the kill switch
#   remote.sh <env> tunnel [local port]  the monitor on http://localhost:<port>
#   remote.sh <env> push-data <dir>      copy a local environment's data/ up (migration; the stack must be down)
#   remote.sh <env> down                 stop the stack (before moving its data or account)
#   remote.sh <env> ssh                  a shell on the host
#
# Where the host is comes from the environment (the CD workflow sets it from
# the GitHub Environment's variables), else from
# ~/.config/optionsbot/cloud-<env>.env (KEY=value lines, not secret):
#   CD_TARGET=gcp    GCP_PROJECT, GCP_ZONE, GCP_VM (SSH through IAP)
#   CD_TARGET=ssh    SSH_HOST (user@host), SSH_PORT (22)
#   MONITOR_PORT     the host's monitor port (stable 3000, mvp 3100)
#   SECRETS_SOURCE   gcp (.env from Secret Manager on every deploy) or file (placed by hand); init only
set -euo pipefail

die() { echo "remote.sh: $*" >&2; exit 1; }
[[ $# -ge 2 ]] || die "usage: remote.sh <stable|mvp> <init|deploy|status|logs|kill|restart|tunnel|push-data|down|ssh> [args]"
env="$1" cmd="$2"
shift 2
case "$env" in
  stable | production) env=stable ;;
  mvp | staging) env=mvp ;;
  *) die "unknown environment '$env' (stable | mvp)" ;;
esac

ROOT=/opt/optionsbot
repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
conf="${CD_CONFIG:-$HOME/.config/optionsbot/cloud-$env.env}"

# setting <KEY> [default] — the environment's value, else the config file's, else the default.
setting() {
  local v="${!1:-}"
  if [[ -z "$v" && -f "$conf" ]]; then
    v="$(sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*//p" "$conf" | tail -1 | sed -e 's/[[:space:]]*$//' -e 's/^["'\'']//' -e 's/["'\'']$//')"
  fi
  echo "${v:-${2:-}}"
}

target="$(setting CD_TARGET)"
default_port=3100
[[ "$env" == stable ]] && default_port=3000
port="$(setting MONITOR_PORT "$default_port")"
project="optionsbot-$env"

# on_host <command> — run a command on the host (stdin passes through).
on_host() {
  case "$target" in
    gcp)
      gcloud compute ssh "$(setting GCP_VM)" --project "$(setting GCP_PROJECT)" --zone "$(setting GCP_ZONE)" \
        --tunnel-through-iap --quiet --strict-host-key-checking=no --command "$1"
      ;;
    ssh)
      ssh -o BatchMode=yes -p "$(setting SSH_PORT 22)" "$(setting SSH_HOST)" "$1"
      ;;
    *) die "no CD_TARGET for $env: set it (gcp | ssh) in $conf or the environment (docs/cloud.md)" ;;
  esac
}

# q <args...> — the arguments quoted for the host's shell.
q() { printf '%q ' "$@"; }

case "$cmd" in
  init)
    secrets="$(setting SECRETS_SOURCE file)"
    case "$secrets" in gcp | file) ;; *) die "SECRETS_SOURCE must be gcp or file" ;; esac
    if [[ "$env" == stable ]]; then
      body="OPTIONSBOT_ENV=stable
MONITOR_PORT=$port
BOT_RECORD_MARKET=1
BOT_LINEAR=$(setting BOT_LINEAR 0)
SECRETS_SOURCE=$secrets"
    else
      body="OPTIONSBOT_ENV=mvp
MONITOR_PORT=$port
BOT_RECORD_MARKET=0
BOT_CONFIG_BTC=./config_btc.mvp.yaml
BOT_LINEAR=$(setting BOT_LINEAR 1)
SECRETS_SOURCE=$secrets"
    fi
    printf '%s\n' "$body" | on_host "sudo mkdir -p $ROOT/$env && if [ -f $ROOT/$env/deploy.env ]; then echo 'deploy.env already there, left as it is:'; sudo cat $ROOT/$env/deploy.env; else sudo tee $ROOT/$env/deploy.env; fi"
    ;;
  deploy)
    [[ $# -eq 7 ]] || die "usage: remote.sh <env> deploy <commit> <version> <tag|-> <trigger> <why|-> <bot image> <monitor image>"
    commit="$1"
    rel="$ROOT/releases/$env/$commit"
    # The release: compose files, configs and the scripts the host runs, from that commit.
    configs=()
    while IFS= read -r f; do configs+=("$f"); done < <(git -C "$repo" ls-tree --name-only "$commit" | grep '^config_.*\.yaml$')
    git -C "$repo" archive --format=tar.gz "$commit" docker-compose.yml docker-compose.cloud.yml "${configs[@]}" \
      scripts/env_lib.sh scripts/env_registry.py scripts/cd |
      on_host "sudo rm -rf $(q "$rel") && sudo mkdir -p $(q "$rel") && sudo tar -xzf - -C $(q "$rel")"
    on_host "sudo bash $(q "$rel/scripts/cd/host_deploy.sh" "$env" "$rel" "$@")"
    ;;
  status)
    on_host "sudo docker compose -p $project ps; echo; echo 'release:'; sudo cat $ROOT/releases/$env/current 2>/dev/null || echo none"
    ;;
  logs)
    on_host "sudo docker compose -p $project logs $(q "${@:---tail=200}")"
    ;;
  kill)
    [[ $# -eq 1 ]] || die "usage: remote.sh <env> kill <bot-btc|bot-eth|bot-sol|bot-xrp>"
    on_host "sudo docker compose -p $project kill -s SIGUSR1 $(q "$1")"
    ;;
  restart)
    [[ $# -ge 1 ]] || die "usage: remote.sh <env> restart <service>..."
    on_host "sudo docker compose -p $project restart $(q "$@")"
    ;;
  down)
    on_host "sudo docker compose -p $project --profile linear down"
    ;;
  tunnel)
    local_port="${1:-$port}"
    echo "monitor: http://localhost:$local_port (Ctrl-C ends it)"
    case "$target" in
      gcp)
        # The monitor listens on the host's 127.0.0.1 only: forward through SSH (over IAP).
        gcloud compute ssh "$(setting GCP_VM)" --project "$(setting GCP_PROJECT)" --zone "$(setting GCP_ZONE)" \
          --tunnel-through-iap -- -N -L "$local_port:127.0.0.1:$port"
        ;;
      ssh) ssh -N -p "$(setting SSH_PORT 22)" -L "$local_port:127.0.0.1:$port" "$(setting SSH_HOST)" ;;
      *) die "no CD_TARGET for $env (docs/cloud.md)" ;;
    esac
    ;;
  push-data)
    [[ $# -eq 1 && -d "$1/data" ]] || die "usage: remote.sh <env> push-data <local environment dir holding data/>"
    if on_host "sudo docker compose -p $project ps -q | grep -q ."; then
      die "$env is running on the host: run remote.sh $env down first"
    fi
    tar -C "$1" -czf - --exclude data/agents --exclude data/sme data |
      on_host "sudo mkdir -p $ROOT/$env && sudo tar -xzf - -C $ROOT/$env && sudo chown -R 10001:10001 $ROOT/$env/data/btc $ROOT/$env/data/eth $(if [[ -d "$1/data/sol" ]]; then echo "$ROOT/$env/data/sol"; fi) $(if [[ -d "$1/data/xrp" ]]; then echo "$ROOT/$env/data/xrp"; fi)"
    echo "data/ copied to $env; deploy to start it"
    ;;
  ssh)
    case "$target" in
      gcp) gcloud compute ssh "$(setting GCP_VM)" --project "$(setting GCP_PROJECT)" --zone "$(setting GCP_ZONE)" --tunnel-through-iap ;;
      ssh) ssh -p "$(setting SSH_PORT 22)" "$(setting SSH_HOST)" ;;
      *) die "no CD_TARGET for $env (docs/cloud.md)" ;;
    esac
    ;;
  *) die "unknown command '$cmd'" ;;
esac
