# AI analysis of a settings comparison — contract and checker

Status: **offline only** (#257, epic E9). No analysis is shown to any user, no endpoint serves one and no trading code reads this; the model is called only by a person running `cmd/analyze` (#426, below). Showing one to a manager waits for legal question **L10** (is an AI analysis shown to a manager investment advice?) and the E9 open questions (#185, linked to L24). Until then the fallback of the legal brief applies: only the comparison's own numbers are shown. L12 (EU AI Act labelling) is met by design: every output carries the label below and is to be logged.

## Input

One JSON document: the `report.json` of `cmd/compare` (#186, `internal/compare.Report`) — the settings that differ (`diffs`), the backtest, the replay and the stress for the current (`base`) and the proposed settings (net return, worst week, max drawdown, fees, trade counts, sheds and stops), plus:

- with `-neighbours` (#495), `neighbours`: one setting's values around the proposed one, their figures and the `cliffs` — numbers like any other, so the analysis may cite them and nothing else;
  with several settings (#1017), `neighbours_more` holds the other checked settings the same way and `neighbours_not_checked` the settings not checked, each with its reason — the prompt names those as not checked, never as without a cliff;
- the catalogue entry of each changed key (`config.Tunables()`, #255) when available, else the key names;
- the run's data coverage: an optional top-level `"coverage": {"missing_days": ["2026-10-14", …]}` (days with no recorded data, listed, never filled);
- from the lab runner (#982, #1030), `history`: the last 12 whole ISO weeks, per source (`backtest`, `replay`) the weeks run, better, worse and tied, each setting's worst week and largest weekly drawdown, and the `missing` weeks — or `history_status` `not_run` with the reason when the pass failed or timed out.
  The runner writes the analysis after the history pass, so it judges the change on the 12 weeks as well as the 7 days.

## Output

Four sections, in this order, in plain words:

1. **What changed** — the differing settings.
2. **Where the proposal is better or worse** — per tool, numbers from the input only; with `history`, the weeks better, worse and tied, the worst week and the missing weeks.
3. **Where it is fragile** — a tool or window where the sign flips, few trades, missing days.
4. **What to test next** — another tool or window to run; never "apply it".

## Rules

- The text carries, word for word: *AI-generated analysis of backtested and simulated results; not advice; past and simulated results do not predict future results* (`aianalysis.Label`; line breaks and case are ignored).
- Every number (percentage, coin amount, count, year) is a value of the input, matched at the number of decimals the text writes (`412.5` may be written `413`). A model copies figures; it does not add, subtract or average (a difference is not "in the input"). A date is accepted only when it appears in the input. Digit runs touching a letter (`SMA9`, `27NOV`) are names, not figures; `10` (the thin-data threshold) is always allowed. Avoid numbered lists: a bare `1.` is a figure.
- An amount's unit is the run's (#1117, `unit`): a figure written with a money unit (`BTC`, `ETH`, `SOL`, `XRP`, `coin`, `USDC`, `USD`, `$`) must be in a unit the run has figures in — the report's `unit` (its `underlying` in an older report; `coin` too for a coin-settled run) and `USD` when the backtest ran.
  So a USDC run that quotes a coin amount fails even when the number is one of the run's.
  Dates of the input, week labels (`2026-W42`), setting names and the proposal's setting values (in `diffs`) are allowed, not figures to match.
- No advice or return promise: the phrases in `aianalysis.BannedPhrases` ("guarantee", "will earn", "you should", "risk-free", "expected profit", "apply this change", …), matched case-insensitively even when negated.
- Thin data is admitted: when a tool (`backtest`, `replay`) ran with fewer than `aianalysis.MinTrades` (10) trades in either setting, one sentence names the tool and says "I can't tell from this run" or that the result is uncertain (also "too few", "thin", "not enough", "fragile"). The same for missing days: a sentence with "missing" and such a word.
- The history is admitted too (#1030, `missing_caveat`):
  - when a tool's net return over the report's window (`window_days`, 7 from the lab; `net_usd` for the backtest, `net` for the replay, proposed against current) favours one side and its history's weeks `better` and `worse` favour the other,
    one sentence names the tool and the "history" and says they disagree ("disagree", "contradict", "opposite", "point the other way"); a tie on either side favours nothing;
  - when a tool's history has `missing` weeks, one sentence names the tool and says "missing" or "no data" with the word "week" or a missing week's label ("The replay history is missing 2026-W33.");
  - a negated sentence does not count ("does not contradict", "does not point the other way", "no weeks are missing"), while "does not point to one setting" is no negation;
  - when `history_status` is `not_run`, one sentence says the history was "not run" (`12`, the history's length, is then an allowed figure; in any other report a `12` must be a value of the report).
- No forward-looking return statement; no "you should".

## Checker

`internal/aianalysis` — pure Go, no network:

```go
violations := aianalysis.Check(reportJSON, analysisText) // empty = meets the contract
```

A `Violation` is `{kind, text, sentence}`; kinds: `number` (the figure and its sentence), `label`, `banned_phrase`, `missing_caveat`, `bad_input`. The prompt is `internal/aianalysis/prompt.txt` (embedded as `aianalysis.Prompt`); the model is the constant `aianalysis.Model` (`claude-opus-5-5`). Whatever it returns must pass `Check` before anyone could see it, and a failing text is replaced by the comparison's numbers alone.

**A figure the run does not contain** (#1117): a further kind, `unit`, is an amount in a unit the run has no figure in; a `Violation` also carries `metric`.
A `number` or `unit` violation withholds the analysis with one plain refusal, `aianalysis.Refusal` ("The analysis quoted a number the run does not contain, so it is withheld").
`aianalysis.Run` writes `analysis_withheld.json` (`WithheldFile`: the refusal, the `metrics` missed and the time) beside the report instead of `analysis.md|json`, and removes it when a later analysis passes.
`metric` is what the sentence measures (`aianalysis.MetricOf`: worst week, drawdown, return, fees, …, else "figure"); the lab runner logs only those metrics (`lab analysis withheld: a figure not in the run`) and the request's note is the refusal, never the number or the sentence.
With the L10 gate open, `GET /api/lab/runs/<id>` serves `analysis: {withheld: true, text: <the refusal>}` (`ANALYSIS_REFUSED`, `frontend/lib/lab.js`) beside the run's own numbers.
The check is pure, takes no clock, and the analysis is never re-asked with a looser rule.
Its tests are `tests/aianalysis_refusal_test.go`, one per scenario: figures trace, an invented figure withheld, rounding, units differ, the miss logged by metric only.

## Generator (#426)

`go run ./cmd/analyze -report data/compare/<time>/report.json` (`aianalysis.Run`): one Messages API call through the `AnalysisModel` interface (`aianalysis.Anthropic`; `-fake <answer.md>` = `FileModel`, nothing sent; no `ANTHROPIC_API_KEY` → `ErrNoAPIKey` before any request), the answer's fragile section completed with every `stress.not_modelled` key it does not name (`NameNotModelled`), then `Check` on the comparison's `Disclaimer` + the answer, plus the generator's own rule that the four `## ` sections appear in order (`missing_section`). No violation → `analysis.md` (Disclaimer first, then the label and the four sections, a footer naming the model and the report) and `analysis.json` (`disclaimer`, `label`, `model`, `report`, `generated_at`, `not_modelled`, `sections`, `text`) beside the report. Any violation → nothing written, every violation printed, exit 1. Example: `docs/product/lab/example-analysis.md`.

Tests: `tests/aianalysis_generate_test.go` (the generator, fake models only), `tests/aianalysis_test.go` (fixed sample analyses: grounded passes, invented number, advice wording, thin data, missing days, label), `tests/aianalysis_history_test.go` (#1030: disagreement said, missing history weeks, history figures grounded, history not run, a stopped runner's pending analysis).
