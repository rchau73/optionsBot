# Strategy-change lab (E9)

A manager's parameter change is studied offline before anyone decides on it:

1. `cmd/compare` (#186, #301) runs the current and the proposed settings through the backtest, the replay of the recorded books and the stress shocks → `data/compare/<time>/report.md|json`.
   `-neighbours <key>` (#495) adds the fragility check: the proposed config re-run with that setting at −20 %, −10 %, +10 % and +20 % (rounded to the catalogue's step, clipped to its range; a value `Validate` refuses is skipped with the reason) and the return, worst week, drawdown and fees of each.
   A cliff is flagged where the worst week or drawdown moves by more than 1 pp of equity between adjacent values or the return flips sign (`compare.CliffPP`, its reason in `internal/compare/neighbours.go`).
   **Coins** (#949): BTC, ETH and mvp's USDC-settled SOL and XRP (`config_sol.yaml`, `config_xrp.yaml`).
   The report's `unit` is the replay's and the stress's money: the coin for BTC and ETH, USDC for SOL and XRP; `report.md` heads those sections with it, so a SOL run shows no figure in SOL or BTC.
   The daily backtest prices coin-settled options only, and its data (`cmd/gendata`) is BTC: it is not run for SOL or XRP, nor on data of another coin (an ETH run on the BTC data), and the report says why in one sentence (`compare.BacktestRefusal`) instead of a wrong number.
   The standard stress shocks (`cmd/stress`) model a coin-settled book, so a SOL or XRP run skips them with a note (`compare.StressLinearNote`); its figures are the replay's, priced in USDC with linear fees and whole contracts (#832), and the replay's starting balance is the account's USDC margin balance.
   #1092 studied a linear stress and kept the skip: `cmd/stress` prices inverse options in the coin (Black-Scholes on the coin price, margin in the coin), and no linear shock model has been checked against a replay of recorded SOL or XRP books, so a figure would be unvalidated.
   The skip is one fixed sentence (`compare.StressLinearNote`, with or without a captured book) and the report's stress section carries `reason: linear_not_validated` (`compare.StressReasonLinear`); any outcome handed in for a SOL or XRP config is dropped, so no BTC or ETH figure is ever shown as theirs (#1004).
   `evidence.LinearStressNote` (the weekly evidence report) is unchanged.
   With few recorded SOL or XRP books the thin-replay rule below applies: the run says how many days were covered, and gives no confirm token.
   `-neighbours` is repeatable (#1017): each number setting is checked on its own; a `[]` key moves every element together, as `-set` does, and is listed as not checked when its elements hold different values.
   A setting that is not a number (a choice, on/off or text) or not in the catalogue is listed as not checked, with the reason; it never stops the run.
   `-neighbours-timeout` bounds the checks together: a setting whose neighbours had not all run by then is listed as not checked ("the check did not finish within its … time limit"), never with partial rows, and the report is written whole.
   A number setting none of whose neighbours could be tried (each rounds or clips onto a value already in the table, e.g. a proposed 0, or `Validate` refuses them all) is listed as not checked too ("no value 10 % or 20 % away could be tried"), never as checked without a cliff.
   So is one whose neighbours ran but where neither the backtest nor the replay gave figures for two values (no data in the window, no recorded book, or every run failed): "no backtest or replay figures for two values to compare".
   `report.json` keeps the first checked setting in `neighbours` for older readers, the others in `neighbours_more`, and the settings not checked in `neighbours_not_checked` (`key`, `title`, `number`, `reason`); an older report has only `neighbours` and reads as before.
   The report counts the replay's coverage (#926): `replay_days`, the UTC days of the window with at least one recorded book, out of `window_days`, and `report.md` says "Replay covered 3 of 7 days"; with no book at all the note "no recorded books" stays as before and no line is added.
2. `cmd/analyze` (#426) asks the model for a plain-words analysis of that `report.json`, checked number by number against it (`internal/aianalysis`, contract in `docs/ai-analysis.md`, #257) → `analysis.md|json` beside the report, or nothing when the check fails.
   Every figure must trace to the run (#1117): a number none of the report's figures matches (rounding to the written precision matches, so "4.1 %" is 4.07), or an amount in a unit the run has no figure in (a USDC run quoting a coin amount), withholds the analysis.
   Then `analysis_withheld.json` holds the refusal, "The analysis quoted a number the run does not contain, so it is withheld", and the metrics missed; the runner logs the metric names only, no amount; the run's own numbers stay as they are, and nothing is retried.
   Dates, week labels, setting names and the proposal's values are allowed, not figures; the other rules (the label, the risks next to the figures, the 12-week disagreement line) still apply.

3. The monitor serves the runs read-only to managers and admins (#539, `frontend/docs/users-and-roles.md`): `GET /api/lab/runs` lists them newest first with the settings changed and the headline numbers in percentages (return, worst week, drawdown, fees), each labelled "backtested, not a forecast"; `GET /api/lab/runs/<id>` returns one run with its `report.json`.
   The AI analysis is not served: `analysis` says "withheld pending legal review" until counsel answers legal question L10 and the constant `L10_ANALYSIS_GATE_OPEN` (`frontend/lib/lab.js`) is changed in a reviewed PR.
   Once it is open, a run whose analysis quoted a figure the run does not contain serves `analysis: {withheld: true, text: "The analysis quoted a number the run does not contain, so it is withheld"}` (#1117), its numbers beside it as for any run.
   Both routes carry a `stress` block beside `backtest` and `replay` (#998, `stressOf`): `ran`, `book_at` (the captured book's time, shown as it is, no staleness rule), and one row per standard shock with its plain-words `title` and the `base` and `proposed` return, lowest equity and highest maintenance margin in percent (null for a side whose run failed).
   `not_modelled` names each changed setting the stress does not see (`evidence.StressModels`), with its catalogue title and the sentence "the stress test does not model these settings, so its figures cannot show their change": two equal rows then do not read as "no extra risk".
   A stress that did not run says one fixed sentence and shows no figure (a SOL or XRP run its own, `not_run_linear` in `lab-stress.json`, selected by `reason`, #1092); amounts, the command, the source path and the raw note or error never leave, and the served `report` carries its stress section reduced the same way. `stress_ran` stays for older readers.
   The shock titles have one definition, `evidence.ShockTitles`, copied into `frontend/content/lab-stress.json` by `go run ./cmd/paramdocs` (`tests/lab_stress_test.go` fails on a shock without a title or a stale copy).

4. Before a run, `POST /api/lab/validate` (#586, managers and admins) says whether a proposed value may be tried: the range, step and unit from the catalogue, the cross rules `Validate` enforces against the shipped config, whether it is a core policy (a new default needs the product owner), the tip and the current value.
   Its data, `frontend/content/lab-settings.json`, is generated by `go run ./cmd/paramdocs` with `docs/parameters.md`, and `tests/lab_settings_test.go` loads each bound through `config.Load`, so it cannot drift from the bot; the check applies nothing.
   The margin bands' list rules (lowest band at 0, no two bands at one percentile) are listed and flagged not checked, since one value does not say which band it replaces.

5. A manager asks for a run through `POST /api/lab/requests` (#641, managers and admins): each proposed value is checked like `POST /api/lab/validate`, and a refused one queues nothing.
   A valid request is a small file in the private queue `data/compare/requests/` (id, requester, time, underlying, values, status `queued`; no secret, no amount), with an audit line `lab_request` naming the person and the keys.
   The runner, `scripts/lab_runner.sh` (`cmd/labrun`), takes one request at a time (a lock folder: never two runs together) and runs `cmd/compare -base config_<coin>.yaml -set <key>=<value> … -neighbours <each changed setting> … -neighbours-timeout 20m` over the last 7 whole UTC days, with the recorded books and the captured stress book when they are there.
   The 20 minutes (`compare.LabNeighboursTimeout`, `cmd/labrun -neighbours-timeout`, #1017) bound up to 5 settings × 4 neighbours, each a backtest and a replay, so a run with its checks stays near the 30-minute median target; an assumption to revisit with `cmd/labstats`.
   A done record copies `fragility_checked` and `fragility_missed` (the number settings checked and not checked) from its report; `cmd/labstats` reports the share of done runs that changed a number with every changed number checked (target 90 %, an assumption), runs recorded before the count apart.
   `-set` (#641) builds the proposed config as a temporary copy of the base with only those values (`compare.WriteWith`), removed after the run; the report's `proposed` reads "config_btc.yaml with gamma_flip_buffer_sd=1.2".
   The status goes `running`, then `done` with the report's id (`run_id`, and the report's `replay_days` and `window_days`, #926) or `failed` with a short reason, and the queue moves on; a request still queued a day after it was made is `expired`, one a stopped runner left `running` is `failed`.
   Each person may have 3 requests waiting or running.
   `GET /api/lab/runs` lists the requests without a report yet under `requests`, with their status; a done run is a row of `runs` as before.
   After a run is done (and its history pass, item 11) the runner writes its AI analysis beside the report (#792, `cmd/analyze`'s code, one call per run, `ANTHROPIC_API_KEY` from the runner's environment); without the key, on a model error or a failed check the run stays done and its file gets a `note` ("analysis not written: <reason>").
   The analysis stays withheld behind `L10_ANALYSIS_GATE_OPEN`, and `GET /api/lab/runs` does not return the note.
   The runner is scheduled (#876): the agents' tick (`scripts/agents/lab.sh`, every 6 minutes, in the background) runs it on the mvp clone's queue when a request is queued and no run holds the lock.
   It files one Triage bug (`E9`, ids and ages only) for a request queued over 2 hours or left `running` by a runner that died; the runner still runs by hand from the environment the monitor reads (its `data/compare` is the monitor's `COMPARE_DIR`).
   Metrics from the queue files alone (ids and times, no values): the share of requests that end `done`, the median minutes from `requested_at` to the done `updated_at`, and requests per manager per week.

6. `GET /api/lab/runs/<id>/preview` (#682, managers and admins) says what confirming a finished run would change, and applies nothing: each setting with its title and tip, the account's value and the proposed one, the account (one at a time, decision of 2026-10-20), the person, the numbers labelled "backtested, not a forecast", the fragility flags, and the text of the audit line.
   `needs_product_owner: true` (a core policy, or a key the catalogue does not know) or `stale: true` (the run is over 7 days old, the value it started from is not the account's, the account's value cannot be read, or the proposed value is now refused) gives `confirm_token: null`, and so does a run with no numbers for the proposal; `reasons` says why in plain words.
   The 7 days are `PREVIEW_MAX_AGE_DAYS` (`frontend/lib/labpreview.js`): the runner compares the last 7 days, so an older run has no day in common with the week after it.
   A run whose replay covered fewer than `PREVIEW_MIN_REPLAY_DAYS` (4 of 7, an assumption the product owner may change, #926) of its days also gives no token, `reasons` saying how many days were covered; a report written before #926 has no count, and the preview says "coverage unknown" and gives no token.
   `GET /api/lab/runs` and the preview's `backtested` carry `replay_days` and `window_days` (null for an older report); the apply refuses such a run like any run that is not confirmable, and the drop still records it.
   The preview's `backtested` also carries the run's `stress` block (#998, item 3): shown beside the numbers, never a reason to refuse, and the confirm token does not depend on it.
   The preview's `fragility` (#1017) carries `checks` (each checked setting with its cliffs), `cliffs` (all of them), `not_checked` (each setting with the reason) and a `note` naming them; like the stress, never a reason to refuse.
   "The account's value" is the shipped config in `frontend/content/lab-settings.json` until E8's tenancy gives a real one; mvp's BTC runs `config_btc.mvp.yaml`, which differs only in `gex_direction`, a core policy that never gets a token.
   The token is an HMAC, under `AUTH_SECRET`, of the run, the person, the account, both values and the 5-minute window it was issued in, so the confirm can recompute it and see that what is confirmed is what was shown.
   Reading a preview writes one audit line, `parameter_change_previewed`, naming the person, the account, the run and both values; a refused call writes none.
   `may_confirm` (#890) says whether this person may confirm for this account, with `may_confirm_reason` in plain words when not: a manager linked only to other accounts (#760) gets `may_confirm: false` and no token.
   It is the apply route's own check (`decisionRefusal`, `frontend/lib/labapply.js`: the role, then the account link), so the field and the apply's refusal cannot disagree; a user is refused by the preview itself, as before.

7. `POST /api/lab/runs/<id>/apply` `{"confirm_token"}` (#741, managers and admins) records the confirmed change, and applies nothing.
   The server recomputes the preview and refuses a token for another run, person or value, one over 15 minutes old (`CONFIRM_TOKEN_MINUTES`), a core policy (it names the product owner as the approver), a stale or out-of-range value, a run whose request is not done and a run already recorded (a token is used once).
   Success writes `data/compare/applied/<id>.json` once and one audit line, `parameter_change_recorded` (the person, the account, the run, old → new, the token's id), and answers `applied: false, recorded: true`, with the numbers labelled "backtested, not a forecast" and the risks beside them.
   The record itself changes nothing: no config file is written, no bot restarted, no order placed.
   **A recorded change reaches the running bot through a reviewed config pull request** (decision `../decisions/2026-11-20-lab-change-reaches-bot-by-pr.md`, #862): `cmd/labapply` checks it into a candidate, `cmd/labpr` opens the draft PR (item 10), a person's merge is the approval and the usual deploy restarts the bot; hot-reload stays a later story.
   It runs on the shipped configs only: per-account changes wait for E8's tenancy (until then a manager confirms for every account) and the legal answer on advisers (PRD §11, L10).
   A manager may instead **drop the proposal**: `POST /api/lab/runs/<id>/drop` (#890, managers and admins, the same role and account-link check) records the decision to leave the setting as it is.
   It writes `data/compare/dropped/<id>.json` once (the person as an 8-character hash, the account, the run and the time; no setting value and no amount) and one audit line, `parameter_change_dropped`, and applies nothing.
   A second drop answers that it is already recorded, a confirmed run cannot be dropped and a dropped one cannot be confirmed.
   The admin rule stays as it is: the apply and the drop accept an admin; whether to refuse one on an onboarded account (PRD §3) is open for a person until E8's tenancy defines one.

8. `cmd/labstats` (#824) is the lab's usage report, from its own files and read-only.
   Over the last 28 days (`-days`) it gives the requests made and the share ending `done`, `failed` and `expired`, the median minutes from `requested_at` to the done `updated_at`, and requests per manager per ISO week (an 8-character hash, never a name).
   It also counts the done runs with a recorded change (`applied/`), those with a dropped proposal (`dropped/`, #890), the share of done runs ending in a decision (recorded or dropped: the lab's metric), those refused as a core policy (`candidates/<id>/candidate.json`), and the AI analyses written (an `analysis.json` and no `note`), a count only.
   It counts the replay coverage of the done runs (#926), from the counts `cmd/labrun` copies from `report.json` into the done record: those under `compare.LabMinReplayDays` (the preview's floor, 4), those replayed on every day of their window (the metric: the share with full coverage), each with its share of the done runs, and those done before #926, with no count.
   It counts the done runs with every standard shock run for both configs (#998, `stress_shocks_base` and `stress_shocks_proposed` in the done record, copied by `cmd/labrun` from `report.json`), its share of the done runs (the metric; target ≥ 90 %, `compare.LabTargetFullStressPct`, an assumption), and those done before #998, with no count.
   Since #1092 that share is of the coin-settled (BTC, ETH) done runs; the USDC-settled (SOL, XRP) runs are counted apart (`linear_done`, `linear_full_stress`, `linear_full_stress_pct_of_done`, their own 90 % target), so they do not dilute it — their share stays 0 while the linear stress is not validated.
   A request file that cannot be read is counted as unreadable; no setting value, amount or account appears; Markdown or `-json`.
   The weekly usage report appends it as its "Lab usage" section (`scripts/agents/usage.sh`, `docs/operations.md` "Lab usage report").
   Targets, assumptions to confirm after the first four weeks of use: done share ≥ 90 % and median time to a finished run ≤ 30 min (`compare.LabTargetDonePct`, `LabTargetMedianMinutes`; the report says met, not met or too early to judge).

9. `cmd/labfollow` (#855) is the lab follow-up: after a recorded change went live, the run's numbers beside what the bot realised, read-only.
   A person gives the day the change reached the bot (`-live-from YYYY-MM-DD`: the day its pull request deployed, item 7); `-record-live-from` keeps it in `applied/<run id>.live`.
   It shows the settings changed (keys and titles, no value) and, in % of equity, the run's backtested return, worst week, largest drawdown and fees ("backtested, not a forecast"; return and fees scaled from the run's days to the window's).
   Beside them are the realised figures over `[live-from, live-from + days)` (default 7) from `perf.Summarize` on the P&L history and the journal's close fees ("realised, one short window"), and the gap in percentage points.
   The realised figures use the run's replay equity, the same basis as its report.
   "Too early to judge" while fewer than `-days` whole UTC days have passed, "no data" when the history has no point in the window; neither prints a gap.
   A realised worst week or drawdown deeper than the backtest's is flagged in words, and every follow-up ends with a line that a single week is not evidence.
   A missing record, or a live-from day in the future or before the record, exits 1 and writes nothing.
   The weekly usage report appends `-all` (every record with a `.live` day) as its "Lab follow-up" section (`docs/operations.md` "Lab usage report").
   Since #1050 nobody has to give the day: `-detect-live` reads it from the bot's journal (its `config_loaded` lines, the first start after the record running every changed key at its proposed value) before the section, and keeps it in `.live`; a day set by hand is kept.
   Not live yet, partly live (the keys still old) and an unreadable journal are said in words and write no day; a reverted change keeps its day and the follow-up's window ends when it went back.
   `cmd/labstats` counts the recorded changes, those live and those followed over a whole window (target 100 % followed, an assumption).
   Target for the gap: set after the first four recorded changes; only an assumption exists today.

10. `cmd/labpr` (#862) opens the draft pull request of a ready candidate, run by hand only (`docs/operations.md` "Lab candidates").
   Branch `lab/<run id>` from `origin/main` changes only the recorded values, in the shipped config and its twin (`config_btc.yaml` and `config_btc.mvp.yaml` stay different only in `gex_direction`; ETH, SOL and XRP have none, so their PR changes their one file), and the generated files `scripts/regen.sh` rewrites.
   The PR body carries the run id, the old and new values, the headline numbers in percentages labelled "backtested, not a forecast", the fragility flags, the risks, the requester as the 8-character hash and a line that the merge is the approval; no name, account or amount, and not the AI analysis.
   Since #998 the headline numbers include each standard shock's current and proposed return, lowest equity and highest maintenance margin, and the not-modelled line.
   A refused or missing candidate exits 2 and opens nothing, `-dry-run` prints the branch, the diff and the body and touches nothing, and a second run reports the PR already open (one per run id).
   It never merges, pushes to `main`, restarts a bot or sends an order.
   Metric: the count of lab PRs opened; guardrails: none touches a core policy without the product owner's approval reference, none has an amount or a name in its body.

11. The 12-week history (#982): a done run gets a second pass, so one calm week does not decide a change.
   The 7-day headline, its replay coverage and the confirm rules stay exactly as they are.
   After the 7-day comparison, `cmd/labrun` calls `cmd/compare` once more with `-history-into <run folder>` over the last `compare.LabHistoryWeeks` (12, fixed in code, an assumption) whole ISO weeks, Monday to the last Sunday that is over (`compare.LabHistoryWindow`).
   It runs `compare.RunWindows` by week (backtest and replay, each week from a flat book; stress not re-run) and writes the result into the run's `report.json` as `history` and into `report.md` as "History: week by week".
   Per source (backtest; replay where books exist) `history` holds the weeks run of the 12, the weeks the proposal did better, worse or tied, each config's worst week and largest weekly drawdown, and the weeks with no data, named and never filled: a missing week is never counted as a tie or as zero.
   `GET /api/lab/runs`, `/<id>` and the preview's `backtested` return `history` in percentages and week labels only (`historyOf`, `frontend/lib/lab.js`), labelled "backtested, not a forecast"; an older report returns `null`, and the preview's `history_note` says "the 12-week history was not run for this run".
   The history never refuses a token: it is shown beside the headline, and the confirm token does not depend on it.
   The pass is bounded by `-history-timeout` (`compare.LabHistoryTimeout`, 1 hour); past it the runner kills the whole process group (`compare.CommandRunner`), `go run`'s compiled child too, so a stopped pass never writes afterwards.
   A failure or a time-out leaves the run `done`, with `history_note` ("history not run: <reason>") in its request file; a done request with a history carries `history_weeks`, the weeks its backtest history ran.
   A week the backtest data has no day for is not run ("no backtest data between …"), so it is named in `missing` like a week without recorded books.
   The run is published `done` with its report marked `history_status` `running` (`compare.MarkHistory`) and its request `history_note` "history running"; the preview then says "the 12-week history is still being computed: look again later".
   A failed pass marks it `not_run` with the reason, and the preview says "the 12-week history was not run for this run: <reason>"; a written history removes the status.
   A runner that stopped mid-pass is recorded as not run by the next runner pass; the preview treats a status still `running` after 90 minutes as stopped.
   The AI analysis runs after the history pass (#1030), still one call per run, so it judges the change on the 12 weeks as well as the 7 days.
   Its check (`missing_caveat`, `docs/ai-analysis.md`) requires one sentence saying the 7-day result and the history disagree when the 7-day net return favours one side and the history's weeks better and worse the other, one naming the missing weeks, and, when the pass failed or timed out, one saying the history was not run (the analysis then reads the 7-day report).
   The run is published `done` and confirmable with `analysis_pending` in its request file; a runner that stopped before the analysis leaves the mark and the next runner pass makes the call (the agents' tick starts one for such a run even with nothing queued, `lab_queue.py action`), or notes why it could not, so no run silently goes without its analysis or its note.
   The lab follow-up (`cmd/labfollow`) and `cmd/labpr`'s body carry one history line (`compare.HistoryLine`): counts and percentages, or "not run".
   `cmd/labstats` reports the median minutes to a finished run before the history pass and with it, each against the 30-minute target, the done runs with a backtest history of 12 of 12 weeks (the metric) and those whose pass failed; a run whose pass is still running is counted apart, in neither median.

No page shows them yet: that waits for E9's UI prototype. The AI never changes a setting, and neither tool, route, queue nor runner applies one: a change takes effect only after a manager confirms it.

- [`lab-screens.md`](lab-screens.md) — the spec of the lab page for the prototype (#841): flow, comparison screen, states, copy, menu, phone, accessibility.
- [`example-analysis.md`](example-analysis.md) — a saved `analysis.md` (percentages and counts only), kept passing the checker by `tests/aianalysis_generate_test.go`.
