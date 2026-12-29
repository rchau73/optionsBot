# Operations guide

How to run, watch and stop the bot.
For architecture and design see the [main README](../README.md); for the trading logic in plain language see [OptionStrategy.md](../OptionStrategy.md).

> Testnet is the default.
> Live trading only happens with `DERIBIT_ENV=live` in `.env` — an explicit opt-in.

## Contents
- [Run locally](#run-locally)
- [Environments: stable and mvp](#environments-stable-and-mvp)
- [Live monitor](#live-monitor)
- [Watch the logs](#watch-the-logs)
- [Kill switch](#kill-switch)
- [BTC and ETH side by side](#btc-and-eth-side-by-side)
- [macOS sleep caveat](#macos-sleep-caveat)
- [Troubleshooting](#troubleshooting)
- [Account keys (registry and key store)](#account-keys-registry-and-key-store)

## Run locally

```bash
cp .env.example .env          # add your Deribit testnet API key (account:read, trade:read_write)
make build                    # → ./bot
./bot --config config_btc.yaml          # testnet
./bot --config config_btc.yaml --debug  # per-cycle diagnostics
```

## Environments: stable and mvp

Two local environments run side by side and **share nothing at runtime**.
They can also run on cloud hosts, deployed by GitHub Actions: [cloud.md](cloud.md).
Your development checkout runs neither.

| | **stable** (pseudo-production) | **mvp** (staging) |
|---|---|---|
| Where | `~/dev/go/optionsBot-env/stable` (its own clone) | `~/dev/go/optionsBot-env/mvp` (its own clone) |
| Code | a **release tag**, changed only by `scripts/promote.sh` (a person, or the agents' weekly/hotfix release) | `main`: `scripts/agents/deploy.sh` moves it after every merge |
| Deribit | its own testnet account (`.env` in the clone) | **another** testnet subaccount (`.env` in the clone) |
| Monitor | <http://localhost:3000> | <http://localhost:3100> |
| Data | its own `data/`: the track record, never reset | its own `data/` |
| Market recorder | on | off (`BOT_RECORD_MARKET=0`): one dataset, no duplicate mainnet calls |
| BTC direction source (`gex_direction`) | `sma` (`config_btc.yaml`; `bias` from 2026-10-12 to the trial's end, #574) | `sma` (`config_btc.mvp.yaml`, `BOT_CONFIG_BTC` in `deploy.env`, #168; identical to stable's since #574) |
| Agents | the SME agent judges performance here | the agents run from this clone; the SME agent verifies fixes here |
| Bots | `bot-btc`, `bot-eth` | also `bot-sol` and `bot-xrp` (#837, `BOT_LINEAR=1` in `deploy.env`), each on its **own** testnet account with 5,000 USDC |

The environments folder is `optionsBot-env` beside your checkout (`~/dev/go/optionsBot` → `~/dev/go/optionsBot-env`), holding `stable/`, `mvp/`, `history/` (deploys and promotions) and `agent-worktrees/`; set `OPTIONSBOT_ENVS` to put it elsewhere.

**Run `scripts/envctl.sh` and `scripts/promote.sh` from your development checkout** (`~/dev/go/optionsBot`), on an up-to-date `main`.
Each environment's clone keeps the scripts of the code it runs: stable's are its release tag's, which may predate today's layout or checks.
Only the scheduled agents run from the mvp clone, which `deploy.sh` keeps on `main`.

**Why separate accounts:** at startup a bot cancels every order of its currency on the account, and every cycle it adopts any short position it finds there.
Two environments on one account would cancel each other's orders and manage each other's positions.
`envctl.sh` refuses to start an environment whose `DERIBIT_CLIENT_ID` (or monitor port) another one uses.
The account check covers every folder of `~/dev/go/optionsBot-env` with a `.env`, not only stable and mvp (#538, `env_accounts_distinct`), and names both folders.
When a clone holds an account registry (`data/accounts.json`, `internal/accounts`), the check also reads it through `go run ./cmd/accounts -check -json` (#800, `env_registry_check`, `scripts/env_registry.py`; read-only):
- each bot is matched to its account by currency and config file name (BTC: `BOT_CONFIG_BTC` of `deploy.env`, else `config_btc.yaml`; ETH: `config_eth.yaml`; with `BOT_LINEAR=1`, SOL: `config_sol.yaml` and XRP: `config_xrp.yaml`);
- it refuses a registry that breaks a rule, an account whose key is not `ok` (missing, revoked, may move funds, unknown scope), a bot listed under two accounts, and two folders whose registries map a bot to the same account id (naming both folders);
- a bot not in the registry is noted on stderr, and refused only when the registry lists its currency under another account;
- the refusal names the account id and the state, never a key id, client id or scope string; without a registry file nothing changes.
Each bot also checks its own API key at startup: a key that can move funds (withdraw or transfer) logs an ERROR, shows `key_scope.can_move_funds: true` in `/api/status` and is journaled as `key_scope`, but the bot still starts — replace it with a trade-only key (`account:read trade:read_write`).

```bash
scripts/envctl.sh mvp init              # clone into ~/dev/go/optionsBot-env/mvp + write deploy.env; then add its .env
scripts/envctl.sh mvp check             # set up, and sharing nothing with stable?
scripts/envctl.sh stable up             # build and start
scripts/envctl.sh stable status         # version, containers, monitor URL
scripts/envctl.sh stable logs -f bot-btc
scripts/envctl.sh stable stop bot-eth   # any scripts/envctl.sh stable command, on that stack only
scripts/envctl.sh stable down
```

Each clone's `deploy.env` holds `OPTIONSBOT_ENV`, `MONITOR_PORT` and `BOT_RECORD_MARKET`, plus, in mvp, `BOT_CONFIG_BTC=./config_btc.mvp.yaml` and `BOT_LINEAR=1` (`deploy.env.example` shows both).
`config_btc.mvp.yaml` is identical to `config_btc.yaml` since the bias trial ended (#574), and `TestConfig_MVPBTCEqualsStable` fails on any difference: when you change `config_btc.yaml`, copy the change there.
`envctl.sh` also sets `BOT_VERSION` (`git describe`), and the bots report `deployment` and `version` in `/api/status`, which the monitor header shows (**STABLE · v0.3.0**, **MVP · v0.3.0-4-gabc123**).

**The SOL and XRP bots (mvp, #837).**
They trade Deribit's USDC-settled options on `config_sol.yaml` and `config_xrp.yaml` (slots 30 and 50 DTE at 0.16 Δ), with the futures hedge on from their first start.
`BOT_LINEAR=1` in `deploy.env` turns them on: `env_compose` then starts the compose profile `linear` (`bot-sol` on `:8083`, `bot-xrp` on `:8084`, data in `data/sol` and `data/xrp`) and adds them to the monitor's `BOT_APIS` (`env_compose_vars`).
Without it (stable, or an mvp clone whose `deploy.env` predates it) nothing changes; stable gets them only when a person adds the line and the keys there after a release.
To switch them off, set `BOT_LINEAR=0` and run `scripts/envctl.sh mvp stop bot-sol bot-xrp`, then redeploy: a deploy's `up` leaves the two containers out but does not stop them, while `down`, `stop`, `rm` and `kill` always include the profile.
Each runs on its **own** Deribit testnet account, never the BTC/ETH one: two USDC bots on one account would cancel each other's orders and share one USDC margin.
The person adds the keys to the mvp clone's `.env`, each a trade-only key (`account:read trade:read_write`) of a subaccount holding 5,000 USDC:

```bash
SOL_DERIBIT_CLIENT_ID=…      SOL_DERIBIT_CLIENT_SECRET=…
XRP_DERIBIT_CLIENT_ID=…      XRP_DERIBIT_CLIENT_SECRET=…
```

Compose passes them to the bot as its `DERIBIT_CLIENT_ID`/`SECRET`; the bot's `.env` never overrides a variable already set, so a SOL bot without its keys refuses to trade rather than use the BTC/ETH account.
`env_check` refuses to start (`envctl up`, `deploy.sh`, `promote.sh`) when `BOT_LINEAR=1` and a key is missing, and when any two bots of the platform share a client id — SOL and XRP, either and the BTC/ETH account, or another folder's (`env_accounts_distinct` reads `DERIBIT_CLIENT_ID`, `SOL_DERIBIT_CLIENT_ID` and `XRP_DERIBIT_CLIENT_ID`).
With an account registry the SOL and XRP bots are matched by `config_sol.yaml` and `config_xrp.yaml` too.
Six containers need more memory: give Docker Desktop more than 3 GB before turning them on (2026-11-26: four bots ran it out).
```bash
scripts/envctl.sh mvp logs -f bot-sol
```

A plain `docker compose up` refuses to run (no `OPTIONSBOT_ENV`): always go through `envctl.sh`.

### Releasing to stable

```bash
scripts/promote.sh v0.3.0          # a new tag: picks the newest mvp build that has soaked 3 days, checks, asks, tags, promotes
scripts/promote.sh v0.3.1 --commit 9c58ea6   # a new tag on an older build that ran in mvp (same checks)
scripts/promote.sh v0.2.0          # rollback: a tag stable ran before skips the soak
scripts/promote.sh v0.3.2 --commit 9c58ea6 --escalate "stop-loss bug on BTC"   # admin escalation: no soak, the reason is audited
```

**Automatic release** (#471, [docs/agents/release.md](agents/release.md#automatic-release)): the agents' `release.sh` runs `promote.sh` from the mvp clone with the next patch version — weekly (first tick of a Monday UTC) on the build the first command above would pick, and early for a merged `bug` + `release:hotfix` fix once it has been live 1 h on mvp.
Nothing to release → a one-line note on the E6 epic.
`AUTO_RELEASE=0` in `agents.env` stops it; a person can still promote by hand.
An escalation (`--escalate "<reason>"`, with `--commit`) skips only the soak: the commit must have run in mvp and no `sme:not-fixed` may be open.

**What's new notes** (#979, [docs/product/releases/README.md](product/releases/README.md)): after a healthy release, `release.sh` drafts the note in `data/agents/release/notes/<tag>.md` and notifies with the path; a person edits it and merges it as `docs/product/releases/<tag>.md`.
Each tick copies main's notes to `~/dev/go/optionsBot-env/history/releases/`, which compose mounts as the bell's folder in both environments, so stable shows a note merged after its release without a new tag.
That mount reaches stable's compose only with the next promotion; until then stable shows the notes of its own checkout.
A promotion by hand gets no draft: write the note from the README's format.

**What a new tag goes on** (#360): the newest `mvp` deploy line of `deploys.tsv` (never a `rollback` line) that is at least `PROMOTE_SOAK_DAYS` old — not the build mvp runs now, which a merge replaces several times a day and so never soaks.
Every later deploy contains it (mvp runs `main`), so the soak gate below passes by construction and still checks it.
The confirmation shows the commit, since when it has been in mvp and for how many days, and the commits since stable's release.
When every mvp deploy is newer than the soak, it refuses and says when the oldest will have soaked.
`--commit <sha>` names another build: it must appear on an mvp line of `deploys.tsv`, and the same checks apply.
An existing tag (a rollback, or one made by hand) is used as it is.
`promote.sh` and `envctl.sh … init` refuse to run from inside an environment's clone (a folder with a `deploy.env`) — except that `promote.sh` runs from the mvp clone, which is on `main` (the automatic release).

A new release is promoted only when the tagged commit (or a later one) has run in mvp for **3 days** (`PROMOTE_SOAK_DAYS`), and no open issue carries `sme:not-fixed` (the SME agent found that a merged fix did not work).
Then stable checks out the tag and rebuilds, and every bot's decision loop must report again within 5 minutes.
**If not, stable goes back to its previous release.** History: `~/dev/go/optionsBot-env/history/deploys.tsv` (mvp) and `promotions.tsv` (stable); since #470 each promotion also appends a `stable` line to `deploys.tsv` — `<time> stable <commit> release <tag> <trigger> <who> <why>` when healthy (#471: trigger `manual`, `weekly`, `hotfix` or `escalation`), `<time> stable <commit> rollback <prev tag>` when a failed promotion went back — for the delivery report (`cmd/dora`, [docs/agents/dora.md](agents/dora.md#delivery-report-dora)).
The mvp soak reads `mvp` lines only.
Promotion is testnet-only: a live stable is promoted by hand.

**Soak check: deploy effect** (#219, E1's "no restart changes the book").
Before promoting, run the report over the soak window for each mvp bot (from the dev checkout, on the mvp clone's files):

```bash
M=~/dev/go/optionsBot-env/mvp
go run ./cmd/deployeffect -journal $M/data/btc/orders.log -config $M/config_btc.mvp.yaml -deploys ~/dev/go/optionsBot-env/history/deploys.tsv -days 3
go run ./cmd/deployeffect -journal $M/data/eth/orders.log -config $M/config_eth.yaml -deploys ~/dev/go/optionsBot-env/history/deploys.tsv -days 3
```

It lists every startup (its startup `reconciled` lines; a deploy into a flat book from `deploys.tsv`, which also names the commit) with the orders the journal shows in its first 30 minutes by trigger, in counts and lots only, and classifies it: **neutral** (no order, or only entries into slots vacant at the restart), **expected** (an exit rule already due on the leg's mark at the restart, a rebalance after a confirmed limit change or a person's request, a repair of a leg not held, the MM cut, a manual close or the kill switch) or **restart-made** (a rebalance with no confirmed limit change, leg balancing, `close_long`, a repair of a leg still held by its cooldown, an exit or shed of a position held at the restart that was not due, any unknown trigger).
The target is 0 restart-made; each restart-made order is printed with its reason — read it before promoting.
The full rules are in `internal/deployeffect` (package comment).
The weekly evidence report's **E1 reliability** section (#361, README "Evidence report") runs the same classification on every bot's week, with the startups' times, commits and restart-made lots, so the count is there each Monday without running the tool.

### Inside an environment

`docker-compose.yml` defines one service per underlying (`bot-btc`, `bot-eth`) plus the monitor.
Each bot mounts its own config as `/app/config.yaml` and **runs inside its own host folder** of the clone (`data/btc/`, `data/eth/`, mounted at `/app/run`), so everything it keeps persists across rebuilds and the two never share a file:

```
data/btc/
  bot.log             structured log
  orders.log          decision journal (every order, fill, close, skip, P&L, margin-policy change)
  hedge_report.json   delta-hedge suggestion, when written
  data/pnl_history.jsonl     P&L history for the monitor chart
  data/regime_history.jsonl  gamma regime per daily close (margin policy)
  data/shadow_legs.jsonl     every held missing leg and what it did, for the full-strangle study (never read by trading)
  data/market/        recorded mainnet books (stable only), read by the backtest, stress and replay tools
  data/market_gex/    every GEX snapshot (one a minute), read by the replay
  data/market_usdc/   recorded USDC-settled books, to compare liquidity
  data/market_usdc_sol/, data/market_usdc_xrp/   SOL's and XRP's USDC books (BTC bot only, #356)
data/stress/btc/      stress inputs captured by scripts/stress_inputs.sh (positions, account, market.json)
data/evidence/<week>/ weekly evidence reports, btc.md/.json and eth.md/.json (cmd/evidence, below)
```

How much of that recorded history exists, and where restarts left gaps: `go run ./cmd/datacoverage -dir data/btc` (days, missing hours and gaps per dataset, and the days a replay can only decide hourly; README "Recorded-history coverage").

**Weekly evidence report** (#176, README "Evidence report").
After a week ends (Monday UTC), capture each bot's book and run the report for the environment, from the repository checkout:

```bash
MONITOR_URL=http://127.0.0.1:3000 scripts/stress_inputs.sh btc ~/dev/go/optionsBot-env/stable/data/stress/btc   # and eth
go run ./cmd/evidence -env stable                     # the last complete week, both bots
go run ./cmd/evidence -env mvp -books-root ~/dev/go/optionsBot-env/stable   # mvp records no books: replay on stable's
```

It prints the two files written per bot and, on stderr, every input it could not read (a missing journal, history, books, `market.json`); the report then lists the days or sections that lack them.
Its **account reconciliation** (#566) sets the margin balance's change over the week beside the P&L the journal booked, net of fees, and flags a gap over 1 % of the starting balance with its possible causes (a transfer, unrealised P&L not yet booked, funding or fees not journaled, a position the book missed) — measured on the account; a week with under two balance points says "not enough history".
Its **futures hedge trial** (#678) reads the benchmark's ledger in `data/hedge_mode.json`: the mode now, the advantage in coin (positive: the hedge did better than the shed), hedge P&L net of fees, real and paper trades, fees, the worst day of shed decisions and the counterfactual legs still open, with the days measured beside each.
The figures are testnet and shadow-based, cumulative since the ledger began and not a result; a bot never switched on says "not started", under 7 days it says "not enough days" with the days missing, and a live account shows days and counts only.
The amounts stay in `data/` — never paste them into an issue of the public repository.
Scheduled since #244: the agents' first tick of a Monday (UTC) does both steps for stable and mvp through `scripts/agents/evidence.sh` and posts a summary on the E2 epic (percentages only for a live account; docs/agents/evidence.md "Weekly evidence report").
The commands above remain for a re-run by hand.

`restart: unless-stopped` revives a crashed container, and the bot's decision-loop watchdog exits a stuck process so it is restarted.
The bot reconciles its positions with Deribit on every start, so a restart is always safe.
Research tools in the dev checkout read stable's recorded books through `data/btc` → `~/dev/go/optionsBot-env/stable/data/btc` (a symlink).
Running a bot by hand (`./bot`, above) needs a Deribit account no environment uses.

Why each environment needs its own Deribit account, and what a bot does to an account it shares: [account-isolation.md](account-isolation.md).

## Live monitor

Each environment also starts its **monitor** (stable <http://localhost:3000>, mvp <http://localhost:3100>, this machine only): open positions per strategy and slot with strikes, DTE and Greeks, working orders, a live activity feed with reasons and market context, and P&L — refreshed every second.
It is read-only.
The P&L chart's longer ranges (1h to all) read each bot's P&L history (`data/<underlying>/data/pnl_history.jsonl`), which survives restarts and rebuilds; delete it to start the history over.
Details and local/demo runs: [frontend/README.md](../frontend/README.md).

### Margin utilisation

How much of the approved margin a bot actually uses (#174).
Each P&L history line also carries the margin the policy saw that cycle: `im_pct` and `mm_pct` (Deribit's, % of margin balance), `im_limit_pct` (the policy's IM limit) and `entries_allowed` — false while new risk is frozen, MM is at its limit, GEX is not ready, a stop-loss waits for the spread, or the margin read failed.
Lines written before this change have none of these fields; they still load and are left out of the measure.

`/api/status` reports `utilisation_7d` and `utilisation_30d`:

```bash
curl -s localhost:8081/api/status | jq '.utilisation_7d, .utilisation_30d'
```

- `mean_pct` — the time-weighted mean of IM ÷ IM limit, in %, over the time entries were allowed (null if they never were).
  E1's target is ≥ 60 %; a bot at 10 % of a 20 % limit shows 50.
- `allowed_share` — the share (0–1) of the measured time entries were allowed.
  A low `mean_pct` with a high `allowed_share` is idle capital; a low `allowed_share` means the policy kept the bot out.
- `allowed_hours`, `measured_hours` — the time behind the two figures.
  Each line stands for the time until the next one, at most 15 minutes, so the hours a bot was down are not counted.

Every week the evidence report's **E1 reliability** section (#361, README "Evidence report") states the week's `mean_pct` against the 60 % target and splits the slots' idle time by cause (`internal/idlemargin`, as `cmd/idlemargin`).

### Sign-in (each environment)

The monitor requires a signed-in session for every page and API route (#170).
Each environment has **its own users** (a `monitor-auth` Docker volume, `auth.db`) and its own secrets, in its clone's `.env` (names in `.env.example`; never in git — the pre-commit hook refuses any `*SECRET*`/`*TOKEN*`/`*PASSWORD*` value of `.env`):

```bash
# in ~/dev/go/optionsBot-env/<stable|mvp>/.env — different values per environment
AUTH_SECRET=<openssl rand -base64 48>       # required: without it the monitor exits at start
ADMIN_USERNAME=<you>                        # first admin, created only while there are no users
ADMIN_PASSWORD=<12+ characters>
ADMIN_EMAIL=<optional>
MONITOR_API_TOKEN=<openssl rand -hex 32>    # read-only token for the deploy health check and the agents
```

Then `scripts/envctl.sh <env> up`, open the monitor and sign in.
The first start logs `created the first admin`; after you have signed in, remove `ADMIN_PASSWORD` from `.env` (an existing user is never changed by it).
**Set both secrets in an environment before it runs this release**: without `AUTH_SECRET` its monitor does not start, and without `MONITOR_API_TOKEN` the deploy health check (`deploy.sh`), `promote.sh`, the SME agent and `scripts/stress_inputs.sh` get 401 (they read it with `env_monitor_token`).
Five failed sign-ins lock a username for 15 minutes; the lock is kept in the environment's `auth.db`, so restarting the monitor does not clear it (#213).
Sign-in events (who, from which IP, failures, lockouts) are JSON lines in `scripts/envctl.sh <env> logs monitor`.

**Roles and audit (#171).** Only a `manager` or an `admin` may close a leg or rebalance (dry run included); a `user` only watches — the monitor answers 403 and the bot receives nothing.
The monitor re-reads the person from `auth.db` on each of those requests, so a role change, a deletion or a sign-out everywhere takes effect at once (each of them also ends every session of that user).
Each close and rebalance reaches the bot with `"actor": {"user", "role"}` (with `BOT_ADMIN_TOKEN` only): the bot's `manual close` / `manual rebalance requested` log lines carry `by`, its journal's `closed` line (`manual_close`) and `risk_limit` `rebalance_manual` line carry `actor` and say "by bob (manager)" in `detail`.
A request without an actor (e.g. the `curl` below) is recorded as `monitor`.
Who did what on the monitor itself — sign-ins, failed sign-ins, lockouts, user changes, close and rebalance requests — is in the `monitor-auth` volume's `audit.jsonl` (`docker compose exec monitor tail data/monitor/audit.jsonl`), one JSON line each; never a password or token.

**Audit chain and rotation (#619).** Each audit line carries `prev`, the SHA-256 of the line before it, and `line_hash`, the SHA-256 of itself; both are hashes of audit lines, never of a password or a token.
The Audit page checks the whole trail (`GET /api/admin/audit/verify`) and says "Chain intact — N lines checked" or "Chain broken at line N (time)".
Broken means a line was edited by hand, a line was removed or moved, or a line is damaged (cut short by a crash or a full disk); the page names the first such line, and the lines before it are intact.
Lines written before #619 have no `prev`: they are legacy, counted and named, not checked.
When it breaks, an admin: does not edit the file back (that is a second change); copies the trail and its archives out of the volume as they are (`docker compose cp monitor:/app/data/monitor ./audit-evidence`); compares the broken line with the nightly backup's copy and with the monitor's logs of that time (`scripts/envctl.sh <env> logs monitor`); and records what was found.
A hash chain shows tampering; it cannot stop someone with write access to the whole volume from rewriting every line after a change, and lines removed from the very end leave no break — anchoring the newest hash off the host is a later option.
When `audit.jsonl` reaches `AUDIT_MAX_BYTES` (`.env`, default 20 MB), the next audited action renames it to `audit.<UTC time>.jsonl` (owner-only, e.g. `audit.20261104T031433123Z.jsonl`) and starts a new file whose first line links to the old one's last line, so the chain crosses files.
The Audit page reads the current file, then the archives newest first; the app deletes nothing — how long audit data is kept is a data protection question for counsel (PRD §11).
One process writes each line whole (read the last line, link, append in one synchronous step); `scripts/analytics-user.mjs`, run by hand in another process, appends to the same file, so do not run it during heavy use.

**Security digest and alerts (#717).** The agents' host reads each environment's audit trail (`scripts/agents/security.sh`, from the tick).
At most every 30 minutes it checks the alert rules (10 failed sign-ins for one username within an hour, 3 lockouts in a day, any role change to admin outside the first-admin setup) and shows each new alert as a Mac notification.
After each week it notifies a one-line digest and adds a "Security" section to the usage report (`data/monitor/reports/<week>.md`).
Counts only, never a name or an address; the Audit page names who.
A digest that opens with "Audit chain BROKEN" is handled as a broken chain above.
To build a digest by hand: `go run ./cmd/security -audit-dir <folder with audit.jsonl> -week 2026-W45 -out /tmp/digest` (files: `data/agents/security/`; rules: `frontend/docs/sign-in.md` "Security digest").

## Watch the logs

**Market history.** Each bot records the option market every 60 minutes to `data/<coin>/data/market/YYYY-MM-DD.csv.gz` — one gzip CSV per UTC day, one block appended per snapshot (`zcat` reads it whole).
Columns: `date` (snapshot time, RFC 3339 UTC), `instrument, underlying, underlying_price` (the expiry's forward), `strike, expiry, option_type, bid, ask, mid, mark` (coin), `delta, gamma, theta, vega` (Black–Scholes from the mark IV), `iv, open_interest, dvol_index`.
The quotes are Deribit **mainnet** (the GEX poll's book summary), even on testnet, because testnet books are thin.
About 0.5 MB a day per coin.
`--reset-history` does not touch it.
Log lines: `market snapshot recorded` / `market snapshot not recorded`.
A block reaches the file whole or not at all (#661); an older file with a damaged block fails `gzip -t`, but `cmd/stress -replay`, `cmd/compare` and the coverage reports read its complete blocks, warn `recorded day damaged` with the day, `last_good` and `resumes`, and show the missing hours as a gap.

**Daily recording check** (#716).
The morning after, the agents' `recording_check.sh` checks yesterday's (UTC) books and minute GEX of every bot of the recording environment: `go run ./cmd/datacoverage -dir data/btc -yesterday` prints each dataset's covered hours of 24, its share and its longest gap (`-json` for the script).
Under 90 % (`ReplayFullCoveragePct`, the weekly report's floor for a `full` replay) or with a gap over 3 h, it notifies once and comments on the E2 epic with the bot, dataset, day, share and gap — hours and percentages only; a complete day is silent.
A dataset folder without yesterday's file counts as 0 %; a damaged stretch is a gap, not an error.
Fix the recorder (logs above) the same day, so the week's replay stays `full` ([docs/agents/evidence.md](agents/evidence.md#daily-recording-check)).

The same record for the coin's **USDC-settled** options (`BTC_USDC-…`, prices in USDC; `underlying` = `BTC_USDC`) goes to `data/<coin>/data/market_usdc/`, one extra mainnet `public/get_book_summary_by_currency` (USDC) call per snapshot.
It exists to compare their liquidity with the coin-settled options (2026-10-13: as tight or tighter on a calm day, but under 0.5 % of the open interest), especially on volatile hours; trading never reads it.
The log lines carry `dir`.

**SOL and XRP books** (#356, for the SOL/XRP decision #117).
The BTC bot of the environment with `BOT_RECORD_MARKET` on (stable) also writes the `SOL_USDC-…` and `XRP_USDC-…` options to `data/btc/data/market_usdc_sol/` and `market_usdc_xrp/`, same columns and hour, from the **same** USDC book summary (`recorder.USDCBooks`: fetched once per snapshot and split by underlying, so no extra Deribit call), through the mainnet public gateway.
They have no DVOL index: `dvol_index` is empty.
XRP strikes are fractional (`2d5` = 2.5, parsed by `marketdata.ParseOptionName`).
Coverage: `cmd/datacoverage` lists both datasets.
The liquidity report: `go run ./cmd/usdcstudy -dir data/btc,data/eth -from … -to …` → `data/usdcstudy/<time>/report.md|json` (README "USDC-settled study").

**GEX every minute** (#122).
Each GEX snapshot the bot computes (one a minute) is also written as one JSON line to `data/<coin>/data/market_gex/YYYY-MM-DD.jsonl.gz` (gzip member per line; `zcat` reads it): `computed_at, spot, regime, flip, flip_found, median_flip` (the bias's window median, `StableBiasDir`), `gex_sum` (Σ weighted signed GEX), `dvol, flip_buffer_pct`.
No Deribit call, a few hundred KB a day, never read by trading, not touched by `--reset-history`; recorded whenever the market history is.
`cmd/stress -replay` reads it to decide the GEX side at the bot's pace.
Log lines: `gex recorder started` / `gex snapshot not recorded`.

**Activity feed.** The bot keeps its last 500 decisions in memory for the monitor (`/api/events`); periodic `pnl` lines are counted but not kept there, so they never push decisions out — the feed shows the latest orders, fills, closes, skips, margin changes and SMA trend changes (`trend_changed`, journaled once per change with the reason and the levels, whichever `gex_direction` the bot uses) however long ago they happened, also right after a restart.

**History across restarts.** Each bot replays its journal (`orders.log`) at startup, so realized P&L, close and order counts, the activity feed and the trade history continue where they stopped (`history restored from the journal` in the log gives the totals).
To start a fresh history — e.g. after changing the strategy — archive it; nothing is deleted:

```bash
scripts/envctl.sh stable stop bot-btc
scripts/envctl.sh stable run --rm --no-deps bot-btc --config /app/config.yaml --env-file /app/.env --reset-history
scripts/envctl.sh stable start bot-btc
```

The journal and `data/pnl_history.jsonl` move to `data/btc/data/archive/<UTC time>/`; move them back to restore that history.

`bot.log` (structured `slog` JSON) and `orders.log` (the decision journal) are both mirrored to stdout, so `scripts/envctl.sh stable logs` shows one stream; the files themselves are in `data/<underlying>/`.
Each `orders.log` line has an `event` (`submitted`, `amended`, `cancelled`, `filled`, `closed`, `reconciled`, `skipped`, `pnl`), the `strategy_id` and `slot`, a `market` object with the conditions at that moment and a `portfolio` object with the book's Greeks.
Closes also carry `detail`: the rule that fired, with its numbers — e.g. `stop-loss: loss 2.31× the premium ≥ 2.00×`, `delta exit: |Δ| 0.312 ≥ 0.30`, `take-profit: 55% of the premium earned ≥ 50%`, `time roll: 15 days to expiry ≤ 15`, `leg balance: call … 262 vs put … 162 — buying back the 100 excess … (not a stop)`, `GEX shed: …`, `MM limit: …`, `downsize: …` — and the option's greeks at that moment (`delta`, `gamma`, `theta`, `vega`, per contract as Deribit quotes them).
Fills carry `fee` (what Deribit charged, coin, from the order's trades) and, for entries, repairs and top-ups, how much of the order filled: `qty` of `target_qty`, `fill_pct` = qty ÷ target_qty × 100; a cancelled sell carries `filled_qty` of its `qty` (absent = nothing filled) — together they measure how much of each target size the book absorbed.
Closes carry `fees` (the opening share + the closing fee) and a **net** `pnl` = premium − buy-back − fees.
Every P&L the bot books, journals, serves or charts is net; closes journaled before 2026-10-06 are gross.
Sells carry a `trigger_reason` saying why they were sent: `entry` (a vacant slot), `repair` (re-selling the missing leg of a one-legged strangle) or `rebalance_upsize` (a complement bringing a slot up to the IM limit), and `close_long` for a long found on a traded instrument (sold at the bid; the strategy only holds shorts).
A `churn_paused` skip means the churn breaker paused a slot; ERROR lines `buy back capped`, `long position on a traded instrument` and `churn breaker` mean the book and the exchange disagreed — check `position drift` lines around them.

```bash
scripts/envctl.sh stable logs -f bot-btc                                    # everything, one underlying
scripts/envctl.sh stable logs -f                                            # both, prefixed by service
scripts/envctl.sh stable logs -f bot-btc | grep '"msg":"heartbeat"'         # equity, margin, positions every 60 s
scripts/envctl.sh stable logs -f bot-btc | grep '"order_id"'                # all order events
scripts/envctl.sh stable logs -f bot-btc | grep '"close_reason":"stop_loss"'
scripts/envctl.sh stable logs bot-btc | grep '"close_reason"' \
  | jq '{instrument, close_reason, pnl, pnl_usd_fmt, roi_pct_fmt, hold_days}'

# P&L per strategy slot and total (every 60 s)
grep '"event":"pnl"' orders.log | jq '{slot, realised, unrealised, total_usd, open_legs}'

# Market conditions at each entry: DVOL, moneyness, open interest
grep '"event":"filled"' orders.log \
  | jq '{instrument, slot, dvol: .market.dvol, iv_pct: .market.iv_percentile,
         moneyness: .market.moneyness, dist_pct: .market.distance_to_strike_pct,
         strike_oi: .market.strike_oi, oi_rank: .market.strike_oi_rank, gex: .market.gex_regime}'

# Why slots were not entered
grep '"event":"skipped"' orders.log | jq '{slot, skip_reason, dvol: .market.dvol}'
scripts/envctl.sh stable logs -f bot-btc | grep '"msg":"rate_limit_metrics"' # gateway health every 60 s
```

Useful events to know: `strangle filled and active`, `rollout triggered`, `stop loss triggered`, `partial close: remainder stays open and tracked`, `gex_regime_trigger`, `reconnecting` / `reconnected successfully`, `gateway giving up`, `hedge_report`.

### Setting changes

Every start journals one `config_loaded` line (#256) with the fingerprint of the effective strategy settings and what changed since the previous start, so results can be read per settings version.
`first: true` marks the first such line of a journal, `unchanged: true` a restart with the same settings; `/api/status` shows `config.fingerprint` and `config.since` (when they last changed).
The meaning, range and policy of each setting are in [parameters.md](parameters.md).

```bash
# Every settings change, with its date, release and keys (from → to)
grep '"event":"config_loaded"' orders.log | jq -c 'select(.unchanged != true) | {timestamp, version, deployment, fingerprint, first, changes}'
# The settings in force now
grep '"event":"config_loaded"' orders.log | tail -1 | jq .settings
```

### Lab candidates

A change a manager confirms in the strategy-change lab is only recorded (`data/compare/applied/<run id>.json`, #741); `cmd/labapply` (#806) turns the record into a checked candidate and applies nothing.

```bash
go run ./cmd/labapply -id 20261104T230000Z -compare data/compare   # → data/compare/candidates/<id>/: candidate.json (ready | refused, reasons), diff.md, config.candidate.yaml when ready
```

A core-policy setting is refused (`needs_product_owner`) unless the record carries `product_owner_approval`, the reference of the product owner's approval that a person adds.
`refused` lists the reasons in plain words (a fixed key, a value out of range, the shipped setting changed since the run, no report); fix the cause and run it again: a second run on an unchanged record rewrites nothing.

A `ready` candidate reaches the bot only through a pull request a person merges (decision `docs/product/decisions/2026-11-20-lab-change-reaches-bot-by-pr.md`, #862).
A person runs `cmd/labpr` by hand, from a clone whose `origin` is GitHub and with `gh` signed in; nothing schedules it.

```bash
go run ./cmd/labpr -id 20261104T230000Z -compare data/compare -dry-run   # prints the branch, the config diff and the PR body; touches nothing
go run ./cmd/labpr -id 20261104T230000Z -compare data/compare            # branch lab/<id> from origin/main, one commit, one draft PR; exit 0 opened or already there, 2 refused, 1 error
```

- It acts only on a `ready` candidate whose `config.candidate.yaml` still matches the shipped config on `origin/main`; anything else exits 2 with the reasons and starts no git command (run `cmd/labapply` again after the shipped config moved).
- The branch changes only the recorded values, in the config named by the candidate and in its twin (`config_btc.yaml` ↔ `config_btc.mvp.yaml`, except `gex_direction`); the twin must still hold the value the run started from.
- The candidates are `compare.CandidateConfigs`: `config_btc.yaml`, `config_btc.mvp.yaml`, `config_eth.yaml`, and mvp's `config_sol.yaml` and `config_xrp.yaml` (#949), these three without a twin.
  `scripts/regen.sh` then rewrites the generated files (the effective-config goldens); any other changed file stops it before the commit.
- The draft PR's body has the run id, each setting with its old and new value, the headline numbers in percentages ("backtested, not a forecast"), the fragility flags, the risks, the requester as the 8-character hash `cmd/labstats` uses and a line that the merge is the approval.
  It has no name, account or amount (checked: a body naming the person or holding an amount is refused), and the AI analysis stays out while L10 is open.
- One PR per run id: a second run reports the open (or merged) PR and changes nothing; a PR a person closed unmerged is not reopened.
- It never merges, never pushes to `main`, restarts no bot and sends no order: after the merge the usual deploy (`deploy.sh` for mvp, `scripts/promote.sh` for stable) restarts the bot on the new config.

### Lab usage report

`cmd/labstats` (#824) measures the lab from its own files (the request queue, `applied/`, `dropped/`, the candidates' status and the analyses written), read-only.

```bash
go run ./cmd/labstats -compare data/compare            # Markdown: requests in the last 28 days, done/failed/expired %, median minutes to a finished run, requests per manager per week, recorded changes, dropped proposals, done runs ending in a decision, analyses written
go run ./cmd/labstats -compare data/compare -days 7 -json
```

No one runs it by hand: the weekly usage report (`scripts/agents/usage.sh`) appends it to each environment's `data/monitor/reports/<week>.md` as its "Lab usage" section when that clone has a lab queue (`data/compare/requests/`).
It prints counts, shares and minutes only: a manager is an 8-character hash, never a name, and no setting value, amount or account appears.
A request file that cannot be read is counted as unreadable; an empty window says "no requests in the window" and exits 0.
A deliberate drop (#890, `POST /api/lab/runs/<id>/drop`, `dropped/<id>.json`) counts beside the recorded changes, and "Done runs ending in a decision (recorded or dropped)" is the lab's metric; a run with both files counts once, as recorded.
The stress share (#998) has two rows since #1092: the coin-settled (BTC, ETH) done runs with every shock run for both configs, and the USDC-settled (SOL, XRP) ones apart, each against its own 90 % target, so the SOL and XRP runs, whose stress is not validated yet, do not dilute the first.
The replay coverage (#926) counts the done runs replayed on under 4 of their days (no confirm token), those replayed on every day (the share with full coverage, the metric of #926) and those done before the count existed.
The section ends with one more line, the requests the agents' tick started in the last 28 days (below).

### Lab runner on the tick

The agents' tick runs the lab runner itself (#876, `scripts/agents/lab.sh`, in the background, so a long comparison never delays the tick), on the mvp clone's queue (`data/compare/requests/`; `LAB_ENV` in the agents' environment names another clone):
- a queued request and the runner's lock free → one `scripts/lab_runner.sh` pass from that clone: each request goes `running`, then `done` with a run id or `failed`; one run in the ledger (agent `lab`);
- the lock held (a run in progress) → a "skipped" line in `data/agents/tick-lab.log`, no second run; nothing queued → nothing starts and no model call; a clone without the folder → skipped silently;
- a request queued over 2 hours, or left `running` with the lock free (the runner died), files one bug `[E9] Lab queue stalled: <id> <status> <age>` in Triage, as the agent-health alert does: ids and ages only, no setting value, account or amount, and none while one is open.
The runner's rules do not change: one run at a time, a run applies nothing, one model call per done run with the `ANTHROPIC_API_KEY` of the agents' environment (none → `done` with a note, withheld until L10).
`bash scripts/lab_runner.sh` by hand still works; while a tick's pass runs it takes nothing.

`cmd/labfollow` (#855) follows a recorded change after it went live: the run's backtested return, worst week, drawdown and fees beside the realised ones over the days after, and the gap in points (percentages only, read-only).

```bash
go run ./cmd/labfollow -id 20261104T230000Z -live-from 2026-11-10 -record-live-from -root .   # once a person knows the day the change reached the bot: prints the follow-up, keeps the day in data/compare/applied/<id>.live
go run ./cmd/labfollow -all -compare data/compare -root .                                     # every record with a .live day
go run ./cmd/labfollow -all -detect-live -compare data/compare -root .                        # the same, each record's live day read from its bot's journal first (#1050)
```

The weekly usage report appends `-all -detect-live` as the "Lab follow-up" section of each environment's `<week>.md` when it has a recorded change (`lib.sh lab_follow_section`): the live day is read from the journal's `config_loaded` lines and kept in `.live`, never over a day already on file.
"Too early to judge" and "no data" are printed in words, never as a zero; a bad id or day exits 1 and writes nothing.

## Agents (SME review, PM, Dev agent, mvp deploy)

The repo is developed with AI agents and a person approving: the **SME agent** reviews the bots daily and files GitHub issues, the **Dev agent** implements issues moved to *Ready* as pull requests, and merging to `main` redeploys **mvp** (stable moves only with `scripts/promote.sh`).
How it works, permissions and guardrails: [AGENTIC.md](../AGENTIC.md).

```bash
gh auth refresh -s project              # once
scripts/agents/setup_github.sh          # once: labels, project board, ruleset on main
scripts/agents/install.sh               # launchd: SME daily at 09:00; tick every 6 min (deploy, then review/PM/Dev in parallel; nightly backup)
launchctl kickstart gui/$(id -u)/com.optionsbot.sme-review   # run a review now
scripts/agents/install.sh --uninstall
```

Run them on the machine that runs the bots, logged in to Claude Code and `gh`.
Reports and the data each review read: `data/sme/<date>/`; Dev runs, deploys and launchd logs: `data/agents/`.
The agents run from the **mvp clone** (`~/dev/go/optionsBot-env/mvp/scripts/agents/install.sh`), so each deploy also updates their scripts; automatic deploys need that clone on a clean `main` and its bots on testnet; set `DEPLOY_ENABLED=0` to pause them, `SME_PUBLISH=0` to keep the SME's findings local.

**A failed mvp deploy rolls back** (#204).
When the build, `docker compose up` or the health check fails for a new commit, `deploy.sh` resets the mvp clone (still on `main`) to the last commit that passed (`history/mvp.deployed`), rebuilds it one image at a time, starts it and health-checks it again.
A healthy rollback is recorded in `deploys.tsv` as `<time> mvp <commit> rollback` (a commit that had already run, so the soak clock `promote.sh` reads does not move) and notified as "Deploy FAILED, rolled back to …".
If the rollback is unhealthy too, the script notifies "ROLLBACK FAILED" and stops; nothing retries it, so look at `scripts/envctl.sh mvp logs`.
Either way the bad commit stays in `history/mvp.failed` and is not retried until main moves.
The script also files one `bug` issue in Triage, titled `[E6] mvp deploy failed: <sha> (<subject>)`, with the failed step, the rollback outcome, the commit range and the last 80 log lines.
Secret values from mvp's `.env` (the `*SECRET*`/`*TOKEN*`/`*CLIENT_ID*`/`*KEY*`/`*PASSWORD*` variables the pre-commit hook guards) and bearer tokens are redacted (`scripts/agents/deploy_issue.py`).
The issue is deduplicated by the sha in its title.
If GitHub is unreachable, filing is retried on the next tick.
The PM triages it like any bug, and the next merge redeploys.

**A build killed for memory is built once more** (#892: on 2026-11-26 the monitor's `next build` ran 770 s and the Docker VM killed it, "cannot allocate memory", while compose built every image at once).
`deploy.sh` builds mvp's images one service at a time (`docker compose build <service>`), then starts them with `docker compose up -d --no-build`.
It never runs `up --build` after that (#903: on 2026-11-27 `up --build` built every image once more, all at once, and the monitor's `next build` compiled for 38 min and timed out on its static pages).
When a build fails and its log reads as an out-of-memory kill (`cannot allocate memory`, `ResourceExhausted`, `signal SIGKILL`, `exit code: 137`, a Node heap limit; `deploy_issue.py oom`), it builds once more, one image at a time, before the failure counts.
A second failure, or any other build error, fails the step `docker compose build` and rolls back as above.
The monitor's image caps Node's heap during the build (`BUILD_HEAP_MB`, 3072 MB, in `frontend/Dockerfile`) and sends no Next.js telemetry.
If it fails again, give the Docker VM more memory (Docker Desktop → Settings → Resources) or stop what else builds or runs on the host at deploy time.

**An exchange outage is not a failed deploy** (#631: on 2026-11-04 Deribit testnet answered HTTP 502 to every connect, and a good commit was rolled back).
When the health check fails and every bot exit in the log is a connect Deribit or the network refused (a 5xx handshake, a refused, reset or timed-out dial, an unknown host; `deploy_issue.py outage`), `deploy.sh` waits `DEPLOY_OUTAGE_WAIT_SEC` (600) more.
If the bots come up, the deploy is healthy as usual.
If Deribit is still down, it is logged and notified once as an exchange outage: no rollback (the last good commit could not connect either), nothing in `mvp.failed` or `deploys.tsv`, no issue, ledger outcome `exchange_outage`.
The next tick deploys the same commit again; a 4xx handshake, a panic or any other exit is the commit's and rolls back as above.

**A healthy deploy prunes the Docker disk** (#548).
Every rebuild leaves the old image untagged and adds to the build cache; on 2026-10-30 they filled the Docker VM disk and each monitor's volume (sign-ins, assistant log, analytics) failed to write with ENOSPC.
After the health check passes, `deploy.sh` runs `docker image prune -f` (untagged images only) and `docker builder prune -f --filter until=72h`; one Docker daemon serves both environments, so stable's leftovers go too.
Volumes are never pruned: a monitor's data lives in one.
It then reads the disk as the mvp monitor's volume sees it (`df -P /app/data/monitor`); over 85 % full it logs a warning, notifies and files one `bug` issue `[E6] Docker disk over 85 % full (<pct> %)` in Triage with `docker system df` (none while one is open, `scripts/agents/deploy_disk.py`).
A failed deploy prunes nothing, and the warning never fails a deploy.

### Nightly backup and restore

**Backup** (#328).
The first tick after 00:00 UTC runs `scripts/agents/backup_data.sh`: for stable and mvp, each bot's `orders.log`, `data/pnl_history.jsonl`, `data/regime_history.jsonl`, `data/direction_history.jsonl`, `data/shadow_legs.jsonl` and `data/archive/` are copied to `~/dev/go/optionsBot-env/history/backups/<YYYY-MM-DD>/<env>/<bot>/` (outside both clones, so a lost clone or a bad deploy keeps them).
Each environment's monitor files go to `<YYYY-MM-DD>/<env>/monitor/` (#650), read from where the deployed monitor keeps them, its `monitor-auth` Docker volume (`/app/data/monitor`), through the running container (`scripts/envctl.sh <env> cp monitor:/app/data/monitor/. <temp>`, read-only).
When the monitor is not running the script reads the clone's `data/monitor/` instead and the log names which source it used (`monitor files from the monitor-auth volume` or `monitor not running, monitor files from the clone's …`); that alone does not fail the backup.
Only these files are copied, as they are: the users (`auth.db`: accounts, sign-in lockouts, survey answers; passwords and tokens only as hashes), the analytics events (`events.jsonl`), the request queue (`requests.jsonl`, `requests_status.jsonl`, #409), the assistant's review log, `assistant.jsonl` (#438), and the audit trail, `audit.jsonl` with every archive `audit.<UTC time>.jsonl` (#619).
Any other file of the volume stays there.
Every copied `.jsonl` must parse (`go run ./cmd/backupcheck -lines <copy>`) and the audit trail's hash chain must hold on the copy (`go run ./cmd/backupcheck -audit <copy folder>`, the Audit page's "chain intact" check), so a damaged or altered copy fails the backup.
Damage the newest copy before today (good or `.failed`) that holds the same file already held at the same place is the live file's past, not a new failure (#942): the log line counts it as `known=` and the backup passes (`docs/agents/backup.md`).
The users database is opened, not only copied (#1047): `python3 scripts/agents/authdb_check.py <copy>/auth.db` opens the copy read-only as SQLite, runs its integrity check, needs the tables the monitor's sign-in reads and at least one admin, and the log says `users database (auth.db) intact — users=… admin=… manager=… user=…` (counts only, never a name, email or hash).
Compared with the newest earlier copy whose `auth.db` passes the check on its own, users falling to zero or an admin gone (deleted, no longer admin, or re-created as another account) fails the night; other changes are logged as counts (`vs_previous=users+1,…`).
A torn, empty or wrong `auth.db` fails the backup naming it, even on a night another check failed; an environment with no `auth.db` (the monitor never set up) passes and the log says so, but a running monitor whose volume lost the `auth.db` an earlier copy has fails.
No `.env` or secret is copied.
Each copy passes a restore check, `go run ./cmd/backupcheck`: the journal must replay with `orders.ReplayFile` and hold no fewer events than the night before (each copy keeps its result in `check.json`).
The newest 14 days are kept.
A failed check notifies on the Mac, files one `[E6] Backup failed: <date>` bug in Triage (none while one is open), keeps the copy as `<date>.failed`, leaves every earlier backup in place, and is retried once on a later tick; why it failed is in `data/agents/backup/<date>.log` and the run ledger (`python3 scripts/agents/runs.py --agent backup`).
To run it again today, remove `data/agents/backup/<date>.done` and `<date>.attempts` and wait for the next tick, or run the script by hand.

**Restore** a bot from a backup (the bot must be stopped: it appends to its journal and rewrites nothing else):

```bash
b=~/dev/go/optionsBot-env/history/backups/2026-10-24/stable/btc   # the newest good one
go run ./cmd/backupcheck -dir "$b"                                  # the copy still replays
scripts/envctl.sh stable stop bot-btc
cd ~/dev/go/optionsBot-env/stable
mkdir -p data/btc/data/archive/before-restore && mv data/btc/orders.log data/btc/data/pnl_history.jsonl data/btc/data/archive/before-restore/ 2>/dev/null || true   # never delete what is there
cp "$b/orders.log" data/btc/
cp "$b/pnl_history.jsonl" "$b/regime_history.jsonl" "$b/direction_history.jsonl" data/btc/data/
cp -Rn "$b/archive/." data/btc/data/archive/
scripts/envctl.sh stable start bot-btc
```

At startup the bot replays the restored journal (realised P&L, trades, stop and shed holds) and reconciles positions with the exchange as always; what happened between the backup and the loss is not in the journal, so check the monitor's positions against Deribit.

**Restore the monitor's files** (#650) into its volume (the monitor must be stopped; what the volume holds is moved to a `before-restore/<UTC time>/` folder in it first, never overwritten):

```bash
b=~/dev/go/optionsBot-env/history/backups/2026-10-24/stable/monitor   # the newest good one
python3 scripts/agents/authdb_check.py "$b/auth.db"                   # first: the users database opens, is intact and holds an admin (#1047)
go run ./cmd/backupcheck -audit "$b"                                  # the copied audit chain still holds
# a known break (#942): add -previous <the day before>/stable/monitor; known=1 is the break the backup let through
scripts/envctl.sh stable stop monitor
# A one-off container on the same volume moves the current files aside.
scripts/envctl.sh stable run --rm --no-deps --user root --entrypoint sh monitor -c 'cd /app/data/monitor && d="before-restore/$(date -u +%Y%m%dT%H%M%SZ)" && mkdir -p "$d" && for f in auth.db events.jsonl assistant.jsonl requests.jsonl requests_status.jsonl audit*.jsonl; do [ -f "$f" ] && mv "$f" "$d/"; done; true'
scripts/envctl.sh stable cp "$b/." monitor:/app/data/monitor/
scripts/envctl.sh stable run --rm --no-deps --user root --entrypoint sh monitor -c 'chown -R node:node /app/data/monitor && chmod 600 /app/data/monitor/auth.db /app/data/monitor/*.jsonl'
scripts/envctl.sh stable start monitor
```

If the first command fails, restore an older copy's `auth.db` instead: a restored file without an admin would leave nobody able to manage the users.
The restore drill (`frontend/__tests__/auth-restore-drill.test.js`) restores a fixture backup into an empty folder, runs that check and signs in with the fixture user through the monitor's own store.
The monitor goes on from the restored files: the audit trail's next line links to the restored last line, so the Audit page shows the chain intact.
Sign-ins, audit lines and requests made after the backup are only in `before-restore/`; nothing there is deleted.

## Kill switch

Flattens every position at market and halts trading:

```bash
docker kill -s USR1 <container>     # Docker
kill -USR1 <pid>                    # local process
```

What happens: resting orders for the underlying are cancelled, whatever a working entry filled before the cancel is booked, the book is matched to the exchange's short positions, every position is bought back at market (partial fills retried), anything still open is logged as an `ERROR` for manual handling, and the bot then **stays idle** — it does not exit, so Docker's restart policy cannot put it straight back into the market.
To resume trading, restart the container deliberately (`scripts/envctl.sh stable restart bot-btc`).

## BTC and ETH side by side

Both services share one Deribit account (same `.env`) but each process has its own rate limiter, unaware of the other.
At normal load this is fine; if both roll many legs at once, combined requests can approach the account limit.
Watch `rate_limit_metrics` and any `too_many_requests` errors; if they appear, **increase** `eval_interval_ms` or stagger restarts.
Startup clean-up cancels only the bot's own currency (`private/cancel_all_by_currency`), so restarting one never touches the other's orders.

## macOS sleep caveat

Docker Desktop suspends containers while the Mac sleeps.
Use `caffeinate -i`, disable sleep, or — most reliable — run on a small always-on VPS.

Each sleep costs every bot both connections (#966): the socket dies as the Mac goes to sleep, or Deribit closes it (`close 4000: heartbeat close`, `close 1006 … unexpected EOF`) because nothing answered its heartbeat.
On 2026-12-02 and 2026-12-13 the Mac slept 24–26 times a day and every bot, stable and mvp alike, counted 50–58 drops; 96 % of them came within 2 minutes of a `host was suspended` line.
On the other days the bots counted 2–10 drops each over both connections.
To tell them apart, `curl -s $BOT_API_ADDR/api/status | jq .connections` gives `host_suspends_today` and the drops and timeouts while the host slept (`drops_host_asleep_today`, `timeouts_host_asleep_today`).
A sleeping host also stops exits, so the fix is on the host, not in the bot: keep the Mac awake while the bots run (on power: `sudo pmset -c sleep 0`, or `caffeinate -s` running for the bots' lifetime).

The quieter days point at the host too.
From 2026-11-02 to 12-14 the SME's daily snapshots show, on 10 of 34 days, the last drop of both stable bots' four connections (testnet trading and mainnet market data, two Deribit servers) within 60 s, most within 6 s — 2026-11-16, 11-30, 12-07 and 12-14 at 09:00:01–02 local, the second the scheduled review starts (likely the Mac waking for it).
On testnet the bot counts those apart: `drops_shared_today` is the drops within 30 s of a drop of its other connection, the host awake (the local network).
`drops_today − drops_host_asleep_today − drops_shared_today` is what that Deribit endpoint did alone; that is the number to hold under 3 a day, while `drops_today` mostly measures the host.

## Troubleshooting

| Symptom | Likely cause | What to do |
|---|---|---|
| `auth failed: no access_token` | wrong key/secret or missing scopes | check `.env`; key needs `account:read` and `trade:read_write` |
| `invalid config: …` at startup | a value failed validation | the message names the field; see the configuration table in the README |
| `forbidden` then a 60 s pause | API key scope revoked | fix the key; the bot backs off instead of spamming |
| `circuit breaker opened` | exchange overload/maintenance responses | wait; stop-losses still go through (high priority bypasses the breaker) |
| `gateway giving up` then exit code 1 | reconnect attempts exhausted | the supervisor restarts it and reconcile restores state |
| `margin_unknown` skips, `websocket read error` / `reconnected successfully` | the connection to Deribit dropped or a request timed out | `curl -s $BOT_API_ADDR/api/status \| jq .connections` shows drops, reconnects and timeouts today per gateway with the last drop's time and error; the same time on both bots (and on `trading` and `mainnet-public`) points at the host or network, not the bot; `drops_host_asleep_today` counts those the Mac's sleep caused ([macOS sleep caveat](#macos-sleep-caveat)) |
| `decision loop stalled` then exit code 1 | no decision cycle for 10+ minutes (stop-losses were not being checked) | the supervisor restarts it; report it — something blocked the loop |
| monitor shows **LOOP STALLED** | the bot's API answers but its loop has not cycled for 3 intervals (≥ 2 min) | if it persists past the watchdog limit the bot restarts itself; otherwise `scripts/envctl.sh stable restart bot-<coin>` |
| `skip slot: no suitable expiry` | no listed expiry inside the slot's DTE window | change the slot DTE (the ±10-day window is fixed in code) |
| testnet fills look odd | testnet quotes are thin or synthetic | use testnet to prove mechanics, not profitability |

## Book vs exchange

Two log lines mean the bot corrected itself; both are `ERROR` so they stand out:

- `order submit outcome unknown` — an order went out as the connection dropped.
  The bot cancels it by its label (`unconfirmed order resolved` when done) and sends nothing else for that slot or instrument meanwhile.
- `position drift` — the exchange's position differs from the bot's book (an unknown order filled before it could be cancelled, a manual trade, a close whose reply was lost).
  The bot adopts the exchange's size (journaled as `reconciled`), so the position is managed by the stop-loss and rolls.

They mostly appear after network outages.
On a laptop, prevent sleep while the bots run (`caffeinate -s`, or disable sleep on power): on 2026-10-04 both connections dropped six times overnight.

## Margin policy

The bot sizes and limits itself on Deribit's own margin figures (see *Margin policy and sizing* in [architecture.md](architecture.md)).
What to know when running it:

- **Files.** `data/regime_history.jsonl` keeps the gamma regime at each daily close (Deribit has no history of it).
  Like `data/pnl_history.jsonl`, keep `data/` on a persistent volume; deleting it restarts the regime confirmation.
- **First days after deploying.** With no recorded regime closes yet, new entries are **frozen** until the regime has been confirmed (2 daily closes by default).
  Exits, rolls and repairs run normally.
  The monitor shows the countdown.
- **Journal.** Every policy change is a `risk_limit` line in `orders.log` (`change`: `frozen`, `unfrozen`, `limit_changed`, `rebalance`, `rebalance_retry`, `mm_breach`) with IM/MM %, limits, DVOL, IV percentile and regime.
- **Reading a skip.** `risk_frozen` = a band/regime change awaits confirmation; `margin_limit` = no headroom, or no size fits after simulation; `margin_unknown` = Deribit margin data unavailable (fail safe); `repair_held` = a stopped-out leg waits for a calm market (the reason says which condition: frozen, negative gamma, or cooldown until a time).
- **Rate limit.** `private/simulate_portfolio` is limited by Deribit to one call per second; the executor spaces calls, so sizing every slot takes a few seconds of the decision cycle.
- **Two bots, one account.** Under cross collateral both bots measure the same account-wide IM and MM, each against its own limit (BTC and ETH DVOL can sit in different bands).
  The more permissive limit is effectively the account's ceiling for new entries; the MM limit protects the whole account.

### Manual rebalance (after a deposit or withdrawal)

The bot resizes its book by itself only when the confirmed IM limit changes, or at startup.
A deposit or withdrawal moves the margin balance, not the limit, so existing strangles keep their old size until then; new entries size on the new balance at once (it is read from Deribit every cycle), and the MM limit still cuts at any time.
The bot never moves funds and journals no transfer: the change shows in `/api/account` and, since #277, in the weekly evidence report's equity bridge (each P&L history line records the margin balance and equity; the residual the bot's P&L does not explain is listed as transfers, unmanaged positions, funding, rounding) — still note a hand transfer where the P&L is reviewed, so the residual has a name (2026-10-17 ETH: −127 ETH moved by hand, #124).
To resize now without a restart, use the **Rebalance** button in the monitor's *Margin policy per bot* table: it first shows a dry run (what it would sell or buy back, nothing sent), then runs on confirmation.
Under Docker Compose only the monitor's port is published, so use the button; a bot run locally (`BOT_API_ADDR`, `:8081` by default) can also be called directly:

```bash
# preview: same margin simulations, no orders, nothing journaled
curl -X POST -H "Authorization: Bearer $BOT_ADMIN_TOKEN" "http://localhost:8081/api/rebalance?dry_run=true"
# run it
curl -X POST -H "Authorization: Bearer $BOT_ADMIN_TOKEN" "http://localhost:8081/api/rebalance"
```

**When to look:** if IM rises more than 1.5 pp (`rebalance_startup_band_pct`) over the bot's IM limit with no rebalance due — a transfer out, or a price move — the bot journals one `risk_limit` `im_over_limit` line and a WARN (`IM over the limit with no rebalance due`) with IM, the limit, the margin balance now and at the last rebalance or confirmed limit change (`margin_balance`, `ref_margin_balance`), and shows a badge beside the button ("IM over limit since … — review with a dry run"; `risk.im_over_limit` and `risk.im_over_limit_since` in `/api/status`).
It sends no order (#166).
The episode ends, journaled `im_over_limit_cleared`, once IM is back at or under the limit; a new crossing starts a new one.
The episode is kept in memory: a restart in the middle of one journals it once more.

It applies the same gates as the automatic rebalance — **409** with the reason when new risk is frozen, margin data is missing, the MM limit is reached, GEX is stale or a complement or an entry is still working; **429** (`Retry-After`) within 5 minutes of the last real pass (30 s between dry runs); **504** if the decision loop did not take it.
It keeps every hold (stops, hand closes, regime side) and at least one lot per strangle, and never cancels working orders.
A real pass is journaled as `risk_limit` `rebalance_manual`.

**Unused approved margin** (#369, the other direction): when entries have been allowed and IM has stayed under 60 % of the limit for 6 h (`IMUnderUseWindowMinutes`, fixed; a gap of more than 15 min between readings restarts the window), the bot journals one `risk_limit` `im_under_use` line and a WARN (`approved margin unused with entries allowed`) with IM, the limit, the share used (`utilisation_pct`), the minutes and the `cause`, and sets `risk.im_under_use` / `risk.im_under_use_since` (when the under-use began) in `/api/status`.
The cause uses `cmd/idlemargin`'s vocabulary: an empty slot's last skip reason (`no_free_expiry`, `liquidity_cap`, `regime_side`, `repair_held`, …) or `no_skip_logged`; with every slot taken, `rebalance_waiting` (a short top-up waits for its retry), `sized_small_liquidity_cap` or `all_full`.
When the cause changes during the episode (a slot rolled out and left waiting), another `im_under_use` line and WARN (`approved margin unused: cause changed`) give the new cause, its detail `cause: all_full → no_expiry` (#768).
A `no_expiry` cause, like the `no_expiry` skip itself, lists the slot's DTE window and every expiry the exchange lists with its DTE (`window 20–35 DTE; the exchange lists 2026-11-27 (14 DTE), …`), so the journal shows whether only monthlies are listed.
It sends no order and relaxes no rule.
**What to do:** read the cause; for a slot cause, check that slot's skips in the monitor's events; for `all_full` the slots' normal size is what holds IM low (the Rebalance dry run shows any top-up due); run `go run ./cmd/idlemargin` over the episode for the hours by cause.
A change of rule to act on it is a separate proposal with a replay or stress comparison.
The episode ends with `im_under_use_cleared` (and a WARN) when IM is back at 60 % of the limit or more, or when entries stop being allowed (frozen, MM, GEX stale, a stop waiting); missing margin data pauses it.
In memory: a restart starts a fresh window, so an episode is journaled once more 6 h after it.

## Two connections on testnet

On testnet the bot keeps **two** WebSocket connections: `gateway=trading` (testnet, authenticated: orders, positions, margin, tickers) and `gateway=mainnet-public` (mainnet, never authenticated: the book summary for GEX and open interest).
Logs carry the `gateway` field; the public one starts with `connected (public data only, not authenticated)`.
Each has its own rate limiter.
If either gives up reconnecting the bot exits non-zero so the supervisor restarts it.
`gex_snapshot` lines show `method`, `regime`, `gamma_flip` and `first_expiry` — compare them with GestaoCarteira's `runOptIndicator.sh`, which uses the same rules.

## Account keys (registry and key store)

The account registry (`data/accounts.json`, #585) and the key store (`data/keystore.json`, #572) are not wired to the bots yet; these commands keep them in step (#625).
The master key comes from `KEYSTORE_MASTER_KEY` or `KEYSTORE_MASTER_KEY_FILE` in the person's own environment; where it lives in production is the person's choice, and agents never write it.
The key is read from an owner-only JSON file (`{"client_id": …, "client_secret": …, "scope": …}`, the scope as Deribit shows it for the key) or stdin, never from an argument.

```bash
go run ./cmd/accounts key add    --account <id> --key-file key.json   # account with no active key; refuses a key that can move funds
go run ./cmd/accounts key rotate --account <id> < key.json            # new key sealed → key_id moved → old key revoked
go run ./cmd/accounts key revoke --account <id>                       # the account shows blocked (revoked) in -check
go run ./cmd/accounts -check                                          # one row per account, its key-scope status
```

- A refused key (withdrawal rights, or a scope that cannot be read) writes nothing, and the message never holds the key or its scope.
- A rotation that fails at any step leaves the account on its old, working key (a new key already sealed is revoked again).
- Replacing or revoking a key changes nothing in a running bot: a person restarts or stops that account's bot, and the startup reconcile then applies.
  The command restarts nothing.
- Each action that changed a key appends one line to `data/accounts_audit.jsonl` (owner-only): time, the OS user, the account id, the action — no key, key id or scope.
- Exit 0 done, 1 refused or failed, 2 bad usage or an unreadable file.
