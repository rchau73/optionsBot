# Sign-in

Part of the [monitor README](../README.md).
What each table, the audit file and the logs keep about a person, and for how long: [Personal data](personal-data.md).

## Sign-in

People sign in at `/login` with a username and password; `proxy.js` sends every page without a session to `/login?next=…` and answers 401 on every `/api` route except `/api/auth/login`, `/api/auth/refresh` and `/api/auth/reset`; the `/reset` page (a reset link, below) opens without a session too.
The close and rebalance routes check the person again themselves (Roles, below).

### Users

SQLite (`sql.js`, WebAssembly — no native build in the image) in `data/monitor/auth.db` (`AUTH_DB_PATH`), a `monitor-auth` Docker volume per environment: stable and mvp have separate users.
Table `users`: username (3–64 of `a-z 0-9 . _ -`, case-insensitive), argon2id hash, role `admin`/`manager`/`user` (enforced: Roles, above), email, created, last sign-in

### Passwords

argon2id (`hash-wasm`; 19 MiB, 2 passes), at least 12 characters.
An argon2 computation that throws (its WebAssembly memory not allocated in a loaded process) is retried once, then thrown: only a mismatch or a malformed stored hash reads as a wrong password (#866).
Creating a user, changing a password and both resets also pass `guessablePasswordProblem` (`lib/auth/password.js`, #680), the one definition of the rule, which answers 400 with a reason in plain words:
- `too common`: on the bundled list of about 1,000 common passwords (`lib/auth/commonPasswords.js`; public data, not personal data, and no call to an outside service), ignoring case, look-alikes (`p@ssw0rd`) and digits or symbols before or after (`password2026!`);
- `contains your username`: the username inside the password, in any case.
The list's source: the words at the top of Mark Burnett's public-domain list of the 10,000 most common passwords, typed in rather than downloaded, plus long keyboard and digit runs.
Stored passwords are not checked (no forced change), and neither is the first admin's `ADMIN_PASSWORD`, which keeps the length rule alone.
A refused password is neither logged nor audited.
An unknown user is checked against a dummy hash, so it takes as long as a wrong password and gets the same 401 `invalid username or password`

### Access token

JWT HS256 (`jose`), 15 min, cookie `access_token_<env>` (`<env>` = `MONITOR_DEPLOYMENT`, so stable and mvp on one host keep separate sessions, #368; plain `access_token` without it; HttpOnly, SameSite=Lax, path `/`), signed with `AUTH_SECRET`; carries the user id, name, role and `sid` (its session)

### Refresh token

32 random bytes, only its SHA-256 stored, 14 days, cookie `refresh_token_<env>` on path `/api/auth`; reusable until logout (several tabs).
Each session row (`refresh_tokens`) also keeps a random public id (16 hex characters, the only id a person sees), the browser name read from the User-Agent at sign-in (`lib/auth/browser.js`, e.g. `Chrome on Windows`; the header itself is not stored) and when it was last refreshed (written at most once a minute), #584.
A session nobody used for its role's idle limit ends by itself (#821; fixed values in `lib/auth/idle.js`, not settings): **12 hours** for an admin, **14 days** for a manager or a user (the lifetime above, which still applies to every role).
The refresh of such a session deletes its row and answers the monitor's own 401 (`x-monitor-session: required`) with `idle_limit_hours`, so `apiFetch` sends the page to `/login?next=…&idle=<hours>`.
The login page then says "You were signed out because the session was not used for 12 hours." (the role's limit in words); it says nothing for an ordinary expiry, a sign-out or any other `idle` value.
Audited as `session_expired` (`username`, `role`, `target_session`: the short id, `idle_hours`: whole hours unused); logged `session expired: not used`.
A password change, a role change or a deletion ends every session of that user

### Silent refresh

`lib/api/http.js` `apiFetch`: the monitor's own 401 (header `x-monitor-session: required`) → one refresh shared by every waiting request → one retry; when that fails the page goes to `/login` and comes back afterwards.
A bot's 401 passed through a proxy route is shown as an error, never a sign-out

### Password change

`POST /api/auth/password` `{"current", "next"}` (#212), the header's **Account ▾ → Change password** form (current, new, confirm; shows the 12-character rule before sending).
Live session required (re-read like a state-changing route; no session → 401, the service token never reaches it), same-origin JSON only.
`next`: at least 12 characters, not `current` and not guessable (Passwords, above), else 400 with the reason (`Too short: at least 12 characters`, `too common`, …).
A wrong `current` → 401 `Current password is wrong` and counts as a failed sign-in of that username (Lockout, below: 5 lock it for sign-in and for this route, which then answers 429).
Success ends **every** session of the person, then opens a new one for this browser (new access and refresh cookies): other browsers' next refresh fails and they go to `/login`.
Their access token, being a stateless JWT, still reads the monitor for up to 15 min; their close, rebalance and password change are refused at once (the session is gone)

### Deleting your own account

`DELETE /api/auth/account` (body `{}`, #543), the header's **Account ▾ → Delete my account** dialog (`components/DeleteAccount.jsx`).
Live session required (re-read like a state-changing route), same-origin JSON only; any role.
The last admin is refused with 409 and the reason (make another person an admin first); nothing changes.
Otherwise `AuthService.deleteOwnAccount` runs the admin deletion's steps: the user row with its consent, every session, reset links and notification state, then the analytics events and the survey answers.
The answer is `{"events_removed" or "events_error", "survey_answers_removed" or "survey_answers_error"}` and clears both cookies; the page goes to `/login`.
Audited as `account_deleted` (the person's own `username` and `role`), followed by `events_deleted` and `survey_answers_deleted` with `reason: account_deleted`; logged `account deleted by its owner`.
Exchange accounts and funds are not the monitor's and are untouched.
The dialog's exit question is in [Analytics](analytics.md).

### Active sessions

The header's **Account ▾ → Active sessions** dialog (`components/ActiveSessions.jsx`, #584) lists where the person is signed in and signs out the other browsers, without changing the password.
`GET /api/auth/sessions` and `DELETE /api/auth/sessions/<id>`: both need a live session, re-read like a state-changing route; any role ([API routes](api-routes.md)).
A row shows the browser name, when it signed in and when it was last used, and **This browser** on the current one; never a token, hash or address.
Signing out another browser deletes its session row: its close, rebalance and other changes are refused at once, and its next refresh fails, so it goes to `/login` within 15 min (its access token, a stateless JWT, still reads pages until then); the dialog says so.
The session in use is refused with 409 (use **Sign out**); someone else's or an unknown id gets 404 and nothing changes.
Audited as `session_ended` (`username`, `role`, `target_session`: the first 8 characters of the public id); logged `session ended`.
No analytics event is sent.

### Sign-in summary

The Active sessions dialog opens with the person's previous sign-in and the wrong passwords typed for their username since (#803), so a stranger's attempt is noticed by the owner and not only by the admin's [security digest](#security-digest).
The line reads "Last sign-in: <date and time>. <N> wrong-password attempts since.", then "Not you? Change your password and sign out the other browsers." and a **Change your password** button that opens that dialog.
A first sign-in reads "This is your first sign-in." with no count; a sign-in before #803 shipped reads "Your sign-in before this one was not recorded.".
While the username is locked the dialog also says until when.
`GET /api/auth/security-summary` (any role, a live session re-read like `GET /api/auth/sessions`) answers `{previous_sign_in, first_sign_in, failed_since, notice_id, locked_until?, access, account_changes}` (the last two: #968 and [Changes to your account](#changes-to-your-account)) from the person's own `users` row and the lock ([API routes](api-routes.md)); never an IP, a browser, a token or another person's data.
The count is not derivable from what existed: `login_failures` loses its rows after 15 minutes, at a lock and at a sign-in, and the audit trail is a file the monitor does not read per request.
So `users` has three columns: `failed_sign_ins` (wrong passwords at the sign-in form for an existing username since the last sign-in), `failed_sign_ins_before` (those between the previous sign-in and the last one) and `previous_sign_in_at`.
A successful sign-in moves `last_sign_in_at` to `previous_sign_in_at` and `failed_sign_ins` to `failed_sign_ins_before`, and sets `failed_sign_ins` to 0: the count starts again from 0.
`failed_since` = both counters, so an attempt while the person is signed in shows at once.
Not counted: an unknown username (no row), an attempt refused while the username is locked (its password is never checked) and a wrong current password in Change password (the person is signed in).
The counter is written without its own save, in the same file write as the lockout's failure record, so a known username costs no extra write and still looks the same as an unknown one; the 401 text, the lockout thresholds and the audit lines are unchanged.
When `failed_since` > 0 (not on a first sign-in) the bell lists one Needs you item, kind `security` (the bell, [Menu and pages](menu-and-pages.md)), with the id `notice_id` (`security:<last sign-in>:<count>`): opening Active sessions marks it read, and a new attempt brings a new one.
The bell's badge drops at its next refresh (at most a minute).
The count is never logged: the existing `sign-in failed` line keeps its fields.
Analytics: `security_summary_seen` with `failed_since` as a bucket (`0`, `1`, `2_4`, `5_plus`; none on a first sign-in), for consenting people only ([event plan](../../docs/product/analytics/event-plan.md)).

### Changes to your account

When someone else changes a person's account, the person is told in the bell (#1077), so a change they did not make cannot go unnoticed.
The changes are four audit actions: `password_reset` and `role_changed` and `signed_out_everywhere` naming the person as `target`, made by someone else, and `password_reset_by_link` on the person's own row (`username`), whose `by` is the link's creator.
A person's own actions are never listed (changing their own password is `password_changed`, which is not read).
Source: the audit trail itself, no new store; `lib/accountChangesServer.js` reads it newest first through `trailEntries` and stops at the first line older than the start.
The start is the person's previous sign-in (`previous_sign_in_at`), never before their row's `created_at`, so a username used by a deleted person shows nothing of theirs; a first sign-in starts at `created_at`.
Each of these four actions ends every session of the person, so the change always falls after the previous sign-in when they sign in again.
The bell lists at most 5 (`MAX_ACCOUNT_CHANGES`), newest first, as Needs you items of kind `account_change`, labelled "Changes to your account" (`lib/accountChanges.js`).
Each item's id is `account:<action>:<time in ms>`, so each change is read once.
Each line says what changed, who did it (name and role) and when, then "If you did not expect this, tell an admin.":
- "An admin (ana) reset your password on <date and time>."
- "A reset link from an admin (ana) was used to set your password on <date and time>." (only admins make reset links);
- "Your role changed from manager to user on <date and time>. It was done by an admin (ana).";
- "An admin (ana) signed out all your sessions on <date and time>."
Never a token, a link, a password or an IP address: only the action, the actor's name and role, the roles and the time are read from the line.
Active sessions lists the same items under the sign-in line, and opening it marks them read with the wrong-password item (one `POST /api/notifications` read).
`GET /api/auth/security-summary` carries them as `account_changes` (`{id, kind, change, ts, title, text, read}`, newest first; `null` when the trail cannot be read, a WARN).
A trail that cannot be read leaves the rest of the bell listed, with `errors.account_changes` and a line saying so.
Analytics: one `account_change_notice_seen` per unread change shown, with `change` (the action) only, never a name, a role or the time.

### Reset link

For a person who forgot their password, no e-mail is needed (#307).
An admin's **Reset link** on the Users page calls `POST /api/admin/users/<id>/reset-link` and gets `{"url", "expires_at"}`.
The link is shown **once** with a copy button, and the admin hands it over by any safe channel.
The token is 32 random bytes, and only its SHA-256 is stored.
It lives in `reset_tokens` in `auth.db`: `token_hash`, `user_id`, `expires_at`, `created_by` (the admin), `created_at`, `used_at`.
It is valid **30 min** and **single use**.
A new link voids the person's older ones.
Deleting the person deletes their links.
It is not available for your own account (409).
The person opens `/reset?token=…` (public; `<meta name="referrer" content="no-referrer">`; the token is dropped from the address bar), types the new password twice and sends `POST /api/auth/reset` `{"token", "next"}` (public, same-origin JSON, under the per-IP sign-in limit: 429 with `Retry-After`).
`next` follows the 12-character rule and the guessable-password rule (400 with the reason, the link stays usable: it is read, not claimed, to learn whose username to check); an unknown, used, expired or replaced link gets the one 400 `link expired or already used` and nothing changes.
Success sets the password, marks the link used and ends **every** session of the person — they then sign in at `/login`; lockout is untouched.
The admin's direct **Reset password** stays as it was

### Lockout

5 failed sign-ins for a username within 15 min lock it until 15 min after the last one (same 401); 20 sign-ins a minute per IP, then 429 with `Retry-After`.
The username failures and locks are kept per environment in `auth.db` (`login_failures`, `login_locks`; failures older than 15 min are deleted at the next failure), so a restart or deploy of the monitor does not clear a lockout; the per-IP limit is short-lived and stays in memory (a restart forgets it).
A locked person still sees the same refusal and waits, unless an admin lifts the lock (#846): the Users page shows **Locked until HH:MM** on that person's row with an **Unlock** button (`POST /api/admin/users/[id]/unlock`, `frontend/docs/users-and-roles.md`).
Unlock deletes the lock and the recent failures, so the person can sign in at once and the next 5 wrong passwords lock again; it ends or starts no session and leaves the password as it is.
It is audited `login_unlocked`; it is not a lockout, and the security digest counts it apart ("Lockouts lifted by an admin")

### Secure cookies

`Secure` except on plain http to `localhost`/`127.0.0.1` (the compose port), where a browser would drop them.
Opened from another machine over plain http, sign-in cannot work: put TLS in front first

### Service token

`MONITOR_API_TOKEN` (≥ 32 chars) as `Authorization: Bearer …` reads `GET /api/bots/*` without a session — the deploy health check, `promote.sh`, the SME agent and `stress_inputs.sh` use it (`env_monitor_token` in `scripts/env_lib.sh`).
Never a page, a close or a rebalance

### Security headers

Every response of the monitor tells the browser it may not be framed, sniffed or leak its address (#980): pages, API answers, the 401, the 500 and the redirect to sign-in.
The list is one module, `lib/securityHeaders.js` (`SECURITY_HEADERS`, `contentSecurityPolicy`), and `proxy.js` sets it on every response it returns or lets through (`withSecurityHeaders`); Next's own static files (`/_next/static`) are outside the proxy and carry none.
- `Content-Security-Policy: frame-ancestors 'none'; object-src 'none'; base-uri 'self'; form-action 'self'; script-src 'self' 'nonce-…' 'strict-dynamic'; connect-src 'self'`.
  The first four (`BASE_POLICY`, #980): no other site can put the monitor in a hidden frame and make a person click Close or Delete.
  `script-src` (#1006): the browser runs only the scripts the monitor sent with this request's nonce, and the scripts those load; an injected script has no nonce and does not run, so a flaw in one page cannot act with a manager's session.
  `connect-src 'self'`: the page's requests go to the monitor only.
- **The nonce:** `proxy.js` makes a fresh one per request (`newNonce`, 128 random bits) and puts it in the response's policy and, on a request it lets through, in the request's own `Content-Security-Policy` header.
  Next reads it there and adds it to every script of the page; every page already renders on demand (the root layout reads the session cookie), so the build is unchanged.
  The redirects, the 401 and the API answers carry a nonce too, though nothing on them runs.
- **Never `'unsafe-inline'` or `'unsafe-eval'` in production.**
  The one exception is `'unsafe-eval'` under `next dev` (`isDevelopment`: `NODE_ENV=development`; React's development build evaluates code for its call stacks); `next build` sets `NODE_ENV=production`, and the tests check that production, test and an unset `NODE_ENV` send no unsafe source.
- `X-Frame-Options: DENY` — the same for browsers that ignore `frame-ancestors`.
- `X-Content-Type-Options: nosniff` — a JSON or CSV answer is never run as a script.
- `Referrer-Policy: same-origin` — the monitor's addresses never leave in a `Referer` header; the `/reset` page sends `no-referrer`, stricter, since its token is in its URL.
- `Permissions-Policy: camera=(), microphone=(), geolocation=()` — the monitor uses none of them.
- `Cache-Control: no-store` on every `/api` response.
  The proxy's value replaces a route's own: on a response it lets through, Next sends the proxy's header and drops the route's of the same name.
  Every route sets plain `no-store` today; a route that needs more directives is handled in `lib/securityHeaders.js`, and the test fails on a route file that sets another value.
- No `X-Powered-By` (`poweredByHeader: false` in `next.config.mjs`).
`__tests__/security-headers.test.js` checks each case through `proxy.js`, and `e2e/headers.spec.js` checks them on the production build (`npm run test:phone`); a failure names the path and the header (`headerProblems`, which compares the policy with the one its own nonce gives).
The browser check also opens every page and dialog and fails on any policy violation, naming the page, the directive and the blocked source ([`testing.md`](testing.md) "Viewport check").
No violation is reported anywhere outside the monitor: the policy has no `report-uri`.
Not set: HSTS and `style-src` (the monitor is plain http on localhost; its styles are out of this policy's scope).

### Logs

One JSON line for each of these, with username and IP:
- a sign-in, a failure (reason, `locked`), a lockout, a rate limit, a sign-out and the first admin;
- a user change: `user created`, `role changed`, `password reset` (with `event: password_reset`), `reset link issued` (with `expires_at`), `signed out everywhere`, `sign-in lock lifted` (with `event: login_unlocked` and `locked_until`) and `user deleted`, each with `by`;
- a reset by link: `password reset by link`, with `event: password_reset`, `via: link`, the person, `by` (the admin who issued it) and the IP;
- a refused link: a WARN `reset by link refused` with the IP only;
- a password change: `password changed` (with `event: password_changed`) or `password change failed`;
- another session signed out by its owner: `session ended` (with `event: session_ended` and `target_session`, #584);
- a session ended for inactivity: `session expired: not used` (with `event: session_expired`, `target_session`, `idle_hours` and `limit_hours`, #821);
- a person's own data downloaded: `my data exported` with the counts per section (#750);
- a refused action.

Never a password, hash, token or `AUTH_SECRET`

### Audit

`data/monitor/audit.jsonl` sits beside the user database (`AUDIT_PATH`; off for an in-memory database).
It is append-only and owner-only.
Each line is JSON, `{time, action, username, role, …}`, one per action:
- `signed_in`, `sign_in_failed` (reason), `locked` and `signed_out`;
- `login_unlocked` (an admin lifted a sign-in lock, #846), with `target` and the lifted `locked_until`, where `username` and `role` are the admin's;
- `password_changed` and `password_change_failed` (reason `password` or `locked`);
- `user_created` (`to` = the role) and `role_changed`;
- `password_reset` (an admin set another person's password, #306);
- `reset_link_issued` (with `expires_at`, #307);
- `user_deleted` and `signed_out_everywhere`, each with `target`, where `username` and `role` are the admin's;
- `account_deleted` (a person deleted their own account, #543), where `username` and `role` are the person's;
- `account_link_added` and `account_link_removed` (#760), with `target` (the manager) and `account_id`, where `username` and `role` are the admin's;
- `session_ended` (a person signed out one of their other sessions, #584), with `target_session` (a short id, never the token or its hash);
- `session_expired` (a session unused for its role's idle limit ended at its next refresh, #821), with `target_session` (the short id) and `idle_hours`; never a token, hash or address;
- `my_data_exported` (a person downloaded their own data, #750), with `counts` per section, never the content;
- `password_reset_by_link`, where `username` and `role` are the person's, `by` is the admin who issued the link, and `ip` is set;
- the analytics retention lines `events_pruned`, `events_deleted`, `events_exported` and their `_failed` forms (counts only, never an event; see "Analytics");
- `survey_answers_deleted` and `survey_answers_delete_failed` (counts only, never an answer);
- `survey_text_purged` and `survey_text_purge_failed` (the daily erasure of survey free text older than 24 months, #849: `retention_days` and the `erased` count, never a text, user id or name);
- `analytics_consent_changed` (`consent` true or false);
- `survey_answered` (`survey_id` only, never the codes or text, #490);
- `nps_survey_changed` (`change`: shown, opt_out or opt_in, #490);
- `answers_survey_shown` (the four answers card was shown, nothing else, #498);
- `manual_close` and `manual_rebalance` (bot, position ids or dry run, the bot's status and, for a close, what it filled).
- `audit_exported` (an admin downloaded the trail as CSV, #702: `filters`, `lines`, `cut`, `skipped` and `complete`, never an exported line);
- `futures_hedge_switched` (bot, `enabled` true or false and the bot's status; #657, admins only);
- `parameter_change_previewed` (#682, a lab apply preview was read: `run_id`, `underlying`, `config`, `changes` with each `key`, `current` and `proposed`, `needs_product_owner`, `stale` and `line`, the same in plain words; never the confirm token);
- `parameter_change_recorded` (#741, a manager confirmed a lab run's change and it was recorded, nothing applied: `run_id`, `underlying`, `config`, `changes` with each `key`, `old` and `new`, `token_id` (a hash prefix, never the token), `applied: false` and `line`);
- `parameter_change_dropped` (#890, a manager decided to leave the setting as it is and the drop was recorded, nothing applied: `run_id`, `underlying`, `config`, `applied: false` and `line`; no setting value).
Every line ends with two fields of the hash chain (#619, `lib/auth/auditchain.js`): `prev`, the SHA-256 of the previous line's exact bytes (`""` for the first line of the trail), and `line_hash`, the SHA-256 of the line itself up to `,"line_hash"`.
Both are hashes of audit lines, never of a password or a token; the Audit page leaves them out of the detail column and the export out of the file.
Never a password, hash or token (nor a reset link).
Admins read it on the Audit page (below)

The first start with no users creates an admin from `ADMIN_USERNAME` / `ADMIN_PASSWORD` / `ADMIN_EMAIL`; later starts never touch existing users.
The server exits at start (`instrumentation-node.js`) when `AUTH_SECRET` is missing or shorter than 32 bytes, or the database cannot be opened.

### Security digest

An admin hears about password guessing and odd account changes from a weekly digest and a same-day alert (#717), not by reading the audit trail.
Both come from the agents' host (`scripts/agents/security.sh`, `go run ./cmd/security`, pure rules in `internal/security`), as Mac notifications; the monitor has no new page or route for them.
They read the audit trail (above) and its archives, never write it, and hold counts only: never a password, token, reset link, IP address or a person's name.
They read the trail rather than `login_failures`, because failures there are deleted after 15 minutes and a weekly count needs the history.
The weekly digest of the last ISO week (Monday to Sunday, UTC), per environment:
- the audit chain first: "Audit chain intact — N lines checked." or "Audit chain BROKEN: <file, line and reason>", which opens the digest before any count;
- for failed sign-ins, lockouts, lockouts lifted by an admin, failed password changes, passwords set by an admin, reset links issued, passwords reset with a link, role changes, users created, users deleted by an admin, accounts deleted by their owner, sessions ended and signed out everywhere: the count this week and the week before;
- usernames locked out this week, and distinct sources (IP addresses) signing in this week, as counts;
- the date of the last change of the admin role (any line that gave or took it, the first-admin setup included);
- the "Access" line (#919), at the end of the week and of the week before: people per role (admin, manager, user), managers with no account link, and accounts unused for 90 days;
  - it replays `user_created`, `role_changed`, `user_deleted`, `account_deleted`, `signed_in` and `account_link_added`/`_removed` from the first line, because a role at a point in time is not in any single line (it never reads `auth.db`);
  - a manager's links survive a role change, as in `account_links`, and go with the account;
  - unused is the Users page's rule (`UNUSED_DAYS` in `lib/users.js`, the same 90 as `security.UnusedDays`, kept equal by a test): the last sign-in 90 whole days or more before the week's end, or never signed in and created that long ago;
  - when the trail cannot rebuild them (no first-admin `user_created` line, or a line acting on someone the trail never created: archives missing), it says "access count incomplete" and gives no figure;
- "No data yet" when the trail has no line.
It is one notification per environment ("Security 2026-W45: chain intact; 12 failed sign-ins (3 the week before), 2 lockouts (0), 0 role changes (0). Access: 1 admin, 2 managers, 4 users (1 admin, 2 managers, 5 users the week before); 1 manager with no account link (0); 3 unused for 90 days (2).") and the "Security" section of that week's usage report.
The alert rules, fixed values in `internal/security/alerts.go`, not settings:
- at least 10 failed sign-ins for one username within any hour: one alert per username and UTC day, with the most in any hour;
- 3 or more lockouts in one UTC day: one alert per day;
- any role change to admin outside the first-admin setup (a `role_changed` to admin, or an admin creating another admin; the first start's own admin is the setup): one alert per change, with its date and time.
The check runs at most every 30 minutes over the last 48 hours of lines, so an alert reaches the admin the same day.
Its text states the count and the rule that fired and says the Audit page names it; the IDs of alerts raised are kept (with a hash of the username, never the name), so one pattern never alerts twice.
