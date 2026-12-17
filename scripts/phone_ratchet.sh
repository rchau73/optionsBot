#!/usr/bin/env bash
# phone_ratchet.sh — the phone ratchet (#1116, epic E12): a screen the phone
# check measures may not get worse than frontend/e2e/phone-baseline.json.
#
#   bash scripts/phone_ratchet.sh            compare the last `npm run test:phone` with the baseline
#   bash scripts/phone_ratchet.sh --update   write better values and new screens into the baseline
#                                            — locally only, committed in a reviewed PR (CI refuses)
#
# Per screen (each page at 360 px, each content state at 360 and 390 px, each
# dialog walked by keyboard): page overflow, kinds of tap target under 44 px,
# the smallest drawn text, focus failures, and each menu page's visible
# requests and bytes per minute. Tolerances: frontend/e2e/ratchet.js.
# A failure names the screen, the metric, the baseline and the new value.
# CI's "Phone viewport check" runs it after npm run test:phone, only on a pull
# request that touches the monitor (scripts/agents/checkfail.py suites).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
exec node frontend/scripts/phone-ratchet.mjs "$@"
