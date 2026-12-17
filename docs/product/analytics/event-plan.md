# Analytics event plan (E13)

**Status:** plan (#192); the collector exists (#193: `POST /api/events`, `frontend/lib/track.js`, `frontend/README.md` "Analytics") and accepts exactly this file's events and properties — anything else is refused whole (400). Consent can be set through `GET`/`POST /api/consent` and a survey answer stored through `POST /api/survey` (#363); the one-time consent notice and the Account › Privacy switch ask it (#577, `frontend/docs/analytics.md`). Instrumented (#424): every signed-in page sends `screen_viewed` (one `screen` per page of `frontend/lib/menu.js`) and the assistant panel its four events — only for a person whose stored answer is yes (the monitor reads it from `GET /api/consent` when a page loads; not asked or no sends nothing). The in-product surveys (NPS, the four answers, the exit survey) and their wording, triggers, caps and data rules are in [`surveys.md`](surveys.md) (#251, #297).

**Rule in one line:** an event says *what a person looked at or did*, never *what the account holds*. No amount, size, price, P&L, margin figure, instrument name, secret or email can travel in an event — the allow-list below is the only set of properties the collector accepts, and `tests/event_plan_test.go` checks this file against that rule.

## 1. Questions the data must answer

Every event answers at least one of these. An event that answers none is not collected. The weekly usage report (`cmd/usage`, #295, README "Usage report": `data/monitor/reports/<week>.md|json`, counts and shares only) answers each question in the section named in the last column.

| ID | Question | Feeds | Answered in (`cmd/usage`) |
|---|---|---|---|
| Q1 | How many accounts are active each month — a person visited at least once while a strategy ran? | PRD §7 north star (product phase) | "North star" (#801: environments with a strategy-running day — a non-seeded line in a bot's `data/regime_history.jsonl` — and a `session_started` in the 30 days; visits without a running strategy, running without visits; no new event) and "Active users" (day, week, 30 days; by role and environment) |
| Q2 | Do people come back: weekly and monthly cohort retention of signed-in users? | PRD §7 retention | "Weekly cohort retention" (+1 … +12 weeks, each cohort's curve `flattening`, `falling`, `rising` or `too few to judge`, #607: PRD §7's "curve flattens by month 3"), "Active users", "Lapsed" (#569: people with a `session_started` in the 4 weeks before and none in the week, by role and weeks away; counts only, from the same consented events, no new event or property), "Activation in the first day" (#620, §8), "Device split" (#967, §10: week +1 … +4 return per device of the first session) |
| Q3 | Which parts of the monitor do people actually use, and which do they never open? | E3 investor view, E13 engagement | "What is opened" (panels opened and closed, never-opened panels, drill levels, filters, page views per screen, Details section jumps, the Overview's layer and unit switches), "Notification bell" (#1005, §11: people who opened it, follows by `kind`, people who followed; #1099: Needs you items acted on within 7 days, by `kind`) |
| Q4 | Can a new person answer E3's four questions within 5 minutes without help (what it holds, making or losing, worst case, why the last trade)? | E3 5-minute test | "First answers within the first session" (share, median `elapsed_ms`), "Activation in the first day" (#620, §8: time-to-value), "Device split" (#967, §10: activation per device of the first session) |
| Q5 | Which help (tips, videos, empty-state text) is used, and does it resolve the question without a person? | PRD §7 self-service understanding, E11, E10 | "Help" (tips, videos played/completed, share helped), "Education" (#642: per active person, resolved share against the assistant, tips to rewrite), "Assistant" (opened and asked per entry, replies per kind, flagged), "Notification bell" (#1005, §11: follows by `kind`; #1099: the share of Needs you items acted on within 7 days) |
| Q6 | Are the state-changing flows (manual close, rebalance) understood — how often is one started, previewed, cancelled or confirmed, and do they fail? | E7 roles, guardrails | "Manual close funnel", "Rebalance funnel" |
| Q7 | Do people trust what they see: how often is the page stale, errored or signed out under them? | guardrails, E6 | "Trust" (stale data per source, sign-outs per reason, Download my data per outcome, sign-in summaries per bucket) |
| Q8 | Why do people stay or leave: NPS, its coded reason, and every exit's coded reason (`surveys.md`)? | PRD §7 retention (every cancellation gets a coded reason), E13 churn | "Why they stay or leave" (#342: each survey's shown/answered/dismissed and response rate, NPS bands and the score from 10 answers, coded why, came for / hardest to find, exit reasons with the top 3) |
| Q9 | Do people activated in their first day come back more often than those who are not (does time-to-value predict that a person stays)? | PRD §7 north star and retention, E3, E11 | "Retention by activation" (#818, §9: each cohort's activated and not activated and their weeks +1 … +4, pooled week 4 in the E13 comment; an association, not proof; no new event) |

**Are users stopping?** The engagement-drop alert (§7) answers it every week from Q1, Q2 (the lapsed share), Q4, Q5 and Q6.

## 2. Events

Every event carries the envelope (§3) plus its own properties. Property names are the allow-list's (§4); an event with a property not listed there, or with a value outside its rule, is refused whole by the collector (400, nothing stored).

| Event | Trigger | Properties | Answers |
|---|---|---|---|
| `account_change_notice_seen` | the Active sessions dialog shows a change to the person's account they had not seen (#1077): an admin reset their password, a reset link set it, their role changed or all their sessions were signed out; one per change, its kind only, never a name, a role or the time | `change` | Q3, Q7 |
| `assistant_answered` | the panel shows the monitor's reply to a question (status 200; a limit, an error or the assistant being off is no reply) — its kind only, never the question, the answer or their ids (#424) | `answer` | Q5 |
| `assistant_ask` | a question is sent from the panel; never its text | `entry` | Q5 |
| `assistant_flag` | the person flags an answer as wrong; never the answer or its id | — | Q5, Q7 |
| `assistant_helpful` | the person who asked clicks "Helped" or "Didn't help" under an answer (#579) — the choice only, never the question, the answer or its id; their opinion, not a measure of correctness | `helped` | Q5 |
| `assistant_open` | the assistant panel opens: the menu bar's Ask, or Why? on a trade (E10, #408) | `entry` | Q5 |
| `consent_answered` | the person says yes to usage analytics, on the one-time notice or the Account › Privacy switch (#577); sent only after the yes is stored, so a no is never an event (the no totals come from the Analytics page's server-side consent counts) | `consent` | Q1, Q8 |
| `consent_notice_shown` | the one-time consent notice was shown and answered yes (#577); sent with that yes, never before it (the shown totals come from the server-side consent counts) | — | Q1, Q8 |
| `data_stale_shown` | the page shows a stale or failed-poll badge | `source` | Q7 |
| `details_section_jump` | a link of the Details (pro) page's section bar, or the Overview's futures hedge line (#666), is followed (#405) | `section` | Q3 |
| `details_trade_expand` | a trade row of Details (pro) is opened to its detail row (#405) | — | Q3 |
| `drill_opened` | a row is expanded to its detail (strategy → slot → leg → orders) | `level` | Q3, Q4 |
| `filter_changed` | a filter or grouping of Open positions changes (which one, not its value) | `filter` | Q3 |
| `first_answers_seen` | in the first session, the KPI strip, the open positions, the worst-case figure and the last trade's reason have all been on screen | `elapsed_ms` | Q4 |
| `help_resolved` | the person answers "did this help?" under a tip or video | `tip_id`, `video_id`, `helped` | Q5 |
| `manual_close_cancelled` | the dialog is dismissed without sending | `side` | Q6 |
| `manual_close_confirmed` | the person confirms the close | `side`, `last_leg` | Q6 |
| `manual_close_opened` | the manual-close dialog opens for a leg | `side`, `allowed` | Q6 |
| `manual_close_result` | the close request returns | `side`, `outcome` | Q6, Q7 |
| `my_data_downloaded` | Account › Download my data returns (#750): the file was saved (`ok`), refused at 3 downloads an hour (`refused`) or failed (`error`); counts only, never the file or its counts | `outcome` | Q3, Q7 |
| `needs_you_listed` | the bell's list (dropdown or `/notifications` page) shows a Needs you item of a kind counted on the badge (`survey`, `request_needs_info`) for the first time in this browser (#1099); its kind only, never its text, id, a request number or a time; the ids already reported stay in the browser's local storage, never sent (a cleared browser may report an item again; the report counts a person once per kind per week) | `kind` | Q3, Q5 |
| `notification_followed` | the person follows an item of the bell (opens the question, My requests, the public issue, or Why?); its kind only, never its text (#447; with `needs_you_listed`, the share of Needs you items acted on within 7 days, §11) | `kind` | Q3, Q5 |
| `notifications_opened` | the bell's list opens: its dropdown, or the `/notifications` page on a phone (#447) | — | Q3 |
| `overview_layer_toggle` | a layer pill of a bot band's price chart is toggled (#404) | `layer` | Q3 |
| `overview_unit_toggle` | the overview's P&L chart switches between Coin and USD (#404) | `unit` | Q3 |
| `panel_collapsed` | a collapsible panel is closed | `panel`, `open_ms` | Q3 |
| `panel_expanded` | a collapsible panel is opened | `panel` | Q3, Q4 |
| `rebalance_confirmed` | the person confirms the real rebalance | `outcome` | Q6, Q7 |
| `rebalance_previewed` | the rebalance dry run is shown | `outcome` | Q6 |
| `screen_viewed` | a signed-in page is shown (one `screen` per page of the menu, `frontend/lib/analytics/screens.js`, #424, and `analytics` for the admin Analytics page, #445, whose view also carries its `topic`, #473, sent again when the topic changes); `login` is in the list but never sent (signed out, no consent known) | `screen`, `topic` | Q1, Q2, Q3 |
| `security_summary_seen` | the Active sessions dialog shows the person's sign-in summary (#803): the wrong passwords typed for their username since the previous sign-in as a bucket, never the count above 1, a name or the times; no property on a first sign-in (no count is shown) | `failed_since` | Q3, Q7 |
| `session_started` | first page load after sign-in, or after 30 min without an event | `entry_screen`, `viewport` | Q1, Q2 |
| `signed_out` | sign-out, or the session expired and the page went to `/login` | `reason` | Q2, Q7 |
| `survey_answered` | the person sends a survey: NPS with at least a score, the four-answers card or the exit reason; free text never travels here | `survey_id`, `score`, `reason_code`, `came_for`, `hardest_to_find` | Q4, Q8 |
| `survey_dismissed` | the card is closed or the exit question skipped (one click) without an answer | `survey_id` | Q8 |
| `survey_shown` | an in-product survey card or the exit question is shown (`surveys.md`: frequency caps, never in the first 14 days) | `survey_id` | Q8 |
| `tip_opened` | a contextual tip (E11) is shown for longer than 1 s | `tip_id`, `screen` | Q5 |
| `video_completed` | a how-to video reaches 90 % | `video_id`, `watched_ms` | Q5 |
| `video_played` | a how-to video starts | `video_id` | Q5 |

What is deliberately **not** an event: each poll of the bot API, mouse movement, scrolling, keystrokes, text typed anywhere (the sign-in form included), hovering over numbers, and anything the bot itself does (that is the journal's job, not analytics).

## 3. Envelope (every event)

| Field | What | Why it is safe |
|---|---|---|
| `event` | the event name from §2 | — |
| `ts` | UTC time, rounded to the second | stored in UTC like every other file; shown in BRT only in reports |
| `user_id` | pseudonymous id (§5) | not the username, not the email |
| `session_id` | random id per browser session, new after 30 min idle | cannot be linked to a person without `user_id` |
| `role` | `admin`, `manager` or `user` (E7) | coarse, needed to split usage by role |
| `environment` | `stable` or `mvp` | the deployment, not the account |
| `app_version` | the monitor's release tag or commit | ties a behaviour change to a release |

Never in the envelope: IP address, full user agent, referrer URL, query strings (filters live in the URL), the Deribit account or client id.

## 4. Property allow-list

The only properties an event may carry. Every one is an enumeration, a flag, a count of milliseconds or an id from the product's own help catalogue — none can hold a free-text value or a number about money.

| Property | Type | Allowed values |
|---|---|---|
| `allowed` | bool | whether the rule allowed the close when the dialog opened |
| `answer` | enum | `answered`, `dont_know`, `refused`, `fallback` (the kind of the assistant's reply: a cited answer, "I don't know", the refusal, the safe fallback) |
| `came_for` | enum | `holding`, `income`, `worst_case`, `last_action`, `none` (E3's four answers) |
| `change` | enum | `password_reset`, `password_reset_by_link`, `role_changed`, `signed_out_everywhere` (the kind of a change to the person's account made by someone else, #1077, `frontend/lib/accountChanges.js`) |
| `consent` | enum | `yes`, `no` (the person's analytics answer, #577; only a yes can be sent) |
| `elapsed_ms` | duration | milliseconds since `session_started`, capped at 1 h |
| `entry` | enum | `menu`, `why` (the assistant panel's opener: the menu bar's Ask, or Why? on a trade) |
| `entry_screen` | enum | `monitor`, `login` |
| `failed_since` | enum | `0`, `1`, `2_4`, `5_plus` (wrong passwords since the previous sign-in, as a bucket, #803) |
| `filter` | enum | `bot`, `strategy`, `type`, `moneyness`, `group_by` |
| `hardest_to_find` | enum | `holding`, `income`, `worst_case`, `last_action`, `none` |
| `helped` | bool | `true`, `false` |
| `kind` | enum | `survey`, `request_needs_info`, `bot_event`, `request_status`, `whats_new` (the kind of the bell's item followed, or listed under Needs you — `survey`, `request_needs_info` only, #1099; `frontend/lib/notifications.js`) |
| `last_leg` | bool | whether the leg was its strangle's last (the slot is re-entered) |
| `layer` | enum | `sma` (before the TradingView chart), `sma9`, `sma21`, `swings`, `flip`, `median`, `strikes`, `breakout`, `hedge`, `signals` (the layer toggled) |
| `level` | enum | `strategy`, `slot`, `structure`, `leg`, `orders` |
| `open_ms` | duration | milliseconds, capped at 1 h |
| `outcome` | enum | `ok`, `refused`, `error`, `timeout` |
| `panel` | enum | `account`, `positions`, `held`, `others`, `trades`, `activity`, `pnl`, `pnl_coin`, `orders` (the `monitor.panel.*` keys) |
| `reason` | enum | `user`, `expired`, `refresh_failed` |
| `reason_code` | enum | `value_unclear`, `losses`, `too_complex`, `price`, `trust`, `switched`, `steady_income`, `easy_to_follow`, `saves_time`, `clear_risk`, `explains_trades`, `trust_numbers`, `helpful_answers`, `hard_to_find`, `missing_feature`, `other` (`surveys.md` §4) |
| `score` | enum | `0`, `1`, `2`, `3`, `4`, `5`, `6`, `7`, `8`, `9`, `10` (strings: the NPS score) |
| `screen` | enum | `overview`, `income`, `worst_case`, `positions`, `how_it_works`, `activity`, `account`, `details`, `login`, `analytics` (one per page of the menu, #424; the admin Analytics page, #445) |
| `section` | enum | `positions`, `hedge`, `held`, `trades`, `orders`, `others` (the Details (pro) sections) |
| `side` | enum | `call`, `put` |
| `source` | enum | `bot_api`, `account`, `pnl_history` |
| `survey_id` | enum | `nps`, `answers`, `exit` |
| `tip_id` | catalogue id | `tip.` + a key of `frontend/content/glossary.json` in letters and `_` (e.g. `tip.gamma_flip`, `tip.stop_loss`); an id not in the glossary is refused (#300); never generated from data |
| `topic` | enum | `usage`, `delivery` (the admin Analytics page's topic, #473; only with `screen` `analytics`) |
| `unit` | enum | `coin`, `usd` (the unit picked) |
| `video_id` | catalogue id | a key of `frontend/content/videos.json` (e.g. `video.read_summary`); an id not in it is refused (#300) |
| `viewport` | enum | `phone` (< 640 px), `tablet` (< 1024 px), `desktop` |
| `watched_ms` | duration | milliseconds, capped at 10 min |

Rejected properties and why: instrument name (it carries the strike, a price), quantity, premium, P&L, margin figures, equity, the bot's currency balances, error messages (free text that can echo a number or a token), filter values (a strategy id is fine but a search box later would not be), the leg's delta or DTE (position detail, not usage), a survey's free text (the NPS "anything else" and the exit `other` box: personal data, kept in `auth.db` beside the user and deleted with them, never in an event — *needs legal review*, `surveys.md` §6).

## 5. Identity, consent, retention

- **Pseudonymous user id:** `user_id` = HMAC-SHA256 of the user's row id in `auth.db` (E7) with a per-environment `ANALYTICS_SALT`, first 16 hex characters. The salt lives in the environment's `.env` beside `AUTH_SECRET` and never in an event or a log. No email, username or IP in any event. Reports count ids; mapping an id back to a person needs the salt and the users table, which only an admin holds — used only to honour a deletion or access request.
- **Consent:** analytics is off until the person says yes once, on a short notice after sign-in ("help us improve the monitor: we record which screens and help you use, never amounts or positions"), with *Yes* and *No* equally prominent. The answer is stored on the user (not a cookie) and can be changed at any time in the account menu. *No* means no event is sent at all — not a reduced set. *(needs legal review: whether LGPD art. 7 legitimate interest or GDPR art. 6(1)(f) would allow strictly first-party usage analytics without consent; until a lawyer says so, consent is required.)*
- **Opt-out:** turning analytics off stops collection from the next event; already-collected events stay until retention ends unless the person asks for deletion.
- **As built (#363):** `POST /api/consent {"consent": true|false}` (signed-in, same-origin) sets the answer on the user's row and writes an `analytics_consent_changed` audit line (the person and the new value only); `GET /api/consent` reads it (null = never answered). *No* makes `/api/events` and `/api/survey` answer 403 at once, and the reply says events already stored stay until the person asks for their deletion. The screens (#577): a one-time notice above the page for a signed-in person whose answer is null (Yes and No alike, no close button, never on sign-in or reset), and a switch on the Account page's Privacy card; the words are in `frontend/lib/analytics/consent.js`.
- **Retention:** raw events are kept 13 months (enough for a year-over-year cohort), then deleted by a daily job; aggregated reports (counts per week and cohort, no `user_id`) may be kept longer. *(needs legal review: the 13-month period and whether aggregates count as anonymous under LGPD art. 12.)*
- **Deletion and access on request:** an admin removes every event of a `user_id` (and the user's consent record) within 15 days of the request, and can export them for an access request. Deleting a user in `auth.db` deletes their events in the same step. *(needs legal review: LGPD art. 18 / GDPR arts. 15 and 17 deadlines and the request channel.)*
- **Storage:** append-only JSON lines in `data/monitor/events.jsonl` on the environment's own monitor volume (stable and mvp separate, like `auth.db`), written by the monitor's server — the browser posts events to a same-origin route that checks the session, the consent flag and the allow-list, and drops anything else. No third-party tracker, SDK, pixel or CDN script; nothing leaves the host. Not archived with the trading history and never read by the bot.
- **How the monitor enforces these promises** (#296, `frontend/lib/analytics/retention.js`; commands in `frontend/README.md` "Analytics"):
  - *Retention:* `EVENT_RETENTION_DAYS` (395) is the one place the period is set. `pruneEvents` runs when the monitor starts and then every 24 h. It removes the lines older than the period and logs an `events_pruned` audit line with the kept and removed counts. A line without a readable time is kept, counted and logged at WARN; it is never deleted on a guess.
  - *Deleting a user:* `AuthService.deleteUser` removes the user's row (the consent is a column of it) and their sessions first, then every line with their `user_id` (`events_deleted`). If that second step fails, it logs at ERROR, writes an `events_delete_failed` audit line and tells the admin to retry with the CLI using the row id.
  - *A request from a person:* `node frontend/scripts/analytics-user.mjs export|delete <username>` (`--row-id <n>` for a user already deleted). It reads `auth.db` without writing to it. It prints counts and the export path only, never an event, and writes an `events_exported`/`events_deleted` audit line. It does not change the person's consent answer: to stop collection, the person says no or the admin deletes the user.
  - *Every rewrite is atomic:* the kept lines go to a temp file (mode 0600, flushed to disk), which is renamed over `events.jsonl`. A crash therefore leaves the old file or the new one whole, never a partial file.
- **Surveys** (`surveys.md`): the survey events carry codes only. A survey's free text is personal data: it is kept in `auth.db` beside the user (`survey_answers`, #363), deleted with them, and never sent in an event; `cmd/usage` reads events only (`tests/usage_free_text_test.go`). Deleting a user, by an admin or by the person (Account menu › Delete my account, #543), also deletes their exit answer (`surveys.md` §3). *(needs legal review: the survey consent, the free text's retention and an anonymous exit count, questions C1–C6 in `surveys.md` §6.)*
- **Anonymous exit count** (#947, `surveys.md` §3, off unless `EXIT_REASON_COUNTS=on`, waiting for counsel's C4): not an event.
  When a person who said yes to analytics deletes their own account after picking an exit reason, the deletion adds 1 to `data/monitor/exit_reasons.json` under (ISO week, `reason_code`) before it deletes their events and answers.
  The file holds `{"weeks": {"2026-W48": {"price": 2}}}` only: no `user_id`, session, username, free text or time finer than the week; a code outside the exit list is counted as `other`.
  Weeks older than `EVENT_RETENTION_DAYS` are dropped when it is next written; a count that cannot be written is an ERROR log and never delays or blocks the deletion.
  `cmd/usage` reads it as "Why people left" (`docs/agents/usage.md`).
- **Access:** only admins read raw events; managers and users see aggregates at most. *(needs legal review: whether a processing record or a DPIA is required before beta customers, and who is the controller once customers bring their own accounts — E8.)*

## 6. How this file is kept true

- `tests/usage_reader_guard_test.go` (#1005) fails, naming the event, when an event of §2 is read by no section of `internal/usage` and is not on its allow-list with a one-line reason (today: `consent_answered` and `consent_notice_shown`, whose totals come from the server-side consent counts, which also see the no's).
- `tests/event_plan_test.go` reads the tables above and fails when an event uses a property not in §4, when a property's name or type could carry an amount, a size, a price or a secret, or when an event answers no question of §1.
- A new event or property is added here first, in the same PR that instruments it, and must pass that test.
- The §2 and §4 tables, and their copies in `frontend/lib/analytics/plan.js` and `internal/usage/plan.go`, are in alphabetical order (#465): a new row goes in its place, not at the end, so two PRs do not collide.

## 7. Engagement-drop alert ("are users stopping?")

`cmd/usage -alert` (#341, #252) compares each week with the 3 weeks before it. `scripts/agents/usage.sh` runs it every Monday and files one `[E13] Engagement drop: <metrics> <week>` issue in Triage when a key number falls (docs/agents/usage.md "Weekly usage report"). The alert rules are fixed in `internal/usage/drops.go`:

| Metric | From | Drop when |
|---|---|---|
| weekly active users | Q1 "Active users" | ≥ 30 % under the mean of the 3 weeks before |
| help used (tips opened + videos played) | Q5 "Help" | ≥ 30 % under that mean |
| first answers found (with ÷ first sessions) | Q4 | completion share ≥ 20 points under the 3 weeks' pooled share |
| manual close (confirmed ÷ opened) | Q6 | ≥ 20 points under |
| rebalance (confirmed ÷ previewed) | Q6 | ≥ 20 points under |
| lapsed share (lapsed ÷ people active in the 4 weeks before, #569) | Q2 "Lapsed" | ≥ 20 points **over** the 3 weeks' pooled share (rising is bad); under 10 people in either base is too few |
| activation (activated in the first day ÷ new people, §8, #918) | Q2, Q4 "Activation" | ≥ 20 points under the 3 weeks' pooled share; under 10 new people in the week or in the pooled base is too few |

The activation threshold (20 points) is an assumption, taken from the Q4 completion rule; revisit it after 12 weeks of data.

A base under 10 users (or 10 funnel starts, in the base weeks and in the week) is "too few to judge" and raises nothing. A week with no events is noted and left out of the base, never counted as zero; a week with no events itself raises nothing. The issue and the epic comment carry counts and percentages only (percentages only for a live account).

## 8. Activation (time-to-value, #620)

Does a new person reach a useful answer early, and how fast? `cmd/usage` answers it in "Activation in the first day" (Q2, Q4) from events this plan already collects: no new event or property.

- **New person:** their first `session_started` ever falls in the week (the cohort's rule, Q2).
- **Activated:** within 24 h of that start (`usage.ActivationWindow`), a `screen_viewed` with `screen` `overview`, then one of these steps:
  - a risk / worst-case view: `screen_viewed` with `screen` `worst_case`;
  - a trade's reason: `assistant_open` with `entry` `why` (Why? on a trade), or `details_trade_expand`;
  - a tip or the assistant: `tip_opened`, `assistant_open` with `entry` `menu`, or `assistant_ask`.
- **Time-to-value:** minutes from that first `session_started` to the step; the week shows the median.
- **Weeks:** the report's week and the 11 before it (`usage.ActivationWeeks`), each with new people, how many opened the Overview, how many were activated, the share, the median and the first step of each activated person.
- **Small base:** under 10 new people (`usage.ActivationMinUsers`) the week is `too few to judge`: no share and no median.
- **Missing weeks:** a week with no event at all is noted and left out, never counted as zero.
- **Alert:** §7's `activation` row (#918) raises a drop when the week's share falls 20 points or more under the 3 weeks before's pooled share; it is in the Analytics page's **Needs your attention** and the `[E13] Engagement drop` issue.

Only people who said yes send events (§5), so a person who did not accept analytics is in no figure; counts and shares only, never a `user_id`.

## 9. Retention by activation (Q9, #818)

Does reaching a useful answer in the first day go with staying? `cmd/usage` answers it in "Retention by activation" (Q9) by joining §8's rule with the cohort table (Q2): no new event or property.

- **Cohorts:** the report's week and the 11 before it (`usage.ActivationWeeks`); a cohort is the new people of the week (first `session_started` ever, as Q2).
- **Split:** each cohort into *activated* (§8's rule, unchanged: within 24 h, the Overview and then a step) and *not activated* (everyone else of the cohort).
- **Came back:** a person of a group with any accepted event in week +1, +2, +3 and +4 after the cohort's week (`usage.ActivationReturnWeeks`) — the cohort table's "active"; counts and the share of the group.
- **Small group:** under 10 people (`usage.ActivationMinUsers`) a group is `too few to judge`: its counts, no share.
- **Not ended:** a later week that has not ended reads `not yet`, never 0.
- **Missing weeks:** a cohort week with no event at all is noted and left out; a later week with no event at all reads `no events` — no count, and it is in no base.
- **Pooled:** per later week, the cohorts whose week has ended and had events, summed per group; the E13 weekly comment carries the week 4 line ("activated come back 62 % in week 4, not activated 31 % (n = 14 / 22)", shares only for a live account).
- **Association, not proof:** said beside every figure — a person curious enough to activate may also be one who stays.
- **No alert:** §7's drop rules do not read it.

Only people who said yes send events (§5); counts and shares only, never a `user_id`.

## 10. Device split (#967)

Do people who start on a phone activate and come back as often as people on a desktop (E12's phone work)? `cmd/usage` answers it in "Device split" (Q2, Q4, Q9) from the `viewport` of `session_started` (§4): no new event or property.

- **Device:** the `viewport` of a person's first `session_started` ever — `phone` (< 640 px), `tablet` (< 1024 px) or `desktop`; fixed for that person, later sessions on other devices do not change it (`usage.Devices`).
  A first session without a viewport counts under `unknown`, listed only when someone is in it, so the groups always add up to the week's new people of "Activation in the first day".
- **Activation:** §8's rule, unchanged, for the report's week: per device, new people, who opened the Overview, who was activated, the share and the median minutes to value.
- **Came back:** per device, weeks +1 … +4 (`usage.ActivationReturnWeeks`) pooled over §9's cohorts (the report's week and the 11 before it): the cohorts' people on that device and how many had any accepted event in that later week.
- **Small group:** under 10 people (`usage.ActivationMinUsers`) a group is `too few to judge`: counts, no share and no median.
- **Missing weeks:** a week with no event at all is left out of every base, never counted as zero; a later week not ended is in no base.
- **Association, not proof:** said beside the table — the device and staying may share a cause.
- **No alert:** §7's drop rules do not read it.

Only people who said yes send events (§5), so a person who did not accept analytics is in no figure; counts and shares only, never a `user_id`.

## 11. Notification bell (#1005)

Do people open the bell and follow what it lists (#447)? `cmd/usage` answers it in "Notification bell" (Q3, Q5) from `notifications_opened`, `notification_followed` and, since #1099, `needs_you_listed` (§2; no new property).

- **Weeks:** the report's week and the 3 before it (`usage.BellWeeksShown`), oldest first.
- **Opened:** people with at least one `notifications_opened` in the week, as a count and a share of the week's active people (any accepted event).
- **Followed:** `notification_followed` per `kind` (the kinds followed only), and the people who followed at least one item, as a count and a share of the active people.
- **Account changes seen** (#1077): `account_change_notice_seen` per `change`, added to the week's line when there are some.
  The issue's metric (the share of admin-made changes seen within 7 days) divides these by the audit trail's `password_reset`, `password_reset_by_link`, `role_changed` and `signed_out_everywhere` lines, which `cmd/security` counts; the usage report reads events only.
- **Small base:** under 10 active people (`usage.BellMinUsers`) a week is `too few to judge`: counts, no share.
- **Missing weeks:** a week with no event at all reads `no events`, never 0.
- **Needs you acted on within 7 days** (#1099): per week and per `kind` (`survey`, `request_needs_info`, `usage.NeedsYouKinds`), the people with a `needs_you_listed`, and how many of them have a `notification_followed` of the same `kind` within 7 days (`usage.NeedsYouWindow`) of their first listing that week; then the share.
  The bell sends `needs_you_listed` once per item per browser (the ids already reported stay in local storage, never sent); a cleared browser may report an item twice, which changes nothing here since a person counts once per kind per week.
  Under 10 people listed (`usage.BellMinUsers`) a kind is `too few to judge`: counts, no share.
  A week with no event reads `no events`; a week with events and no listing `no item listed`; a week whose 7 days end after the report reads `not yet`, never a low share.
  An association, not proof: the follow and the item may share a cause, said beside the figure.
  A report with no `needs_you_listed` event in its 4 weeks (events from before #1099) says not measured (`usage.NeedsYouNotMeasured`), so an old window never reads 0 %.
- **On the monitor:** the admin Analytics page shows these lines inside its Q3 card, as the report wrote them; a report written before #1005 says it has no bell figures.
- **No alert:** §7's drop rules do not read it; §12's engagement alert reads the Needs you share.

Only people who said yes send events (§5); counts and shares only, never a `user_id` or an item's text.

## 12. Engagement alert (#1113)

Does engagement, or a key flow, fall before people leave? `cmd/usage` writes the "Engagement alerts" block (`internal/usage/engagement.go`, pure `EngagementAt(events, from, now)`) from events already collected — no new event or property.
- **Metrics:** weekly active people (any accepted event), first-session activation (§8's rule) and the Needs you follow rate (§11's share, its kinds pooled).
- **Rule:** each metric's newest week complete at `now` against the mean of the 4 full weeks before (`usage.EngagementBaseWeeks`; a share pooled over their people); a fall of 30 % or more (`usage.EngagementFallPct`, relative) is an alert.
  The bar is an assumption, written in the report (`usage.EngagementRule`) and kept in those constants; revisit it after 12 weeks of data.
- **Complete week:** activation is judged a day after its week ends (§8's window), the Needs you rate 7 days after (§11's window), so with `now` = the report's end both read the week before the report's.
- **Small base:** under 5 people (`usage.EngagementMinPeople`) — the base's mean for active people, the base's and the week's people for a share — it says `too few people to judge`, never an alert.
- **Missing weeks:** a base week with no event is left out of the mean, never a zero.
- **Recovery:** a metric that was an alert on the week before and is back inside the bar is marked `recovered`.
- **Events read:** `usage.EngagementEvents`; `tests/usage_engagement_test.go` fails on one missing from §2.
- **On the monitor:** the admin Analytics page shows an "Alerts" block above the cards; while a metric is in alert, admins get one bell item under Needs you (`engagement_alert`, `frontend/lib/engagementAlert.js`) naming the metric, the two figures and the weeks, linking to the report, cleared when the latest report has none.
  Managers and users never get it, and `/api/admin/analytics` refuses them.
  Following it sends no event: `engagement_alert` is not a value of `kind` (§4), so the collector drops it.
- **Beside §7:** §7's drop check stays (3 base weeks, 10 people, its own metrics); this block is the E13 alert the bell carries.
