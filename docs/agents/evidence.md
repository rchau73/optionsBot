# Weekly evidence report

Part of [Agentic development](../../AGENTIC.md).

The bots' track record builds itself too (#244, epic E2).
On the first tick of each Monday (UTC), [`evidence.sh`](../../scripts/agents/evidence.sh) runs the [evidence report](../../README.md#evidence-report) for the last complete ISO week on **stable** and on **mvp**, for every bot that environment runs.
It makes no Claude call and places no order.

**Which bots** (#1004): `env_bots <env>` (`scripts/env_lib.sh`, from `scripts/env_registry.py`, the list `env_check` matches accounts with) — `btc eth`, plus `sol xrp` with `BOT_LINEAR=1` in the clone's `deploy.env`.
An environment without `BOT_LINEAR` processes BTC and ETH only and reports nothing missing for SOL or XRP; `EVIDENCE_BOTS` still overrides the list for every environment.
**A SOL or XRP bot's amounts are USDC** (its P&L history's `pnl_unit`, `perf.Summary.Unit`): the report, the track record, the pack and the E2 comment label them USDC, never SOL or XRP (the JSON's `unit` field; absent for BTC and ETH, whose output is unchanged).
Holding the coin stays the benchmark; its USD figures take a USDC amount as dollars, never × the coin's spot.
What cannot be computed for it says why, never a zero: the **stress** section reads `Not run` (`evidence.LinearStressNote`: cmd/stress's shocks are validated for the inverse BTC and ETH options only), and `stress_inputs.sh` captures only its book and account (the starting USDC balance) — Deribit has no DVOL for it;
the **replay** and the gap read `Not run: no recorded book in the week (<path>)` while no environment records its books.
A bot's first week names the days it covers ("N of 7 days" in the Live section, the missing days listed); the sample-size floors apply as to any bot.

1. For each environment and bot, `scripts/stress_inputs.sh <bot>` captures the week-end book into that clone's `data/stress/<bot>/`, through that environment's monitor with its read-only `MONITOR_API_TOKEN`.
2. `go run ./cmd/evidence -env <env> -root <clone> -bot <bot> -week <week>` writes `data/evidence/<week>/<bot>.md` and `.json` in the clone.
   mvp records no books, so it gets `-books-root` = stable's clone.
   Each report carries the **twelve-week scoreboard** (#537, `scoreboard` in the JSON, a section in the Markdown): PRD §6's kill test as of that week
   — the engine's weekly Sharpe ratio against holding the coin's over the last 12 weekly reports with both returns known, read from the clone's earlier reports and this week's
   — with the weeks counted, the weeks still needed, both ratios, the status (`meets`, `fails`, `not enough weeks`, `no spread`) and the ISO weeks missing since the first counted week.
   Ratios, counts and weeks only, labelled "past performance, net of fees" and "a measured window, not a promise of returns"; the calculation is `docs/product/go-no-go.md` §3's.
   Right after, `go run ./cmd/evidence -env <env> -root <clone> -bot <bot> -track-record -trend -pack` refreshes the track record and the trend and writes the **evidence pack** to `data/evidence/pack/<bot>.md|json` (#700, [README](../../README.md#evidence-pack)): internal, kept in the clone, not posted; a failure is listed like any other step.
3. [`evidence_week.py`](../../scripts/agents/evidence_week.py) builds one comment from the `.json` reports, posted on the E2 epic: a row per env × bot with net P&L (% of equity), the account reconciliation's gap (#566: the margin balance's change − booked P&L − transfers, % of the starting balance only, `⚠` over the 1 % tolerance, or why not known), excess return vs holding the coin, worst 7 days, replay gap, the worst stress shock,
   E1 reliability (#361: mean IM ÷ limit against the 60 % target and whether it was met, the largest cause of idle slot time, startups and how many were restart-made — with their lots on testnet only — or `not measured` and why)
   and the missing days with the market books' share of the week's hours (`(replay partial)` under 90 %, #362),
   then one **gap split** line per env × bot (#802, see "Gap split" below),
   then one line per env × bot × dataset with a **recorder gap** over 3 h
   (the dataset, how many such gaps, the longest with its start — times and hours only, so for live accounts too;
   `evidence_week.py gaps` prints the same lines and `evidence.sh` sends the first as a notify, so the recorder can be fixed before the next week),
   then every failed step.
   The script posts on E2 only; the E1 figures ride in that comment.
   **Live accounts:** an environment whose `.env` has `DERIBIT_ENV=live` gets percentages and the report's path only — no coin or USD amount, no failure detail (the rule of `sme_review.sh`).

**Settings changes** (#1026): every start journals a `config_loaded` line with the setting keys changed since the previous one (#256).
Each weekly report has a "Settings" section (`settings` in the JSON): for every start in the week that changed a setting, the day, the keys with their catalogue titles (`config.Tunables`; a fixed value shows its key alone) and the version.
A first record and a restart with the same settings are no change; a week with no `config_loaded` line at or before its end reads `not recorded`, never `no change` (a journal not read says so too).
Keys only, never a value, so a live account shows it whole.
The comment carries one **Settings** line per env × bot (`evidence_week.py settings_line`; a report written before #1026 says so).
The track record, the trend and the evidence pack read the journal's lines themselves, so every week of the span has its status, reported or not: a `Settings` column ("settings changed: N (days, keys)", `no change` or `not recorded`),
and under the table the weeks it changed, how many weeks have their status known and the caveat that figures across a change are not one strategy's record (`evidence.SettingsCaveat`); the pack's "Settings changes" section copies the same rows.

**Hedge only** (#1061, [`docs/hedge-only-trial.md`](../hedge-only-trial.md)): a bot switched to hedge only (#1059) runs the futures hedge and sells no options.
Each weekly report says, near its headline, `hedge only: whole week`, `part (N h)`, `no` or `not recorded` (`hedge_only` in the JSON), from the journal's `hedge_mode_changed` lines: their `options_off` field, else the detail of a line written before it; switching the hedge off ends hedge only too, and a stretch switched on before the week carries into it.
A journal not read is `not recorded`, never `no`.
A week with any hedge-only time is `not comparable` in replay vs live, with that reason, shows no gap and no gap split, and the gap over time does not count it; the twelve-week scoreboard does not count it either and lists it with the reason (`excluded_weeks`, as `go_no_go.py` row 3, pinned by `tests/testdata/scoreboard/cases.json`).
Live results are shown in full, losses included; the track record and the trend carry a `Hedge only` column (`not measured` for a report written before it) and name the hedge-only weeks under the table.
Each report also gives the week's fees and worst day as % of the starting equity (`live.fees_pct`, `live.worst_day`).
After the weekly reports, `go run ./cmd/evidence -compare-hedge-only -bot btc,eth -week <week>` writes the **A/B** to `<stable>/data/evidence/hedge-only/<week>.md|json`: per coin, mvp's hedge only against stable's strangles + hedge, copied from both weekly reports (USD and coin return net of fees, hold, max drawdown, worst day, fees, hedge method, hours hedge only), percentages only;
a week where mvp was not hedge only all week, stable was hedge only at all, a clone's futures hedge was off (the mode as its report read it) or not rebuilt, the methods differ, a USD return is unknown or a report is missing is shown with the reason and left out of the running total; under 12 counted weeks it reads "too few to conclude (N weeks)". No verdict: the brief's thresholds are assumptions.
A failure is listed like any other step; the E2 comment does not carry the A/B yet.

**Direction trial — decided** (#1026): the trial was decided on 2026-11-29 (#574, `sma` on both environments).
Its last week is **2026-W48** (`evidence_week.py TRIAL_LAST_WEEK`, `evidence.DirectionTrialLastWeek`, pinned equal by `tests/evidence_settings_test.go`).
For a later week the job runs no scorecard, posts no block and files no ticket (`evidence_week.py trial-open`); the comment carries the one line "Direction trial: decided 2026-11-29 (#574)".
Rebuilding a week up to 2026-W48 works as below, and `cmd/evidence -compare-direction` still runs by hand.
Its live rows are named by the `gex_direction` each bot's journal says it ran that week (`evidence.SettingValueIn`: `bias`, `bias → sma` across a change, or `not recorded`), never by today's config — a row that is not one source has no live − replay gap.
Tickets #940 and #941, filed after the decision, are closed by a person, not by an agent.

**Direction trial** (#440, [`docs/direction-trial.md`](../direction-trial.md)), up to 2026-W48: after the per-bot reports, `go run ./cmd/evidence -compare-direction -bot btc -week <week>` writes the bias-vs-sma scorecard to `<stable>/data/evidence/direction/<week>.md|json` — for last week and every week since 2026-W43 still without one (the back-fill, `evidence_week.py direction-weeks`).
The comment gets a "Direction trial" block: each source's replay net %, max drawdown and sheds, the live sheds, live − replay, and the brief's counters (weeks counted toward 6, weeks excluded for more than 2 days of missing books, mean bias − sma, the noise, the early-stop streak, the first GEX shed, the review).
Percentages and counts only.
The first week with a GEX shed (a replay or live row with sheds > 0) is named on the comment's first line, and three decision tickets go to **Triage** labelled `agent:needs-human`,
each kind once ever (deduplicated by its title's start against every issue, open or closed; none when the issue list cannot be read):
`[E2] Direction trial: first GEX shed in <week>, review bias vs sma`,
`… early stop in <week>, decide bias vs sma` (bias's replay net under sma's by more than the noise for 3 counted weeks in a row) and `… review due in <week>, decide bias vs sma` (6 counted weeks, or the report made on or after 2026-12-07).
A ticket only asks: a change of `gex_direction` is a person's config PR.
The kill rule's live drawdown (stable BTC's live max drawdown over 2× mvp BTC's in any week, #850) is in the scorecard's verdict (`verdict.live_drawdown`), copied from both clones' weekly reports.
When it fires, the early-stop ticket is filed too, naming the weeks; `evidence_week.py` reads the field and never recomputes it.
The scorecard's `## Verdict` block (#788, `verdict` in its JSON) applies the brief's rule to every trial week up to its own: `needs more weeks` (with the weeks missing), `no difference`, `bias better`, `sma better` or `kill rule hit` (the half that fired, `replay streak` and/or `live drawdown`, and its weeks named).
A week lacking either bot's live max drawdown, or with mvp's at 0, is `not checked` for the live half with its reason, and `not_checked` names it; the figures are percentages only, so a live account shows no amount.
It lists d, the noise, the tail, every week and why it counted or not, and the thresholds named as assumptions; "span too short: extend by 4 weeks" when the sign of bias − sma flips with no trend.
The comment's block and each decision ticket carry its one line (`verdict.line`), never recomputed; a scorecard written before #788 says so.

**Futures-hedge trial** (#780, [`docs/hedge-trial.md`](../hedge-trial.md)): each weekly report's hedge section ends with one verdict line — `needs more days` (with the days missing), `keep running`, `stop` or `propose as a core-policy change` — and the figures it used (advantage, fees, worst day, `hedge_unavailable` and `hedge_rate_limited` lines of the journal since the ledger began, days).
None when the trial has not started, without a spot, or on a live account.
The verdict only proposes: it changes no hedge mode, setting or config, and the E2 comment does not carry it yet.

A failed step (stress inputs, a report, a scorecard) is listed in the comment and the rest goes on.
`data/agents/evidence/<week>.done` marks the week done once the comment is posted; a week whose comment could not be posted is tried once more on a later tick and then marked done whatever happened.
Logs of each step: `data/agents/evidence/<week>/`.
Tests: `test_evidence.py` (the comment, and `evidence.sh` end to end on throwaway clones with stub `go`/`gh`/`curl`).

## Sample size

Every figure of the evidence pack, and the weekly report's headline figures (its "Sample size" table, `samples` in the JSON), carry how much data stands behind them (#772, `internal/evidence/sample.go`).
A `Sample` is the days of data, the whole weeks and, where the figure depends on them, the events: leg closes by a stop-loss, a delta exit or a GEX shed, or for the hedge trial its hedge orders (real and paper) and shed legs.
A figure is **thin** below any floor and then reads "too few to conclude (N days)" beside its number, which stays visible.

The floors are **assumptions**, chosen from rules already in the repo while the history is a few weeks long, to be revisited after 8 more weeks of history (from 2026-11-13, so in 2027-W02):

| Floor | Value | Why |
|---|---|---|
| `SampleMinWeeks` | 12 weeks | PRD §6's kill test reads 12 weekly reports (`ScoreboardWeeks`): under them, the go/no-go itself says "not enough weeks" |
| `SampleMinDays` | 84 days | the same 12 weeks in days, for figures over a span of history |
| `SampleMinEvents` | 10 events | a short strangle's result is made by its few bad days; under ten stops, delta exits and sheds nothing says how the next ones go |

Holding the coin and the scoreboard's ratios depend on days or weeks only; the net return, drawdown, worst 7 days, excess over holding and the replay-vs-live gap also on the tail events; the hedge trial on its days and orders.
One week's report is always thin: a week is one sample, not a result.
`tests/evidence_sample_test.go` fails on a pack figure with a number and no sample, and on a weekly headline figure missing from the table, naming it.

## Transfers in the reconciliation

The account reconciliation (#566) compares the margin balance's change with the P&L the journal booked; a deposit or withdrawal moves the balance without being the bot's (#1096).
The bot's transfer log (`account.TransferLog`, the reader behind `/api/balance`, every 10 minutes) copies each successful read to `data/<bot>/data/transfers.jsonl`: a header line (read time, currency, the earliest time covered) and one dated line per transfer (id, UTC time, signed amount), merged by id.
The evidence reads that file only, never the exchange.
- Gap = balance change − booked P&L − the transfers between the week's first and last balance points; the section lists their count and their size as % of the starting balance (an amount only on a testnet account).
- A week with its transfers netted no longer lists "a deposit or withdrawal" among the causes of a flagged gap.
- No file, an unreadable one, one last read before the week's last balance point, or a currency the balance cannot take → "transfers not known": the gap stays as before, the cause stays listed, and nothing reads 0.
- A USDC bot (SOL, XRP) nets in USDC; a coin moved into a USD balance (cross collateral) is valued at the P&L history's spot at its time.
- The comment's reconciliation cell, the track record and trend's "Reconciliation gap %" column and the pack's "Account reconciliation" section add "transfers netted: N" or "transfers not known"; a report written before #1096 reads `not measured`, never recomputed.

## Gap split

Each weekly report cuts the Gap section's replay − live into its causes (#802, `internal/evidence/gapsplit.go`, `gap_split` in the JSON, [README](../../README.md#evidence-report)): fill price, fees, trades one side made, marks and unexplained.
Each part is in coin, pp of the starting equity and % of the gap, with the legs behind it as its `Sample` (events named `legs`).
The comment's line per env × bot gives each part's pp and share of the gap (a live account: the share only), whether the gap is explained, the one-sided legs counted and `partial` when the books are.

**The bar (an assumption a person confirms):** a week's gap is **explained** when its unexplained line is within `GapExplainedPct` (20 %) of the gap.
The metric to follow is the share of weekly reports that meet it.
A one-sided leg is a leg one side filled and the other did not within `FillMatchWindow` (1 h, one recorded-book interval); a wider window would match more legs and move their difference from "trades one side made" to "fill price".
A journal close without its fill price, the perpetual hedge's P&L and an expiry the two sides book differently land in the unexplained line, never in a named part.

## Gap over time

Each weekly report follows the replay − live gap over its last 12 weekly reports, this week's included (#820, `internal/evidence/gaptrend.go`, `gap_trend` in the JSON, [README](../../README.md#evidence-report)), so one good week is not read as proof that replay stands in for live.
It reads each report's `replay_vs_live` and `gap_split` as written and replays nothing; a partial or not-comparable week and a week without a gap are listed with their reason and left out of the statistics.
The E2 comment posts the report's verdict line as written (`evidence_week.py` `trend_line`), never recomputing it; the pack copies it with the statistics behind it.

| Verdict | When |
|---|---|
| too few to conclude (N weeks) | under `SampleMinWeeks` (12) comparable weeks; the figures stay visible |
| stable | the comparable weeks' gaps keep one sign and range (largest − smallest) within `GapStableRangePP` (1 pp of each week's starting equity) |
| drifting | otherwise: the sign changed, or the range is over the bar |

**The bar is an assumption** about the size of a typical week's live result: a gap that moves by more than 1 pp of equity from week to week cannot stand in for live.
Verify it in 2027-W02, with the sample floors: put the range next to the spread of the weekly live results over the same 12 weeks (the trend's net %), and lower or raise the constant in a PR that says why.
The causes' shares sum each part's pp of equity over the comparable weeks that carry a split, against their summed gap, so a week's share weighs by its size.

## Daily recording check

A short recorded day is told the next morning, not in the weekly report (#716).
On the first tick of each UTC day, [`recording_check.sh`](../../scripts/agents/recording_check.sh) checks **yesterday** for every environment that records the market (its `deploy.env` without `BOT_RECORD_MARKET=0`: stable) and bot it runs (`env_bots`: `btc eth`, plus `sol xrp` with `BOT_LINEAR=1`, #1004; `RECORDING_BOTS` overrides it) whose folder exists.
It makes no Claude call and no Deribit call, and writes nothing in a clone.

1. `go run ./cmd/datacoverage -dir <clone>/data/<bot> -yesterday -json` (`evidence.CheckYesterday`, the reader of `cmd/datacoverage` and of the weekly coverage section) gives, per market recording (the books and the minute GEX; not the P&L history), the covered hours of the previous UTC day out of its 24 market hours, the share, the longest gap and each gap over `LongGapHours` (3 h).
   A dataset is short under `ReplayFullCoveragePct` (90 %), the floor under which the weekly report labels the replay partial, or with a gap over 3 h.
   A folder without the day's file is 0 %; a folder that does not exist is `not recorded` (the bot never records it) and never short; a damaged stretch of a day file is a gap (#661).
2. Every dataset at the floor → one log line, nothing sent, nothing posted.
3. Otherwise [`recording_day.py`](../../scripts/agents/recording_day.py) builds one notification — the bot, the dataset, the day, the covered share and the longest gap with its start, `+n more` — and one comment on the E2 epic (`🤖 **Recording check**`, marker `<!-- agent:recording day=<day> -->`) with every short dataset, its gaps over 3 h and a table of every recorded dataset.
   Hours and percentages only, so the text is the same for a live bot.
   A check that could not run is named the same way.

`data/agents/recording/<day>.done` marks the day done once the comment is posted (or there is no open E2 epic); a comment that could not be posted is retried on a later tick, the notification is sent once (`<day>/notified`).
Run ledger: agent `recording`, outcome `complete`, `short` or `posted`.
Files: `data/agents/recording/<day>/` (`<env>-<bot>.json`, `.err`, `comment.md`).
Tests: `test_recording.py` (the message, and the script end to end with the real `cmd/datacoverage` and a fake `gh`) and `tests/evidence_daily_test.go` (the check, one test per scenario, the floor pinned to the weekly constant).
