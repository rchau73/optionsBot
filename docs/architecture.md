# Architecture

A detailed look at how the bot is built: packages, goroutines, data flow and the invariants that keep it safe.
The [README](../README.md) has the overview; [diagrams](README.md) are listed in the docs index.

Setting names in `code` such as `eval_interval_ms` or `gex_shed_confirm_snapshots` name rule values; since 2026-10-14 most are fixed in `internal/config/fixed.go` rather than set in `config_*.yaml` (README "Configuration" says which).

## Contents
1. [Design goals](#1-design-goals)
2. [Package map](#2-package-map)
3. [Concurrency model](#3-concurrency-model)
4. [Gateway](#4-gateway)
5. [Market data](#5-market-data)
6. [Strategy](#6-strategy)
7. [Orders and state](#7-orders-and-state)
8. [GEX regime](#8-gex-regime)
9. [Hedge reporting](#9-hedge-reporting)
10. [Backtest](#10-backtest)
11. [Configuration](#11-configuration)
12. [Observability](#12-observability)
13. [Invariants (do not break)](#13-invariants-do-not-break)
14. [Known limitations](#14-known-limitations)
15. [Exchange adapters](#15-exchange-adapters)

## 1. Design goals

- **Safety first.** The bot can trade real capital, so every path that places or closes an order is explicit, tested end to end and logged.
  Testnet is the default.
- **The exchange is the source of truth.** State lives in memory and is rebuilt from Deribit on every start (reconcile), so a crash or restart is always recoverable.
- **Small, consumer-defined interfaces.** Packages depend on the few methods they use, which keeps them testable with fakes and lets the backtest reuse the pure decision functions.
- **Simple over clever.** One process per underlying, one WebSocket, plain goroutines and mutexes, standard library first.

## 2. Package map

| Package | Responsibility | Depends on |
|---|---|---|
| `cmd/bot` | Composition root: flags, logger, config, wiring, `SIGUSR1` → kill switch, live vs backtest | everything below |
| `cmd/gendata` | Synthetic historical CSV for backtests | — |
| `internal/config` | `config.yaml` (strategy) + `.env` (platform), defaults, `Validate`, `RequireCredentials` | — |
| `internal/gateway` | The only Deribit connection: priority queue, rate limiter, circuit breaker, retries, reply routing, reconnect | config |
| `internal/marketdata` | Option chain, ticker/index/DVOL subscriptions, IV percentile, shared expiry-window rule | gateway (interface) |
| `internal/gex` | Market-wide gamma exposure regime from **mainnet** open interest; pure `Build` + 60 s refresher | gateway (interface), marketdata (name parsing) |
| `internal/risk` | Margin policy, pure: IM limit by DVOL IV-percentile band, negative-gamma override, changes confirmed on daily closes, fixed MM limit | — |
| `internal/strategy` | Decision loop: entry, fill tracking, exits, margin policy, repair, reconcile, rebalance, kill switch; pure rule functions | orders, marketdata, gex, risk (interfaces) |
| `internal/orders` | `Executor` (Deribit order/account calls), `StateManager` (in-memory book), order journal | gateway (interface) |
| `internal/exchange` | Exchange boundary for E8: interfaces only (orders, account, portfolio simulation, option chain, vol index, open interest, transport, naming, rate-limit pools, fees) with compile-time checks that the Deribit types satisfy them; the strategy's exchange, market-data and open-interest dependencies are its interfaces, and marketdata/account use its `transport` subpackage ([§15](#15-exchange-adapters)) | gateway, marketdata, orders, gex (types) |
| `internal/hedge` | Writes `hedge_report.json`; never trades | — |
| `internal/shadow` | Records every missing leg the rules hold back and what it did (`data/shadow_legs.jsonl`, append-only, restored on start, #676); never trades, nothing trading reads | — |
| `internal/history` | P&L history (`data/pnl_history.jsonl`, bucketed range queries) and gamma regime per daily close (trading day, 08:00 UTC) (`data/regime_history.jsonl`, which Deribit does not keep); append-only, reloaded on start, corrupt lines skipped; on start the P&L file is trimmed to its 366-day retention, older days kept as their last line (`TrimFile`: temp file, fsync, rename; #1084) | — |
| `internal/account` | Polls the account summaries (Deribit: `private/get_account_summaries`, fallback per-currency `get_account_summary`) and positions every `BOT_ACCOUNT_POLL_SEC` through `account.Source` (`deribit.AccountSource`, #746) and caches collateral per asset, margin model and IM/MM — Deribit's figures, plus IM %/MM % of margin balance | `Source` (interface) |
| `internal/api` | Read-only monitor API (`BOT_API_ADDR`) from `Strategy.View()` and the journal's recent events; no exchange calls. Each `/api/events` and `/api/trades` item carries `plain`, a sentence for a holder new to options from one catalogue (`explain.go`, #201: by event, trigger, close/skip reason, risk change; facts only, never advice; an unknown value → a generic sentence + one WARN per value) — `/api/summary`'s last action reads the same one | strategy, orders (interfaces) |
| `internal/helpkb` | The E10 assistant's help index (#312, #259): OptionStrategy.md, the glossary and `api.Catalogue()` as passages ≤ 1,200 characters with a stable citation each, written to `frontend/content/help-index.json` by `cmd/helpindex`; BM25 keyword search and a no-answer rule (`cmd/helpkb`). Pure but for `load.go`; no model, no network; **not wired to the bot** | api (catalogue sentences) |
| `internal/assistant/guard` | The E10 assistant's answer guard (#260): pure `Check(Answer, passages)` → `Verdict` with reason codes `no_citation`, `unknown_citation`, `ungrounded_number`, `advice`, `forecast`, `points_to_document`, `language` (not English, #565); `Fallback` gives the canonical safe reply. Phrase lists and canonical replies in `phrases.go` (legal brief L11 fallback; `docs/product/assistant/contract.md`). No model, no network; **not wired to anything** | helpkb (passages) |
| `internal/keystore` | Exchange API keys sealed at rest (#572): one owner-only file (`data/keystore.json`), AES-256-GCM with a data key per secret wrapped by a key derived from `KEYSTORE_MASTER_KEY`; `Put` refuses a key whose scope can move funds (`gateway.ParseKeyScope`), `Revoke` leaves a tombstone, `Credentials` print `[redacted]`; **not wired to the bot**; `ListFile` lists labels and scope statuses without the master key | gateway (scope parser) |
| `internal/accounts` | Account registry (#585): customer → exchange account → bots in an owner-only `data/accounts.json` (opaque ids, labels, a `key_id` reference, never a key); `Validate` refuses two bots of one currency on one account and a key shared by two accounts; each account joined to its key's scope status, `blocked` when the key is missing, revoked, can move funds or unreadable; `cmd/accounts -check` prints the table; `cmd/accounts key add|rotate|revoke` (#625) changes an account's key through the key store with `key_id` following, each action one line of `data/accounts_audit.jsonl`; **not wired to the bot or the deploy tooling** | exchange (names), keystore (entries), gateway (scope words) |
| `internal/backtest` | CSV feed, simulated executor, day-loop engine, metrics, sweep, walk-forward | strategy (pure functions), orders |
| `internal/logger` | `slog` JSON to stdout + `bot.log` | — |

`internal/strategy/deps.go` lists every interface the strategy consumes (`Exchange` and `MarketData`, `OISource` — aliases of `internal/exchange`'s `Trading`, `MarketData`, `OpenInterest` — and `TradeJournal`, `HedgeReporter`, `GEXSource`) and the `Deps` struct `main` fills in.

## 3. Concurrency model

| Goroutine | Owner / lifetime | Shares |
|---|---|---|
| `gateway.readLoop` | one per connection; stops when the connection context is cancelled | `pending` map (mutex), notification channel |
| `gateway.dispatchLoop` | one per connection — the **only writer** to the socket | write mutex |
| `gateway.heartbeatLoop`, `metricsLoop` | one per connection | — |
| `gateway.reconnect` | at most one at a time (atomic flag); drops during it re-arm it (`reconnectWanted`); runs on the root context | — |
| watchdog (`main`) | one; reads `Strategy.Progress()` every 30 s | root context |
| `marketdata.processNotifications` | one, until the root context ends | instrument map (RWMutex) |
| `gex` background refresh | one, every 60 s | published snapshot (immutable, RWMutex) |
| `strategy.Run` | one — **every trading decision runs here**, so decisions never race | book (StateManager), pending map |
| `strategy.heartbeat` | one, read-only logging and P&L lines every `report_interval_sec` | reads snapshots only |
| monitor API handlers | `net/http`, one per request | `View()`: snapshots + state the loop publishes after each cycle |
| `main` signal watcher | one; `SIGUSR1` → `KillSwitch()` | — |

Rules: every goroutine stops on a context; no lock is held across a network call; readers of shared state get copies (`StateManager` and `marketdata` return snapshots).
The suite runs under `-race`.

## 4. Gateway

See [seq_gateway](seq_gateway.png), [rate limiter](gateway_ratelimiter.png), [circuit breaker](gateway_circuitbreaker.png).

- **Call path:** `Call(ctx, method, params, priority)` → priority queue (high lane drained first) → rate limiter (matching-engine pool for buy/sell/edit/cancel, non-matching pool for everything else) → circuit breaker (skipped for high priority) → write.
  The writer never waits for the reply; `readLoop` routes each reply to its caller by request ID.
- **Every request is answered exactly once:** reply, RPC error, timeout (30 s from the `Call`, queue time included), `ErrConnectionLost`, or `ErrCircuitOpen`.
  Requests that expire in the queue are dropped, never sent late.
  The caller also holds its own deadline, so even a request that is never sent (no connection, no dispatcher) times out instead of waiting forever.
- **Circuit breaker** counts transport failures, timeouts and exchange-health errors (10028, 10040, 10041, 11051, 13888).
  Business rejections (bad price, no funds) prove the exchange is up and reset it.
- **Retries** (full-jitter exponential backoff) only for idempotent reads (`public/*`, `private/get_*`); orders are never retried, because a "failed" order may already be on the book.
- **Reconnect** runs on the root context: backoff, dial, auth, restore subscriptions.
  Only one runs at a time, but a drop during a reconnect is never lost (`reconnectWanted`): the running reconnect goes round again.
  A failed subscription restore counts as a failed attempt, and channels still owed from an interrupted restore are carried over.
  When it gives up, `Fatal()` tells `main` to shut down so the supervisor restarts the process and reconcile rebuilds state.
- **Connection stats** (`connstats.go`, `Gateway.ConnStats`): drops (with the read error), successful reconnects and request timeouts per UTC day, plus the last time of each — served by `/api/status` under `connections.<gateway name>`.
  In memory, so they restart with the process: `counting_since` (the later of the gateway's start and the UTC midnight) says what window the counts cover — compare two bots only over similar windows (#966).
  Each `websocket read error` log line carries `drops_today`, so a burst shows in the log alone.
  The drops and timeouts within `HostSuspendMargin` (2 min) of a host suspension are also counted apart (`drops_host_asleep_today`, `timeouts_host_asleep_today`, `host_suspends_today`, `last_host_suspend_at`):
  `strategy.WatchLoopAge` detects the suspension and tells both gateways (`NoteHostSuspended`), which also attribute the drops already counted as the host went to sleep (#966).
  On testnet the two gateways reach two Deribit servers and are paired (`PairConnections`): a drop within `SharedDropWindow` (30 s) of the other's, the host awake, counts as `drops_shared_today` — the local network, since two exchanges do not fail in the same seconds.
  `drops_today − drops_host_asleep_today − drops_shared_today` is what that endpoint, or the path to it alone, did while the bot ran.
- **Decision-loop watchdog** (`strategy.WatchProgress`, in `main`): if no decision cycle completes for max(10 × `eval_interval_ms`, 10 min), the bot logs `decision loop stalled` and exits non-zero for a supervised restart — a stalled loop checks no stop-loss.
  A halted bot (kill switch) is idle on purpose and never trips it.
- **Heartbeats:** Deribit `test_request`s are answered directly on the socket, bypassing the queue.
- **Every method sent through it** (and every subscription channel), with package, pool, retry and lane: [exchange-adapter.md §1](exchange-adapter.md#1-inventory-every-deribit-method-and-subscription), pinned by `tests/exchange_coupling_test.go`.

## 5. Market data

See [marketdata_flow](marketdata_flow.png).

- Loads the option chain once, seeds a year of daily DVOL, and subscribes to the index price, DVOL and the tickers of **tradable** expiries only: per slot, every expiry in `ExpiryWindow(target, deviation, rollout_dte)` up to `StretchHi(target, deviation, expiry_stretch)` — every expiry `PickExpiry` could choose for it — plus the next three expiries for rollouts.
- Reads the chain again every 15 minutes, or at once after a 3 % index move (`ChainRefreshDue`, #1001): new strikes and expiries are added, known instruments keep their quotes, and every instrument of a tradable expiry without a ticker is subscribed; a failed read keeps the previous chain.

**One expiry per slot.** Deribit lists weeklies only a few weeks out, then month- and quarter-ends, so the windows of nearby slots overlap (on 2026-10-05 both the 45- and 60-day slots picked Nov 27).
`PickExpiry` gives a vacant slot its window's nearest expiry unless another slot already holds it (open, pending or unconfirmed); then the nearest free expiry up to target × `expiry_stretch` (60 → Dec 25 at 81 days), otherwise the slot waits and journals `no_free_expiry`.
In a stress simulation on Deribit's real calendar this removed expiry sharing (46 % of strangles shared one before) with P&L unchanged within noise and a lower peak maintenance margin.
- Ticker pushes update bid/ask/mid (mark price when there are no quotes, common on testnet), greeks and IV.
  The spot comes from `deribit_price_index`, not the per-option underlying price.
- `DVOLTracker` keeps **one value per trading day** (`TradingDay`: 08:00 UTC → 08:00 UTC, Deribit's day); the IV percentile ranks today against the configured number of days.

## 6. Strategy

See [event loop](strategy_eventloop.png), [startup](seq_startup.png), [entry](seq_entry.png), [exit](seq_exit.png), [rollout rules](strategy_rollout.png), [position states](strategy_position_states.png), [kill switch](seq_kill_switch.png).

**Startup:** seed price history → log account → **reconcile** (cancel this currency's stale orders, load open shorts, regroup them into strangles with `GroupPositions` — one expiry may hold several strangles, so calls and puts are paired by size, then rank from the money, an uneven pair's excess is split onto a lone leg of the other type or onto another pair's opposite excess, leftovers stay one-legged and every position lands in exactly one strangle — and give each the slot the journal says opened it, else the assignment with the lowest total distance that puts no strangle beyond a slot's window and no expiry in two slots — a slot may stay vacant, and the `reconciled` lines say why, `assignSlots`, #242) → wait for the index price → **rebalance** to the current budget → fill vacant slots.

**Each cycle (`eval_interval_ms`):** refresh marks → evaluate the GEX regime → poll pending orders → GEX sheds at-risk legs → rollout rules per position → repair one-legged strangles → hedge report → open vacant slots.

| File | What it owns |
|---|---|
| `open.go` | slot occupancy, expiry choice (with fallback), strike choice, PM-aware sizing, premium floor, GEX leg gate, submitting entry legs |
| `pending.go` | fill tracking: partial fills, price step-down (ask → mid → `entry_price_floor`/`repair_price_floor`, `pricing.go`) and ask-drift amends, timeout → cancel + read back final fill → book filled legs |
| `close.go` | `buyToClose` (market, or IOC limit at the ask) with partial-fill handling; stop-loss, rollouts, GEX closes |
| `restingclose.go` | take-profit, delta drift and the DTE roll: a buy limit resting at the mid for one fill window, then IOC at the ask (#239); any other close of the leg, and a shutdown, cancels it and books its fill first |
| `balance.go` | strangles whose legs differ by ≥ 1 lot (partial fills, a double fill): buy back the excess of the larger leg, IOC at the ask; risk-reducing, so not frozen; waits while an exit rule is closing the smaller leg |
| `stopguard.go` | spread guard: a triggered stop-loss waits while the leg's book is empty (ask > `stop_spread_guard_pct` above mid), re-checked each cycle, at most `stop_spread_max_wait_minutes` |
| `repair.go` | reopen a missing leg at the strangle's expiry, entry delta and size; GEX-gated and regime-side-gated (`regimeside.go`); skipped inside the rollout window; a **stopped-out** leg waits for a calm market (`stopped.go`: not frozen, no confirmed negative gamma, `repair_cooldown_hours` passed); a **GEX-shed** leg waits for spot back above the flip it was shed at plus the buffer on `gex_repair_confirm_snapshots` snapshots, or a non-negative regime for `gex_repair_release_hours` (`shed.go`) |
| `reconcile.go` | rebuild the book from the exchange; startup account log |
| `limits.go` | margin policy each cycle: evaluate `internal/risk`, journal changes, reduce at market on an MM breach, size entries with `private/simulate_portfolio` |
| `rebalance.go` | resize strangles toward a newly confirmed IM limit (downsize at market only while IM is above it, upsize via a complement entry); sizes are compared per slot (a filled complement is a second strangle in it); a complement that times out short re-runs the rebalance after `rebalance_retry_minutes`, doubled (up to `rebalance_retry_max_minutes`) from the `rebalance_backoff_after`-th pass in a row whose complements all timed out unfilled (`RebalanceRetryWait`, `NextUnfilledPasses`; the bot's own cancels don't count, held top-ups re-arm at the base wait; a complement filled on both legs or a limit change resets it — a one-sided fill counts as unfilled, #98) |
| `killswitch.go` | cancel all → flatten at market with retries → stay idle |
| `entry.go`, `rollout.go`, `gamma.go`, `margin.go` | pure decision functions shared with the backtest |

**Book vs exchange.** A submit that fails without an answer from Deribit (connection lost, timeout) may still have reached the book — on 2026-10-04 such an order rested untracked, filled next to its replacement, and doubled a call.
Every order therefore carries a unique label; an order with an unknown outcome is cancelled by label every cycle until that succeeds, and its slot and instrument are blocked meanwhile.
And every cycle the exchange's short positions are compared with the book (plus fills of tracked entry orders): a difference that persists for two cycles, or that follows an unknown order, is adopted into the book with an ERROR log and a `reconciled` journal line (`strategy/orphans.go`).

**Marks.** Every cycle the strategy subscribes to the ticker of any held instrument that has none (`marketdata.Track`: positions loaded at startup can sit in expiries the bot would not open today), then copies live quotes onto positions.
An instrument that has never had a quote is skipped, so the position keeps its last known mark (Deribit's, from reconcile) instead of a zero, and is flagged not live until a quote arrives.

**Rollout priority** (`EvaluateLeg`, pure): stop-loss → DTE roll → delta exit → delta drift → ROI take-profit.
The delta exit buys back a short leg whose |Δ| has reached `delta_exit_threshold` (IOC at the ask) and holds it like a stopped leg (`stopped.go`).
Delta exit, drift and take-profit need a live mark; stop-loss and the DTE roll act on the last known one, so a missing quote can neither trigger a close nor blind the stop-loss.
Rollouts only *close*; replacement legs are opened by repair (single leg) or entry (whole strangle), so there is exactly one fill-tracked way to open a leg.

**Margin policy and sizing.** All margin figures are Deribit's: the account-wide USD totals when cross collateral is on, otherwise the currency's own (`AccountSummary.MarginUsage`, used for both the live summary and simulations so they compare).

| Rule | Behaviour |
|---|---|
| IM limit | `iv_margin_bands` by the confirmed DVOL IV-percentile band (default ≥70 → 50 %, ≥30 → 35 %, else 20 % of margin balance) |
| Negative gamma | a confirmed negative GEX regime forces the lowest band, and in a trend no new short is sold on the side the trend runs toward (`RegimeSideBlockReason`: entries, repairs; a top-up adds both sides or none) |
| Confirmation | a band or regime change must hold for `iv_band_confirm_days` (2) consecutive daily closes (trading days, 08:00 UTC); a missing day resets the count. Until then, when confirming it would lower the limit: **frozen**, no new entries or upsizes (working ones are cancelled); exits, rolls and repairs continue. A change that cannot lower the limit (a DVOL band rise; DVOL under a confirmed negative regime; the regime turning positive) only shows as pending — the current, stricter limit applies until it confirms; the regime turning negative always freezes. A change that reverts before confirmation unfreezes with nothing else changed |
| Manual rebalance | `POST /api/rebalance[?dry_run=true]` (monitor button, bearer `BOT_ADMIN_TOKEN`, live and testnet): the same `rebalancePositions` pass with the same gates (`RebalanceBlockReason`), skipping only "limit unchanged" and the retry wait — for a deposit or withdrawal, which moves the margin balance but not the limit. Dry run: same simulations, no orders, no journal. Cooldown 5 min (dry run 30 s); a real pass is journaled `rebalance_manual` with its `actor` |
| Auth boundary (#171) | **People → monitor:** signed-in sessions, roles `admin` ≥ `manager` ≥ `user` checked in the monitor's route handlers; close and rebalance need `manager`, re-read from the monitor's user database on each request (`frontend/README.md` "Roles"). **Monitor → bots:** the service token `BOT_ADMIN_TOKEN` (bearer) on the two state-changing routes, plus `"actor": {"user", "role"}` naming the person — the bot checks only the token and that the actor is well formed (`api.ActorOf`), logs it and journals it (`orders.Actor`: the close's `actor`, `rebalance_manual`'s `actor`, served in `/api/trades`); without one it records `monitor`. The bots' APIs stay unpublished on the compose network |
| Rebalance | on a confirmed limit change (and at startup, unless IM is within ±1.5 pp of the limit: `rebalance_in_band`): buy back whole lots above each strangle's share while IM is above the limit, at least one lot kept; open complements up to the headroom when below |
| MM limit | MM ≥ `max_mm_pct` (35 %): reduce every position at market each cycle until under, regardless of any freeze; repairs and entries blocked |
| Fail safe | margin unknown, simulation failed or units disagree → no new risk; unknown DVOL → lowest band, no rebalance; no confirmed regime yet (first days after deploying) → frozen |

Each vacant slot gets its **slot share** of the limit (limit × margin balance ÷ all slots — the same target the rebalance uses), capped by an equal part of the remaining headroom (limit × margin balance − IM in use, ÷ vacant slots).
A single vacant slot therefore never takes all the headroom.
Finally the size is capped at `max_leg_size_multiple` × the slot's **normal size** — its share divided by the strangle's margin per lot **on its own** (`private/simulate_portfolio` with `add_positions=false`): when the new strangle offsets the book (a short call against short puts after a drop) portfolio margin prices it almost free, but that offset lasts only as long as the rest of the book.
`private/simulate_portfolio` — Deribit allows one call per second, so the executor spaces them — prices one strangle lot as the difference between two simulations of the same moment (the book now, resting orders included, and the book plus one lot) (legs offsetting), the size is scaled to the share, and a second simulation confirms post-trade IM and MM fit; otherwise the size shrinks or the slot is skipped (`margin_limit`).
A simulation Deribit refuses as rate limited (10028) is sent again twice, after 2 s then 4 s, still spaced; one refused every time skips the slot as before (#888).
A result is reused for at most 30 s while the book is unchanged — the same request, the cycle's margin reading, the IM limit and every position's size, no order sent, amended or cancelled since (`strategy/simcache.go`) — so the vacant slots and the strangles of a rebalance pass do not each ask for the same book.
The executor logs each minute's `simulate_portfolio` and `get_account_summary` calls and the share refused (`exchange calls per minute`).
Every freeze, unfreeze, limit change, rebalance and MM breach is journaled as a `risk_limit` event.

## 7. Orders and state

- `Executor` wraps every Deribit order/account method behind a small `rpcCaller` interface; one generic `call[T]` decodes results; `forbidden` errors become `orders.ErrForbidden`; risk-reducing orders go through the high-priority lane.
- `StateManager` is the in-memory book (positions + strangles, strangle legs linked by ID).
  Readers get snapshots; all changes go through methods.
  Portfolio greeks are short-signed (Deribit greeks are long-perspective).
- The order journal (`orders.log`) is the decision record: one JSON line per submit, amend, cancel, fill, close, reconcile and skipped entry, each tagged with `strategy_id` and slot and carrying a **market snapshot** built by the pure `strategy.BuildMarketSnapshot`: spot, DVOL, IV percentile, option IV, ATM IV and skew, ITM/ATM/OTM with distance to strike (in % and in standard deviations), bid/ask/spread, intrinsic and extrinsic value in coin, open interest of the instrument, strike and expiry with the strike's rank and the expiry's max-pain strike (from the GEX manager's 60 s book-summary poll — no extra API calls), and GEX regime/flip.
  Closes add P&L in coin (`pnl`) and USD at the close-time spot (`pnl_usd`).
  Skips are written once per reason until it changes.
- **P&L:** realised P&L is booked per slot on every close; every `report_interval_sec` the journal gets one `pnl` line per slot plus the strategy total (realised since start + unrealised marked to mid, coin and USD).
  A slot no longer in the matrix that still holds P&L (and the zero slot, for anything without a known slot) gets its own line marked `retired`, so the slot lines always add up to the total (#108).
  `Strategy.PnLReport()` exposes the same numbers to `/api/pnl`.
  Orders carry a Deribit `label` (`<strategy_id>:<dte>d:<delta>`) so exchange-side fills can be attributed too.

See the [data model](data_model.png).

## 8. GEX regime

See [seq_gex](seq_gex.png).
**Data source:** open interest always comes from **mainnet**.
Testnet mirrors mainnet's prices (index, DVOL, option marks and IVs match), but its open interest belongs to test accounts — 4–5× mainnet's on a typical day — and its "dealers" hedge nothing in the real market, so a testnet GEX says nothing about the moves the bot's positions face.
On testnet the bot therefore opens a second, **public-only** gateway to mainnet: it never authenticates, refuses every `private/*` method, and has its own rate limiter; orders, positions and margin stay on the trading gateway.
On live both are the same connection.

Every 60 s the GEX manager pulls `public/get_book_summary_by_currency` (open interest, mark IV, each expiry's future price), reads strike/expiry/type from the instrument names, computes Black-Scholes gamma × OI × spot² per strike over the nearest five expiries, weights each expiry by its open-interest share × a weekday/month-end weight, consolidates them and finds the **gamma flip**.
`gex_method` picks the rules:

| `gex_method` | Expiries | Strike window centre | Flip | Regime | Hysteresis |
|---|---|---|---|---|---|
| `script` (default) | 5 nearest of the chain | each expiry's own future | lowest zero crossing | sign of the summed weighted GEX | none |
| `nearest_flip` | 5 nearest with OI and IV | latest future price | crossing nearest spot | spot vs flip | `gamma_regime_band_pct` |

`script` reproduces GestaoCarteira's `deribit_tc_export_v3.py`; `tests/gex_parity_test.go` feeds captured mainnet data to `gex.Build` and requires the script's own flip, regime, score and strikes (computed by its functions on the same data with the clock frozen).
`GammaMonitor` combines the regime with a trend from daily closes (swing pivots + SMA9/21).
Trading uses only `GammaDecision.Action`: shed puts in a confirmed negative regime with a bear trend, shed calls with a bull trend, otherwise trade both legs.
Entry and repair apply the same gate.
Separately, under a *confirmed* negative regime (the margin policy's), entries, top-ups and repairs do not sell the side the trend runs toward (`regimeside.go`), whatever spot's distance to the flip.

## 9. Hedge reporting

See [hedge_flow](hedge_flow.png).
When |net delta| ≥ `hedge_report_threshold` and has moved by at least that much since the last report, `hedge_report.json` is rewritten with the side (buy/sell perpetual), size and five staged tranches.
It never places orders.

## 10. Backtest

See [backtest_flow](backtest_flow.png) and [SimExecutor](backtest_simexec.png).

`HistoricalFeed` replays `data/historical/options.csv` (prices in USD in the synthetic data from `cmd/gendata`) grouped by day; `Engine` runs the pure strategy functions (`EvaluateLeg`, `SelectSlotExpiry`, `SelectStrike`, `GammaMonitor`) **at the simulated date**; margin is an approximation (`ApproxIMLimitPct`: premium as margin, capped by the DVOL band's IM limit, no confirmation or gamma rule) because Deribit's simulator is not available offline; `SimExecutor` fills market orders with slippage and limits per the configured rule; results are written to `data/results/`.
`--sweep` runs five scenarios in parallel (each applied as a slot matrix); walk-forward splits the period into train/validate windows and flags > 30 % Sharpe degradation as overfit.

## 11. Configuration

`config.yaml` holds strategy logic, `.env` holds platform settings (credentials, `DERIBIT_ENV`, rate limits, retry, circuit breaker, heartbeat/reconnect) — never mixed.
`config.Load` fills defaults and runs `Validate`: underlying set, at least one slot, deltas in (0, 0.5), every slot above `rollout_dte`, margin bands covering 0–100 with limits in (0, 100], `max_mm_pct` below 100 and the removed `leverage` / `max_margin_pct` keys rejected, positive stop-loss, `DERIBIT_ENV` ∈ {testnet, live}.
Credentials are checked only for trading, so backtests need no API key.
The full table is in the README.

## 12. Observability

- `bot.log`: `slog` JSON with key/value context (instrument, slot, order ID, reason).
  Levels: `Error` needs attention, `Warn` degraded but handled, `Info` lifecycle and trades, `Debug` per-cycle detail (`--debug`).
- `orders.log`: the audit trail of every order event.
- Every 60 s: `heartbeat` (equity, margin, positions) and `rate_limit_metrics` (tokens, breaker state, retries, in-flight requests, dropped notifications).

## 13. Invariants (do not break)

1. All exchange I/O goes through `gateway.Gateway`.
2. Trading decisions use `GammaDecision.Action`, never raw trend; entry and repair gate legs identically.
3. Every short leg the exchange holds is tracked: partial fills are booked, timeouts keep filled legs, failed closes keep the position.
4. Rollouts only close; opening a leg has one path.
5. Stop-loss and kill-switch orders use the high-priority lane and are never blocked by the circuit breaker.
6. Orders are never retried automatically.
7. Testnet is the default; live requires `DERIBIT_ENV=live`.
8. `hedge` never places orders.
9. Pure decision functions take time as a parameter (`now`), so the backtest replays the past correctly.

## 14. Known limitations

- **Backtest ≠ live loop.** The backtest engine re-implements the day loop around the shared pure functions instead of running `strategy.Strategy` itself, so order-lifecycle behaviour (pending fills, amends, partial fills) is only tested live/testnet and in the end-to-end tests.
  Running the real strategy against `SimExecutor` is the planned next step.
- **Synthetic data.** `cmd/gendata` produces Black-Scholes prices in USD with monthly expiries only (`-calendar deribit`: weeklies, monthlies and quarterlies as Deribit lists them, for the ladder sweep); results on it validate mechanics, not profitability.
- **In-memory state.** Pending orders are not persisted; a restart cancels them and reconciles positions.
  The only persisted state is the P&L history for the monitor chart (`data/pnl_history.jsonl`); trading never reads it.
- **One account, two processes.** BTC and ETH bots share the account's rate limit without coordinating.
  Two bots on one account also cancel and adopt each other's orders and positions: every account-wide action, the isolation options and key handling ("Tenancy and keys", #326) are in [account-isolation.md](account-isolation.md).

## 15. Exchange adapters

The bot trades on Deribit only.
E8 (PRD "Multi-customer, multi-account, multi-exchange") adds exchanges behind one boundary, so that a new exchange does not change the strategy.
`internal/exchange` (#181) names that boundary: **interfaces only**, no behaviour.
Today's Deribit types satisfy them as they are (compile-time checks in `internal/exchange/deribit.go`) and are the only adapter.
Since #182 the strategy depends on the boundary itself: `internal/strategy/deps.go` names `Exchange = exchange.Trading`, `MarketData = exchange.MarketData` and `OISource = exchange.OpenInterest` (type aliases, so there is one definition), and `tests/exchange_test.go` checks that `Deps` carries exactly those types.
`marketdata` and `internal/exchange/deribit` read the connection through `internal/exchange/transport` (`Caller`, `Streamer`; `exchange.Transport` is built from them) — a subpackage because `marketdata` cannot import `internal/exchange`, which names `marketdata.Instrument`.
`marketdata.Manager` reads the chain and the DVOL history and names its channels through `deribit.ChainSource` (#710), behind an interface declared in `marketdata`.
`account.Poller` (the monitor's account view) reads the summaries and positions through `deribit.AccountSource` (#746), behind `account.Source`.
`deribit.Adapter` (#761, `internal/exchange/deribit/adapter.go`) composes the trading `Gateway`, the `orders.Executor` and the `marketdata.Manager` and satisfies `exchange.Exchange` (`Connection` + `Trading` + `MarketData`); `cmd/bot` builds it once and passes it as the strategy's `Exchange`, `Market` and `Futures`.
It adds no method of its own (`tests/exchange_adapter_test.go`), so every request, its order, priority and rate-limit pool are the composed type's.
Open interest is not part of it: `gex.Manager` reads mainnet, on testnet over a second, public-only connection.
A second exchange is an adapter that satisfies these interfaces and converts to the bot's own types (`orders.Order`, `orders.AccountSummary`, `marketdata.Instrument`, …).

What the strategy asks of an exchange, and the Deribit call behind each:

| Interface · method | Deribit today | Deribit-specific? |
|---|---|---|
| `OrderPlacer.Submit` | `private/buy`, `private/sell` (limit, market, IOC; `label`; fees from the reply's trades) | no; the per-order `label` is a client order ID elsewhere |
| `OrderPlacer.Cancel` | `private/cancel` | no |
| `OrderPlacer.CancelAllOrders` | `private/cancel_all_by_currency` (startup, kill switch) | the per-currency scope is Deribit's; elsewhere per symbol or per account |
| `OrderPlacer.CancelByLabel` | `private/cancel_by_label` (unknown order outcomes, `orders.MaybePlaced`) | **yes**: needs a cancel or lookup by client order ID |
| `OrderTracker.GetOrderState` | `private/get_order_state` | no |
| `OrderTracker.AmendOrder` | `private/edit` (re-pricing a resting entry) | amend in place is not universal; cancel-and-replace changes the fill risk |
| `OrderTracker.OrderFee` | `private/get_user_trades_by_order` | no |
| `AccountReader.GetAccountSummary` | `private/get_account_summary` (`extended`: IM, MM, margin balance, cross collateral) | the margin figures and models are each exchange's own |
| `AccountReader.GetPositions` | `private/get_positions` (`kind=option`) | no |
| `AccountReader.GetMargins` | `private/get_margins` | margin per order is not universal |
| `AccountReader.GetDailyCloses` | `public/get_tradingview_chart_data` (daily candles for the SMA trend — closes; with the open, high and low for the monitor's price chart, `/api/status` `sma.candles`, #394, and a year of them once per UTC day for `/api/chart`) | no |
| `InstrumentNamer.PerpetualName` | none: names `<COIN>-PERPETUAL`, the instrument of the daily closes, the hedge report and the futures hedge (#786); the strategy holds no exchange instrument literal | **yes**: instrument naming |
| `PortfolioSimulator.SimulatePortfolio`, `SimulateAlone` | `private/simulate_portfolio` (≤ 1 call/s, `add_positions`): entry and top-up sizing, the size cap | **yes**: without it, sizing needs a local margin model the bot does not have |
| `OptionChain` (`UnderlyingPrice`, `GetInstrument`, `AllInstruments`, `InstrumentFromName`, `Track`) | `public/get_instruments`; subscriptions `deribit_price_index.*`, `ticker.<name>.100ms` (all in `ChainSource`, `internal/exchange/deribit`); `InstrumentFromName` sends nothing (it reads a name the chain does not hold, #773) | channel names, ticker greeks and instrument names are Deribit's |
| `VolIndex` (`DVOL`, `IVPercentile`, `DVOLDaily`, `IVSource`, `IVCloses`) | `public/get_volatility_index_data`; subscription `deribit_volatility_index.*` (both in `ChainSource`); for SOL and XRP neither: the chain's 30-day ATM IV from the tickers already subscribed, its daily closes in `data/chain_iv_history.jsonl` (#834) | **yes** (DVOL); elsewhere read it from Deribit over a public connection, or use the chain-IV substitute |
| `OpenInterest` | `public/get_book_summary_by_currency` on a **mainnet** public connection (`gex.Manager`, which also builds the GEX; the one call site is `BookReader.BookSummary` in `internal/exchange/deribit`, shared with the recorder) | open interest is universal; the GEX method is ours |
| `Transport` (`Call`, `Subscribe`, `Notifications`, `Fatal`, `ConnStats`) | `gateway.Gateway`: one WebSocket, JSON-RPC 2.0, `public/auth`, `public/set_heartbeat`, priority lanes, retries, circuit breaker, reconnect | the wire format is Deribit's; every adapter keeps invariant 1 (all I/O through its one transport) |
| `RateLimitPool` | `gateway.IsMatchingEngine`: two credit pools, matching engine (buy/sell/edit/cancel) and everything else | pool layout and limits differ per exchange |
| `OptionNameParser` | `marketdata.ParseOptionName` (`BTC-4OCT26-60000-P`): the research tools and GEX; the strategy reads names only through `OptionChain.InstrumentFromName` (#773) | **yes**: instrument naming |
| `FeeModel` | `orders.OptionFee`: 0.03 % of the underlying, capped at 12.5 % of the price (backtest and stress; live books the fee Deribit reports) | **yes**: each exchange has its own schedule |

The full inventory — every Deribit method and subscription with its package, access, rate-limit pool, retry and lane, the Deribit-specific assumptions outside the gateway, the proposed four-group adapter interface with its capability list, and the migration steps — is [exchange-adapter.md](exchange-adapter.md) (#325, #253); `tests/exchange_coupling_test.go` fails when a `"public/…"`/`"private/…"` literal under `internal/` is missing from it or appears under `internal/strategy`.

`exchange.Capabilities` says what an exchange can do, as data (`DeribitCapabilities`: all true, pinned by a test, read by nothing yet).

Order handling, reconcile and the trading rules do not change with this boundary.
A change that a new exchange needs (e.g. no portfolio simulation, no amend) is a person's decision.
The capability gaps per exchange (Bybit, OKX, Binance, Hyperliquid) belong to the E8 feasibility briefs, in their own document, linked here when it exists.
