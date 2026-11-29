# Interview guide — replaced by the survey (E5)

**Status:** replaced (#178). The product owner chose a short written survey over interviews: no calls, no recordings. Use `survey.md`. Answers and contacts stay only in `data/product/interviews/` (gitignored, never committed).

## Churn-lever questions (#924)

Four questions, one per lever of `pricing-proposal.md` §4. Each asks about something that already happened, in the person's own words; the answer is coded afterwards (see the coding sheet), never read back to them.
No question names a price or promises a return, and none is a hypothetical: if the person has no such experience, code the field empty, not `other`.

| # | Lever | Question | Coded field |
|---|---|---|---|
| Q-pause | Pause | "In the last bull run, what did you do with a yield or options product you were using? Did you keep it running, stop it for a while, or close it?" | `pause` |
| Q-downgrade | Downgrade | "Think of a crypto product you left before. What made you leave, and which part of it did you miss afterwards, or wish you had kept?" | `downgrade` |
| Q-annual | Annual plan | "Have you ever paid for a year at once to get a lower monthly cost, for any software or service? What happened afterwards?" | `annual` |
| Q-exit | Exit reason | "Think of the last tool or product you stopped using. Why did you stop?" | `exit_reason` |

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
| `pause` | optional (#924), Q-pause: `value`, `price`, `fit`, `competitor`, `trust`, `other` (the main reason behind what they did) |
| `downgrade` | optional, Q-downgrade: `value`, `price`, `fit`, `competitor`, `trust`, `other` (the main reason they left) |
| `annual` | optional, Q-annual: `value`, `price`, `fit`, `competitor`, `trust`, `other` (the main reason they did or did not take it) |
| `exit_reason` | optional, Q-exit: `value`, `price`, `fit`, `competitor`, `trust`, `other` (the main reason they stopped) |

A pain counts only when `pain_happened` is `yes`, as in `synthesis.md` §2: a pain named by someone it did not happen to is left out of the counts.
The tool refuses an unknown code, a missing or extra column, a duplicate participant and any cell that looks like an e-mail address or an amount; it names the row and the column, never the cell.
The four lever columns are optional: a sheet without them still loads, and the tally reports each as missing, never as zero.
They are informational: they enter no scorecard row and not the PRD §6 kill rule.
A sample under ~15 qualified interviews is noted in the output, never hidden.
