# Users and roles

Part of the [monitor README](../README.md).
Who may do what, and the Users page that manages them.

## Roles (#171, PRD §3)

- See the monitor
  - admin: ✓
  - manager: ✓
  - user: ✓
- Manual close, manual rebalance (and its dry run)
  - admin: ✓
  - manager: ✓
  - user: — (403)
- Switch the futures hedge experiment on or off (Account page, `POST /api/bots/<bot>/hedge`, #657; testnet only, the bot refuses it live)
  - admin: ✓
  - manager: — (403)
  - user: — (403)
- Read the strategy-change lab's runs, check a proposed setting value and request a comparison run (`/api/lab/runs`, `POST /api/lab/validate`, `POST /api/lab/requests`; nothing is applied)
  - admin: ✓
  - manager: ✓
  - user: — (403)
- Confirm a lab run's previewed change, which records it and applies nothing (`POST /api/lab/runs/<id>/apply`, #741; a core policy needs the product owner), or drop its proposal, which records the decision to leave the setting as it is (`POST /api/lab/runs/<id>/drop`, #890)
  - admin: ✓
  - manager: ✓ (every account without a link; a linked manager only the linked accounts, #760; the preview's `may_confirm` says which, #890)
  - user: — (403)
- Create, edit and delete users; reset a password or issue a reset link (Users page, `/api/admin/users`)
  - admin: ✓
  - manager: — (403)
  - user: — (403)
- Link a manager to the accounts they manage (Users page → Edit accounts, `PUT /api/admin/users/<id>/accounts`, #760; below)
  - admin: ✓
  - manager: — (403)
  - user: — (403)
- See your own sessions and sign out your other browsers (Account ▾ → Active sessions, `/api/auth/sessions`, #584); never another person's
  - admin: ✓
  - manager: ✓
  - user: ✓
- See your own previous sign-in and the wrong passwords typed for your username since (Account ▾ → Active sessions, `GET /api/auth/security-summary`, #803); never another person's
  - admin: ✓
  - manager: ✓
  - user: ✓
- Download your own data as one file (Account ▾ → Download my data, `/api/auth/my-data`, #750); never another person's
  - admin: ✓
  - manager: ✓
  - user: ✓
- Read the audit trail, check its hash chain and export it as CSV (Audit page, `/api/admin/audit`, `/api/admin/audit/verify`, #619, `/api/admin/audit/export`, #702)
  - admin: ✓
  - manager: — (403)
  - user: — (403)
- Read the weekly usage report (Analytics page, `/api/admin/analytics`)
  - admin: ✓
  - manager: — (403)
  - user: — (403)

`admin` satisfies `manager` satisfies `user` (`lib/auth/roles.js`).

### Manager–account links (#760)

An admin may link a manager to the exchange accounts they manage (Users page → **Edit accounts**); the link is user → account id, n:n, stored in `auth.db` (`account_links`, [Personal data](personal-data.md)).
The account ids, labels and each account's bots come from the registry's key-free status file (`ACCOUNTS_STATUS_PATH`, default `data/accounts_status.json`, written by `go run ./cmd/accounts -check -json -out`, #655); no key or secret is read.
A monitor bot (`btc`) belongs to the one account with a bot of that currency (`botAccount`, `lib/auth/accountLinks.js`).
- A manager with **no** link acts on every account of this deployment, as before: nothing changes until an admin sets a link.
- A manager with at least one link: every state-changing route that targets a bot (`linked: true` in `STATE_CHANGING_ROUTES`: close, rebalance, the hedge switch, and the lab apply and drop, whose run names its bot by the underlying, #741, #890) checks the link on the server after the role check (`refuseOtherAccount`, `lib/auth/server.js`).
  The lab's two use `decisionRefusal` (`lib/labapply.js`), which the preview's `may_confirm` reports too.
  On another account it answers 403 with the account in words ("you do not manage account Account B (acct-b), which bot eth trades for: …"); the bot hears nothing and nothing is audited.
  When the monitor cannot tell the bot's account (no status file, no account or several accounts with that currency) a linked manager is refused too: the check fails closed.
- Admins are never limited; users keep read-only access (their role is refused first).
  Links may be set on managers only (409 otherwise); a manager who becomes admin keeps the rows, which apply again only if they become manager again.
- **Needs legal review before it is used with an adviser who is not the account owner** (PRD §11): the mechanism ships off (no link), and no link is set for a real adviser until counsel approves.
The role matrix calls every `[bot]` route as a manager linked to another account and fails on one without `linked: true`.

**Accounts you can act on** (#968): the Account page's card tells each person, from their own links only, which accounts they may act on.
- admin: "All accounts."
- manager with links: the linked accounts (name and id from the status file, the id alone when the registry no longer lists it), then "Actions on any other account are refused. An admin changes this on the Users page."
- manager with no link: "All accounts (no links set)."
- user: "You can look, not change. Ask a manager or an admin."
- a failed read: "We could not read your accounts. Try again.", with no account listed.
It reads the `access` field of the person's own `GET /api/auth/security-summary` (the read Account ▾ → Active sessions already makes), so no route was added; it changes no check: the server still decides.
`components/AccountAccessCard.jsx`, words in `lib/accountAccess.js`.

### The role matrix (#490)

Every route that changes state is one line of `lib/auth/routeRoles.js` (`STATE_CHANGING_ROUTES`): the roles that may call it (`anonymous` for sign-in, refresh and the reset link) and the audit action an allowed call writes, or why it writes none.
`__tests__/role-matrix.test.js` calls each route through `proxy.js` and its handler as admin, manager, user, with no session, with the read-only `MONITOR_API_TOKEN` and with an expired session.
A signed-in person of the wrong role gets 403, the others 401, and nothing is written; an allowed call leaves its audit line with the person's username and the time.
A route file exporting `POST`, `PUT`, `PATCH` or `DELETE`, or a non-GET route of the bot's API, that the table does not list fails the test by name: a new state-changing route needs its line first.
Read-only routes that only some roles may call are in `ROLE_GUARDED_READS` of the same file and called as every caller too: `GET /api/admin/audit/export` (admins only, #702), `GET /api/admin/audit/verify` (admins only, #619), `GET /api/auth/my-data` (#750), `GET /api/auth/security-summary` (#803), `GET /api/auth/sessions`, `GET /api/lab/runs` and `GET /api/lab/runs/<id>`.

### The read matrix (#782)

Every route file under `app/api` that exports `GET` is one line of `READ_ROUTES` in `lib/auth/routeRoles.js`: the roles that may read it, `token` when the read-only `MONITOR_API_TOKEN` may read it too, and a one-line reason.
`ROLE_GUARDED_READS` is a part of it, called as every caller by the role matrix as before.
`__tests__/read-matrix.test.js` calls each route through `proxy.js` and its handler as admin, manager, user, with no session, with the service token and with an expired session.
The roles the table lists get 200; a signed-in person of another role gets 403, the others 401, with a body of `error` only, no audit line and no call to a bot.
A `GET` route file the table does not list fails the test by name: a new read route needs its line first.
Admins only: `GET /api/admin/analytics`, `/api/admin/analytics/delivery`, `/api/admin/audit`, `/api/admin/audit/export`, `/api/admin/audit/verify` and `/api/admin/users`.
Managers and admins: `GET /api/compare`, `/api/compare/<id>`, `/api/lab/runs`, `/api/lab/runs/<id>` and `/api/lab/runs/<id>/preview`.
The service token reads only `GET /api/bots`, `/api/bots/<bot>/<endpoint>` and `/api/bots/<bot>/hedge` (`serviceTokenOk` in `proxy.js`); every other read is any signed-in role.
Nothing is audited for a refused read, as for a refused write.
Checked on the server, in the route handlers — not by hiding buttons (a user still sees them; the route answers 403 `manager role required` and the bot receives nothing).
**State-changing routes re-read the person from the database** (`requireRole` in `lib/auth/server.js` → `AuthService.actingUser`): the user must still exist, their **current** role must allow the action (else 403), and the access token's session (`sid`, its refresh token's SHA-256) must still be live (else 401).
So a demoted manager is refused at once, and a deleted user or one signed out everywhere too — not 15 minutes later.
Read routes trust the token.
An access token from before #171 has no `sid`: its first close answers 401, the page refreshes into a new token and retries.

The route sends the person to the bot with the request — `"actor": {"user": "bob", "role": "manager"}` beside `BOT_ADMIN_TOKEN` — and the bot logs and journals it (the close's `actor` and `detail` "manual close from the monitor by bob (manager)", `rebalance_manual`'s `actor`).
User management is in `AuthService` (`createUser`, `changeRole`, `resetPassword`, `deleteUser`, `signOutEverywhere`, `unlockUser` (#846): never zero admins, never delete yourself, every change ends that user's sessions), behind the Users page below.

## Users page (#306)

`/admin/users`, linked as **Account ▾ → Users** for admins only — the link is a convenience, the routes decide: a manager or a user gets 403 from every one of them (`requireRole(admin)`, the person re-read from the database like close and rebalance).
The page lists every person (username, role, email, accounts, created, last sign-in) and has an **Add user** form; each row changes the role, resets the password, signs the person out everywhere or deletes them, each after a confirmation that says what follows.
The **Accounts** column says what each person may act on: "All accounts" (admin), "None: sees only" (user), "All accounts (no links)" or the linked accounts (manager); **Edit accounts** on a manager's row opens a dialog of the registry's accounts with checkboxes, the consequence in words, and **Save accounts** (#760, `AccountLinksDialog.jsx`).
Your own row cannot be deleted or reset (use **Change password**).
A row whose username is locked after 5 wrong passwords shows a **Locked until HH:MM** badge in words and an **Unlock** button (#846); its confirmation says "They can sign in again now. Their failed attempts are forgotten. If someone else is guessing this password, reset it instead." and the row refreshes after it.

### Unused accounts (#910)

The **Last sign-in** cell shows `last_sign_in_at` in the display time zone, or "never"; it was already on the page and in `GET /api/admin/users` (#306), so the server is unchanged.
A row whose last sign-in is 90 days or more ago shows the tag **Unused for 90 days**; a row that never signed in shows **Never signed in, created N days ago** once `created_at` is 90 days or more ago, and no tag before.
The rule is `unusedLabel` (`lib/users.js`, pure, `now` passed in) and the 90 days are `UNUSED_DAYS`, fixed in code, not a setting.
The **Unused (N)** button above the table (`aria-pressed`) shows only the tagged rows in the list's own order; with none it says so in words instead of an empty table.
The tag is shown only: it never blocks a sign-in, and nothing is deleted, downgraded or signed out by it — Delete and the role change stay the only ways, each confirmed and audited.
Viewing or filtering reads nothing beyond the list (no audit-trail read, no IP address) and writes no audit line.
N, the number of tagged accounts, is the metric: the accounts without a sign-in in 90 days.

### Routes

#### `GET /api/admin/users`

**Does:** `{"users": [{id, username, role, email, created_at, last_sign_in_at, accounts, locked_until?}], "accounts": [{account_id, label, environment}]}` (ISO times, `null` = never).
A user's `accounts` are the ids they are linked to (`[]` = none), the top-level ones the registry's (`[]` without a status file, #760).
`locked_until` is there only while the username is locked after 5 wrong passwords (#846); never a hash.

**Refusals:** 403 not admin

#### `POST /api/admin/users` `{"username", "password", "role", "email"?}`

**Does:** `AuthService.createUser` → 201 `{"user"}`; audited `user_created`

**Refusals:** 400 username rule (3–64 of `a-z 0-9 . _ -`), password under 12 characters, `too common` or `contains your username`, unknown role, malformed email · 409 username taken

#### `PATCH /api/admin/users/<id>` `{"role"}`

**Does:** `changeRole`; the user's sessions end; audited `role_changed`

**Refusals:** 400 unknown role · 404 · 409 the last admin

#### `POST /api/admin/users/<id>/password` `{"password"}`

**Does:** `resetPassword`: sets it and ends every session of that user (each browser's next request that re-reads the session, and its refresh, answer 401); audited `password_reset`

**Refusals:** 400 under 12 characters, `too common` or `contains your username` · 404 · 409 yourself

#### `POST /api/admin/users/<id>/reset-link` `{}`

**Does:** `issueResetLink` → `{"url", "expires_at"}` once (Reset link, above); audited `reset_link_issued`, never with the token

**Refusals:** 404 · 409 yourself

#### `PUT /api/admin/users/<id>/accounts` `{"accounts": [account ids]}` (#760)

**Does:** `setAccountLinks`: the manager's links become this list (`[]` = every account again) → `{"accounts", "added", "removed"}`; one audit line per account, `account_link_added` or `account_link_removed`, with the admin, `target` and `account_id`.
Admins only, same-origin JSON; in the role matrix

**Refusals:** 400 not a list, a malformed id, over 50, or a new id the registry does not list · 403 not admin · 404 · 409 the person is not a manager

#### `POST /api/admin/users/<id>/signout` `{}`

**Does:** `signOutEverywhere`; audited `signed_out_everywhere`

**Refusals:** 404

#### `POST /api/admin/users/<id>/unlock` `{}` (#846)

**Does:** `unlockUser` → `{"unlocked": true}`: the username's sign-in lock and recent failures are deleted (`LoginLimiter.unlock`, `AuthStore.clearLoginLock`), so the person can sign in at once and the next 5 wrong passwords lock again; audited `login_unlocked` with `target` and the lifted `locked_until`, never any password data.
`{"unlocked": false}` when the username was not locked: nothing changes, no audit line.
No session ends or starts and the password is unchanged.
Admins only, same-origin JSON; in the role matrix

**Refusals:** 403 not admin · 404

#### `GET /api/auth/sessions` (#584)

**Does:** `{"sessions": [{id, browser, created_at, last_used_at, current}]}`: the signed-in person's own live sessions, last used first, `current: true` on the one asking (`AuthService.listSessions`); never a token, hash or address.
Any role; the session is re-read like a state-changing route (`requireRole`), and the role matrix calls it as every caller (`ROLE_GUARDED_READS`)

**Refusals:** 401 no session, an ended one or the service token

#### `GET /api/auth/security-summary` (#803)

**Does:** `{"previous_sign_in", "first_sign_in", "failed_since", "notice_id", "locked_until"?, "access"}`: the signed-in person's previous sign-in (ISO, `null` = none recorded) and the wrong passwords typed for their username since (`AuthService.signInSummary`, [Sign-in](sign-in.md#sign-in-summary)); `locked_until` only while the username is locked.
`access` (#968): `{"role", "accounts": [{"account_id", "name"}]}`, the accounts the person may act on, for the Account page's card (`ownAccess`, `lib/auth/accountLinks.js`); `null` when their links cannot be read (a WARN), so the card shows an error instead of a guess.
`account_changes` (#1077): the changes someone else made to the person's account since their previous sign-in (a password reset by an admin or by a reset link, a role change, every session signed out), read from the audit trail, at most 5, newest first, each `{id, kind, change, ts, title, text, read}`; `null` when the trail cannot be read (a WARN) ([Sign-in](sign-in.md#changes-to-your-account)).
Active sessions shows them and marks them read; the bell lists them under Needs you until then, so a demoted manager learns it from the bell, not from a refused action.
Their own row only: never an IP, a browser, a token or another person's data.
Any role; read-only and self-only, the session re-read like a state-changing route (`requireRole`), in the read matrix (`READ_ROUTES`) and called as every caller (`ROLE_GUARDED_READS`)

**Refusals:** 401 no session, an ended one or the service token

#### `DELETE /api/auth/sessions/<id>` `{}` (#584)

**Does:** `endSession`: deletes one of the person's own other sessions (its next refresh fails); audited `session_ended` with `target_session` (the id's first 8 characters).
Any role; in the role matrix (`STATE_CHANGING_ROUTES`)

**Refusals:** 404 someone else's or an unknown id (nothing changes) · 409 the session in use ("use Sign out")

#### `GET /api/auth/my-data` (#750)

**Does:** one JSON file (`Content-Disposition: attachment`) of the signed-in person's own data (`lib/auth/mydata.js`): account without the password hash, consent, live sessions, survey answers, analytics events and the audit lines where they are the `username`; a section that cannot be read says `unavailable` with its reason.
Audited `my_data_exported` with the counts per section, never the content.
Any role; the session is re-read like a state-changing route (`requireRole`), and the role matrix calls it as every caller (`ROLE_GUARDED_READS`)

**Refusals:** 401 no session, an ended one or the service token (nothing written) · 429 a 4th download within the hour, with the wait in words (nothing written)

#### `GET /api/compare` (#302)

**Does:** `{"reports": [{id, underlying, base, proposed, from, to, ran: {backtest, replay, stress}}]}` from `COMPARE_DIR/<id>/report.json`: newest first, 50 at most, file names only (never paths), a folder that is not a report time or whose report cannot be read skipped (WARN with the ids); missing or empty dir → empty list.
Manager or admin; every read logged with the person; read-only

**Refusals:** 401 no session · 403 role user

#### `GET /api/compare/<id>` (#302)

**Does:** that `report.json` exactly as stored, `disclaimer` included.
`<id>` is a folder time (`20261012T093000Z`)

**Refusals:** 400 any other id (`..`, a slash, …; the disk is not touched) · 404 no report · 500 unreadable or malformed JSON (a log line with the id, never the content) · 401/403 as above

#### `GET /api/lab/runs` (#539)

**Does:** `{"runs": [{id, time, underlying, label, changed, replay_days, window_days, backtest, replay, stress, stress_ran, windows, cliffs, fragility, history}]}` from the same `COMPARE_DIR/<id>/report.json` as `/api/compare`, newest first, 50 at most (`lib/lab.js`).
`label` is "backtested, not a forecast"; `changed` is the report's `diffs` (key, base, proposed).
`backtest` and `replay` are `{base, proposed}`, each `{return_pct, worst_week_pct, max_drawdown_pct, fees_pct}`: percentages only, drawdown and fees as % of the run's starting equity, so the risk sits beside the return; null when the source did not run or the config's run failed.
`windows` is the proposal's wins per window (`-windows`), `cliffs` the number of cliffs across every checked setting (`-neighbours`, #1017); null without them, and `cliffs` null too when no setting was checked.
`fragility` (#1017) is null without a check, else `{checked, not_checked}`: the keys checked and each setting not checked as `{key, title, reason}` (the reason, for example not a number, out of time, no neighbour to try or no figures to compare), never counted as "no cliff".
`replay_days` and `window_days` (#926) are the days of the run's window with a recorded book and the window's days, counts only; null for a report written before #926.
`stress` (#998) is `{label, ran, note, book_at, shocks, not_modelled}`: `label` "backtested, not a forecast", `book_at` the captured book's ISO time (null when not run).
`shocks` has one `{shock, title, base, proposed}` per standard shock, `base` and `proposed` each `{return_pct, worst_equity_pct, worst_mm_pct}` or null when that config's shock failed (its error is not served).
`ran: false` gives `shocks: []` and `note` "the stress test did not run for this run: no captured order book was found, so it shows no figure", never zeros; a report without a stress section reads the same.
`not_modelled` is null, or `{settings: [{key, title}], note}` naming the changed settings the stress does not see, with "the stress test does not model these settings, so its figures cannot show their change".
Never an amount, the command, the source path or the report's raw note; `stress_ran` (= `stress.ran`) stays for older readers.
`history` (#982) is the run's 12-week history, week by week, labelled "backtested, not a forecast": `{label, weeks, from, to, backtest, replay}`, each source `{run, of, better, worse, tied, missing, worst_week, largest_drawdown}`.
`worst_week` and `largest_drawdown` are `{base, proposed}`, each `{week, pct}`; percentages and week labels only, the weeks with no data named in `missing`, never counted; null for a report without a history (before #982, or its history pass failed).
`history_status` is null when `history` is set or for an older report; otherwise `{state, started_at, note}`, `state` `running` while the history pass runs or `not_run` with its `note` when it failed.
`requests` (#641) are the run requests (`POST /api/lab/requests`) whose report is not in `runs` yet, newest first, 50 at most: `{id, requested_at, requester, underlying, settings, status, updated_at, run_id, reason}`.
`status` is `queued`, `running`, `failed` (with `reason`), `expired` (queued over a day ago; shown so before the runner marks the file) or `done` while its report cannot be read yet; a done request whose report is listed appears only in `runs`.
Manager or admin (`ROLE_GUARDED_READS` in `lib/auth/routeRoles.js`, called as every caller by the role-matrix test); read-only, applies nothing.

**Refusals:** 401 no session · 403 role user

#### `GET /api/lab/runs/<id>` (#539)

**Does:** that run's list row, `report` (the `report.json` content, its `disclaimer` included; its `stress` section reduced to `{ran, book_at, base, proposed, not_modelled}` with each outcome's `shock`, the three percentages and `failed`, #998) and `analysis`.
`analysis` is "withheld pending legal review", and `analysis.json` is not read, while `L10_ANALYSIS_GATE_OPEN` in `lib/lab.js` is false: a constant, no setting, pinned to false by `__tests__/lab-route.test.js` until counsel's answer to legal question L10 is recorded in `docs/legal/preliminary-answers.md`.

**Refusals:** 404 an id that is not a folder time (`../secrets`, a slash, …; the disk is not touched) or no run · 500 unreadable or malformed JSON (a log line with the id, never the content) · 401/403 as above

#### `GET /api/lab/runs/<id>/preview` (#682)

**Does:** says what confirming a finished run would change (`lib/labpreview.js`); it changes no config and applies nothing, and the apply itself is not built.
Answer: `run_id`, `time`, `person`, `account` (`underlying`, `config`) and `changes`, each with `key`, `title`, `tip`, `current` (the account's value, from `content/lab-settings.json`), `base` (the value the run started from), `proposed`, `core_policy` and `policy_note`.
It also carries `backtested`: `label` "backtested, not a forecast", `backtest`, `replay`, `replay_days`, `window_days`, `stress_ran`, `stress` (#998, as on `GET /api/lab/runs`; never a reason to refuse), `windows`, `history`,
  and `history_note` when `history` is null (#982): "the 12-week history is still being computed: look again later" while it runs (for at most 90 minutes), else "the 12-week history was not run for this run", with its reason when known.
It carries `fragility` (`checked`, `key`, `cliffs`, `checks`, `not_checked`, and a `note` when the check was not run or a setting was not checked, #1017; never a reason to refuse) and `analysis`, withheld behind `L10_ANALYSIS_GATE_OPEN` like the run's.
Last come `needs_product_owner`, `stale`, `confirmable`, `reasons` (plain words, `[]` when confirmable), `may_confirm`, `may_confirm_reason`, `confirm_token`, `audit_line` and `applied`.
`may_confirm` (#890) says whether this person may confirm this run for its account: the apply route's own check (`decisionRefusal`, `lib/labapply.js`: the role, then the manager–account link), so the field and the apply's 403 cannot disagree.
When false, `may_confirm_reason` is the apply's refusal in plain words ("you do not manage account Account A (acct-a), which bot btc trades for: …") and `confirm_token` is null; when true it is null.
`confirmable` is about the run (stale, core policy, no numbers, too thin a replay), `may_confirm` about the person.
A run whose replay covered fewer than `PREVIEW_MIN_REPLAY_DAYS` (4, an assumption the product owner may change, #926) of its days gives the reason "the replay on recorded market data covered only 2 of 7 days, fewer than the 4 needed to confirm"; a report with no count (written before #926) gives "coverage unknown: …"; either is not confirmable, and the drop still records it.
`needs_product_owner` is true for a core policy or a key the catalogue refuses; `stale` for a run over 7 days old, a value the run started from that is not the account's, an account's value that cannot be read, or a proposed value now refused.
Either, no numbers for the proposed value, too thin or unknown replay coverage, or `may_confirm: false`, gives `confirm_token: null`; else it is an HMAC of what was shown and of the 5-minute window it was issued in, which `POST /api/lab/runs/<id>/apply` accepts for at most 15 minutes.
Manager or admin (`ROLE_GUARDED_READS`, called as every caller by the role-matrix test); each answered preview writes one audit line, `parameter_change_previewed`, with the person, the account, the run and both values.

**Refusals (no audit line):** 404 an id that is not a folder time, or no run · 409 a run that changed no setting · 500 unreadable or malformed JSON · 401/403 as above

#### `POST /api/lab/runs/<id>/apply` `{"confirm_token"}` (#741)

**Does:** records the change a manager confirms (`lib/labapply.js`); it writes no config, restarts no bot and places no order.
The server recomputes the preview of the run now, for the person asking, and checks the token against it: the same run, person, account and values, issued at most 15 minutes ago (`CONFIRM_TOKEN_MINUTES`, at least 10), compared in constant time.
It then re-checks everything the preview checks: the role (re-read from the database), the range and cross rules, the account's value, the run's age and numbers, and the core-policy block.
On success it writes `COMPARE_DIR/applied/<id>.json` once (mode 0600, created exclusively, so a second confirm, or two at once, records one) with `run_id`, `recorded_at`, `person`, `role`, `account`, `changes` (`key`, `title`, `old`, `new`), `token_id` (the first 16 hex of the token's SHA-256, never the token), `applied: false` and `recorded: true`.
201 with that record, `message` (what was recorded, that the result was backtested, not a forecast, and that nothing was applied to a running bot), `next_step`, `backtested`, `risks` (worst week, drawdown and fees in %, the fragility check, "past data only") and `audit_line`.
A recorded change reaches the running bot only through a reviewed config pull request and the usual deploy (decision of 2026-11-20, #862; hot-reload is a later story): the record itself changes nothing.
On the bot side `cmd/labapply` (#806) re-checks the record and writes a candidate config and its diff under `COMPARE_DIR/candidates/<id>/`, and a person runs `cmd/labpr` (#862) to open it as a draft pull request; a person's merge is the approval (`docs/operations.md` "Lab candidates").
Manager or admin (`STATE_CHANGING_ROUTES`); one audit line, `parameter_change_recorded`, with the person, the account, the run, each `key` with `old` and `new`, and `token_id`.
A manager linked to accounts (#760) is refused 403 on a run whose bot (its underlying: BTC → bot btc) trades for another account, as the bot routes are; a manager without a link may confirm for every account, and a token works only for the person it was shown to.

**Refusals (every one answers `applied: false, recorded: false`, writes no record and no audit line):**
- 400 no `confirm_token` or malformed JSON.
- 409 a token that does not match (another run, person or value, a changed character) or is older than 15 minutes ("open the preview again").
- 409 a run already recorded ("a confirm is used once"), a run whose proposal was dropped (#890: "a dropped proposal cannot be confirmed"), a run whose request is not done, a run that changed no setting, or one the preview would not confirm (stale, out of range, no numbers; `reasons`).
- 409 a core policy: "a new default needs the product owner, not a manager's confirm", with `approver`.
- 404 an id that is not a folder time, or no run · 403 cross-origin · 413 a body over 1 KB · 415 not JSON · 500 an unreadable report or a record that could not be written · 401/403 as above.

#### `POST /api/lab/runs/<id>/drop` `{}` (#890)

**Does:** records a manager's decision to leave the setting as it is (`lib/labapply.js`), so the lab's usage report counts it beside the confirmed changes; it writes no config, restarts no bot and places no order.
No body is needed (same-origin JSON, at most 1 KB, ignored); the role and the manager–account link are checked as for the apply (`decisionRefusal`), so a linked manager is refused 403 on another account's run with the same words.
On success it writes `COMPARE_DIR/dropped/<id>.json` once (mode 0600, created exclusively) with `run_id`, `dropped_at`, `person` (the first 8 hex of the username's SHA-256, as `cmd/labstats` hashes a requester), `role`, `account` (`underlying`, `config`), `applied: false` and `dropped: true`: no setting value and no amount.
201 with `message`, `run_id`, `dropped_at`, `person`, `account` and `audit_line`.
Manager or admin (`STATE_CHANGING_ROUTES`, `linked: true`); one audit line, `parameter_change_dropped`, with the person's username, the account and the run; an audit line that cannot be written takes the record back (500), so the drop may be retried.
A dropped run can no longer be confirmed, and a confirmed one cannot be dropped.

**Refusals (every one answers `applied: false, dropped: false`, writes no record and no audit line):**
- 409 a run already dropped ("a drop is recorded once", naming the hash and the time), a run whose change was recorded ("a confirmed run cannot be dropped"), a run whose request is not done, or a run that changed no setting.
- 403 a linked manager on another account's run · 404 an id that is not a folder time, or no run · 403 cross-origin · 413 a body over 1 KB · 415 not JSON · 500 an unreadable report or a record that could not be written · 401/403 as above.

#### `POST /api/lab/requests` `{"settings": [{"key", "value"}], "underlying"?}` (#641)

**Does:** asks for a comparison run of the shipped config of that underlying (BTC by default) against the same config with these values (`lib/labrequests.js`).
Each value is checked like `POST /api/lab/validate` (a key with a list index, `dte_delta_matrix[0].dte`, as its catalogue key; `[]` means every element); one refused value refuses the whole request, with the reason, and nothing is written.
A valid request becomes `COMPARE_DIR/requests/<id>.json` (mode 0600; id = UTC time and a random suffix): `id`, `requester`, `requested_at`, `underlying`, `settings`, `status: "queued"`, `updated_at` — no secret, no amount.
201 with that record and `queued: true`.
The runner (`scripts/lab_runner.sh` → `cmd/labrun`, one at a time) runs `cmd/compare -set … -neighbours <each changed setting> -neighbours-timeout 20m` (#1017) over the last 7 whole UTC days and writes `running`, then `done` with `run_id` or `failed` with a short `reason`; a request still queued after a day becomes `expired`.
Manager or admin (`STATE_CHANGING_ROUTES`); the audit line `lab_request` names the person, the request id, the underlying and the keys, never the values.
It writes no config and applies no setting.

**Refusals** (every refusal answers `queued: false`):
- 400 no settings, more than 5, a key listed twice or not a setting key, a value outside its range or a cross rule (`error` "<key>: <reason>", `reasons`), a fixed key or an unknown underlying.
- 404 an unknown key · 429 three requests of yours already queued or running · 403 cross-origin.
- 413 a body over 4 KB · 415 not JSON · 500 the file could not be written · 401/403 as above.

#### `POST /api/lab/validate` `{"key", "value", "underlying"?}` (#586)

**Does:** says whether a proposed value may be tried and who must approve a new default, from `content/lab-settings.json` (`lib/labvalidate.js`); it writes and applies nothing.
That file is generated by `go run ./cmd/paramdocs` from the Go catalogue (`config.Tunables()`) and the shipped configs (`config_btc.yaml` for BTC, the default, and `config_eth.yaml` for ETH); `tests/lab_settings_test.go` fails when it is stale and loads every cross-rule bound in it through `config.Load`.
Answer: `key`, `title`, `value`, `underlying`, `config` (the file), `valid`, `reasons` (plain words; `[]` when valid), `range` (`kind`, `min`, `max`, `step`, `unit`, `values` for a choice) and `cross_rules`.
It also carries `core_policy`, `policy`, `policy_note` ("changing the default needs the product owner", null when not core policy) and `tip` (`/api/help/tips`'s answer for the key, or null).
Last come `current` (the shipped config's value; a list for a `[]` key) and `applied` ("nothing was changed").
The setting's own range, step and kind are checked first, then the cross rules against the rest of that config (drift at most 75 % of every entry delta, exit above every entry delta, slot days to expiry above `rollout_dte`; a list key's value is checked as each element's).
Rules that depend on the whole list (the margin bands' "the lowest band starts at 0" and "no two bands start at the same percentile") are listed but not checked for one value: the answer says `cross_rules_checked: false` with `cross_rules_note`, and `Validate` checks them when the run's config loads.
Manager or admin (`STATE_CHANGING_ROUTES`, called as every caller by the role-matrix test, though it changes nothing); the audit line `lab_validate` names the key, the underlying and `valid`, never the value.

**Refusals:** 400 no key or no value, malformed JSON, an unknown underlying, or a key fixed in code (`fixed.go`: "not tunable: it is fixed in code (<value>)") · 404 an unknown key · 403 cross-origin · 413 a body over 2 KB · 415 not JSON · 401/403 as above

#### `DELETE /api/admin/users/<id>` `{}`

**Does:** `deleteUser` (and the person's analytics events, "Analytics" below) → `{"events_removed"}` or `{"events_error"}`

**Refusals:** 404 · 409 yourself or the last admin

### Notes on the routes

All state-changing ones are same-origin JSON only (403 cross-origin, 415 without `application/json`); an ended session is 401.
Every change is one audit line and one JSON log line naming the admin and the person — never a password.
`last_sign_in_at` is a column of `users`, added to an older `auth.db` at start and set by each successful sign-in.
