# internal/backtest

Folder notes for `CLAUDE.md` (the root file's trading rules apply here too): the backtest and the research tool `cmd/stress`.

```bash
scripts/stress_inputs.sh btc && go run ./cmd/stress -dir data/stress/btc -shock crash -calm 14   # stress test of the live book (README "Stress test")
go run ./cmd/stress -replay data/btc/data/market -from 2026-10-12 -dir data/stress/btc -direction sma -journal data/btc/orders.log   # the bot's rules on recorded books (README "Replay of recorded books")
```

- **`internal/backtest`** — CSV feed, `SimExecutor`, day-loop `Engine` using the pure rules at the simulated date, sweep (scenarios applied as slot matrices),
  ladder sweep (`ladder.go`: DTE ladders with/without weeklies → slot occupancy from `occupancy.go`, return on margin, worst week), walk-forward.
  As live, a DTE roll only closes (the slot re-enters); other exits are repaired on the same strangle and expiry, except a close-only exit under 25 DTE (#753: not repaired, its expiry held for the slot).
- **`cmd/stress`** — research tool, not the bot: replays the live book (snapshot from `scripts/stress_inputs.sh`) through scripted shocks with the bot's pure rules and modelled prices/fills/fees.
  Keep its defaults equal to today's bot when a rule changes, and re-run it to compare rule changes on the same paths.
  Its scripted shocks price an inverse (coin-settled) book only; a SOL/XRP lab run skips them (`compare.StressLinearNote`, #1092) until a linear shock model is validated against a replay of recorded SOL/XRP books.
  Its trend is the bot's own (`strategy.SMALevelsOf`, which `GammaMonitor.SMALevels`/`detectTrend` call — swings included).
  `-replay <data/market dir>` (`internal/replay`, reader `recorder.ReadDir`) runs the bot's pure rules and its `GammaMonitor` (`PushPriceAt`) hour by hour on the recorded mainnet books:
  - GEX rebuilt with `gex.Build`, fills at the recorded bid/ask/mid by the bot's price floors, margin modelled;
  - where minute GEX records exist (`-gex`, default `market_gex` beside the books; `none` = hourly) it decides at each record on the last hourly book's prices (`replay/ticks.go`), hourly where they are absent;
  - a USDC-settled coin (SOL, XRP: `-replay data/btc/data/market_usdc_sol -config config_sol.yaml -equity 5000`, #837) replays in USDC (`engine.linear`):
    the margin scan prices each leg at Black–Scholes × spot, fees are `LinearFee` (0.03 % of the index), the perpetual is linear, orders are whole contracts (`LotFor`: 10 SOL, 1,000 XRP);
    `-equity` is USDC, `Result.NetInUSD` is the net as it is, and `-gex` defaults to `none` for it (`DefaultGEXDir`: `market_gex` is the BTC book's); BTC/ETH replays are unchanged;
  - `-journal` prints the bot's actual P&L over the window to measure the gap.
  - `-liqcaps 5,10,20` (study, #487, `replay/liqcap.go`): one replay per `liquidity_cap_oi_pct`, one table — IM as % of the limit, decisions under 60 % of it with entries allowed, entries and lots cut, worst week;
    days with no recording are listed and the table marked indicative (`docs/studies/liquidity-cap.md`). The bot's cap stays fixed at 10.
  - `-regimeholds confirmed,live` (study, #550, `replay/regimehold.go`): one replay per regime-side rule — the bot's (confirmed negative regime) and also on a live negative regime — one table:
    net, entries opened without the held side, side holds, legs sold into a live negative regime on the trend's side, worst week (`docs/studies/regime-hold.md`); `-regimehold live` runs one replay so.
  - `-sheds all` (study, #637, `replay/shed.go`): one replay per GEX shed variant (today, none, `partial:K`, `delta:D`, a perp `hedge`) at each `-costs` multiple (1,2), one table:
    net (coin, USD), shed closes per break, the named windows 9–17 Oct and 29 Oct–4 Nov, worst day/week, max MM, a −20 % gap on the held book, stops, MM cuts, a verdict against today's shed (`docs/studies/shed-variants.md`); `-shed hedge` runs one replay so.
  - `-fullstrangle today,hedged,full` (study, #677, `replay/fullstrangle.go`): today's rules vs the perpetual holding the book's coin delta (the bot's band and order limit) with the rules that leave a leg missing relaxed; `hedged:H` = a stopped leg waits H hours;
    `full` = those relaxed rules without the perpetual, and `-daysout DIR` writes each row's days as CSV (`replay.DaysCSV`) to add a hedge studied outside the replay (`docs/studies/breakout-hedge.md`);
    at each `-costs` multiple, one table: net (coin, USD), legs missing, perpetual traded and fees, the named windows, worst day/week, avg IM, max MM, a −20 % gap, stops, MM cuts, a verdict; `-trace` prints each row's actions (`docs/studies/full-strangle-hedge.md`).
    Run it with `-start journal -limits journal -rebalance prorata`: from an empty book a variant can run a far smaller book, which the verdict refuses to compare.
  - `-hedgemodes all` (study, #812, `replay/hedgemode.go`): the bot's futures hedge (`bot`) against no hedge (`off`), standing down on a one-sided book (`onesided`) and hedging only the delta opposing the trend (`trend`), each also `+after` (the hedge after repairs and entries);
    at each `-costs` multiple, one table: net, hedge and options P&L, perpetual orders, traded and fees, worst day/week, avg IM, max MM, a −20 % gap, stops, delta exits, a verdict against `bot` (`docs/studies/one-sided-hedge.md`).
    A lot is priced without the perpetual in these modes: next to the hedge a short leg's per-lot IM came out ≤ 0 and sized one lot.
  - `-rebalance prorata` (#638, `replay/rebalance.go`; default `off`, so earlier replays are unchanged): the bot's rebalance — a pass on a confirmed limit change (cuts to the exact limit),
    retries of a held or short top-up (cut only above limit + 1.5 pp, `DownsizeDue`), top-ups as `rebalancePositions`; `-limits journal` takes the limit, freeze and starts from the journal's `risk_limit` lines
    (each start a startup pass with the ±1.5 pp band), and with `-journal` the bot's downsizes are listed beside the replay's per day and side.
  - Starting balance (#638): `-equity`, else with `-journal` the bot's own margin balance at `-from` (its `risk_limit` lines and `data/pnl_history.jsonl`, `-pnlhistory`), else `account.json` (today's);
    none → an error, never a 1-coin default (it priced ETH's ~489 ETH book on 1 ETH).
  - `-deltaexits 0.25,0.30,0.35,off` (study, #769, `replay/deltaexit.go`; `all` = those four): one replay per `delta_exit_threshold`, `off` = the 2× stop alone, one table:
    net, return on margin (net ÷ avg IM), worst week, delta exits and stops with their P&L as % of premium, MM cuts, re-entries (repairs of a stopped or exited leg) (`docs/studies/delta-exit.md`).
  - `-stopvariants all` (study, #1000, `replay/stopvariant.go`; pure `StopMultiple`): one replay per stop rule — `today` (the bot), `deltagate:M` (no premium stop while |Δ| < entry delta + M, a live mark only), `fallcall:K` (a call's stop at K× while spot is below its sale's spot) — one table:
    net, worst week, drawdown, peak IM, max MM, stops with their P&L and what they paid over the recorded mid a day later (% of premium), stops held, delta exits, MM cuts, re-entries (`docs/studies/stop-loss-vol-spike.md`).
    `-stopvariant` runs one rule, on a replay or a modelled path (default `today`); `-shock crashrally` is a three-day crash with DVOL near doubling, then a rally.
    `-shock ivjump|ivjumprally` (#1024, pure `replay.IVJump`): every option's price ×`-ivjump` (3.5) at the same delta for `-ivjumphours` (4) on day 2, then reverting or a rally through the strike — the only modelled shock that asks a stop rule to hold a stop; other shocks ignore both flags.
  - `-stretches all` (study, #1003, `replay/stretch.go`; `all` = 1.5,2.2): one replay per `expiry_stretch`, one table: each slot's reach, net, worst week, drawdown, IM avg/max, return on margin,
    slot-hours and days waiting for a free expiry (`no_free_expiry`, counted where entries run), empty slot-hours (`docs/studies/expiry-stretch.md`); `-stretch` runs one value, on a replay or a modelled path (default 1.5).
  - `-rebalances prorata,cheapest,winners` (study, #638): which strangle a downsize cuts — downsize P&L, IM freed, cost per pp, IM and slot balance after the cut, top-ups (`docs/studies/downsize-cut.md`).
  Not modelled there: leg balancing, churn breaker, journal-restored holds; margin is the replay's scan, not Deribit's simulator.
