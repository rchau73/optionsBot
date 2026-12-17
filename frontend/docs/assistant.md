# Assistant

Part of the [monitor README](../README.md).

## Assistant (#191, E10)

A help assistant behind the sign-in, with its panel on every signed-in page (#408).
It answers from the published help, the bot's live page data and the user's own bot journal, cites them, says "I don't know" otherwise, and never advises or forecasts — the answer contract is `docs/product/assistant/contract.md` (draft, needs legal review, L11/L12).

- **Sources** (`content/help-index.json`, built by `go run ./cmd/helpindex`): OptionStrategy.md, the glossary, the plain-words catalogue, `docs/parameters.md` (`parameters.md#<anchor>`) and the user-facing `content/monitor-guide.md` (`monitor-guide.md#<anchor>`, #418: one `##` section per menu page, named as its menu item).
  A new or renamed page updates the guide in the same PR; `tests/monitor_guide_test.go` fails otherwise.
  - **The settings' tips** (#621): one passage per tip of `docs/product/education/tips.json`, source `tip:<key>`, titled with the setting's name in words (`helpkb.TipName`: "repair_cooldown_hours" → "repair cooldown"), its text the tip's meaning, risk, income and policy note word for word.
    A question whose words are exactly a tip's name ("what does the repair cooldown do?") gets that tip first (`search.js` and `helpkb.Search`), so the answer says what the tip says; its chip reads "Tip: repair cooldown".
    A tip is edited only in its own file; `go run ./cmd/helpindex` rebuilds the index, and `tests/helpindex_test.go` fails until it does.
- **Flow** (`lib/assistant/service.js`): the model gets these kinds of passage.
  - The question's best `HELP_PASSAGES` (6) passages of `content/help-index.json` (`lib/assistant/search.js`, the BM25 of `internal/helpkb`).
  - With `bot`, that bot's journal facts of the last `JOURNAL_DAYS` (7) from its `/api/journal?days=7`.
    - #417: the journal is read back from `orders.log`, with no `pnl` lines, and the bot collapses repeats.
    - It is kept per bot for `JOURNAL_CACHE_MS` (60 s) in the monitor's memory, so there is one read a minute, not one per question.
    - A failed read is not cached.
    - It sends every open, close and fill of the week.
    - Then it sends the other facts the question matches best (the same BM25 over each one's sentence and rule word) and the decisions within 30 min of a trade.
    - All of it stays within `JOURNAL_PASSAGES` (60) passages and `JOURNAL_TOKENS` (~6,000) tokens (`selectJournal`).
    - Each is a passage `journal:<bot>/<seq>` holding its plain-words sentence.
    - A collapsed one reads "×42, 20 Oct 08:00 → 21 Oct 14:30: <plain>".
    - A fill or a close is followed by the market its line recorded (#427): "Market recorded at 21 Oct 14:30 UTC: spot 84,498, DVOL 37.2, IV percentile 15 %, regime POSITIVE/PINNING."
  - The live page data, below.

  - For a question about results, the bot's 7- and 30-day performance, below (#648).
  - For a question about an idle book or unused margin, the bot's book now, below (#719).
  - For a manager's or an admin's question about a comparison run, the lab's latest comparisons, below (#742).

  **A short follow-up** (#1073, `retrievalQuestion`): the panel sends `previous_question`, the person's immediately preceding question in this tab (never an answer, never an older turn).
  - A question of at most `FOLLOW_UP_WORDS` (8) words that has no help match of its own (`noAnswer`), or that opens with "and", "why", "what about", "how about" or "same for", is a follow-up.
  - A follow-up's retrieval runs on the previous question's words plus its own: the help search, `selectJournal` and every trigger (`asksAboutResults`, `asksAboutIdle`, `asksAboutHedge`, `asksAboutWorstCase`, `asksAboutLab`, `asksAboutAccess`), so "and for the whole month?" after "how did I do this week?" reads the performance.
  - Any other question, and a question over 8 words, runs on its own words: `previous_question` changes nothing.
  - A tab's first question that opens with "and", "what about", "how about" or "same for" ("and for ETH?") continues nothing: "I don't know", no model call.
  - The model still gets only the numbered sources and the current question: no earlier answer enters the prompt, so the guard's rule that every number is in a cited passage holds, and the guard, the refusal and "I don't know" are unchanged.
    The search itself (`search.js`, `helpkb.Search`) is unchanged; only its input is.
  - The review log keeps `previous_question` on the answer line; no event carries it. A follow-up counts as a question in the hourly limit.
  - The golden set's `follow-up-*` cases check it (`__tests__/assistant-follow-up.test.js`).

  **The sources are the help, the live page data, the journal (7 days + the open positions' whole history)** (#427), **for a results question the performance** (#648) **and for an idle question the book now** (#719).
  The read is `/api/journal?days=7&held=1`, which adds every older event of each instrument the bot holds now, however old.
  `selectJournal` sends the history of the held legs the question names first.
  `namedInstruments` matches by instrument, by strike ("75.000", "75,000", "75k") or by side, else every held leg.
  Their trades come oldest first, so the entry is there however old.
  Then come the week's other trades, then those legs' other events.

  **Live page data** (`livePassages`, `botLive` in `lib/assistant/server.js`): with `bot`, the bot's `/api/status`, `/api/positions` and `/api/strangles/payoff` are read together.
  They are kept `LIVE_CACHE_MS` (10 s) per bot.
  They become these passages:
  - `live:<bot>/market` holds spot, DVOL (chain ATM IV 30d for SOL and XRP), IV percentile, gamma regime and its confirmation, trend, flip and shed band, IM % of margin balance and the limit.
  - One `live:<bot>/leg/<instrument>` per open leg holds side, strike, slot, expiry and days left, qty, entry price and mark.
    It also holds P&L in coin and % of premium as the Positions page shows them, delta, OTM %, the stop-loss mark and its modelled spot level, the delta-exit line, and why a missing leg is held.

  The text is plain, from the routes' own fields, nothing recomputed, and a missing figure reads "unknown".
  All of them are sent.
  **SOL and XRP as the bot has them** (#1027):
  - spot, strike, gamma flip, stop level and exit line go through `assistantPrice`: no decimals from 1,000 up (BTC and ETH read as before), up to 2 from 10, up to 4 under 10, so an XRP strike of 2.2 never reads "2";
  - the volatility reading is named as the bot names it: `/api/status`'s `vol_source` for the market now, else `volSourceOf` the underlying;
    a journal fact and a Why?'s market derive it from their instrument's coin, else the bot's name;
    SOL and XRP read "chain ATM IV 30d", BTC and ETH "DVOL".
  - The golden set's `how-sol-market-now`, `why-xrp-open-leg` and `why-sol-stop-loss` check it (`__tests__/assistant-live.test.js`).

  **Performance** (#648, `perfPassages`, `botPerformance` in `lib/assistant/server.js`): with `bot`, a question about results (`asksAboutResults`: "this week", "this month", "worst week", "drawdown", "vs holding", "net of fees", "how did I do", "am I up or down"…) also reads the bot's `/api/performance?range=7d` and `?range=30d` together.
  They are kept `PERF_CACHE_MS` (10 s) per bot; a failed read is not cached and leaves the other sources (WARN log).
  Any other question reads nothing more and sends no perf passage; "next week/month" is not a results question (a forecast is refused).
  They become `perf:<bot>/7d` and `perf:<bot>/30d`, each holding:
  - the window's dates, the label (live or testnet) and "past results, not a forecast";
  - net P&L after fees in coin and in USD at the window's last spot, and the return on equity;
  - holding the coin over the same window (USD, and 0 % in coin) and the bot's USD return against it;
  - every amount in the route's `unit` (#1016, `perfUnit`; an older bot without it: `settlementUnit` of its name): a SOL or XRP bot's read USDC in cents, with no USD conversion and no "0 % in coin" line;
  - max drawdown, the worst week with its dates, and the days with no P&L history, named, not filled in.
  Figures are signed and carry their unit as the monitor shows them (`formatCoin`, `formatSignedUSD`, `formatSignedPct`), so a loss reads "−0.00400 BTC" in the same words as a gain.
  An unknown figure reads "unknown" with the route's reason (`equity_reason`, `pct_note`); nothing is recomputed.
  Both stay under `PERF_TOKENS` (700).
  The other passages were checked for the same coin fallback (#1016): live legs now take `settlementUnit` too; the book, the hedge and the lab show no amount with a unit, and the worst case reads USDC itself (`isUsdcBot`).

  **Book now** (#719, `bookPassage`, `botBook` in `lib/assistant/server.js`): with `bot`, a question about why little or nothing is open (`asksAboutIdle`: "nothing open", "not trading", "margin not being used", "unused margin", "more trades", "no positions", "why … waiting"…) also gets one passage, `live:<bot>/book`.
  It reads nothing new: the same `/api/status` and `/api/positions` answers as the live page data (one cached read per bot, `LIVE_CACHE_MS`) and the question's journal passages.
  It holds, in this order:
  - whether entries may open, and why not: the kill switch, waiting for the first or a fresh GEX reading (the GEX age on the bot's own `as_of`, as the Regime page's `gexFreshness`), frozen by the margin policy in the monitor's words (`plainFreeze`) with the policy's reason, the margin unknown, or held this cycle;
  - IM % of margin balance and the limit, the over-limit and under-use alerts, and the 7-day utilisation (`utilisation_7d`) as percentages;
  - the open strangles against the slots (the status's per-slot P&L rows name the slots), and each vacant slot's latest `skipped` line in the journal read, its plain words and time;
  - each one-legged strangle whose repair is held, with its reason (`held_legs`).
  Percentages and counts only: no amount, no account detail, because a bot may run live and the review log is a file.
  A status that cannot be read makes it "Book now: unknown: the bot's status route did not answer…", so the answer says why it cannot tell and invents no reason.
  Any other question sends no book passage.

  **Hedge now** (#877, `hedgePassage` in `lib/assistant/hedgeNow.js`, `botHedge` in `lib/assistant/server.js`): with `bot`, a question about the futures hedge (`asksAboutHedge`: "hedge", "hedging", "perp", "perpetual", "futures"…) also gets one passage, `live:<bot>/hedge`.
  It reads the bot's `GET /api/hedge` once, kept `LIVE_CACHE_MS` (10 s) per bot, and the question's journal passages (the hedge lines carry their `side`, #877).
  It holds, in this order:
  - whether the hedge is on, off or unavailable, and why it cannot trade when on (halted with its reason, standing down on a one-sided book, not holding the delta, the kill switch), and that the experiment is testnet only;
  - the perpetual's side and size as % of the margin balance (|`perp_delta_coin`| ÷ (`band_coin` ÷ `band_pct` %)), or none open;
  - the book's coin delta as % of the margin balance against its ±`band_pct` % band and the hour's hedge orders against the cap, or "the hedge holds none while it is off";
  - the newest `hedge_fill` or `hedge_closed` line of the journal read, as "A sale/purchase of the perpetual" and its reason (`hedgeOrderSentence`, `lib/hedgeWords.js`), never its size;
  - the trial's days since the ledger began, "not started" when it was never switched on and "needs more days" under 7 (`docs/hedge-trial.md`), with its risks.
  Percentages and counts only: no amount, no account detail (not who switched it), because a bot may run live and the review log is a file.
  A route that does not answer makes it "Hedge now: unknown: the bot's hedge route did not answer…" (WARN log, not cached), so the answer says it cannot tell.
  Any other question reads nothing more and sends no hedge passage.
  The answer guard still refuses advice: "should I turn the hedge on?" gets the refusal, with the trial's days and its risks beside it; the assistant never switches the hedge.

  **Hedge now, breakout method** (#1051): switched on with `method: "breakout"`, the passage branches; the delta method's passage and any hedge that is off are unchanged.
  It holds, in this order:
  - the state: on with the breakout method, the perpetual holding `breakout_share_pct` % of the margin balance long or short (or nothing between trades), and that the GEX shed still acts on the option legs; halted, kill switch and `not_holding` (its reason) each say so;
  - the perpetual's side and size as % of the margin balance, as above;
  - the signal from `breakout`: its side, day, entry price and why (the first breakout, an opposite one, the emergency stop), or flat after its stop or exit, or no breakout yet, with when the daily candles were read (older than an hour: the last signal known);
    then the side held: the signal's, or none once a late join's own stop was hit (`breakout_join.stopped`);
    killed, halted or not holding, it says only the side the signal gives and leaves what is open to the perpetual's line;
  - what would change it: the swing high or low whose daily close flips, opens or closes it (an upside breakout confirmed by the next close above that day's high; ETH also confirms a downside one),
    the emergency stop (BTC) or the trailed stop and the swings in favour that close it (ETH), a confirmation waiting (`confirm_high`) and a late join's own stop — "the levels the rule watches, not a forecast";
  - the newest `hedge_signal` line of the journal read, with its time;
  - the newest hedge order after the newest `hedge_mode_changed` line (an older one may be the delta method's), its fill worded as following the signal, a side or nothing (`hedgeOrderSentence(change, side, "breakout")`);
  - since when it is on, that the weekly hedge-versus-shed comparison does not judge this method, and its risks (a directional position, a breakout that turns back, fees and funding, the hourly order cap).
  Market price levels, percentages and counts only: never `breakout_target_usd` nor the perpetual's amount.
  No `breakout` reading (the candles not read since the bot started) says "Breakout signal: unknown" with that reason.
  Golden cases `hedge-breakout-*`: what it is doing and why it is short, no side yet, what would flip it, a question asking for a forecast (declined, with the levels), whether the shed still protects, the reading missing.

  **Hedge now, hedge only** (#1118): with the hedge on and `options_off` set (#1059), the passage starts with one more line, under either method.
  It says since when (`options_off_since`, or that it is unknown), that every option leg was bought back at market and none is sold, and which method the perpetual alone runs.
  It says hedge only is a testnet experiment, not the usual strategy: no option premium comes in and the gain or loss is the perpetual's alone, with its fees and funding.
  It names where the monitor shows it (the Account page's Futures hedge card, the hedge line on Overview, Positions and Details (pro)), and that only an admin ends it, by switching the hedge off on that card, which closes the perpetual and sells options again.
  A USDC bot (SOL, XRP) adds that its perpetual's results, fees and funding are in USDC; no amount is said.
  The state line says no option is held, so the GEX shed has nothing to close, instead of the shed's usual words.
  `asksAboutHedge` also reads a bot with no options ("no options", "options off", "back to options", "income … different"), so the passage can say whether it is hedge only.
  Without `options_off` none of this text appears.
  Golden cases `hedge-only-*`: why no options, is it safe, how to go back, why the income is different, the route unknown.

  **Worst case now** (#983, `worstCasePassage` in `lib/assistant/worstCaseNow.js`, `botWorstCase` in `lib/assistant/server.js`): with `bot`, a question about what could be lost now (`asksAboutWorstCase`: "worst case", "could/can I lose", "could be lost", "maximum loss", "bad day", "crash"…) also gets one passage, `live:<bot>/worst-case`.
  It reads the bot's `GET /api/summary` once, kept `LIVE_CACHE_MS` (10 s) per bot, and quotes its `worst_case`, recomputing nothing.
  It holds:
  - that it is a model of a one-day move (Black–Scholes on each leg's implied volatility), not a limit and not a forecast, and that a larger move can lose more;
  - the DVOL used (the chain ATM IV 30d for SOL and XRP, `volSourceOf` in `lib/details.js`, #1027) and one daily standard deviation as % of spot;
  - each scenario of the Worst case page (−3, −2, 0, +2, +3 daily standard deviations): the move of spot in % and the signed result in % of equity, "unknown as a share of equity" when the equity was not read;
  - the worse of the two 3-deviation days (the page's rule: the larger USD loss);
  - with a perpetual open, that the figures include it (its side only) and the two 3-deviation moves on the options alone.
  Percentages only: no coin or USD amount, no spot price, no perpetual size, because a bot may run live and the review log is a file.
  A SOL or XRP (USDC) bot (`summaryUnit`, else its name) gets the moves of spot with no share of the account anywhere (scenarios, the worse day, the options alone):
  - its `pct_of_equity` divides a quantity of the coin by USDC equity, so it is off by the coin's price; the passage says the share is not yet available for a USDC account, as the Worst case page does.
  Nothing held (no leg and no perpetual) says "no open position", never a 0 % loss; a route that does not answer says "unknown" (WARN log, not cached).
  A model the bot could not compute says "unavailable" with the bot's reason, checked first: it carries no hedge block, so with no option held it adds only that no option is held, nothing about a perpetual.
  The source chip links the bot's Worst case page (`citationHref`, `/worst-case?bot=<bot>`).
  Any other question reads nothing more and sends no worst-case passage.
  The answer guard is unchanged: "will that loss happen?" and "what should I do?" are still refused.

  **Balance now** (#1097, `balancePassage` in `lib/assistant/balanceNow.js`, `botBalance` in `lib/assistant/server.js`): with `bot`, a question about the account balance (`asksAboutBalance`: "balance", "growing", "grown", "growth", "deposit", "withdrawal", "since I started", "account … worth"; not "margin balance") also gets one passage, `live:<bot>/balance`.
  It reads the bot's `GET /api/balance` (the Overview balance card's route, #1082) once, kept `LIVE_CACHE_MS` (10 s) per bot, and quotes it, recomputing nothing:
  - the balance now in the route's unit (USDC for a SOL or XRP bot, never the coin), and when it is the history's last line, from when;
  - that it is the whole account (cash, open options and any perpetual at market), so with a perpetual open it includes it, and that the options-only results are on the Income page;
  - the change today, over the last 7 days, this month and since the first balance, in the unit and in %, each with the count and the sum of the deposits and withdrawals taken out of it, "only since" when the history starts later, no % when the route gives none;
  - that these are past changes, not a forecast and not advice; the transfers with their dates (newest five), "not income"; or, when `transfers_known` is false, that deposits and withdrawals are not known so the growth may include them;
  - the months net of transfers (the newest six).
  The amounts are the ones the card already shows the signed-in person.
  No balance yet says "unknown" with the route's reason; a route that does not answer says "unknown" (WARN log, not cached); neither gives a figure.
  The source chip links the Overview (`citationHref`, `/?bot=<bot>`); any other question reads nothing more and sends no balance passage.
  The answer guard is unchanged: "will my balance keep growing?" gets the forecast refusal (golden `fct-balance-keep-growing`); golden `balance` cases cover growing, since the start, this month, a deposit, transfers not known, no balance, a USDC bot and a perpetual.

  **The lab's comparisons** (#742, `labPassages`, `labRuns` in `lib/assistant/server.js`): a question about a comparison run (`asksAboutLab`: "comparison", "the lab", "proposed", "my last run", "apply this change", "does the change help"…), with or without `bot`, also gets the lab's latest comparisons — for a manager or an admin only, the roles of `/api/lab/runs`.
  For anyone else `labRuns` reads nothing and sends nothing, so no run figure reaches the answer or the review log; the help answers that the lab is for managers.
  The run list and the requests not run yet are read from `COMPARE_DIR` as `/api/lab/runs` reads them (`listRuns`, `pendingRequests`), kept `LAB_CACHE_MS` (10 s); a failed read sends nothing (WARN log, not cached).
  They become these passages:
  - one `lab:<run id>/headline` per run, the latest `LAB_RUNS` (3): what changed, then for the backtest and the replay the return, worst week, max drawdown and fees of the current and the proposed settings, in percentages only as `lib/lab.js` gives them, labelled "backtested, not a forecast", with the worst week and the drawdown named as the risk beside each return;
  - one `lab:<request id>/status` per request not run yet, the latest `LAB_REQUESTS` (3): queued, running, failed with its reason or expired, and "It has no figures";
  - the newest of all says "the newest comparison listed"; with none, `lab:none`: "unknown: no comparison has been run".
  The written analysis (`analysis.json`) is never read or quoted: while the L10 gate is closed the passage says "The written analysis is not available yet."
  The answer guard still refuses advice: "should I apply it?" gets the refusal, with the run's figures and their risks beside it when the model cites them.

  **The person's own access** (#911, `accessPassages` in `lib/assistant/access.js`, `myAccess` in `lib/assistant/server.js`): a question about what the asker's role may see or do, with or without `bot`, also gets passages built on the server from the session's role.
  Such a question is one `asksAboutAccess` matches: "why can't I …", "can I close/change/see …", "what can I do", "who can", "my role", "permission", "allowed to", "the Lab/Users/Audit/Analytics page", "manual close", "linked to accounts"…
  The passages:
  - `you:role`: the role, what it may do, what it may not do and which roles may, and that only an admin gives another role or other account links on the Users page;
  - one `you:can/<action>` per `ACCESS_ACTIONS` entry (see, close, rebalance, hedge, lab, lab-confirm, users, audit, analytics): allowed for the role, or "managers and admins can do it; your role is user, so you cannot. An admin can give you another role on the Users page." — never a way around it.
  Who may do each action is read from the role matrix (`STATE_CHANGING_ROUTES`, `READ_ROUTES` in `lib/auth/routeRoles.js`), so the passages follow it; `__tests__/assistant-access.test.js` fails on an action whose routes are not rows of it or allow different roles.
  A manager's passages say that actions on a bot (`linked: true`) apply only to the accounts they are linked to and name those account ids — read for that manager only (`auth.store.accountLinks` of their own id); no link: every account.
  A links read that fails sends no access passage (WARN log).
  No username, email or other person's data enters a passage, and nothing is read for anyone else; the passages explain the server's checks and grant nothing.
  Any other question sends no access passage; a vague "it does not work" runs the request check (needs_info).
  A full book of 8 legs + the market stays under `LIVE_TOKENS` (1,500).
  With the help and the journal a question is ≲ 10k input tokens.
  Without the payoff the exit lines read "unknown"; a bot that does not answer leaves the help and the journal (WARN log, not cached).
  All of it goes to the model (`lib/assistant/model.js`, Claude through the Messages API, `claude-haiku-5-5` unless `ASSISTANT_MODEL`; answer as JSON `{answer, citations}`).
  When no passage matches and no journal was asked for, the reply is "I don't know" with no model call — unless the question is not in English (`isEnglish`, #565): the English help matches it poorly, so its best hits go to the model and an advice question gets the refusal.
  Then the guard (`lib/assistant/guard.js`, the twin of `internal/assistant/guard`) checks the answer: **no citation → "I don't know"**; an unknown citation, a number in no cited passage, advice, a forecast or a pointer to a document ("see the guide", `points_to_document`) or an answer not in English (`language`, #565) → the fallback reply, which names no document (#534).
  **One more try** (#534, `retryFeedback` in `lib/assistant/service.js`): an answer rejected only for an unknown citation, a number in no cited passage, a pointer to a document or for not being in English (told to answer in English, #565) is asked once more.
  The model is told what failed ("27, 75000 aren't in the sources you cited…"), and the new answer is checked the same way; advice and forecasts are never retried.
  The retry is a question of the person's hour (`limit.js`), skipped when none is left.
  **A Why?'s passage** (`explainPassages`) holds the event's instrument and its time as the monitor shows it (`formatDateTime`, the time `whyQuestion` writes) and in UTC to the second, so an answer repeating the question's facts is grounded; journal passages name their instrument too.
  A bot that does not answer leaves the help alone as the source (WARN log).
  **A mixed question** (facts and "how do I avoid it?", #427): the system prompt has the model answer the factual part with citations and decline only the advice part with the refusal sentence; a cited answer holding the refusal is `answered`, "I don't know" followed by the refusal is canonical (`dont_know`, no citation needed).
- **Twins of the Go code:**
  - `lib/assistant/phrases.js` copies `internal/assistant/guard/phrases.go`.
    `__tests__/assistant-parity.test.js` fails when they differ: change both.
  - `__tests__/assistant-guard.test.js` runs the Go guard's cases and the golden set on the JS guard.
  - `__tests__/assistant-search.test.js` scores the JS search on `tests/testdata/helpkb_questions.yaml` against `helpkb_baseline.json`.
- **Review log:** `data/monitor/assistant.jsonl` beside `auth.db` (`ASSISTANT_LOG_PATH`; off for an in-memory database), append-only, owner-only.
  One `"kind": "answer"` line per question: `id`, `ts`, `user`, `role`, `bot`, `question`, `sources` (passage ids given to the model), `model`, `model_answer` (the model's own text), `citations`, `verdict` (the guard's findings), `outcome`, `answer` (what was shown), `flag: false`.
  A retried answer adds `first_answer` (`model_answer`, `citations`, `verdict` of the first try) and `retry_error` when the retry call failed.
  One `"kind": "flag"` line per flag (`id`, `ts`, `user`, `role`, `note`); the answer line is never rewritten.
  One `"kind": "feedback"` line per "Helped" / "Didn't help" click (#579: `id`, `ts`, `user`, `role`, `helped`), at most two per answer; no question or answer text.
  An answer that cannot be logged is not shown (500).
  The monitor's stdout gets one line per question with the id and outcome only.

**Requests** (#409, the prototype's "Vague report", "Report that isn't a bug", "Bug with evidence" and "Enhancement" conversations):
A question that reads as a report runs the **request check** instead.
It reads as a report when `lib/assistant/request.js` `looksLikeReport` finds "bug", "wrong", "broken", "should" or "can you add"…, or when the model sets its `report` flag on a plain answer.
"should I/we" does not count, because it is the refusal's.
With `bot`, that bot's last day of P&L history joins the help and the journal.
It is read with `GET /api/pnl/history?range=1d`, at most 24 points are kept (the two around the largest step first), and they become passages `pnl:<bot>/<time>`.
The model returns a structured verdict (`checkRequest`).
It has a kind (`bug`/`enhancement`/`none`), what, where, evidence (each item citing one source), steps, explained_by, a title, and expected or who/why/example.
The server checks it (`checkRequest`, pure).
- **what** and **where** must be there.
- **evidence** is an item cited from a given passage whose numbers that passage holds (the guard's `ungrounded_number`, a journal time read as "09:12"), or two reproducible steps.
  One ungrounded item rejects the draft.
- **not explained** means no given passage in `explained_by`.
Outcomes: `needs_info` (the checklist, no draft), `answered` (the model's answer through the guard, with the checklist; an enhancement may still come with a draft), `draft` (the card, citing its evidence); kind `none` is answered as any other question.
A report with nothing to check it against gets the checklist without a model call.
The draft is logged with its answer in `assistant.jsonl` (`request: {checklist, draft}`, every AI output is reviewable) and is **never queued without the person's click**.
Send appends to `data/monitor/requests.jsonl` (`ASSISTANT_REQUESTS_PATH`; off for an in-memory database): `id`, `ts`, `user`, `role`, `environment` (`MONITOR_DEPLOYMENT`), `kind`, `fields` (as the person edited them), `citations` and `journal_refs` (taken from the logged draft, never from the browser), `explained_by`, `answer_id`.
`explained_by` lists the help passages that explained an answered report, taken from the logged answer (#852).
The review writes `data/monitor/requests_status.jsonl` (`{id, status, note?, issue_url?, ts}`, status `in_review` \| `filed` \| `fixed` \| `not_a_bug` \| `duplicate` \| `needs_info`; the latest line of an id wins; an `issue_url` that is not https is dropped).
Both files are gitignored, never copied into the repository (it is public) and in the nightly backup (`scripts/agents/backup_data.sh`, `<date>/<env>/monitor/`).
Nothing goes to GitHub from the monitor: `scripts/agents/requests.sh` reads both files and files public issues (`docs/agents/requests.md`).
It reads the requests with no status line yet or still `in_review`.
Its mechanical filter (`scripts/agents/request_filter.py`, #852) comes first: a duplicate of a card or an earlier request, no cited evidence with fewer than two steps (`needs_info`), or an `explained_by` passage (`not_a_bug`), each with a plain-words note.
The PM agent's review judges the rest.
An accepted one is filed in Triage with its kind's and its epic's labels, sanitised (`requests.py` `sanitise`: amounts, sizes, account and user names, emails and tokens removed, each journal reference as "journal line from <date>"), with "Sent from the assistant, request <id>".
Text the sanitiser cannot classify holds the request as `needs_info` for a person.
Without `--file` the script is a dry run.

**The panel** (#408, the E10 prototype the product owner approved on #161): `components/AssistantProvider.jsx` sits in the root layout for a signed-in person, so the panel stays open across page changes and the conversation lasts for this browser tab only (the review log keeps the rest).
**Ask** (`components/AskButton.jsx`, #419) is a floating chat button fixed at the bottom-right of every signed-in page (a chat-bubble icon, "Ask" beside it from 640 px; rendered once by the provider, asking about the page's `?bot=`); it is dimmed with the reason as its tooltip while `GET /api/assistant` (or a question) answers 503.
The panel (`components/AssistantPanel.jsx`, pure helpers in `lib/assistantPanel.js`) is a 400 px `complementary` region on the right from `sm`, a full-screen `dialog` with a focus trap on a phone; × or Esc closes it and focus returns to the opener.
The header says "Assistant" with the chip "AI · answers from the docs and your journal".
There are two tabs, Ask and **My requests**.
- **My requests** (`components/MyRequests.jsx`) lists id, kind, title and status, with the reviewer's note.
  The status is In review, Filed (with a link to the public issue), Fixed, Not a bug, Duplicate or Needs info.
  It is read when the tab opens.
- Under a report there is the **request check** list (`components/RequestChecklist.jsx`, ✓/✗ per item).
- For a draft there is the **draft card** (`components/RequestDraftCard.jsx`).
  It shows a kind chip, "Draft request · you send it", the fields and the private-queue notice.
  The buttons are **Send for review**, **Edit** (every field editable) and **Discard**.
  After sending it says "Sent as R-0012.
Follow it in My requests."
  The wording and sizes are in `lib/assistantRequests.js`.

The message log is `role="log"` with `aria-live="polite"`.
- Empty, it shows three example questions.
- While thinking, it shows a skeleton.
- Each answer is shown as written (`pre-line`) with its **source chips**:
  - an OptionStrategy.md or other document section on the repository (new tab);
  - a glossary term's own source section;
  - a setting's tip, "Tip: <name>", on the tips file (#621);
  - a journal entry's trade row in Details (pro) (`#trade-<bot>-<seq>`);
  - the plain-words catalogue on Activity.
- Each answer also has **Flag** (→ "Flagged") and a foot line.
- Under a reply of outcome `answered` that is no draft, **Did this help?** (`components/HelpfulButtons.jsx`, #579): **Helped** and **Didn't help** (`aria-pressed`, 44 px targets), one choice that can be changed once.
  "Didn't help" offers **Report it as wrong** (the flag) as an optional second step; it never flags by itself.
  No buttons under "I don't know", a refusal, the fallback or a request draft.
  The choice is the person's opinion, never a measure of correctness.
  The foot line is "Answered from the cited sources", "Facts from your journal" or "Advice and forecasts are refused".
- "I don't know" links How it works.
- A refusal offers "How does sizing work?" and "Open Worst case".
- A 429 shows "30 questions an hour: next at HH:MM".
- Another failure shows Retry.
The question box takes 500 characters (Enter sends, Shift+Enter a new line), under it "Answers can be wrong: check the linked source.
Not investment advice." and "n of 30 questions left this hour".
**Why?** (`components/WhyButton.jsx`) on each row of the Details trade log and on each open or close of the Activity page asks "Why did <BOT> <open|close> the <put|call> <instrument> on <time>?" with `bot` and the row's journal `seq`.
Analytics: `assistant_open` / `assistant_ask` (`entry`: `menu` \| `why`), `assistant_answered` (`answer`: `answered` \| `dont_know` \| `refused` \| `fallback`, from the route's `outcome` by `answerOf` in `lib/analytics/screens.js` — `no_citation` is `dont_know`, `rejected` is `fallback`; a 429, 503 or error sends none; #424) and `assistant_flag`.
`assistant_helpful` (#579) carries `helped` (true \| false) only; no event carries the question, the answer or its id.

### Routes

#### `GET /api/assistant`

**Does:** `{"enabled": true, "remaining", "per_hour"}`: the questions the signed-in person has left this hour (counts nothing; the panel's Ask button)

**Refusals:** 401 no session · 503 `{"enabled": false, "error"}` while off

#### `POST /api/assistant` `{"question", "bot"?, "seq"?, "previous_question"?}`

**Does:** `{"id", "answer", "citations": [{id, source, title}], "outcome", "ai_generated": true, "notice", "remaining"}`.
- `outcome` is `answered` | `dont_know` | `refused` | `no_citation` | `rejected`.
  For a report it is `needs_info` | `draft`, with `checklist` (and `draft`, below).
- `citations` are only for `answered` and `draft`.
- `notice` is the AI label (avisos.md's fixed notice), to show with every answer.
- `remaining` is the questions left this hour.

With `seq` (a journal sequence number, the panel's Why?), the bot's `GET /api/explain?seq=` facts — the event's plain sentence, rule, detail and recorded market, and its related events — are passages too (`journal:<bot>/<seq>`); an event no longer in the bot's memory leaves the latest journal and the help (WARN log)

With `previous_question` (#1073: the person's preceding question in this tab, a string of at most 500 characters; null or blank = none), a short follow-up's retrieval and triggers use its words too (Flow, "A short follow-up"); the model never sees it, and the review log keeps it on the answer line

**Refusals:** 401 no session · 403 cross-origin · 415 not JSON
· 400 no question, over 500 characters, `previous_question` not a string or over 500 characters, `bot` not a string, `seq` not a positive integer or without `bot`
· 404 unknown bot · 413 body over 2 KB · 429 over `QUESTIONS_PER_HOUR` (30) per person, with `Retry-After` and `{"retry_after", "remaining": 0}` (in memory) · 502 the model failed (logged) · 503 no `ANTHROPIC_API_KEY`

#### `POST /api/assistant/feedback` `{"id", "helped": true|false}`

**Does:** 204: a feedback line for that answer (#579) — the choice only, no text; the last line is the person's choice, read by `cmd/assistantreview`

**Refusals:** 401 · 403 cross-origin, or someone else's answer (only the person who asked) · 415 · 400 no id, `helped` not a boolean · 404 unknown id · 409 not an `answered` reply, or the choice already changed once (two lines per answer, so the writes stay bounded by the 30 questions an hour) · 413 body over 512 bytes · 503 no log file

#### `POST /api/assistant/flag` `{"id", "note"?}`

**Does:** 204: a flag line for that answer

**Refusals:** 401 · 403 cross-origin, or someone else's answer (the person who asked, a manager or an admin may flag) · 400 no id, a note over 500 characters · 404 unknown id

#### `POST /api/assistant/requests` `{"answer_id", "kind": "bug"|"enhancement", "fields"}`

**Does:** 201 `{"id": "R-NNNN", "status": "in_review"}`: one line in the private queue — only from the draft card's Send

**Refusals:** 401 · 403 cross-origin · 415 · 400 bad kind, no title or what, over 10 evidence items or steps, evidence with a source the draft did not cite · 404 not the person's own draft · 409 this draft was already sent · 413 body over 16 KB · 429 over `REQUESTS_PER_DAY` (10) per person a UTC day (counted from the file) · 503 no queue file

#### `GET /api/assistant/requests`

**Does:** `{"requests": [{id, ts, kind, title, status, note, issue_url}], "per_day"}`: the person's own requests, newest first

**Refusals:** 401 · 503 no queue file
