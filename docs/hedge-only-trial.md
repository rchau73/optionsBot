# Hedge-only trial: decision brief (hedge only vs strangles + hedge)

Written before the result, so the A/B ends with a decision and not an opinion (#1061, epic E2: "a decision on each running trial").
**This brief only proposes.** What the bots trade is a core strategy policy: at the review the decision goes to the product owner in a ticket marked `agent:needs-human`.
The agents change no hedge mode, setting or config, and nothing here computes a verdict.

Every number below carries its source, or the label **assumption** with how to check it.
Every threshold is an **assumption** until the product owner confirms it on the PR that adds this brief.

## Hypothesis

Since 2026-12-08 the futures hedge can size the perpetual by daily swing breakouts (`breakout`, CLAUDE.md "Futures hedge experiment").
On 2026-12-10 the product owner switched mvp's BTC and ETH to **hedge only** (#1059): the perpetual without options, every option leg bought back.
The question: **do the strangles add return, net of fees, beside the breakout hedge — without a worse tail?**
If hedge only does as well or better, the options are risk and work for nothing; if strangles + hedge does better, the engine earns its place.

## The two arms

| Arm | Env | What it runs | Since | Source |
|---|---|---|---|---|
| hedge only | mvp BTC, mvp ETH | the futures hedge (`breakout`), no options (`options_off`) | 2026-12-10 | #1059, the mode file's `options_off_since` |
| strangles + hedge | stable BTC, stable ETH | the strangle engine plus the same futures hedge | the release stable runs | `scripts/promote.sh`, `deploys.tsv` |

## What differs besides the options

The two arms are **not a controlled test**; the comparison names these differences, it does not remove them:

- **Separate Deribit testnet accounts**, with their own balances, fills and testnet prices (each clone has its own `.env`, CLAUDE.md "Two local environments").
  Percentages of each account's balance at the week's start make the sizes comparable; the fills are not.
- **Different code**: mvp runs `main`, deployed on every merge; stable runs a release tag, moved weekly (`docs/operations.md`).
  A change that reaches mvp first can move its result in weeks before stable has it.
- **The hedge must be on, with the same method, on both**: a week where either clone's futures hedge was off (`hedge_trial.mode` not `hedge`) or the two ran different methods (`hedge_trial.method`) is not counted.
  The mode and method are as each weekly report read the mode file when it ran (Monday, just after the week): a switch inside the week that was undone before then is not seen.
  On mvp a hedge switched off ends hedge only too, so such a week is never `whole week` there; on stable it is the person's to avoid, or to name in the review.
- **Testnet pricing** of the perpetual (~3.5 % from the index) is the same on both arms, so it cancels only in part: the hedge-only arm holds nothing else.

## The evidence: the weekly A/B

`go run ./cmd/evidence -compare-hedge-only -week <YYYY-Www>` → `<stable>/data/evidence/hedge-only/<week>.md|json`, run by `scripts/agents/evidence.sh` every Monday after the weekly reports.
Per coin (BTC, ETH), both arms side by side, **copied from each clone's weekly report, nothing recomputed**, percentages only:

| Figure | From the weekly report | Weight |
|---|---|---|
| Return net of fees, USD | `hold.return_usd_pct` | decides |
| Return net of fees, coin | `live.perf.ReturnPct` | context |
| Hold the coin | `hold.hold_return_usd_pct` | context: the market both arms faced |
| Max drawdown | `live.perf.MaxDrawdownPct` | decides (tail guard) |
| Worst day | `live.worst_day` (the P&L history's total, day by day) | decides (tail guard) |
| Fees at close + hedge | `live.fees_pct` (fees booked at close, each close carrying its leg's opening share, + the hedge's when counted; a strangle still open at the week's end has its opening fee in a later week) | context |
| Hedge method and mode | `hedge_trial.method`, `hedge_trial.mode` | a week with two methods, or a hedge off, is not counted |
| Futures hedge rebuilt | `futures_hedge.status` | `not rebuilt` (the returns are the options alone) is not counted |
| Hours hedge only | `hedge_only.hours` | mvp must be hedge only all week, stable none of it |

A week **counts** when mvp ran hedge only all week (`hedge only: whole week`), stable ran none of it (`hedge only: no`), both clones' futures hedge was on with the same method, both perpetuals were rebuilt in the weekly report, and both USD returns are known.
Any other week — a report missing, hedge only for part of the week, a clone's hedge off or not rebuilt, a hedge method that differs, a return unknown — is shown with its reason (naming the clone) and left out of the running total.
The running total sums each arm's weekly returns and fees over the counted weeks (pp) and keeps the worst weekly drawdown and the worst day.
Under 12 counted weeks each coin reads "too few to conclude (N weeks)" (`evidence.SampleMinWeeks`).

## The weeks hedge only does not judge the engine

A week with any hedge-only time sold no strangles for that time, so the weekly evidence (#1061) keeps it out of the strangle engine's record:

- the weekly report says `hedge only: whole week | part (N h) | no | not recorded` near its headline, read from the journal's `hedge_mode_changed` lines (a journal not read is `not recorded`, never `no`);
- its replay vs live is `not comparable`, with that reason, and no gap or gap split is shown — the replay would sell strangles the live bot never held; the gap trend does not count it;
- the twelve-week scoreboard (PRD §6's engine test) does not count it and lists it by name with the reason, as `scripts/product/go_no_go.py` row 3 does (`docs/product/go-no-go.md` §3);
- the track record and the trend carry a `Hedge only` column per week (`not measured` for a report written before #1061).

Live results are still shown in full, losses included.

## Minimum span

**12 full weeks**, counted from **2026-W51** (Monday 2026-12-14), the first whole week after hedge only was switched on mid-week (2026-W50 shows, not counted). **Assumption**: the same 12 weeks the scoreboard and the sample-size floor use (`ScoreboardWeeks`, `SampleMinWeeks`).
Weeks not counted (above) do not count toward the 12; the review moves with them.

## Outcomes

Per coin, let **d** = the hedge-only arm's summed USD return − the strangles + hedge arm's, over the counted weeks, in pp.

- **No difference:** |d| ≤ 1 pp per 4 counted weeks (3 pp over 12). **Assumption**: about a typical week's spread between two testnet accounts; check it against the spread of the two arms' weekly `hold`-adjusted returns once 12 weeks are in.
- **Hedge only better:** d above that band, and its worst weekly drawdown and worst day no worse than the other arm's.
- **Strangles + hedge better:** d below the band, or the hedge-only arm's tail worse by more than the band (the tail guard alone is enough).

The two coins are read apart: the outcome may differ by coin.

## Tail guard and early stop

Stop early and file the decision ticket at once if, on either coin, **an arm's weekly max drawdown is over 2× the other's in 2 counted weeks in a row**, or **an arm's worst day is below −5 % of its balance**. **Assumption**: 2×, the direction trial's live guard (`docs/direction-trial.md`), and −5 %, about twice the breakout hedge's daily move at 50 % of the balance on a 5 % day.
The trial runs on testnet accounts, so the cost of waiting is evidence, not capital.

## Review

**2027-03-08**, the Monday after the 12th full week (2027-W09: 2026 has 53 ISO weeks), if every week from 2026-W51 counts; later by the weeks not counted. **Assumption**, tied to the minimum span.

## What happens at the review

1. The A/B of every week is already there: `evidence.sh` writes it each Monday (`docs/agents/evidence.md` "Weekly evidence report"); by hand: `-compare-hedge-only -week`.
2. A person reads each coin's running total and its counted and excluded weeks against the outcomes above; nothing computes the verdict yet (a follow-up may, as `directionverdict.go` does for the direction trial).
3. One ticket marked `agent:needs-human` carries the outcome and its numbers; the product owner decides per coin: keep hedge only, return mvp to strangles + hedge, or extend the trial.
   A change of what a bot trades is a person's switch or PR, never an agent's.
