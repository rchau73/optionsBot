# Weekly usage report

Part of [Agentic development](../../AGENTIC.md).

Engagement is measured by itself too (#340, #341, #252, epic E13).
On the first tick of each Monday (UTC), [`usage.sh`](../../scripts/agents/usage.sh) runs the [usage report](../../README.md#usage-report) for the last complete ISO week in every environment whose clone has a non-empty `data/monitor/events.jsonl`.
It makes no Claude call, reads of the bots only the days in their `data/regime_history.jsonl` (the north star's running days, #801) and places no order.

1. `go run ./cmd/usage -events <clone>/data/monitor/events.jsonl -env <env> -week <week> -out <clone>/data/monitor/reports -alert` (from the agents' clone, so stable needs no newer code) writes `<week>.md` and `.json` in the clone and prints the engagement-drop check on its `DROPS` line.
   The report's **North star** section (PRD §7) counts that environment as a monthly active account when one of its bots ran on a day of the 30 and someone started a session in them, else under "visits without a running strategy" or "running without visits"; under 10 people `too few to judge`, no share; counts only. No drop rule and no comment line read it yet.
   **Why people left** (#947, `surveys.md` §3): `cmd/usage` reads the monitor's anonymous exit-reason counter, `exit_reasons.json` beside the events file (`-exits` names another), and prints one line per week for the report's week and the 3 before, also written at the top of `<week>.md` and as `why_people_left` in the JSON.
   Each line has the count per reason code, most first; from 5 answers in a week each count carries its share, under 5 counts only ("counts only, no shares"); a week without a count reads `no events`, never 0.
   A missing file says the count is off (`EXIT_REASON_COUNTS`, waiting for counsel's C4); an unreadable one is named and the rest of the report is written.
   The file holds weeks, codes and counts only (event plan §5), so nothing in the block can name a person; no drop rule and no comment line read it yet.
   **Device split** (#967, event plan §10): per device of a person's first `session_started` ever (`viewport`: phone, tablet, desktop; `unknown` only when someone has none), the week's new people, who opened the Overview, who was activated, the share and the median minutes.
   Then weeks +1 … +4 return per device, pooled over the 12 cohorts of "Retention by activation"; in `<week>.md` and as `device_split` in the JSON.
   The groups' new people add up to the week's "Activation in the first day"; under 10 people a group is `too few to judge` (counts, no share or median); a week with no events is in no base, never 0; "association, not proof" beside it; no drop rule and no comment line read it.
   **Notification bell** (#1005, event plan §11): for the report's week and the 3 before, the people who opened the bell, as a count and a share of the week's active people, the follows per `kind` and the people who followed at least one item; `cmd/usage` prints one line per week, also in `<week>.md` and as `bell` in the JSON.
   Under 10 active people a week is `too few to judge` (counts, no share); a week with no events reads `no events`, never 0.
   The share of Needs you items acted on within 7 days (#447, #1099): per week and `kind` (`survey`, `request_needs_info`), the people with a `needs_you_listed` and how many followed the same kind within 7 days of their first listing that week, then the share.
   Under 10 people listed it is `too few to judge` (counts only), a week whose 7 days end after the report reads `not yet`, and "association, not proof" is said beside it.
   A report with no `needs_you_listed` in its 4 weeks (events from before #1099) reads `not measured`, never 0 %.
   No drop rule and no comment line read it.
   Every event of the plan's §2 has a reader in the report or a reason on `tests/usage_reader_guard_test.go`'s allow-list (#1005); "What is opened" also counts panels closed, Details section jumps and the Overview's layer and unit switches, "Trust" the Download my data outcomes and the sign-in summaries per bucket.
2. When a key number fell, one `bug` issue `[E13] Engagement drop: <metrics> <week>` goes to **Triage**: every falling metric of every environment, counts and percentages only.
   Nothing is filed when an open issue, or one closed in the last 14 days, has an `[E13] Engagement drop:` title ending with that week.
   **Repeated pains** (#1031, `surveys.md` §4): the report's "Repeated pains" section (`repeated_pains` in the JSON, `internal/usage/pains.go`) counts distinct people per code over the report's week and the 3 before.
   It reads NPS "what to improve first" reasons (scores 0–8), the four answers' `hardest_to_find`, and the exit reasons while the anonymous counter is on (each count one person who left); a person counts once per code, `other` and `none` never.
   A code chosen by 5 people or more (`PainFloor`, an assumption fixed in code) is a repeated pain; under it the section says `below the floor` and nothing is notified.
   A repeated pain is one local notification per week (`usage_week.py pain-notice`; its text kept in `data/agents/usage/<week>/pains.notified`), with the code, the window and the count per environment (a live one: the share of the people who answered).
   Filing waits for legal review (publishing counts of consented answers in a public repository): only with `USAGE_PAIN_ISSUES=1` in `agents.env`, a person's switch, does `usage_week.py pain-issues` file one `agent:pm` + `agent:needs-human` issue `[E13] Repeated pain: <survey> <code>` in **Triage** per survey and code.
   It carries the code, its plain words (a fixed table, never the report's text), the window and the count, shares only for a live environment; no free text, id or amount.
   No second issue for the same title while one is open or was closed in the last 90 days.
   The body ends with `<!-- agent:pm-filed -->`, so `pm_answer.sh` never reads it as a person's message; a person's comment on it still reaches the PM agent.
   The check reads every environment whose report was written, even one with no event in the week (the fifth exit reason can arrive alone); when no environment has an event in the week the run stops before it, as for the rest of the report.
   Nothing of it reaches the E13 comment.
3. [`usage_week.py`](../../scripts/agents/usage_week.py) builds one comment, posted on the E13 epic: per environment, active users, the change against the week before, week-1 retention of the latest cohort, the curve of the latest cohort with 4 ended weeks, first answers found, activated in the first day, help used and help answers, the drops and the weeks with no events.
   Under the table, one **Retention by activation** line per environment (#818, event plan §9): the week-4 return of the activated and of the not activated, the cohorts of the last 12 weeks pooled, with "association, not proof" beside it ("activated come back 62 % in week 4, not activated 31 % (n = 14 / 22)"; a group under 10 is `too few to judge`; a live account gets the shares only).
   The curve (#607) is `flattening`, `falling`, `rising` or `too few to judge`, copied only from that fixed list.
   **Activated in the first day** (#620, event plan §8) is the week's new people who opened the Overview and then a worst-case view, a trade's reason or a tip or the assistant within 24 h: "8 of 12 (67 %, median 9 min)"; under 10 new people "too few to judge", a week without events "— (no events)"; the `activation` drop rule below reads it.
   It reads named figures only, so no user, session or amount field can reach GitHub.
   **Live accounts:** an environment whose `.env` has `DERIBIT_ENV=live` gets percentages only.

**Drop rules** (`internal/usage/drops.go`, fixed; `cmd/usage -alert-*` flags study them): weekly active users or help used (tips opened + videos played) at least 30 % under the mean of the 3 weeks before; the first-answers, manual-close or rebalance funnel's completion share at least 20 points under those weeks'.
The share of people who stopped coming back (`lapsed_share`, #569: active in the 4 weeks before, no visit in the week) at least 20 points over those weeks'; the issue names it "people who stopped coming back".
The share of new people activated in their first day (`activation`, #918, event plan §7 and §8) at least 20 points under the 3 weeks' pooled share, on 10 new people or more in the week and in that base; the issue names it "new people activated in their first day" and counts new people (the 20 points are an assumption from the first-answers rule, revisited after 12 weeks of data).
A base under 10 users (or 10 funnel starts, or 10 people active in the 4 weeks before, in the base and in the week) is `too few to judge`.
A week with no events is noted and left out of the base, never counted as zero.

A missing or empty events file, or one with no event in the week, is logged and skipped.
When no environment has events in the week nothing is posted and no marker is written; the week is looked at again at most hourly.
`data/agents/usage/<week>.done` marks the week done once the comment is posted; a comment that could not be posted is tried once more and then the week is done whatever happened.
Logs: `data/agents/usage/<week>/`.
Run ledger agent `usage`, outcomes `posted`, `skipped` or `failed`.
**Lab usage** (#824): for each environment whose clone has a lab queue (`data/compare/requests/`), `usage.sh` runs `go run ./cmd/labstats -compare <clone>/data/compare` and appends its Markdown as the "Lab usage" section of that environment's `<week>.md`, once (`lib.sh` `lab_section`; counts, shares and minutes only, a manager as a short hash).
It is not posted on GitHub; a failed run is logged and the report goes on. What it counts: [docs/product/lab/README.md](../product/lab/README.md), item 8.
It ends with the requests the agents' tick started in the last 28 days, the lines `lab.sh` writes to `data/agents/lab/started.jsonl` for that queue (`lab_queue.py count`).
**Lab runner on the tick** (#876, [docs/operations.md](../operations.md) "Lab runner on the tick"): [`lab.sh`](../../scripts/agents/lab.sh), started by the tick in the background, runs `scripts/lab_runner.sh` from the mvp clone when its queue holds a queued request and the runner's lock is free (a held lock → a "skipped" log line).
It files one `bug` `E9` `[E9] Lab queue stalled: …` in Triage for a request queued over 2 h or left `running` by a runner that died (ids and ages only; none while one is open; pure rules in `lab_queue.py`).
Run ledger agent `lab`, outcomes `ran`, `skipped`, `failed`. Tests: `test_lab.py` (the rules, and `lab.sh` end to end with the real `cmd/labrun`, a fake `cmd/compare` and `gh`).
**Lab follow-up** (#855): when the clone's `data/compare/applied/` holds a recorded change, `usage.sh` appends `go run ./cmd/labfollow -all -detect-live` as the "Lab follow-up" section, once (`lib.sh` `lab_follow_section`; percentages only, item 9), the same way.
`-detect-live` (#1050) first reads each record's live day from its bot's journal in that clone (the `config_loaded` lines: the first start after the record running every changed key at its proposed value) and writes `<id>.live`; a day already on file, set by hand or found before, is never overwritten.
The section opens with one line per record naming the environment and its state in words: live, not live yet, partly live (the keys still old), reverted (the day kept, the follow-up's window ending when it went back) or journal unreadable — keys only, never a value; only live and reverted write a day.
Tests: `test_usage.py` (the comment, the privacy rule, the dedup, the repeated pains, and `usage.sh` end to end on throwaway clones with stub `go`/`gh`), `tests/usage_test.go` (the drop rules on a six-week fixture) and `tests/usage_pains_test.go` (the repeated pains' counting and floor).

**Security digest and alerts** (#717): [`security.sh`](../../scripts/agents/security.sh), started by the tick on its own, reads each environment's audit trail (the running monitor's volume through `envctl.sh … cp`, only the audit files kept; else the clone's `data/monitor/`) and runs `go run ./cmd/security` (pure rules in `internal/security`; what they count and the alert rules: [frontend/docs/sign-in.md](../../frontend/docs/sign-in.md) "Security digest").
At most every 30 minutes (`SECURITY_ALERT_MIN`) it runs the alert check: each new alert is one Mac notification and one log line, its ID kept in `data/agents/security/<env>.alerts` so it is never raised twice.
On the first tick after a week ends it writes `data/agents/security/<week>/<env>/digest.md|json`, notifies its one-line headline per environment, and appends `digest.md` as the "Security" section of that environment's usage report `<week>.md`; `usage.sh` appends it too when it writes the report after the digest, and a report that has the section is left alone (`lib.sh` `security_section`).
A failed environment is retried once on a later tick, then `<week>.done` marks the week done.
Nothing of it is posted on GitHub (the repository is public): the digest and the alerts stay in the notifications and the local files.
Ledger agent `security`: a run per digest (`notified` or `failed`) and per check that raised an alert (`notified`, "N alert(s)").
Tests: `test_security.py` (`security.sh` end to end with the real `cmd/security`, a fake docker and osascript), `tests/security_digest_test.go` (one test per scenario of #717) and `tests/security_access_test.go` (the digest's "Access" line, one test per scenario of #919).
The "Audit retention" line (#1071, archives, MB, oldest age, share of the size limit) is tested in `tests/security_retention_test.go`.

**Assistant quality review** (#438): before its own report, `usage.sh` runs [`assistant_review.sh`](../../scripts/agents/assistant_review.sh).
In each environment with a non-empty `data/monitor/assistant.jsonl` it runs `go run ./cmd/assistantreview` (the private review files go to `<clone>/data/monitor/assistant_reviews/`) and posts `usage_week.py assistant-comment` on the E10 epic.
The comment holds the `<week>.summary.json` named counts and percentages only, percentages only for a live env.
Its table has the overdue rows (#704: open more than 7 days), as a share of the review list for a live env, and when any env has some a line says a person reads the private review list.
A week with no answers and no open rows posts nothing and writes no marker (looked at again hourly).
A comment that fails to post is retried once.
Done marker: `data/agents/assistant_review/<week>.done`.
Ledger agent: `assistant_review`.
Metrics and the review rule: [docs/product/assistant/README.md](../product/assistant/README.md#weekly-quality-review).

**Live golden-set run** (#536): after the quality review, `usage.sh` runs [`assistant_golden.sh`](../../scripts/agents/assistant_golden.sh).
In `ASSISTANT_GOLDEN_ENV` (default mvp), when its `.env` has `ANTHROPIC_API_KEY`, it runs `scripts/product/assistant_run.sh --env <env> --week <week>`: every golden question asked to the real assistant, graded and compared with the baseline.
It posts `assistant_golden.py comment` on the E10 epic: counts and percentages per category and the regressions named, never a question or an answer.
A regression is reported, not a failure; without the key nothing runs and no ledger line is written.
A failed run is tried once more; a comment that fails to post is posted once more from the stored summary, without asking the model again.
Done marker: `data/agents/assistant_golden/<week>.done`.
Ledger agent: `assistant_golden`.
Tests: `test_assistant_golden.py` (end to end on throwaway clones with stub `node`/`gh`).
Score, cost and baseline: [docs/product/assistant/README.md](../product/assistant/README.md#live-golden-set-run).
