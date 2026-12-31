# internal/strategy

Folder notes for `CLAUDE.md`.
The root file's **Trading rules** are the rules; this file adds each rule's history, numbers and mechanics, which did not fit in the root file's 25 KB.
Read both before changing a rule.

- **`internal/strategy`** — the decision loop; depends only on the interfaces in `deps.go`.
  - `strategy.go` Run/evaluate/heartbeat · `limits.go` margin policy (status, MM reduction, simulation sizing) · `open.go` entry · `pending.go` fill tracking ·
    `close.go` `buyToClose`, rollouts, GEX closes · `repair.go` · `reconcile.go` · `rebalance.go` · `killswitch.go`.
  - Pure rules shared with the backtest: `entry.go` (`SelectExpiry(…, now, …)`, `SelectSlotExpiry`, `SelectStrike`, `SelectStrikePair`), `rollout.go` (`EvaluateLeg(pos, now, …)`),
    `gamma.go`, `margin.go`, `pricing.go` (`StepDownPrice`, `FloorPrice`).

## Trading rules: details

- **Margin policy** — the IM alerts:
  - The unfilled-pass backoff (`RebalanceRetryWait`, `NextUnfilledPasses`) answers 2026-10-14 BTC: 12 unfilled top-up orders in 1.5 h.
  - IM more than `rebalance_startup_band_pct` over the limit with no rebalance pass this cycle (a transfer out, a price move) is **alert only** (`imalert.go`, pure `IMOverLimitNext`; the product owner's option B on #166):
    one `im_over_limit` risk line + WARN per episode (IM, limit, `margin_balance` and `ref_margin_balance` = the balance at the last rebalance or confirmed limit change),
    `risk.im_over_limit(_since)` in `/api/status` and a badge beside the monitor's Rebalance button, `im_over_limit_cleared` once IM is at or under the limit;
    never an order, never a rebalance (auto-downsize, option C, was rejected without a stress study); in memory, so a restart mid-episode journals it once more.
  - The other direction (`underuse.go`, pure `IMUnderUseNext`/`UnderUseCause`, #369):
    entries allowed and IM under 60 % of the limit for `IMUnderUseWindowMinutes` (360, fixed; a reading gap > `history.MaxSampleGap` restarts the window, margin unknown pauses it, entries not allowed ends it)
    journals one `im_under_use` risk line + WARN (IM, limit, `utilisation_pct`, `minutes`, `cause` — the vacant slot's last `Skip*` reason or `orders.Idle*`, the vocabulary `cmd/idlemargin` shares),
    again when the cause changes mid-episode (`UnderUseCauseChanged`, #768: ETH's alert said `all_full` for days after a roll left its 30-DTE slot on `no_expiry`; a `no_expiry` cause and skip list the window and listed expiries, `NoExpiryDetail`),
    `risk.im_under_use(_since)` in `/api/status`, `im_under_use_cleared` + WARN at ≥ 60 % or when entries stop being allowed; alert only, in memory.
  - The drift band on downsizes (`limits.go`, pure `DownsizeDue`, #555, the issue's option A): `limitChanged` is set by a confirmed limit change and cleared once its pass is `Done`;
    until then the pass cuts to the exact limit, any other pass (a top-up's retry, startup, the Rebalance button, its dry run) only above limit + `rebalance_startup_band_pct`.
    A strangle left over its target is reported `kept` and the pass's `rebalance` line ends "drift, no leg bought back"; top-ups still need IM under the limit, the MM cut never waits.
    2026-10-29 stable BTC: a retry 15 min after a top-up read 20.4 % of 20 % and cut 0.2 of four legs (−0.0016 BTC + fees); 10-28 the same with four legs.
- **Margin policy** — a coin without DVOL (SOL, XRP, #834): `IVPolicy` (pure, at `New`) sets `risk.Config.IVSource` = `marketdata.ChainIVSource` and `MinIVDays` = `config.FixedChainIVMinDays` (90, a constant: no Config field, so BTC/ETH's effective settings are unchanged);
  - `policyDays` passes `IVCloses` as the live `IVDays`; under 90 the IM limit is the lowest band ("chain ATM IV 30d: 10 of 90 days of history: lowest band"), nothing pending, `CanRebalance` true; then the bands as for BTC/ETH;
  - the `config_loaded` settings add `iv_source` for such a coin only (`orders.StartSettings`); `cmd/stress -replay -chainivdays N` varies the 90 (the replay reads the recorded book's chain IV when it has no DVOL).
- **Size cap:** Portfolio margin can price a leg almost free when it offsets the book; the offset disappears when the rest of the book is closed.
- **Liquidity cap:**
  - A strike missing from the mainnet book has no open interest (nothing sent); a wired source without a snapshot sends nothing.
  - When it binds it is journaled as a `liquidity_cap` skip with the margin size, the capped size and each leg's OI — once per capped order sent and per capped top-up, once per slot for an entry it blocks;
    the rebalance report shows the capped size; under one lot nothing is sent (a top-up is not re-armed: the slot stays short, no re-send of the rest).
  - 2026-10-15: ETH sent 1,454 on a strike whose OI was 164 and filled 152; mvp's 2–12 % of OI filled whole.
  - `cmd/stress -replay … -liqcap N` studies it.
- **Sizing:** The backtest has no simulator: `backtest.ApproxIMLimitPct` (premium as margin, DVOL band only) is a labelled approximation.
  - A rate-limited simulation (10028) is retried by the executor (`orders.SimulateRetries` 2, after `SimulateBackoff` 2 s then 4 s, the 1 call/s spacing kept); refused every time → no new risk as before (#888: ETH skipped most cycles for days).
  - `simcache.go` reuses a result ≤ `SimReuse` (30 s) only for the same request against the same book (`SimKey`/`SimBookKey`: the cycle's margin reading, the IM limit, every position's size);
    `orderWatch` wraps `s.exch` and drops it on every submit, amend or cancel; errors are never kept. `exchange calls per minute` (executor) counts calls and the share refused.
- **Exit priority** — close only under 25 DTE (`closeonly.go`, #753, the product owner's decision 2026-11-10):
  - from `config.FixedCloseOnlyBelowDTE` (25) up, drift and take-profit roll (`ActionRollSameLeg`, repair re-sells on the same expiry);
    under it, down to the time roll, they return `ActionClose`: the same resting close, the detail ending "close only: < 25 DTE …" (`CloseOnlyMarker`).
  - `noteCloseOnly` (before the close) holds that side's repair (`HoldCloseOnly`, journaled `repair_held`) and the expiry for the slot (`ClosedExpiries`, added to `heldExpiries` for that slot only) until it expires,
    so the 25-DTE slot, whose window is 16–35 DTE, re-enters on the next free expiry or waits (`no_free_expiry`) instead of re-selling the expiry the time roll closes days later.
  - In memory, rebuilt at startup from the journal's close details (`CloseOnlyFromTrades` → `applyJournalCloseOnly`); the backtest, the replay and `cmd/stress` (`-closeonly`, 0 = the rule before: nothing under 25) apply the same rule.
- **Exit priority** — resting closes:
  - **Take-profit, delta drift and the DTE roll rest first** (`restingclose.go`, #239, the product owner's option B):
    a GTC buy limit at the mid rounded down a tick (`RestingClosePrice`; no bid or no tick of room under the ask → IOC at the ask at once) for `order_fill_timeout_sec`,
    polled each cycle after `checkPendingOrders` (fills booked as they come, `exit_step: mid`);
    when the window ends it is cancelled, its fill read back, and if the rule still applies that cycle the rest is an IOC at the then-current ask (`exit_step: ask`, `askStep`)
    — retried next cycle as before, cleared when the rule stops applying.
  - Any other close of that leg (`buyToCloseNote`: stop, delta exit, MM cut, shed, manual, kill switch, downsize) cancels the resting order and books its fill first,
    and so does a shutdown (`settleRestingCloses` when Run's context ends, on a detached 5 s context; `main` keeps the trading gateway open until Run returns);
    a failed cancel or read-back goes to the unknown-outcome path (cancel by label).
  - While it rests, leg balancing skips the strangle and the position check does not adopt the exchange being less short on that instrument.
- **Late fills of a market buy-back** (`lateclose.go`, #999; 2026-12-04 stable ETH: a stop answered 190 of 256, the other 66 filled after the reply and left the book unbooked, ~6.9 ETH):
  - a market close whose reply filled less than asked is read back (`GetOrderState`) and every fill past the reply's is booked once on the position, at that part's price (`LatePartPrice`), its detail ending "filled after the reply";
  - an order still open is followed each cycle for up to 10 min (`checkLateCloses`, also in the kill switch before each sync); meanwhile the position check does not take the exchange being less short on that instrument as drift;
  - the stop goes out as before; a re-fired close is capped by the exchange and by what the followed order may still fill (`capToLateOpen`: the exchange's short less every open remainder), so it never buys the same contracts twice and leaves the account long.
  - Every size the position check sets is journaled `reconciled` with a `position check:` detail (`PositionCheckDetail`), a removal as size 0 naming the contracts removed and "price unknown": no close, no P&L is booked for them.
- **Even legs** — a leg an exit closed in part (`closinglegs.go`, #554): a piece of a stop-loss, DTE roll, delta exit, drift or take-profit that leaves a remainder marks the leg closing (`bookClose` → `noteClosingPiece`).
  - Leg balancing skips the strangle while either leg is marked; the mark holds while the leg's rule fires and `ClosingHold` (30 min, `config.FixedClosingHoldMinutes`) after the last piece once it stops, and goes with the position.
  - In memory: a restart forgets it (the strangle is balanced at once if still uneven).
  - 2026-10-29/30 stable ETH: |Δ| on the drift (0.100) or exit (0.30) threshold ticked back between two IOC pieces and balancing trimmed the other leg four times, once 100 calls sold the same second.
- **Position safety:** Churn breaker: a slot that buys back and re-sells `churn_max_round_trips` (3) times within `churn_window_minutes` (60) is paused for the window
  — no entries, repairs, upsizes or leg balancing; exits run.
- **No re-selling into the move:**
  - The rebalance top-up obeys the same record:
    it sells nothing into a slot while one of its strangles' stopped (or hand-closed) legs is held (`slotStopHold`, `repair_held: top-up held`),
    and it tops up only strangles whose two legs are both in the book (`liveLegs`)
    — a closed leg stays linked to its strangle with its last size, and reading the link topped up a strangle whose put had been closed by hand (2026-10-11 BTC).
  - The records live in memory and are rebuilt at startup from the journal (`StopsFromTrades` → `RestoreStops`, applied after reconcile;
    a replayed close carries the journal's `close_reason` label — `stop_loss`, not `stop_loss_200pct` — so `closeReasons` matches both: until 2026-10-14 a stop-loss was never restored):
    a side whose latest close on an expiry was a stop-loss, delta exit, manual close or MM cut, with no repair re-sale since, is held again with its original time,
    so the cooldown runs on (2026-10-11: a deploy forgot BTC's two hand-closed puts).
- **Confirmed negative regime, side by trend:**
  - Every cycle `cancelRegimeBlockedSides` cancels the working entries, repairs and top-ups of a blocked side whole (`cancelSide`, as `cancelShedSide`; journaled with `TriggerRegimeSide`, fills read back and booked).
  - The SMA trend reads the price against SMA9 with a band of `sma9_band_sd` (0.10, fixed) daily σ:
    `SMA9Side` changes side only past SMA9 × (1 ± band), within it the side it was on (`GammaMonitor.sma9Side`, updated in `PushPriceAt`; `SMALevelsBand`; `cmd/stress -sma9band`)
    — #243: spot on SMA9 flipped the trend every cycle and a put repair sent in a one-cycle blip filled 100 lots.
  - The hold also reads the slow structure (`TrendStructure`, `GammaDecision.Structure`, #550): with the trend neutral, puts stay held while SMA9 < SMA21 and price < SMA21, calls in the mirror case; a bull trend (breakout) still lifts the put hold.
    It applies under both direction sources: stable BTC on `bias` read neutral inside the flip buffer and never held a put (replay 2026-10-12 → 11-29: 0 side holds); stable ETH repaired a 558-lot put in a 40-second neutral (2026-10-28, −16 ETH).
    Manual close, top-ups (`complementHold`) and `cancelRegimeBlockedSides` read the same structure; `cmd/stress -replay -regimeholds trend,confirmed` compares it with the rule before (`trend`).
  - Its confirmation lifted the freeze and ETH topped up puts in a bear trend (2026-10-09).
  - Stress: blocking all new risk instead cost ETH 21–27 %; this rule +0.4–1.8 % ETH, +20–24 % BTC.
- **GEX gating:**
  - The buffer scales with the asset's volatility (stress 2026-10-14, 1.5 vs 1: BTC on bias +21.5 % today / −1.2 % general, ETH on sma +8.1 % / −0.8 %, fewer sheds in every setup; live replay BTC 7 → 3 sheds);
    without a DVOL reading it is 0 (shed as before, never less).
  - A shed leg is anchored (`shed.go`, `ShedAnchor`: the flip and buffer at the shed) and repaired only when `ShedRepairBlockReason` is empty
    — spot above that flip × (1 + buffer) on `gex_repair_confirm_snapshots` (2) consecutive snapshots, or the live regime non-negative for `gex_repair_release_hours` (24)
    — never because the live flip jumped under spot (2026-10-06 ETH: flip 2697 → 2440 in a minute, puts shed and re-sold).
  - Anchors are in memory like `stopped` and rebuilt from the journal the same way
    (`ShedsFromTrades` → `applyJournalSheds`: a side whose latest close on an expiry was a GEX shed, with no repair since, is anchored again at the shed's time, `market.gamma_flip` and `market.flip_buffer_pct`
    — older records without the buffer take today's sd at the shed's DVOL); 2026-10-14 a deploy 20 min after a bias shed re-sold BTC's put 24 h early.
  - The backtest (daily) sheds on `Action`.
  - The GEX regime and flip themselves are unchanged (they match the reference script).
  - When a shed starts, every pending entry/repair with a working order of the shed side is cancelled whole (`cancelShedSide`) and finalized at once,
    so a late fill is booked and shed in the same cycle instead of filling into the shed.
- **Direction source:**
  - The bias in use is `StableBiasDir`: `BiasDir` must agree against the live flip and the median flip of the last `gex_bias_flip_window_minutes` (60; `GammaMonitor.recordFlip`, once per snapshot), else neutral;
    until the record spans the whole window (startup, or a GEX gap longer than it) the bias sheds nothing
    — `GammaDecision.WarmupHeld`, journaled once as a `bias_warmup` skip, `Action` still skips the side for entries and repairs (2026-10-14: a flip jump 10 min after a restart was the whole window and shed BTC's calls)
    — before daily expiries the script's flip jumped for 3–20 min (BTC 2026-10-12 → 72,000, 10-14 → 79,500) and the live bias shed every call with spot flat.
  - Under `bias` the shed is `ResolveBiasAction` (bias down → puts, up → calls, confirmed on 2 snapshots), the regime-side rule, entries, top-ups and manual close read the bias,
    and a shed leg is re-sold by `BiasRepairBlockReason` — `gex_bias_repair_cooldown_hours` after the shed, then the bias off its side on `gex_repair_confirm_snapshots` (anchors count every snapshot in `repairIncompleteStrangles`).
  - Both sources are always computed: journal `portfolio.sma_trend`/`gex_bias`,
    and `data/direction_history.jsonl` (`history.DirectionLog`, one line per change, with `other_action` = what the unused source would shed).
  - Stress 2026-10-12: bias −16…−139 % vs sma (3–5× the sheds); live trial on BTC since 2026-10-12, ETH on sma as the control;
    since 2026-10-18 only stable's BTC ran bias, mvp's BTC sma (#168); since 2026-11-29 both run sma, the product owner's decision on #574 (replay to 11-29: sma 6–8 pt better on BTC; under bias the regime-side rule never held a put).
- **Manual rebalance** (`manualrebalance.go`): `RequestRebalance` hands the request to the Run goroutine (`rebalanceCh`), which reads fresh margin and applies `RebalanceBlockReason`
  — the same pure gate `applyMarginPolicy` uses, so the two never drift — then runs `runRebalance`; it skips only "limit unchanged" and `rebalanceRetryAt`.
  - `rebalancePositions(…, dryRun)` reports every decision (`RebalanceReport`/`RebalanceAction`); with `dryRun` it works on copies of the strangles, sends nothing, journals nothing and does not re-arm.
  - Cooldowns: 5 min per real pass (`ManualRebalanceWait`), 30 s per dry run; a refused request does not start the cooldown.
  - Journaled `rebalance_manual`.
- **Manual close:**
  - Each leg's view says whether it is allowed and what follows (`rebuilt` when it is its strangle's last leg: the slot is re-entered).
  - The request runs on the Run goroutine (`manualCh`), re-checks the rule, records the leg like a stop (repair held by `RepairBlockReason`) and closes with `TriggerManualClose`;
    a request the loop has not taken within 25 s is dropped unexecuted.
- **Kill switch:** 2026-10-09: pending entries were dropped unread and 100 filled lots stayed short.
  It also closes the bot's perpetual at market, reduce-only, retried and checked (`flattenPerp`, #657): the ledger's real size at most, in the direction that reduces it, capped by the exchange (`hedge.OwnPerp`, #667).
  Anything beyond it is left alone and journaled once (`perp_left_open`); the ledger follows the exchange down, never up, in this close.
  A live account with the mode off sends no futures order, whatever a mode file's ledger says.
- **Futures hedge experiment** (`futureshedge.go`, `futureshedgeview.go`, #657; the product owner's go on the issue, 2026-11-05):
  - The mode lives in `data/hedge_mode.json` (`hedge.ModeState`: on/off, since, by, the benchmark's ledger); missing or unreadable → OFF.
    It is switched only by `POST /api/hedge` (admins, testnet), on the Run goroutine (`hedgeCh`), journaled `hedge_mode_changed` with the person.
  - While ON, `handleGammaAction` keeps every leg the shed would close (`noteShedHedged`: one `shed_hedged` skip per leg with the ask it would have paid, no shed anchor); `Action` still holds entries and repairs of that side.
  - Every cycle after leg balancing `stepFuturesHedge` reads the perpetual from the exchange (`GetFuturePositions`, kind=future: `GetPositions` stays option-only, so reconcile never adopts it),
    and trades it by −net delta in whole contracts when |options + perpetual| ≥ band = 5 % of the margin balance in coin (`hedge.HedgeOrder`, `config.FixedFuturesHedgeBandPct`):
    the options count in **coin** delta (`TotalCoinDelta` = −qty × (delta − mark): an inverse option's coin delta is its Black–Scholes delta less its mark in coin),
    since the USD delta under-hedged a 1-lot strangle by ≈ 0.025 BTC; the preview's USD scenarios keep the Black–Scholes delta;
    IOC at the bid (sell) or ask (buy) from `public/ticker`, contract size from `public/get_instrument` (none → no order, never guessed), at most 12 orders a rolling hour (the 13th journals `hedge_rate_limited` once).
    Allowed while frozen (it only reduces delta); never during the kill switch.
    Each fill journals `hedge_fill` with the market snapshot.
    A cycle with the margin unknown (band 0) or a leg without greeks (`UnpricedLegs`: it would count as its mark alone) trades nothing, real or paper.
  - **A SOL/XRP bot** (#836, `hedge.Perp{Linear: true}`): the perpetual is the linear `<COIN>_USDC-PERPETUAL` (read from `currency=USDC`, its own rows only), its size and orders in the coin, in whole steps of the larger of its contract size and minimum trade amount (`Perp.Step`);
    the options count in their Black–Scholes delta (`hedgeOptionsDelta` = `TotalNetDelta`: no mark subtraction, the equity is dollars); the band = 5 % of the USDC balance ÷ spot;
    the ledger (`PerpBook.Linear`) books P&L and fees in USDC, the benchmark's `unit` is `USDC`, hedge lines carry `amount_unit` (the coin) and `unit: "USDC"`; BTC/ETH lines and orders are unchanged.
    `GET /api/hedge` and the preview keep their units (`linearView`, `linearPreview`): `perp_size`/`size_unit` the coin,
    `perp_usd`/`contract_usd` at the average price (so the inverse P&L the summary and payoff count is exact),
    the `_coin` figures and the benchmark (`Summary.InCoin`) in coin at the mark; `book_scenarios` use `Perp.BookScenarios`.
    **On at first start:** no mode file on a testnet USDC bot with a futures connection → switched on, the file written (unwritable → OFF), journaled `hedge_mode_changed` by `first start`/`system` once Run starts; a file a person switched off stays off.
  - An order whose outcome is unknown is cancelled by label and journaled `hedge_failed`; the next cycle reads the position before sending anything.
  - **A hedge that cannot trade gives the shed back** (`hedge.Health`, in memory, #664; 2026-11-05 mvp: testnet maintenance, 12 `locked_by_admin` rejections an hour, the book with neither shed nor hedge):
    `hedgeKeepsShed` is false while the hedge is halted, its last order was rejected, or `FixedFuturesHedgeUnfilledCycles` (3) cycles in a row had nothing filled (a hedge due, or the perpetual, its contract or its quote unreadable;
    margin unknown or a leg without greeks neither count nor reset), and `handleGammaAction` then sheds as with the mode off: `hedge_unavailable` once per episode, `hedge_resumed` when it ends.
    Such a shed ends the leg's kept counterfactual (`Ledger.EndKept`) and starts a real one.
  - **A one-sided book is not hedged** (`standDown`, pure `OneSidedBook`; the product owner's option (1) on #813): while every open leg is a call, or every one a put, the hedge stands down —
    the bot's own perpetual closed at market (reduce-only, `closePerp` with `s.ownPerp`, one attempt a cycle), `hedgeKeepsShed` false so the shed acts as with the mode off, the paper hedge flattened the same way —
    journaled `hedge_stood_down` once per episode (and per side), `hedge_back` when both types are held again; `stood_down` in `GET /api/hedge`, the monitor's "paused" line.
    It is not a health episode: `hedge_unavailable` and the trial's stop guard do not count it. A mode switch resets it.
    Study #812 (`docs/studies/one-sided-hedge.md`): 2026-11-05 → 11-16 the calls-only books' long hedge lost ETH −5.18 against +3.88 closed on the calls; replayed, the rule nets more than today's hedge in both recorded falls and three synthetic rallies.
  - A rejection a retry cannot cure (`orders.LastingRejection`: `locked_by_admin`, not enough funds, forbidden) or a ticker `state` other than open **halts** the hedge (`hedge_halted`, once per reason): no order and no ticker read until `FixedFuturesHedgeRecheckMinutes` (10);
    the re-check reads the ticker and, if due, sends one order. An order the exchange takes, or an open ticker with nothing due, clears the halt.
  - **Pricing** (`hedge.Pricing`, the product owner's decision on #664): on testnet the ledger books fills, closes and drift at the index and leaves funding out (its perpetual trades ~3.5 % away), and the real orders still go out to test the path;
    on live the exchange's own prices, funding included, and the guard stops an order priced more than `FixedFuturesHedgeMaxIndexGapPct` (1) % from the index (`hedge_price_away` once per wait; it counts as a cycle without a fill). The experiment itself stays testnet-only (#668 lifts that).
    `GET /api/hedge`'s `benchmark.pricing`/`pricing_note` say which; the preview and `perp_*` fields stay the exchange's.
  - Switching OFF closes the perpetual at market, reduce-only (`closePerp`, `hedge_closed` with its realised coin); if it cannot, the mode stays ON and the request fails.
    The kept legs' holding ends there: the shed acts on them from the next cycle.
  - `HedgePreview` (read-only: a position read, the account summary, one `simulate_portfolio` with the perpetual removed) gives the close's result and fee, delta and IM/MM now → after,
    the options' delta–gamma P&L at −10/−5/+5/+10 % without the hedge, and warnings (a shed on the next cycle, MM over its limit).
  - The benchmark (`hedge.Ledger`, saved in the mode file every 5 min and on every trade or switch): the real perpetual from its fills (drift to the exchange booked at the mark),
    a paper hedge at the index price with a 0.05 % taker fee while OFF, and one counterfactual per shed decision (kept while ON, bought back while OFF) followed at its mark until its DTE roll;
    advantage = hedge P&L + Σ (shed price − later price) × qty — an estimate, labelled so on the monitor.
    `shedNoted` is in memory, so after a restart the persisted ledger says what is already followed (`Ledger.KeptQty` per instrument): a kept leg is never counted twice.
    The band, rate and fee have no `cmd/stress` flag: the backtest has no perpetual, funding or re-hedge fills, so the benchmark studies them live.
- **Futures hedge, breakout method** (`breakout.go` pure `BreakoutHedgeState`, `breakouthedge.go`; the product owner's go, 2026-12-08): `hedge.ModeState.Method` = `breakout` (`POST /api/hedge` `{"enabled": true, "method": "breakout"}`; absent = `delta`).
  - The signal replays `FixedBreakoutHistoryDays` (500) daily candles of the **mainnet** perpetual (`Deps.Candles`, read every 15 min and on a new trading day, `marketdata.TradingDay`: a candle counts as closed only after 08:00 UTC the next day), so a restart rebuilds it with no stored state.
  - Swings: `FixedBreakoutSwingBars` (5) days each side (Pine `ta.pivothigh` ties), BTC's confirmed `FixedBreakoutBTCSwingRightBars` (3) days after (5:3, 2026-12-29); a breakout is a daily close past the newest unbroken line, an upside one confirmed by the next close above the breakout day's high.
  - BTC's rules: the first breakout opens the hedge, an opposite one flips it at the close, and a trade `FixedBreakoutEmergencyPct` (25) % against its entry flips at the stop (the open on a gap), today's candle included; no target, no trailing stop.
  - **Per coin** (`BreakoutParamsFor`, #1040): ETH confirms both breakouts and has no emergency stop.
    Its stop is the opposite swing capped `FixedBreakoutETHStopCapPct` (15) % from the entry, trailed to each new swing in favour (today's candle included).
    It exits at the close of the `FixedBreakoutETHExitSwings` (2)nd new swing in favour, flips on an opposite breakout, and after a stop or an exit holds nothing until the next breakout.
    ETH grid (200 configurations, Binance 1D 2017–2026): CAGR÷DD 1.10 against 0.50 for the flip; picked on the same history, so neither half is out-of-sample.
  - The perpetual is traded to side × `FixedBreakoutHedgeSharePct` (50) % of the margin balance (`BreakoutTargetUSD`, `BreakoutOrder`: one order when outside the 5 % band, a flip in one order) by `tradePerp`, the delta method's order path (rate, halts, price guard, ledger).
  - The GEX shed keeps working (`hedgeKeepsShed` is the delta method's only): the replay of 12 Oct–8 Dec showed always-full strangles −28 % against +3 % with the shed. No stand-down on a one-sided book.
  - Journaled `hedge_signal` when the side, day or event changes, or ETH's stop or swing count moves (and once at start); `GET /api/hedge` gives `method`, `breakout` and `breakout_target_usd`.
  - **Late join** (`BreakoutJoinFor`, `BreakoutJoinHit`; `hedge.ModeState.BreakoutJoin` in the mode file, cleared by every switch): a side taken after the day following its breakout (a start, a switch mid-trade)
    keeps its own stop 25 % (ETH: 15 %, its cap; `JoinStopPct`) against the join's spot: the signal's stop is measured from an entry the bot never got.
    A hit closes the perpetual until the signal changes (`hedge_signal` lines for the join and the hit).
- **Hedge only** (#1059, the product owner's A/B, 2026-12-10: mvp BTC/ETH hedge only against stable's strangles + hedge): `POST /api/hedge` `"options": "off"` after the hedge switch (`SetHedgeOptions`, the Run goroutine).
  - `hedge.ModeState.OptionsOff` (+ `OptionsOffSince`) in the mode file, saved before any order, so a restart keeps it; switching the hedge off clears it; refused with the hedge off or on a live account.
  - The switch runs `flattenOptions` (the kill switch's cancel, settle and market buy-back passes; trigger `hedge_only`) without halting and without touching the perpetual; legs it could not reach keep their exit rules and are named in the reply.
  - While on, `marginState.optionsOff` blocks entries (`options_off` skip), top-ups (`rebalanceBlockReason`) and repairs (`HoldOptionsOff`); exits, the MM cut and the hedge run as usual; `GET /api/hedge` gives `options_off` and `options_off_since`.
    Study 2026-12-09 (late starts every 3rd day 2017–2026): flat at the own stop keeps the signal's mean and cuts ETH's worst 180-day path −98 % → −73 %;
    flipping there, or at the nearer 3/3 swing walls, was worse (BTC 90-day mean 17.7 % → 14.7 %, ETH worst −124 %).
  - For the Overview's charts (#1036) `breakout` also carries `signals` (every change of side in the replay, the chart's markers, each with the `stop` its side started with), `confirm_high` (an upside breakout waiting for its next close) and the view `breakout_read_at`;
    ETH's adds `stop_price`, `swings_in_favour`, `exit_swings` and `stop_cap_pct`.
  - Inverse perpetuals only: a linear (SOL, XRP) bot refuses the method. Study: Python port of the TradingView script, Binance 1D 2017–2026, identical day by day to `BreakoutHedgeState` (both coins' rule sets, 0 mismatches in 3,401 days).
- **Shadow legs** (`shadowlegs.go`, `internal/shadow`, #676; the full-strangle study, #677): records only — no order, no rule, no journal line, no new exchange call beyond a ticker per followed leg; both hedge modes, both bots.
  - Each cycle after repair, every missing leg `heldLegViews` shows as held (the same `repairGate` chain, then repair's own `no_strike` and `premium_floor`) opens one shadow leg: the strike `SelectStrike` picks, the open leg's size, sold at the bid.
    A one-sided entry is covered once it fills, as its strangle then has a missing leg.
  - A leg with a repair working or free to sell is not held, nor one in the rollout window (it would roll at once); a hold with no strike to pick is one `no_leg` line, which `coverage_pct` counts against.
  - It is followed every cycle at its mid, and `EvaluateLeg` ends it: `stop_loss`, `delta_exit` (both exit at the ask, what the real one pays), `dte_roll` (at the mark), never drift or take-profit; an exit's key stays spent until the hold ends, so one held leg is one shadow leg.
  - The hold ending closes it at the mark: `released` while the open leg is held, `strangle_closed` once it is gone.
  - The extra perpetual is a model: it holds the leg's coin delta at zero, re-traded every cycle at spot with the hedge's taker fee; `net_pnl_coin` = P&L + its P&L − its fees (option fees left out).
  - `data/shadow_legs.jsonl`: every line is the leg's whole state (open and close add the market and the book's coin delta; `update` every `shadow.UpdateEvery`, 5 min, or on a change of hold), so a restart restores from the last line.
    The key is `shadow.LegKey` (open leg's instrument + side): strangle and position IDs change at reconcile (`tests/restart_invariance_test.go`).
    A file that cannot be opened logs an error and the bot trades without the record.
- **Startup:** reconcile from the exchange (cancel this currency's orders via `private/cancel_all_by_currency` — a SOL/XRP bot only its own pair's, `cancel_all_by_currency_pair`, #833 — load positions, regroup with `GroupPositions`
  - — an expiry may hold several strangles: calls and puts paired by size, then rank from the money;
  - leftovers one-legged, except that an uneven pair's excess is split onto a lone leg of the other type on the same expiry,
    and two uneven pairs whose excesses offset (one a call too many, the other a put) are split into one more strangle
    (Deribit reports a strike shared by two strangles as one position; without the split, balancing bought it back and repair re-sold it at every restart
    — 2026-10-17 BTC 27NOV calls 2.1 + 0.2 = puts 1.8 + 0.5, #156);
  - every position in exactly one strangle, checked with an ERROR log
  - — and give each strangle a slot with `assignSlots` (`slotassign.go`):
    the slot the journal says opened its legs (`OpenSlotsFromTrades`, handed over by `RestoreStops`; a preference, never a position),
    else the assignment with the lowest **total** `slotScore` — closest pair first swapped ETH's two slots on a tie (2026-10-17, #156)
    — that never puts a strangle the journal does not place there beyond a slot's window (DTE > target + `max_dte_deviation`) nor one expiry in two slots;
  - strangles on one expiry share a slot, and a slot may stay vacant (`VacantSlots`, its reason in the `reconciled` detail;
    2026-10-21 BTC: the empty 25-DTE slot was handed the 50-DTE slot's 36-DTE strangle, both slots on 27NOV, IM 24 % of 20 %, #242);
  - the `reconciled` lines' `detail` gives the pairing and why the slot)
  - → margin policy (rebalance only when the limit rests on confirmed data and nothing is frozen) → entries.
