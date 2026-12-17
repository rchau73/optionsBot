# internal/assistant

Folder notes for `CLAUDE.md` (the root file's trading rules apply here too).

```bash
go run ./cmd/assistantreview -log data/monitor/assistant.jsonl -week 2026-W44   # assistant quality review (#438): answers by kind, guard reasons, flag rates, helped / didn't help / no feedback with the helped share (from 10 responses, else "too few responses") and response rate (#579), the review list of flagged and dont_know answers, gap candidates by nearest help passage (helpkb.Search) → data/monitor/assistant_reviews/<week>.md|json (private: question text) + .summary.json (counts/% only, posted on E10 by usage.sh → assistant_review.sh) + .golden_candidates.jsonl (golden.jsonl untouched); no model, no network (docs/product/assistant/README.md "Weekly quality review")
go run ./cmd/assistantreview close -id <answer id> -how help_fix|golden_case|answer_was_right -ref "..."   # closes a review row (#704): one line in the private assistant_reviews/closures.jsonl, refused on an unknown id or how, an empty ref or a second closure; the review then marks each row "closed (how)" or "open N days", overdue (> 7 whole days) first, carries older unclosed rows (`internal/assistantreview/closure.go`) and adds flagged_total, closed, open, overdue, closed_by_how to .summary.json
bash scripts/product/assistant_run.sh --env mvp [--accept]   # live golden-set run (#536): frontend/scripts/assistant-run.mjs asks the real assistant (answerQuestion, lib/assistant/goldenrun.js) every golden question on its fixtures, paced, outside the per-person limit, its own log run.jsonl with every line test_run (never assistant.jsonl; cmd/assistantreview skips test_run lines) → answers.jsonl graded by assistant_golden.py against golden_baseline.json (> 10 pts down = regression, exit 1); no key → one message, nothing written (README "Live golden-set run")
```

- **`internal/assistant/guard`** — the E10 answer guard (#260), pure;
  - the monitor's `POST /api/assistant` (#191, `frontend/lib/assistant/`;
    - its panel on every signed-in page — Ask in the menu bar, Why? on trade rows sending the journal `seq` whose `/api/explain` facts become passages,
    - #408: Claude on the best help passages + the bot's journal events +
      (#427) its live page data as `live:<bot>/market|leg/<instrument>` passages from `/api/status`, `/api/positions`, `/api/strangles/payoff` (cached 10 s) +
      (#648) for a results question only (`asksAboutResults`) its `/api/performance?range=7d|30d` as `perf:<bot>/7d|30d` passages (`perfPassages`, cached 10 s, unknowns with the route's reason; golden `results` cases) +
      (#719) for an idle-book or unused-margin question only (`asksAboutIdle`) its book now as `live:<bot>/book` (`bookPassage`, golden `idle` cases):
      entries allowed or why not, IM against its limit, slots held, each vacant slot's latest skip — percentages and counts only,
      from the cached `/api/status` + `/api/positions` and the journal read, "unknown: …" when status is down +
      (#742) for a manager's or an admin's comparison question only (`asksAboutLab`; `labRuns` reads nothing for a user) the lab's latest runs as `lab:<run id>/headline` and requests not run yet as `lab:<request id>/status` (`labPassages`, cached 10 s, golden `lab` cases):
      return, worst week, drawdown and fees of current and proposed in percentages only, labelled backtested, a failed or expired request's reason, `lab:none` with no run; the analysis is never quoted ("not available yet" while the L10 gate is closed) +
      (#911) for an access question only (`asksAboutAccess`: why can't I, can I, who can, my role, permission, the Lab/Users/Audit page, manual close) the asker's own access as `you:role` and `you:can/<action>` (`accessPassages`, `lib/assistant/access.js`; golden `access` cases):
      built from the session's role and the role matrix (`lib/auth/routeRoles.js`), what the role may do or which roles may and that an admin gives another role, a manager's own linked account ids (`myAccess`) — nobody else's data, no username or email +
      (#983) for a what-could-I-lose question only (`asksAboutWorstCase`) the bot's `/api/summary` `worst_case` as `live:<bot>/worst-case` (`worstCasePassage`, cached 10 s, golden `worst_case` cases):
      each modelled one-day move with its signed result in % of equity, the DVOL, "a model, not a limit or a forecast", the options alone beside a perpetual — percentages only, "no open position" or the bot's reason instead of a figure +
      (#1097) for a balance question only (`asksAboutBalance`) the bot's `/api/balance` as `live:<bot>/balance` (`balancePassage`, `lib/assistant/balanceNow.js`, cached 10 s, golden `balance` cases):
      the balance in the route's unit (USDC for SOL/XRP), the changes today, 7 days, this month and since the start in the unit and %, net of transfers (count, dates, "not income"),
      "not known, may include them" when `transfers_known` is false, the months, the whole account incl. a perpetual — past, not a forecast; "unknown: <reason>" with no figure +
      (#877) for a hedge question only (`asksAboutHedge`) the bot's `GET /api/hedge` as `live:<bot>/hedge` (`hedgePassage`, `lib/assistant/hedgeNow.js`, golden `hedge` cases);
      #1051: with the breakout method on it says that method's facts (signal, side held, the price levels that flip, open or close it, the GEX shed still acting, its risks), never the delta band — `frontend/docs/assistant.md` "Hedge now, breakout method";
      #1118: with options off (hedge only) it says so first, and "no options", "back to options" and "income different" questions read it too — "Hedge now, hedge only"
    - — a mixed question gets its facts answered and only the advice declined with `Refusal`, `ANTHROPIC_API_KEY` in the monitor's `.env` or 503,
      Q&A logged in `data/monitor/assistant.jsonl`, `POST /api/assistant/flag`, `POST /api/assistant/feedback` (#579: "Helped"/"Didn't help", the asker only, two lines per answer), 30 questions/h per person;
    - #409: a question that reads as a report runs the request check — `lib/assistant/request.js`, the model's structured verdict checked server-side for what/where/evidence/not explained,
      evidence numbers by the guard's `ungrounded_number`, the bot's P&L history as `pnl:<bot>/<time>` passages → `needs_info` | `answered` | `draft`;
    - only the person's Send puts a draft in the private queue `data/monitor/requests.jsonl`, `POST|GET /api/assistant/requests`, 10 a day,
      merged with `requests_status.jsonl`, both gitignored and in the nightly backup, never GitHub; golden `request` cases)
  - runs its JavaScript twin `guard.js` (with `search.js`, the twin of `helpkb.Search`)
    — `frontend/__tests__/assistant-*.test.js` keep phrases, guard cases, golden set and search baseline equal to the Go side, so a change here changes both:
  - `Check(Answer{Text, Citations}, passages)` rejects with `no_citation` (unless the text is exactly a canonical reply: `DontKnow`, `Refusal`, `FallbackReply`), `unknown_citation`,
    `ungrounded_number` (a number/percentage/date in no cited passage; 0.30 = 30 %), `advice`, `forecast`,
    `points_to_document` ("see the guide": the assistant answers, never points to a document, #534),
    `language` (#565: under `minEnglishShare` (10 %) of the words are `englishWords`, the canonical replies left out — the lists read English only, so anything else fails closed; cases shared with the twin in `tests/testdata/assistant_language_cases.json`);
  - `Fallback` is the safe reply, naming no document;
    the monitor asks the model once more (with what failed) before it, for an answer rejected only for `ungrounded_number`, `unknown_citation`, `points_to_document` or `language` (`retryFeedback`);
    a question not in English sends its best help hits to the model even when none is close (`isEnglish`), so advice gets the refusal, not "I don't know".
  Phrase lists, the English word list and replies live in `phrases.go` only (counsel's L11 answer changes a list).
  The answer contract is `docs/product/assistant/contract.md` (needs legal review);
  - the golden set `docs/product/assistant/golden.jsonl` (#313, #258: categories with minimum counts, expected sources, `must_say`/`must_not_say`, refuse/dont_know)
    is checked by `tests/assistant_questions_test.go` (sources resolve to OptionStrategy.md headings or index passages, one question per tuned setting and per close reason `PlainReason` explains)
    and graded offline by `scripts/product/assistant_grade.py` (answers JSONL → score per category);
  - its coverage guard (#936, `tests/assistant_coverage_test.go`): every menu page, hedge term (`hedgeTerms`) and role needs a golden question citing its guide section, glossary tip or the guide's Roles section, or a line with its reason in `coverageAllowList`, which can only shrink;
  - `tests/assistant_guard_test.go` keeps the replies equal in the guard, the contract and the grader and checks every `must_not_say` is rejected.
