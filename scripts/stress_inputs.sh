#!/usr/bin/env bash
# Captures the inputs of the stress test (cmd/stress) into a folder:
#   positions.json  the bot's book            (monitor → bot /api/positions)
#   account.json    Deribit margin figures    (monitor → bot /api/account)
#   market.json     DVOL daily closes, the perpetual's daily closes and spot
#                   (Deribit MAINNET public market data — read only, no key)
# Usage: scripts/stress_inputs.sh [btc|eth|sol|xrp] [out_dir]
# (sol, xrp: positions.json and account.json only, #1004)
# The monitor must be running (docker compose up), on MONITOR_URL; it is read
# with MONITOR_TOKEN, default stable's MONITOR_API_TOKEN (scripts/env_lib.sh).
set -euo pipefail
# shellcheck source=env_lib.sh
source "$(dirname "$0")/env_lib.sh"

bot="${1:-btc}"
out="${2:-data/stress/$bot}"
monitor="${MONITOR_URL:-http://127.0.0.1:3000}"
token="${MONITOR_TOKEN:-$(env_monitor_token stable)}"
# The token goes to curl on stdin, never on the command line.
monitor_get() { printf 'Authorization: Bearer %s\n' "$token" | curl -fsS -H @- "$@"; }
cur="$(echo "$bot" | tr '[:lower:]' '[:upper:]')"
api="https://www.deribit.com/api/v2/public"
now_ms=$(( $(date +%s) * 1000 ))
from_ms=$(( now_ms - 400 * 86400 * 1000 )) # ~13 months: a year of IV percentile + warm-up

mkdir -p "$out"
monitor_get "$monitor/api/bots/$bot/positions" -o "$out/positions.json"
monitor_get "$monitor/api/bots/$bot/account" -o "$out/account.json"
# A SOL or XRP bot (#1004): its book and account (the evidence report's
# starting USDC balance) only. Deribit has no DVOL for it and cmd/stress's
# shocks are not validated for a USDC-settled coin, so no market.json.
case " $ENV_LINEAR_COINS " in
  *" $cur "*)
    echo "inputs in $out — positions and account only: $cur has no DVOL and the standard shocks are not validated for it"
    exit 0 ;;
esac
dvol=$(curl -fsS "$api/get_volatility_index_data?currency=$cur&start_timestamp=$from_ms&end_timestamp=$now_ms&resolution=1D")
closes=$(curl -fsS "$api/get_tradingview_chart_data?instrument_name=$cur-PERPETUAL&start_timestamp=$from_ms&end_timestamp=$now_ms&resolution=1D")

python3 - "$out/market.json" <<PY
import json, sys
dvol = json.loads('''$dvol''')["result"]["data"]          # [ts, open, high, low, close]
tv = json.loads('''$closes''')["result"]                  # ticks[], close[]
market = {
    "dvol": [[d[0], d[4]] for d in dvol],
    "closes": [[t, c] for t, c in zip(tv["ticks"], tv["close"])],
    "spot": tv["close"][-1],
}
json.dump(market, open(sys.argv[1], "w"))
print(f"{sys.argv[1]}: {len(market['dvol'])} DVOL days, {len(market['closes'])} closes, spot {market['spot']}")
PY
echo "inputs in $out — run: go run ./cmd/stress -dir $out -shock crash -calm 14"
