# internal/evidence

Folder notes for `CLAUDE.md` (the root file's trading rules apply here too).

```bash
go run ./cmd/evidence -env stable -week 2026-W42   # weekly evidence per bot → <clone>/data/evidence/<week>/<bot>.md|.json: live, replay, gap, stress, hold (README "Evidence report")
go run ./cmd/evidence -compare-direction -week 2026-W43   # direction trial scorecard: stable BTC (bias) vs mvp BTC (sma), live and replayed both ways on the same books, % only → <stable>/data/evidence/direction/<week>.md|.json (README "Replay of recorded books"; decision rule in docs/direction-trial.md, #324)
go run ./cmd/evidence -compare-hedge-only -week 2026-W51   # hedge-only A/B (#1061): per coin, mvp hedge only vs stable strangles + hedge, copied from both weekly reports, % only, running total since 2026-W50 → <stable>/data/evidence/hedge-only/<week>.md|.json (docs/hedge-only-trial.md)
go run ./cmd/evidence -env stable -track-record -trend   # the whole P&L history + one row per ISO week from data/evidence/<week>/<bot>.json → data/evidence/track-record/<bot>.md|json (#279); the weeks side by side, % only → data/evidence/trend/<bot>.md|json (#323) (README "Track record and trend")
go run ./cmd/evidence -env stable -track-record -trend -pack   # refresh both, then one document joining them and the latest weekly report's scoreboard, replay vs live and hedge trial → data/evidence/pack/<bot>.md|json, internal until counsel approves (#700, README "Evidence pack")
go run ./cmd/idlemargin -journal data/btc/orders.log -history data/btc/pnl_history.jsonl -days 7   # why approved margin went unused: per slot (occupied, skip reason, frozen, not measured) and book state (README "Idle-margin attribution")
go run ./cmd/resends -journal data/eth/orders.log -days 7   # sells re-sent -min (5) times or more after their fill timeout, per ISO week: filled or not, minutes to fill (#1002, README "Re-sent sells"; measures only)
go run ./cmd/deployeffect -journal ~/dev/go/optionsBot-env/mvp/data/btc/orders.log -config config_btc.mvp.yaml -deploys ~/dev/go/optionsBot-env/history/deploys.tsv -days 3   # what each startup sent in its first 30 min, by trigger: neutral | expected | restart-made, counts and lots only (#219, docs/operations.md "Soak check: deploy effect")
```

- **`internal/evidence`** + `cmd/evidence` — the weekly evidence report (#176):
  - pure `Build(Inputs)` over the journal's trades (`Trade.Fees` = a close's fees), the P&L history (`perf`, `history.Utilisation`), `replay.Run` on the week's recorded books from the journal's book at the week start, the gap to `replay.ActualPnL`,
    - that book is `replay.BookAt`: netted per instrument, since a leg that moves slots is closed under its new slot, and without legs past their expiry (2026-12 stable BTC: a 0.9 ghost put made the December gap −0.17 BTC instead of +0.09);
    `cmd/stress`'s standard shocks run as a subprocess on `data/stress/<bot>/` (`StressArgs` from the config; its `RESULT` line parsed by `ParseStressResult` — a change of that line's fields needs it too) and hold-the-coin;
  - every section names its source and missing days are listed, never filled;
  - the futures hedge (`futures.go`, #1045, `Report.Futures`): the perpetual rebuilt from the journal's `PerpFills` with `orders.PerpFlows` (the walk `/api/income` uses, never a second one), marked at each history point's spot (`PointsWithHedge`, in memory);
    - `Live.Perf` (so hold, scoreboard, ROM, bridge, track record, trend and pack) is options + hedge when `counted`, `Live.OptionsPerf` the options alone; the rows: options, futures hedge (realised, fees, funding, unrealised), together;
    - `none` (no fill) leaves every figure as before; `not rebuilt` (journal not read, a fill without a price, a USDC bot, an open perpetual without a spot) says why and the headline is options only, never 0;
    - the fills' open size must equal the mode file's `Ledger.Real.SizeUSD` within `PerpFlatUSD` (`PerpLedgerGap`; `adoptPerpDrift` books changes no fill line records), else `not rebuilt`; `Load`/`LoadTrack` read both again once on a gap (`recheckPerp`);
    - the pricing note is by account (`FuturesPricing`: testnet names its ~3.5 % perpetual-to-index gap, also a reconciliation cause; live the exchange's fills);
    - the reconciliation books the perpetual (`Recon.Hedge`); `live` → % only; `WeekRow.FuturesHedge` is `not measured` for a report written before it, listed under the track/trend table (`Counts.HedgeBefore`).
  - the E1 reliability section (`reliability.go`, #361) adds `history.Utilisation` against the 60 % target, `idlemargin.Attribute`'s idle time by cause and `deployeffect.Analyze`'s startups (journal + `<envs>/history/deploys.tsv`), counts/hours/lots only;
  - the recorded-history coverage section (`coverage.go`, #362) runs `internal/coverage` over the week per dataset (`Inputs.Recorded`, read by `Load`; absent folder → `not recorded`),
    labels the replay and gap `partial` under `ReplayFullCoveragePct` (90) of market hours and lists gaps over `LongGapHours` (3) in `coverage.long_gaps`, which `evidence.sh` posts and notifies;
    the daily recording check (`daily.go`, #716: pure `BuildDailyRecording`, `CheckYesterday`, `cmd/datacoverage -yesterday`) applies the same two constants to yesterday's market recordings, pinned by `tests/evidence_daily_test.go`;
  - the "replay vs live" section (`replayvslive.go`, #488, `Report.RVL`) puts the Replay and Gap figures side by side (result in coin, USD and % of equity, fees, filled legs, worst day; gap in coin and % of the live result), no second replay;
    - not comparable — missing hours listed, no gap — under 90 % market coverage, a market gap over 3 h, coverage not measured or no replay;
    - causes only from the journal (frozen slot-hours, startup rebalance orders, closes with an `Actor`);
    - `Inputs.Account` (`DeribitAccount(root)`, set by `cmd/evidence`) = `live` drops every amount from its Markdown and JSON (% only).
  - the gap split (`gapsplit.go`, #802, `Report.Split`): pure `buildGapSplit` over the journal's fills and the replay's own (`replay.Result.Fills`, `StartBook`, `EndBook`), no second replay;
    - fill price (matched within `FillMatchWindow`, 1 h), fees, trades one side made (to the window's last recorded mid, with the journal's reason), marks, unexplained = the gap minus them — all in the Gap's sign, summing to `Gap.Gap`;
    - a consistent journal leaves 0 unexplained (`tests/evidence_gapsplit_test.go`); explained = within `GapExplainedPct` (20, an assumption) of the gap; the exchange's marks are a line outside the sum;
    - every part carries a `Sample` of its legs; partial as the Gap; `live` → % only, the pack (`packGapSplit`) and `evidence_week.py` `split_line` → the share of the gap only.
  - the gap over time (`gaptrend.go`, #820, `Report.GapTrend`): pure `ScoreGap` over the last `GapTrendWeeks` (12, = `ScoreboardWeeks`) weekly reports up to the report's week (`Inputs.Earlier` + this week's own), each one's `RVL` and `Split` as written, no second replay;
    - a week is `comparable`, `partial` (`Gap.Partial`), `not comparable` (`RVL.Note`) or `no gap` (the reason; a report before #488 says so) — only comparable weeks count;
    - summary: median / worst |gap| (pp of equity), range, weeks replay above / below / equal, the largest named cause and `unexplained` as % of the summed gap (parts' pp summed over the weeks with a split);
    - verdict (`GapVerdict.Line`, computed once): `ThinNote` "(N weeks)" under `SampleMinWeeks` comparable weeks, `stable` when one sign and range ≤ `GapStableRangePP` (1 pp, an assumption, docs/agents/evidence.md "Gap over time"), else `drifting`;
    - live (the env or any report's `RVL.Account`) → no coin, the split's shares only; the pack's "Gap over time" rows (`packGapTrend`) and `evidence_week.py` `trend_line` post the line, never recomputing it.
  - the account reconciliation (`reconcile.go`, #566, `Report.Recon`): pure `BuildReconciliation` — the margin balance at the first and last history point in the week carrying one, the journal's closes in between (net of fees; USD balance → each close's `PnLUSD`, else the history's spot);
    - gap = change − booked − transfers, in the unit and % of the starting balance, flagged over `ReconcileTolerancePct` (1) with `ReconcileCauses` (pinned by `tests/evidence_reconcile_test.go`);
    - transfers (#1096, `tests/evidence_transfers_test.go`): `data/transfers.jsonl`, written by the bot's `account.TransferLog` on each read (`WriteTransferFile`, merged by id), read by `LoadTransfers`;
      netted → `transfers netted: N` and their % (the deposit cause dropped); no file, unreadable, read before the week's last point or another unit → `transfers not known`, the cause kept, never 0;
      a USD balance values a coin transfer at its spot, USDC is USDC; `WeekRow.ReconGapPct`/`ReconTransfers`, the pack's "Account reconciliation" section; a report before it is `not measured`;
    - under two balance points → "not enough history", no gap; days without one listed; `live` → % only; `evidence_week.py` `recon_cell` posts the % on E2.
  - the attribution section (`attribution.go`, #581, `Report.Attr`): pure `buildAttribution` over the week's closes — premium of the legs closed, buy-back cost by exit reason, fees;
    - the buy-back is fill price × quantity, not `api.CloseParts`' remainder, so a close that does not add up shows;
    - the rows sum to `Live.Realised`, any difference a row `unexplained`, flagged over `AttributionTolerancePct` (1) of the starting equity;
    - the week's opens (premium, `Trade.OpenFee`) stand outside the sum;
    - `live` → % only; equity unknown → % `unknown`; `stop_share_pct` (stop-losses' share of the buy-back cost) is the one `WeekRow` figure.
  - the twelve-week scoreboard (`scoreboard.go`, #537, `Report.Score`): PRD §6's kill test as of the report's week, pure `ScoreWeeks` over the last `ScoreboardWeeks` (12) weekly reports with both returns known
    (`Inputs.Earlier`, read by `Load` with `ReadWeekly` from `Paths.Root`; this week's own `Hold`; a report of the same or a later week is ignored);
    - `SharpeRatio` = mean ÷ sample sd, nil under 2 values or an sd ≤ 1e-9; status `meets` / `fails` / `not enough weeks` / `no spread`, ISO weeks missing from the first counted week on;
    - ratios, counts and weeks only (no amount, live or not); a -from/-to report says why it has none;
    - `scripts/product/go_no_go.py` row 3 is the same calculation, pinned by `tests/testdata/scoreboard/cases.json` (a change of the measure changes both);
    - a hedge-only week (#1061) is not counted, listed in `excluded_weeks` with the reason (from the first counted week on), never in `missing_weeks`; row 3 names it in its note.
  - the futures hedge trial (`hedgetrial.go`, #678, `Report.Hedge`): pure `BuildHedgeTrial` as of `HedgeInputs.Now` over `data/hedge_mode.json` (`LoadHedge`), through `hedge.PricingIndex.Summarise`, never recomputed;
    - cumulative since the ledger began, as read, not over the week; marked at the P&L history's last spot (`spotAt`), funding left out as the ledger's testnet pricing does;
    - never switched on (`ModeState.Since` zero, even with a paper ledger) → `not started`; under `HedgeTrialMinDays` (7) → `not enough days`, the days missing, no figure; no spot → no figure;
    - `worst_day` = the UTC day of shed decisions with the lowest Σ `Counterfactual.Value`: the ledger keeps no daily series;
    - `live` → days and counts only; the days stand next to every figure, a negative advantage as bold as a positive one;
    - the verdict (`hedgeverdict.go`, #780, `HedgeTrial.Verdict`): pure `hedgeVerdict` applies `docs/hedge-trial.md` to the section's figures plus the journal's `hedge_unavailable`/`hedge_rate_limited` lines since the ledger began (`ReadHedgeEvents`, read by `Load`);
      under 7 days `needs more days` with the days missing, none when not started, not read, without a spot or live; a proposal needs `HedgeProposeMinDays` (= `SampleMinDays`); it changes nothing.
    - `HedgeTrial.Method` names the method (#1045); under `breakout` the shed keeps working: the real perpetual's result, fees, trades and days, no advantage, paper, legs or worst day, no verdict (`HedgeBreakoutNoVerdict`);
      the sample table's cell is `HedgeBreakoutNoComparison`, the pack adds the method and why-no-verdict rows;
      `MethodsMixed` (`HedgeEvents.MethodSwitches`/`BreakoutSignals`, `orders.MethodSwitchDetailPrefix`): another method ran since the ledger began → no verdict (`HedgeMixedNoVerdict`).
  - the direction trial's verdict (`directionverdict.go`, #788, `DirectionReport.Verdict`): pure `BuildDirectionVerdict` applies `docs/direction-trial.md` to the weekly scorecards from 2026-W43
    (`WithDirectionVerdict` reads the earlier weeks' JSON, `ReadDirectionWeeks`; `cmd/evidence -compare-direction` sets it);
    - a week missing over 2 book days is excluded, one without both replays counts toward neither d nor noise; kill rule first (either half), then the span of 6, sma better (d, then the tail guard alone), no difference (|d| ≤ noise), bias better;
    - the kill rule's halves: `replay streak` (3 counted weeks in a row under −noise) and `live drawdown` (#850, `DirectionLiveHalf`): stable BTC's live max drawdown over `DirectionLiveDDRatio` (2) × mvp BTC's in any week, compared by size;
    - the live figures are `Live.Perf.MaxDrawdownPct` of each clone's weekly report (`ReadDirectionWeeks` → `DirectionWeekCard.Live`, `LiveMaxDrawdownPct`), % only, never recomputed;
    - a week without both, or with mvp's at 0, is `not checked` with its reason; `NotChecked` names those weeks and is empty when every week had both; the half carries a `Sample` (#772);
    - the span check flags a sign of bias − sma changing on half the steps or more; `evidence_week.py` posts `verdict.line` and files the early-stop ticket from `verdict.live_drawdown`, never recomputing either.
  - the trial's end (#1026): `DirectionTrialLastWeek` (2026-W48) and `DirectionTrialDecision`, equal to `evidence_week.py`'s `TRIAL_LAST_WEEK`/`TRIAL_DECISION` (`tests/evidence_settings_test.go`);
    a scorecard after it says it was decided; a live row's source is the `gex_direction` the journal's `config_loaded` lines say ran that week (`DirectionEnv.Ran`, `SettingValueIn`), never today's config.
  - settings changes (`settings.go`, #1026, `Report.Settings`): pure `BuildSettingsWeek` over the journal's `config_loaded` lines (`ReadConfigRecords`, `LoadSettings`) — `changed` (day, keys with `SettingTitle` from the catalogue, version), `no change`, `not recorded`;
    - a first record or an unchanged restart is no change; no line at or before the week's end (or a journal not read) is `not recorded`; keys only, never a value;
    - the track record and the trend (`WithSettings`, `WithTrendSettings`) read the journal themselves, so every week has a status; `Counts.SettingsKnown`/`SettingsChangedWeeks`, the `Settings` column and `SettingsCaveat` under the table; the pack's "Settings changes" section copies them.
  - hedge only (`hedgeonly.go`, #1061, `Report.HedgeOnly`): pure `HedgeOnlyIntervals`/`BuildHedgeOnlyWeek` over the journal's `hedge_mode_changed` lines (`LoadHedgeOnly`, `HedgeOnlySwitchOf`):
    - `options_off` (`orders.HedgeRecord.OptionsOff`, set by the strategy since #1061), else an older line's detail; the hedge switched off ends it; a stretch before the week carries in;
    - `whole week` | `part (N h)` | `no` | `not recorded` (journal not read, never `no`); a report before it is `not measured` (`Text`);
    - any hedge-only time (`Any`): `Gap` blanked with its `Note`, RVL `not comparable` (`HedgeOnlyNotComparable`), no split, the gap trend's week not counted, the scoreboard's week in `ExcludedWeeks` (`WeekReturns.Excluded`), live untouched;
    - the track record and trend copy each report's status (`WeekRow.HedgeOnly`, `Counts.HedgeOnlyWeeks`); `Live.FeesPct` and `Live.WorstDay` feed the A/B.
  - the hedge-only A/B (`hedgeonly_ab.go`): pure `BuildHedgeOnlyAB` copies both clones' weekly reports per coin, % only, no verdict;
    a week counts only with mvp `whole week`, stable `no`, both `Hedge.Mode` `hedge` with the same `Hedge.Method`, neither `Futures` `not rebuilt`, and both USD returns known, else its reason naming the clone;
    `HedgeOnlyABFirstWeek` (2026-W50), under `HedgeOnlyABMinWeeks` (12) `ThinNote`; fees are `Live.FeesPct` (booked at close + the hedge's), labelled so.
  - a linear bot (SOL, XRP, #1004, `unit.go`): amounts in `AmountUnit` = `perf.Summary.Unit` (USDC), else the settlement currency — `Report.Unit`, `TrackRecord.Unit`, `Pack.Unit` (`omitempty`: empty = the bot's coin, so BTC/ETH output is unchanged);
    the Markdown names the amounts with it and the coin only for the hold benchmark; a USDC amount's USD = the amount (`attrRate`, the replay vs live rate), never × spot;
    `RunStress` leaves it `LinearStressNote` (not validated for the coin), equity = account.json's USDC asset; `evidence_week.py` labels its comment row with the JSON's `unit`.
  Reads files only; writes under the clone's `data/evidence/`.
  Pure `BuildTrackRecord` (`track.go`, #279:
  - `perf.Summarize`/`ReturnOnMargin`/`Utilisation` from the history's first to last point, equity = the earliest weekly report carrying one,
    one `WeekRow` per ISO week read from `data/evidence/<week>/<bot>.json` — no report → `not reported`, never recomputed;
  - a section an older report lacks (empty `Source`/`Label`) → `not measured`; counts)
  - and `BuildTrend` (#323: the same rows first → last report, amounts dropped, % only);
  - `ReadWeekly` reads only ISO-week folders.
  A new weekly figure worth following needs a `WeekRow` field and its column in `track_markdown.go`.
- The evidence pack (`pack.go`, `pack_markdown.go`, #700): pure `BuildPack(PackInputs)` copies figures from the track record, the trend (the weeks only, when the track record has none) and the latest weekly report, recomputing none;
  - a missing file or section (empty `Label`) reads `not reported`; `LoadPack` lists a file that does not parse;
  - every `PackFigure` carries its source (clone-relative), window and caveat, and every section the replay-vs-live label; risks are rows of the same table, and nothing in a table is bold;
  - live when the clone, the track record or the report says so (`packAccount`) → no coin row, and the caveat says live: the ticket's "testnet" would be false there;
  - `evidence.sh` runs `-track-record -trend -pack` after each weekly report.
- Sample size (`sample.go`, #772): every `PackFigure` with a number carries a `Sample` (days, whole weeks, events where the figure depends on them), and the weekly report's headline figures are `Report.Samples` (its "Sample size" table);
  - `Thin` under `SampleMinDays` (84), `SampleMinWeeks` (12, = `ScoreboardWeeks`) or `SampleMinEvents` (10) → "too few to conclude (N days)" beside the number, which stays;
  - events = `TailReasons` closes (stop-loss, delta exit, shed; `WeekRow.TailEvents`, summed in `Counts.TailEvents`), the hedge trial's real and paper trades and shed legs;
  - the floors are assumptions to revisit in 2027-W02 (`docs/agents/evidence.md` "Sample size"); a new pack figure gets its sample from its `packRows`, a new weekly headline figure needs its row in `buildSamples`.
