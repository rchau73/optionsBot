# Two-factor sign-in: decision brief (#934)

**Status:** decided 2026-12-15 on #934: **option (d), not now.** The monitor is local and the product owner is its only user.
This brief stays as the record; revisit it before any external user signs in.
Nothing here is built.
**The ask (answered):** choose option (a), (b), (c) or (d) below.
The PRD (E7) defers 2FA "until the basics ship"; they have shipped.
**Recommendation in one line:** option (a) first, an authenticator-app code (TOTP) required for admins, then widen to managers (b) once admins have used it for a month.

## 1. Threat model

### Who can move money-side settings today

Sign-in is a username and password.
The roles are enforced on the server (`frontend/lib/auth/routeRoles.js`, the role matrix).

| Role | Can do that matters | Audit action |
|---|---|---|
| admin | everything below, plus add users, change roles, reset passwords, issue reset links, unlock, switch the futures hedge | `role_changed`, `password_reset`, `reset_link_issued`, `login_unlocked`, `futures_hedge_switched` |
| manager | manual close of a position, manual rebalance, parameter change from the lab (for accounts they manage) | `manual_close`, `manual_rebalance`, `parameter_change_recorded` |
| user | read-only | none |

The platform never handles deposits, transfers or withdrawals (decision 2026-10-18).
The worst a taken-over account can do is close or resize positions, change strategy parameters, or (admin) take over other accounts.
That is real financial harm, not a data leak only.

### How an account is taken over

| Path | Today's defence | What 2FA adds |
|---|---|---|
| Guessed password | 12+ characters, a common-password list, argon2id, lockout (5 wrong in 15 min), 20 sign-ins a minute per IP | a guessed password alone no longer signs in |
| Reused password (leaked elsewhere) | none specific; lockout does not help, the first try is right | the main gap: the attacker has the right password |
| Phished password | sign-in summary shows the last sign-in and wrong attempts; sessions can be ended; admin idle limit 12 h | blocks a replay later; a live phishing proxy can still relay a TOTP code (only passkeys stop that) |
| Stolen reset link | single use, expires, ends every session on use, audited `reset_link_issued` | the link sets a password, not a second factor: with 2FA enrolled, the link alone still cannot sign in |
| Stolen session cookie | HttpOnly, SameSite=Lax, 15 min access token, revocable sessions | nothing: 2FA happens at sign-in only |

### Data we already record (counts only)

The monitor already writes what is needed to size the risk, without any new collection:
- `sign_in_failed`, `locked` and `login_unlocked` lines in the audit trail;
- the admin's weekly security digest (counts of failures, lockouts, lockouts lifted by an admin, resets);
- `reset_link_issued` and `password_reset` lines.

**To fill in before deciding (the product owner or the PM agent, from the digest; this brief states no figure it has not read):**
- wrong-password attempts per week, split known and unknown usernames;
- lockouts per month, and how many of them an admin lifted;
- resets and reset links per month;
- how many admins and managers exist.

Reading guide: lockouts on *known* usernames from many addresses point to guessing (supports a, b); none at all means the risk is the reused password, which the logs cannot show (still supports a).

## 2. Options

All four assume TOTP (RFC 6238, any authenticator app).
Passkeys / WebAuthn are a later step, not an option here: more effort, and they need a device-loss story first.

| | (a) TOTP required for admins | (b) required for admins and managers, optional for users | (c) optional for everyone | (d) not now |
|---|---|---|---|---|
| **Effort** | Medium: secret store, enrol and verify screens, sign-in step, recovery codes, reset by a second admin, audit lines, tests in the role matrix. About one epic of 4 to 5 stories | (a) plus a "you must enrol" gate for managers; small extra | (a) minus the gate; same screens, less rollout pain | None |
| **User friction** | Admins only: one code per sign-in (admin idle limit is already 12 h, so about once a day) | Managers too: their sessions last 14 days, so a code about every two weeks | None unless they opt in | None |
| **Lock-out risk** | Highest impact: the admin who loses the phone has no one to reset them if they are the only admin | Same, plus managers lose access to their account's controls until reset | Only for people who opt in | None |
| **Recovery risk** | Needs recovery codes and a second admin; with one admin, the operator step below | Managers are reset by an admin: an easy path, but also a social-engineering target | Same, spread over more people | A takeover of an admin or manager has no second barrier |
| **Covers the threat** | The most powerful accounts, the smallest group | Everyone who can move money-side settings | Only the careful; the exposed accounts are the ones that skip it | Reused-password takeover stays open |
| **What a person must do** | Each admin: scan a QR code once, keep 10 recovery codes. Operator: a break-glass reset (below) | Same for managers, who need guidance (help text, assistant answers) | Same, only if they choose | Nothing; the owner commits to the signals below |

Not a person's secret in this repo: the TOTP seed is per person, stored encrypted in `auth.db`; the encryption key is a new platform secret in the monitor's environment (`.env`), set once by the operator.

### Option (d), the signals that would change it

Pick (d) only with these as the tripwires, to be reviewed in the monthly security digest:
- any confirmed takeover, or a sign-in the person did not make that is not a typo;
- a lockout wave on known usernames from more than one address;
- a first outside customer, or a manager who is not the owner (the legal gate, PRD section 11, opens);
- a customer or counsel asks for it in a contract.

## 3. Recovery

- **Recovery codes:** 10 single-use codes shown once at enrolment, stored only as hashes (like passwords).
  Using one signs in and tells the person to enrol again.
  A "codes left" count shows on the Account page; at 2 left, a notice in the bell.
- **Who may reset a second factor:**
  - a manager or user: any admin, after the confirmation dialog that says what follows;
  - an admin: never alone.
    A second admin must approve it (two different people, both audited), and the first admin cannot approve their own;
  - the only admin (or none available): the operator step, a documented command run on the server by whoever holds the host, never a web route.
    It is audited when the monitor next starts.
- **Reset effects:** removing a second factor ends every session of that person, like a password reset; they enrol again at next sign-in.
- **A password reset link does not remove 2FA.** Otherwise a stolen link would defeat the purpose.
- **Lockout:** wrong codes count with wrong passwords toward the same 5-in-15-minutes lock; a code can be used once per 30-second window.
- **Audit lines (new, with `by` and `target`, never a code, seed or recovery code):** `two_factor_enrolled`, `two_factor_sign_in_failed`, `two_factor_recovery_used`, `two_factor_reset_requested`, `two_factor_reset_approved`, `two_factor_reset_done`.
- **Plain-words messages (draft):**
  - sign-in step: "Enter the 6-digit code from your authenticator app.";
  - wrong code: "That code did not work.
    Check your phone's clock and try the next one." (the same text for a wrong code and a used one, no hint which);
  - enrolment: "Keep these 10 codes somewhere safe.
    Each works once.
    If you lose your phone and these, an admin has to reset you.";
  - admin reset: "They will be signed out everywhere and set up their code again at next sign-in.".

### The read-only `MONITOR_API_TOKEN`

Unaffected.
It is a service token for scripts (the agents, the health check, stress inputs), not a person: it signs in nowhere, holds no role, and reaches only read-only routes. 2FA belongs to the person's sign-in at `/login` and to nothing under `/api` that the token uses.
The role matrix test already calls every route with that token; it stays as it is and gains the new routes.

## 4. Recommendation

**Option (a) now, with (b) as the planned next step.** Reasons:
1. The admin is the account that can take over every other account, so it is the best return on the effort.
2. Today the platform has few people; the lock-out risk is smallest and the rollout can be hand-held.
3. It tests the recovery design (the hard part) on the people best placed to use it, before managers are asked.
4. It does not lock the product into (c), which tends to protect only the careful.

Preconditions the person should confirm: there are at least two admins before it is switched on (else the break-glass step is the only recovery), and each admin has an authenticator app.

**Legal review:** **not needed**, on the present design.
A TOTP seed and hashed recovery codes are authentication secrets of a person already registered; no new category of personal data (no phone number, no SMS, no device identifier) is stored.
It would become **needs legal review** if an SMS or phone number, a device fingerprint or biometric data were added, or if 2FA were required of a customer who is a third party (PRD section 11).

### First buildable story: "Admins sign in with an authenticator code"

Size: one pull request, behind a switch that is off until the person turns it on for admins.

Acceptance criteria:
```gherkin
Scenario: an admin enrols
  Given I am an admin signed in with my password
  When I open Account and choose "Set up two-factor sign-in"
  Then I see a QR code and a text key, and I confirm with a valid 6-digit code
  And I am shown 10 recovery codes once
  And the audit has two_factor_enrolled with my username and no seed

Scenario: sign-in needs the code
  Given I am an admin with two-factor on
  When I type the right password
  Then I am asked for the 6-digit code, and no session exists before it is right
  And a wrong code answers the one plain-words message and counts toward the lockout

Scenario: a recovery code works once
  Given I lost my phone
  When I sign in with a recovery code
  Then I am signed in, the code is spent, and a notice says how many are left

Scenario: an admin is never reset alone
  Given two admins A and B
  When A asks to reset B's second factor
  Then it waits for approval by an admin other than A, and A approving their own request is refused
  And both the request and the approval are audited with their usernames

Scenario: the reset link does not remove it
  Given I have two-factor on
  When I use a reset link and set a new password
  Then I still need my code to sign in

Scenario: the service token and other roles are unchanged
  Given the read-only MONITOR_API_TOKEN
  Then every route it reads still answers as before
  And managers and users sign in as before
  And the role matrix covers each new route as every caller

Scenario: no secret leaks
  Then no seed, code or recovery code appears in a log, an audit line, the Active-sessions data or "my data" export, except the person's own enrolment status
```
Also in the story: the seed stored encrypted with a key from `.env` (a new platform secret, `.env.example` gets the name only); the glossary, the monitor guide and a golden assistant question; the bell notice at 2 recovery codes left.

Out of the first story: managers (b), users (c), passkeys, SSO (still out of scope).

## 5. After the decision

The decision (d) is recorded in `docs/product/decisions/2026-12-15-two-factor-not-now.md`.
Option (d) changes nothing in the product, so the PRD line "SSO and 2FA (later)" stays as it is.
Revisit before any external user signs in (the signals under option (d) above).
