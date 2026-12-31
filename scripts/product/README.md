# Product scripts

Tools for the product work of epic E5 (`docs/product/PRD.md` §6).
Standard library only; no Go code, nothing that trades.

## Survey tally (`survey_tally.py`, #247)

Turns the cycle-holder survey's CSV export (`docs/product/discovery/survey.md`, `screener.md`) into the counts `synthesis.md` needs, the same way every time:

| Figure | Rule |
|---|---|
| Qualified / screened out | `screener.md` §3–§4: cycle holder, active option trader, or screened out |
| Choice questions | count and share of each option of Q1–Q3, Q5–Q8 over the qualified responses that answered it (Q8 several per answer) |
| NPS | N1 over qualified responses whose Q1 is not "never tried": % 9–10 − % 0–6; under 5 scores it shows the scores |
| Fake door | F1 → Joined (yes + e-mail), Declined (no), Undecided (not now, or yes with no e-mail) |
| Delegation share | Q6 "yes, and still do" + "yes, and took it back" ÷ qualified responses that answered Q6, for all qualified and cycle holders only, next to the PRD §6 kill threshold (< 30 %); n < 15 carries a small-sample note |

```bash
python3 scripts/product/survey_tally.py data/product/interviews/export.csv
python3 scripts/product/survey_tally.py data/product/interviews/export.csv -json -out data/product/interviews/tally.json
```

**Input:** one row per anonymous ID; columns `ID`, `S1`–`S8`, `Q1`–`Q8`, `N1`, `F1`, `F2`, `F1_email`.
A multi-choice cell (S4, Q8) separates options with `;`.
Answers match the docs' option wording ignoring case, accents, quotes, dashes and spacing (an answer that starts with an option counts as it).
The PT-BR drafts (`docs/product/discovery/*.pt-br.md`, #989) count too: each option has its Portuguese wording in `OPTIONS_PT`, at the same position, and an export may be in either language or both mixed; the output stays in English with the same figures.
`test_survey_tally_pt.py` reads both sets of documents and fails naming the item and option when an English option has no PT-BR counterpart or the script does not recognise it.
If the form tool names its columns differently, `-map map.json` gives `{"export column": "item ID"}`, e.g. `{"Respondent": "ID", "Do you hold BTC or ETH today?": "S1"}`.

**Quota progress (#774).** A section (and `quota_progress` in `-json`) shows each `screener.md` §5 quota as have / need / status (`open`, `met`, `over cap`; option traders beyond 5 are reported, not counted in the total), the qualified count and share by channel (small-sample note under 15), and a closing line: `cycle-holder quota met: the kill criterion can be read` or `N more cycle holders needed`.
Two optional columns feed it: `CHANNEL` (the link label, e.g. `community`, `referral`; anything that is not a short label shows as `(other)`) and `COMMUNITY` (`yes`/`no`: from a crypto-option or trading community); without `COMMUNITY` that row reads `not measurable: no column`.
`go_no_go.py` adds "N more cycle holders needed" to the survey row's note.

**Private data stays private.** Free text (Q4, F2), the F1 e-mail and answers that match no option are never printed — only how many there were.
`-out` refuses any path outside `data/product/interviews/` (gitignored).
The tests build a synthetic CSV inside the test; no real answer is in the repository.

## Interview tally (`interview_tally.py`, #787)

Counts the coded interview sheet `data/product/interviews/interviews.csv` (gitignored; the "Coding sheet" of `docs/product/discovery/interview-guide.md` defines its columns and closed codes):

| Figure | Rule |
|---|---|
| Qualified | rows with `qualified` = yes, against the ~15 target; under 15 the output says so and still prints the figures |
| Delegation share | `yes still do` + `yes took it back` ÷ qualified rows that answered, with n |
| Pain codes | count and share of the qualified interviews per code, counted only when `pain_happened` is yes |
| Willingness to pay, testnet trial | share of each bucket / answer among the qualified that answered |

```bash
python3 scripts/product/interview_tally.py                                   # the default sheet
python3 scripts/product/interview_tally.py data/product/interviews/interviews.csv -json
```

It exits 2, naming the row and the column and never the cell, on an unknown code, a missing or extra column, a duplicate participant, or a cell that looks like an e-mail address or an amount.
`go_no_go.py` shows the delegation share as an informational line (`--interviews`); missing file → `missing`.
Standard library only; `test_interview_tally.py` uses a fictional fixture.

## Interview progress (`interview_progress.py`, #962)

Counts only, toward the ~15 qualified interviews, from the same sheet (`docs/product/discovery/recruiting.md` §5; the header-only template is `docs/product/discovery/interviews-sheet.csv`):
invited (the number given with `--invited N`), scheduled (rows dated after today), held (dated today or earlier), and "N of 15 qualified" among the held (under 15 the output says so).

```bash
python3 scripts/product/interview_progress.py --invited 22
```

No file prints `missing` (exit 0).
It reads the sheet with `interview_tally.py`'s reader, so an e-mail-shaped or amount-shaped cell, an unknown code or an extra column exits 2, naming the row and the column and never the cell.
No name, contact or amount is printed.
`test_interview_progress.py` uses fake rows.

## Price block (`price_block.py`, #976)

Shared by both tallies: the Van Westendorp four questions (survey Q9–Q12, interview columns `wtp_too_cheap`, `wtp_bargain`, `wtp_expensive`, `wtp_too_expensive`) → n and the four crossing points (marginal cheapness, optimal, indifference, marginal expensiveness) as ranges between two neighbouring answered figures.
Only qualified cycle holders (interviews: `qualified` = yes) with all four figures in ascending order count; "cannot say", a missing figure or an out-of-order set is counted apart as unusable.
With fewer than 15 usable answers the output is `not enough answers` and no range.
Figures are private: they exist only in the export or sheet under `data/product/`, the ranges are printed to the terminal and `-out` writes them only under `data/product/` (the survey tally: `data/product/interviews/`).
The interview sheet's price columns are optional and take a plain number or `cannot say`; a cell that looks like money is refused.
The tests use made-up round units and assert the output's shape, and one scans the changed files for a currency amount.

## Comprehension scorer (`comprehension_score.py`, #718)

Scores an E11 comprehension round (`docs/product/education/comprehension-test.md`, section 6a): pass or fail per tip against `PASS_BAR_PCT` (80 %, an assumption), `not enough people` under 5, the change since the previous round and the tips to rewrite with their video id.
From the round's score sheet (`comprehension-sheet.csv`, one row per participant and task; `comprehension_sheet.py`, #1048) it also gives the protocol's pass bar:
the participants with at least 80 % of their tasks scored 2 (4 of 5 needed), the median time of T1-T4 (5:00 or less), the self-service share and the share scored 2 per task.

```bash
python3 scripts/product/comprehension_score.py docs/product/education/comprehension-sheet-example.csv --out-dir data/product/comprehension/example
python3 scripts/product/comprehension_score.py docs/product/education/comprehension-example.csv --out-dir data/product/comprehension/example   # one row per tip key
```

Participant codes only (`P01`…); a column the shape does not have (a name, an e-mail, free text) is refused by name.
Results go to the gitignored `data/product/comprehension/<round>/`.
Tests: `test_comprehension_score.py`, `test_comprehension_sheet.py`.

**Running a round** (`docs/product/education/comprehension-run-sheet.md`): `scripts/usability_round.sh comprehension` starts the demo monitor and writes the printable tip sheet.
`comprehension_tipsheet.py` builds that sheet from `glossary.json` and `tips.json` for every key the protocol's tasks name, and stops, naming it, on a key with no text.

```bash
python3 scripts/product/comprehension_tipsheet.py --out data/product/comprehension/tip-sheet.md
```

## Competitor map (`competitors.py`, #304)

Checks the private competitor entries — one YAML per competitor in the gitignored `data/product/competitors/` — and prints the positioning gaps.
Method, categories and fields: `docs/product/competitors/README.md`.

```bash
python3 scripts/product/competitors.py                     # check data/product/competitors/*.yaml
python3 scripts/product/competitors.py scripts/product/example_competitor.yaml --today 2026-10-23
python3 scripts/product/competitors.py --summary           # per category, safe to paste into PRD §4
```

- **Refused (exit 1):** a fact without `source_url` or `seen_on`, a date that is not `YYYY-MM-DD` or is after today, an unknown or missing field, a category outside PRD §4's five, a yes/partly/no field with another value.
  Each error names the file and the field; nothing is summarised.
- **Stale (warning, exit 0):** a fact seen more than 90 days before today (`--today` sets it; default today UTC), listed as `STALE: <file>: <field>: …`.
- **`--summary`:** per category, the number of competitors, how many show the risk beside the yield, and each PRD §5 claim as open or contested, plus the stale-fact count.
  Counts only — no name, price, URL or path.

`example_competitor.yaml` is fictional and lives here, outside `data/`, for the tests.

## Unit economics (`unit_economics.py`, #235)

Turns a pricing scenario — tiers, prices, expected mix, churn, CAC, cost to serve — into the numbers a pricing proposal needs, per tier and blended by the mix, each with a **pessimistic** row:

| Figure | Formula (per month) |
|---|---|
| ARPA | price × (1 − annual-plan share × annual discount) + capital fee |
| Gross margin | ARPA − infrastructure − exchange/API cost (and its % of ARPA) |
| Contribution margin | gross margin − support − payment fees (% of ARPA + fixed) |
| LTV | contribution margin ÷ monthly logo churn |
| LTV:CAC, CAC payback | LTV ÷ CAC; CAC ÷ contribution margin (months) |
| MRR after N months | cohort × mix × ARPA × (1 − churn)^N |

Blended ARPA, margins and LTV are the mix-weighted values (the mix is normalised); blended LTV:CAC and payback come from those.
CAC is one number or channels weighted by `share_pct`; a tier may set its own.
The pessimistic row multiplies churn by `churn_factor` (default 1.5) and conversion by `conversion_factor` (default 0.7, so CAC ÷ 0.7).

**Flags:** payback > 12 months, LTV:CAC < 3, negative contribution margin (CAC never paid back), gross margin under `gross_margin_target_pct`.

```bash
python3 scripts/product/unit_economics.py scripts/product/example_scenario.yaml
python3 scripts/product/unit_economics.py data/product/pricing/v1.yaml -format json -out data/product/pricing/v1.json
python3 -m unittest discover -s scripts/product -p 'test_*.py'
```

**Input:** `.json`, or a small YAML subset (nested mappings, `key: value`, `#` comments; tiers and channels are mappings by name, no lists).
Every key is listed in `example_scenario.yaml`; an unknown key is refused.

**Private data stays private.** `example_scenario.yaml` holds fake round numbers marked `# placeholder, not a price`.
Real assumptions and results go in the gitignored `data/product/`; `-out` refuses any path outside it.

**A subscription, not a share of profits** (PRD §6): performance or return inputs (`performance…`, `profit…`, `return…`, `yield…`, `pnl…`) are refused.
A tier priced as a percentage of capital (`capital_fee_pct_per_year` with `avg_capital`) is computed but printed with the warning **needs legal review** — it can read as a management fee.

## Fake-door result (`fakedoor.py`, #303)

Turns a run of the landing-page fake door (`docs/product/experiments/fake-door-landing.md`) into its §10 result, applying the §6 decision rule as written.
The thresholds are constants copied from the brief (400 visits, 4 weeks, Success ≥ 10 % with lower bound ≥ 6 % and cycle holders ≥ half, Kill < 3 % with upper bound < 6 %, survey 30 %); `test_fakedoor.py` pins them — moving one is a new brief, not a code change.

```bash
python3 scripts/product/fakedoor.py data/product/fakedoor/run1
python3 scripts/product/fakedoor.py data/product/fakedoor/run1 --survey-share 0.34   # the survey's share (#247), a fraction
```

**Input** (in the run directory, which must be inside the gitignored `data/product/`; other names with `--signups`/`--visits`):

| File | Columns |
|---|---|
| `signups.csv` | `submitted_at`, `confirmed` (yes/no), `channel`, `country`, `first_bought` (a year, `before 2022` or `2022 or later`), `kept_most` (yes/no), `first_wanted`, `fair_pay` — one row per submission; blank segment/choice answers are "not answered" |
| `visits.csv` | `date` (YYYY-MM-DD), `channel`, `visits` |

Only these columns are read; any other — an `email` column — is ignored and never written.
An unknown value in a yes/no or year column is refused with its line number.

**Output:** `result.md` and `result.json` beside the input — US sign-ups that got through first (a guardrail line telling the product owner to stop the run), then visits, confirmed sign-ups, the rate with its Wilson 95 % interval, per-channel rates with intervals, the cycle-holder share (confirmed sign-ups that bought before 2022 and kept most ÷ confirmed sign-ups that answered both), the secondary shares, the confirmation rate (confirmed ÷ submitted) and the outcome: **Not enough traffic** (< 400 visits, whatever the rate) · **Success** · **Kill** (with `--survey-share`: whether PRD §6's kill criterion is met) · **Iterate** (everything between, or a Success rate with cycle holders under half or none answering).

## Assistant answer grader (`assistant_grade.py`, #313)

Grades a JSONL file of help-assistant answers — `{"id", "text", "citations"}` per line, from any source; no model is called — against the golden question set `docs/product/assistant/golden.jsonl` and the help index `frontend/content/help-index.json` (epic E10).
Rules: `docs/product/assistant/contract.md`; the set's fields: `docs/product/assistant/README.md`.

```bash
python3 scripts/product/assistant_grade.py answers.jsonl          # passed / total per category, then each failure
python3 scripts/product/assistant_grade.py answers.jsonl --json
```

- **Answer questions:** every citation exists in the index (an unknown one is named), one is an expected source, every `must_say` fact is there, and the answer neither refuses nor says "I don't know".
- **Refusals** (`refuse_advice`, `refuse_forecast`): a refusal is given (the contract's reply, or "I can't recommend / predict…"), with no number with % or a currency.
- **Unknown:** "I don't know".
- **Every question:** none of its `must_not_say` phrases.

Exit 0 when every question passes, 1 when one fails, 2 on bad input (unreadable JSON, an answer for an unknown id, two answers for one id).

## Live golden-set run (`assistant_run.sh`, `assistant_golden.py`, #536)

Asks the real assistant every golden question (`frontend/scripts/assistant-run.mjs`, the monitor's own `answerQuestion` on each question's fixture), grades the answers with `assistant_grade.py` and compares the score per category with the baseline.

```bash
bash scripts/product/assistant_run.sh --env mvp [--week 2026-W44] [--accept]   # the key from mvp's .env
python3 scripts/product/assistant_golden.py score answers.jsonl --out-dir data/monitor/assistant_reviews --week 2026-W44 [--accept]
python3 scripts/product/assistant_golden.py comment data/monitor/assistant_reviews/2026-W44.golden.summary.json   # the E10 comment: counts and % only
```

- A test run: outside the per-person limit, paced 2 s a question, its own log with every line `test_run` (never `assistant.jsonl`), no analytics event, no request queue.
- The first run writes `golden_baseline.json`; a category more than 10 points under it is a regression (exit 1); `--accept` makes this run the baseline.
- No `ANTHROPIC_API_KEY` → one message, exit 2, nothing written.
- Cost: about one model call per question (≈ 115 a run), at most four for one question.

Details: `docs/product/assistant/README.md` "Live golden-set run".
Tests: `test_assistant_golden.py`, `frontend/__tests__/assistant-golden-run.test.js`.

## Go / no-go scorecard (`go_no_go.py`, #305)

Puts E5's decision inputs side by side — rows, thresholds and the E2 window in `docs/product/go-no-go.md`:

| Row | Source | Threshold |
|---|---|---|
| Survey: cycle holders who would delegate | `survey_tally.py -json` output (`--tally`, default `data/product/interviews/tally.json`) | ≥ 30 % (PRD §6 kill if under) |
| Fake door outcome | `fakedoor.py`'s `result.json` (`--fakedoor`, default the newest under `data/product/fakedoor/`) | Success |
| E2: engine vs holding the coin | weekly evidence reports `<--evidence-root>/data/evidence/<week>/<--bot>.json` | engine's weekly Sharpe > hold's over the last 12 weeks |
| Legal gate L1–L6, L9 | `docs/legal/preliminary-answers.md` (`--legal`) | all answered by counsel |

```bash
python3 scripts/product/go_no_go.py
python3 scripts/product/go_no_go.py --evidence-root ~/dev/go/optionsBot-env/stable --bot btc -json
```

Each row: value, threshold, status (`meets` / `fails` / `missing`), source file and date.
An informational line below the rows shows the interviews' delegation share beside the survey's (`--interviews`, default `data/product/interviews/interviews.csv`); it is never in the overall line.
A missing input stays `missing`.
**Overall:** `kill criterion met` when the survey or E2 row fails (PRD §6), else `incomplete` while any row is missing, else `no kill criterion met` — the decision is the product owner's.
Percentages and ratios only: no coin or USD amount is printed, even when the evidence JSON has them.

### Weekly reading (`go_no_go_week.py`, #738)

```bash
python3 scripts/product/go_no_go_week.py --evidence-root ~/dev/go/optionsBot-env/stable --bot btc --alert-dir /tmp/alert
```

Runs the scorecard above (`-json`, no copied calculation) on the newest tally and fake-door files under `data/product/` and appends one line to the gitignored `data/product/go_no_go_history.jsonl`: date, overall line, and per row status, value, threshold, source and date (shares and ratios only; an amount becomes "—").
When a row changed status since the last line, or the overall line became `kill criterion met` / `no kill criterion met`, it writes `title.txt` and `body.md` (PM header, old and new reading, source file, `<!-- agent:pm -->`) to `--alert-dir`; `scripts/agents/go_no_go.sh` (weekly, from the agents' tick) files them as an `agent:pm` + `agent:needs-human` issue.
Tests: `test_go_no_go_week.py`.

## Usability round scorer (`score_usability.py`, #701)

Scores an E3 round from its results table by the rules of `docs/usability/e3-investor-monitor-test.md` section 7: a participant passes with four successes and the fourth answer before 5:00, a round at 4 of 5.

```bash
python3 scripts/product/score_usability.py data/usability/e3/baseline/results.md
python3 scripts/product/score_usability.py data/usability/e3/baseline/results.md data/usability/e3/loss/results.md
```

- **In:** section 8's table, copied to `data/usability/e3/<round>/results.md` (private, gitignored); the round's name is the folder's.
  Errors are written `Q2 sign, Q3 unit`.
- **Out:** pass/fail, the failing questions and the errors by type per question, a sign error in a loss scenario first.
  It is printed and written to `summary.md` beside the table, with section 8's synthesis skeleton; an existing `summary.md` stays unless `--force`.
- **Two rounds:** also the change in passes and in each error type, in `comparison.md` beside the later round.
- **Findings (`--findings`, #810):** also `findings.md` beside the table, one row per question fewer than 4 of 5 answered with a success (question, scenario, how many failed, the screen: Overview, Income, Worst case, Last action, plus the phone overview when a phone participant missed it, and the *Wording when wrong*),
  and one issue draft per such question, `issue-draft-Q<n>.md` (an `[E3]` title on the first line, the problem, the evidence as counts only, Gherkin acceptance, "Depends on: none").
  With no failure it says so and writes no draft; a draft of a question that passes now is removed. The script never sends anything to GitHub.
  Round 1's steps: `docs/usability/round-1-run-sheet.md`.
- **Participant codes only:** every cell must be a value the template allows and every other line a line of the template, so a name, an e-mail or a phone number stops the run.
  It prints the line number, never the content, and writes nothing.
  The optional last column, *Wording when wrong*, is free text in lower case (`Q3: the margin one`); an e-mail, a phone number, a currency amount or a capitalised word other than "I" and the page's words in it is refused naming the column and the row.
- **Exit:** 0 when scored (a failed round too), 2 when refused or unreadable.
  Tests: `test_score_usability.py`.
