# Interview guide — replaced by the survey (E5)

**Status:** replaced (#178). The product owner chose a short written survey over interviews: no calls, no recordings. Use `survey.md`. Answers and contacts stay only in `data/product/interviews/` (gitignored, never committed).

## Coding sheet

Interview notes are counted, not read aloud: after each interview, add one row to `data/product/interviews/interviews.csv` (gitignored; never committed, never pasted into an issue or a pull request).
`scripts/product/interview_tally.py` counts the sheet.
It holds participant codes and the closed codes below only: no name, e-mail, amount or private text.

| Column | Values |
|---|---|
| `participant` | `I01`, `I02`… (never a name) |
| `date` | `YYYY-MM-DD` |
| `qualified` | `yes` / `no`, using `screener.md` §1 and §3 |
| `delegation` | `yes still do` / `yes took it back` / `no` (the same three answers as survey Q6) |
| `pain_codes` | a `;` list from: `opaque_yield`, `no_risk_control`, `too_complex`, `surprise_on_account`, `fees`, `other` |
| `pain_happened` | `yes` / `no`: it happened to the person, not a hypothetical |
| `would_pay_bucket` | `nothing` / `subscription` / `per_account` / `unsure` (no amounts) |
| `trusted_testnet_trial` | `yes` / `no` / `unsure` |
| `wtp_too_cheap` | optional (#976): a plain monthly figure the person said, or `cannot say`; no currency symbol, no unit |
| `wtp_bargain` | optional: the same, for "a bargain" |
| `wtp_expensive` | optional: the same, for "getting expensive" |
| `wtp_too_expensive` | optional: the same, for "too expensive" |
| `stopped_paying` | optional: `yes` / `no`, whether they named something they last stopped paying for (never the price) |
| `packaging` | optional: `flat_monthly` / `per_account` / `by_capital` / `none` / `unsure` |

A pain counts only when `pain_happened` is `yes`, as in `synthesis.md` §2: a pain named by someone it did not happen to is left out of the counts.
The tool refuses an unknown code, a missing or extra column, a duplicate participant and any cell that looks like an e-mail address or an amount; it names the row and the column, never the cell.
A sample under ~15 qualified interviews is noted in the output, never hidden.

## Price-sensitivity block (#976)

**Say first:** this is research, nothing is for sale and no price is an offer.
It is a research instrument, not an offer: the product owner confirms counsel's preliminary answer on L8 (`docs/legal/preliminary-answers.md`) allows asking before any interview.

Ask the four as a sequence, the same words as survey Q9–Q12 (`survey.md` §3), each answered with a monthly figure or "cannot say":

1. At what monthly price does a tool like that start to look so cheap that you doubt its quality?
2. At what monthly price does it look like a bargain?
3. At what monthly price does it start to look expensive, though you might still consider it?
4. At what monthly price is it too expensive to consider?

Then two probes:

- **Past behaviour:** "What did you last stop paying for, and at what price?" Code only `stopped_paying`; the price stays out of the sheet.
- **Packaging:** flat monthly, per connected account, or by the capital automated? Ask it without naming a figure and code `packaging`.
  Anything about a fee that scales with capital **needs legal review** (PRD §6, `pricing-proposal.md`); the person asking never suggests a percentage.

The sheet and the tally (`interview_tally.py`) keep the figures under `data/product/` only; the tally prints the four crossing ranges from 15 qualified interviews and "not enough answers" below that.
