# tests

Folder notes for `CLAUDE.md`: all tests live here (package `tests`), not next to the source.

Notable files:
- `strategy_run_test.go` (end-to-end `Strategy.Run` against a fake exchange), `margin_policy_run_test.go` + `risk_test.go` (margin policy end to end and its pure rules),
  `gateway_test.go` (real `Gateway` against a mock Deribit WebSocket),
- `restart_invariance_test.go` (#220: boots twice on one book with a held stop, a shed anchor, a shared strike and IM in the startup band, through main's restore paths
  — no order, same slots, holds kept; a new restore path belongs in it),
- `marketdata_test.go`, `gex_manager_test.go`, `orderlog_test.go`, `state_test.go`, `config_test.go`, `backtest_*_test.go`.
- `usability_kit_test.go` (#202, #646): the E3 usability kit runs from the file alone, keeps participant data out of its templates, and its answer keys match `cmd/monitor-demo`
  — the profit key (section 6) against the no-flag demo, the losing-scenario keys (section 6b) against `-scenario mixed` and `-scenario drawdown`, a failure naming the scenario and the fact.
  The round scorer's own tests, `scripts/product/test_score_usability.py` (#701), read the kit's template, so a changed table fails there;
  they also cover `--findings` and the free-text column (#810) and check that `docs/usability/round-1-run-sheet.md` quotes the kit's script word for word.
- `usability_keys_test.go` (#727): every figure in the kit's fenced `key` blocks equals `cmd/monitor-demo`'s value, per scenario and question; a stale key fails naming both.
  It checks `frontend/test/demoScenarios.json` (#743, the demo's answers per scenario for `scenario-answers.test.jsx`) against the same keys; `-args -update-scenarios` rewrites it from the demo (`-only-scenarios=hedged` just those, keeping the rest, #827).
  `monitor_demo_scenarios_test.go` covers `-scenario hedged` (#827): the hedge on at `/api/hedge`, the worst case = the options alone plus the perpetual's share, a hedge trade as the Last action, an unknown scenario refused;
  and `-scenario frozen` (#975, the kit's section 6d): idle `risk_frozen` from a journal line, a one-sided book, the stop-loss as the Last action, no order sent.
  `-scenario comprehension` (#1048) is there too: everything a task of the E11 comprehension test asks about is on the screen, puts alone can be closed by hand, and the figures hold still.
  `usability_round_test.go` runs `scripts/usability_round.sh` on a copy of the layout with stub `go`, `npm`, `npx` and `curl`.
- `accounts_json_test.go` (#655): `cmd/accounts -check -json`/`-out` — decoded with unknown fields refused, no key material, key id, client id or scope string in it, the status file owner-only and atomic.
- `prd_decisions_test.go` (#464): the PRD's decision log is one file per decision in `docs/product/decisions/`; the old rows are all there and each file is complete.
- `docs_line_length_test.go` (#463): no prose line over 400 characters in a tracked `*.md` (tables, code, link targets exempt); files that still have some are listed with a reason and a count that can only go down.
  `scripts/docs/reflow.py write FILE` puts one sentence per line, `compare REF FILE` lists every sentence of the old file missing from the new one (empty = nothing lost).
- `agentic_docs_test.go` (#461): `AGENTIC.md` is the overview and `docs/agents/*.md` one file per agent;
  every link and quoted section reference to them resolves, the overview indexes every agent file, no prose line over 400 characters in them
  (the one-off "nothing lost" check was retired after it merged).
- `tips_coverage_test.go` (#492): every `config.Tunables()` key has a tip in `docs/product/education/tips.json` and every glossary term has `short` + `risk_income`;
  no sentence over 25 words, no jargon word without a glossary entry, no promised return; a new tunable needs its tip in the same PR.
  A range quoted in a tip must equal the catalogue's `Min`/`Max` (#1115); `parameter_tips_audit_test.go` keeps the audit table `docs/product/education/parameter-tips.md` equal to the catalogue.
- `assistant_coverage_test.go` (#936): each page of `frontend/lib/menu.js` (bar and admin pages), each `hedgeTerms` term, each role of `frontend/docs/users-and-roles.md` and each `notificationTerms` term (#950) has a golden question citing its source passage;
  a failure names the item; an item in `coverageAllowList` (alphabetical, a reason each) passes until it gets a question, then must leave the list.
- `help_numbers_test.go` (#981): every figure in the glossary, tips, captions, empty states, confirm notes and monitor guide has a line in `testdata/help_numbers.json` naming its source
  (a setting, a Go or JS constant, a pattern, or `example:` with a reason); a stale value, an untied figure or a line whose quote left the text fails, naming it.
  The rules of the lines are at the top of the test (a figure that claims several values names every source); a new figure in the help needs its line in the same PR.
- `tip_placement_test.go` (#728): `docs/product/education/tip-placement.md` has a section per menu page, every term and setting in it has a tip, every video id is in `videos.json`, keys are in order and nothing is dropped (placed or listed with a reason); a problem names the page and the key.
- `personal_data_inventory_test.go` (#647): `frontend/docs/personal-data.md` names every column of `auth.db` (from `store.js`) with a purpose and a retention, no column that is gone, every audit action of `lib/audit.js`;
  a new column or audit action needs its row in the same PR.
- `evidence_hedgetrial_test.go` (#678): the weekly report's futures hedge trial — one test per ticket scenario, the 7-day boundary and the live account's counts-only section; the verdict's table of outcomes (#780).
- `evidence_futures_test.go` (#1045): the futures hedge counted in the weekly evidence — one test per ticket scenario (hedge fills against `/api/income`, an open perpetual, no hedge, breakout, live % only);
  not rebuilt, the reconciliation and the track record.
- `evidence_pack_test.go` (#700): the evidence pack equals its source files; a loss's headline matches a gain's with the numbers masked; a live account has no amount; no output holds a promised return.
- `evidence_gaptrend_test.go` (#820): the gap over 12 weekly reports — a table of verdicts (stable, drifting by sign and by range, thin, partial / not-comparable / no-gap weeks), the summary's figures, the Markdown, the pack's rows and the live account's percentages only.
- `evidence_sample_test.go` (#772): every pack figure with a number and every weekly headline figure carries its sample; a thin one reads "too few to conclude" with its days, its number still shown; the floors at their boundary.
- `evidence_settings_test.go` (#1026): settings changes from the journal's `config_loaded` lines — one test per ticket scenario (a change marked, a plain restart, an old journal), the track record, trend and pack rows, the direction live row's source, the trial end equal in Go and Python.
- `evidence_hedgeonly_test.go` (#1061): hedge-only weeks in the weekly evidence — one test per ticket scenario (whole week, part, the hedge switched off, no hedge-only time unchanged, journal not read), the track and trend column, and the A/B (both arms, % only, excluded weeks named).
- `pipe_guard_test.go` (#683): no workflow step, script or git hook pipes a failing command into a filter (`tee`, `head`, `grep`, …) without `pipefail`, unless its left side only prints or `# pipe-ok: <why>` explains it.
- `ledger_coverage_test.go` (#722): every `scripts/agents/*.sh` opens and ends a run (`run_begin`/`run_end`) or is on `ledgerExempt` with a reason; every agent name is in `runs.py`, `docs/agents/run-ledger.md` and `scripts/agents/CLAUDE.md`.
- `lab_follow_test.go` (#855): `cmd/labfollow` — one test per ticket scenario (full window, too early, no data, worse than the backtest, bad input exits 1 writing nothing, read-only with no value, amount or name printed), and the `.live` day with `-all`;
  the weekly report's "Lab follow-up" section is in `scripts/agents/test_usage.py`.
  `lab_live_test.go` (#1050): the live day read from the journal — one test per ticket scenario (live, not merged, only some keys, set by hand, reverted), an unreadable journal, `[]` keys, the labstats counts.
- `lab_linear_stress_test.go` (#1092): a SOL/XRP lab run's stress — the fixed sentence and reason code with no figure, a BTC outcome never kept as SOL's, BTC/ETH unchanged, `cmd/labstats` counting linear runs apart.
- `lab_pr_test.go` (#862): `cmd/labpr` — one test per ticket scenario with a fake git/gh runner (no network) on `testdata/lab_pr_candidate.json`, the twins kept in step, nothing private in the body, the exit codes.
- `claude_docs_test.go` (#460): the root `CLAUDE.md` is under 25 KB and indexes every folder file; no prose line over 300 characters (the split's one-off "nothing lost" check against a frozen copy was retired after it merged).
