# Audit trail retention: decision brief (#1071)

**Status: needs legal review (LGPD/GDPR retention and erasure).**
**No retention period is decided.**
Any number of years below is an assumption to confirm with counsel, not a proposal of the agents.
The decision is the product owner's, after counsel answers; a follow-up story is filed then.
No code in this story deletes or rewrites anything.

## What the trail holds

`audit.jsonl` in the monitor's data folder, one JSON line per audited action ([frontend/docs/audit.md](../../frontend/docs/audit.md), [personal-data.md](../../frontend/docs/personal-data.md) "audit.jsonl"):
- the actor's username and role, the action (sign-in, failed sign-in, lockout, password change, role change, user created or deleted, export …), the target person when the action has one, and a few fields (an IP address on a reset by link, the filters of an export);
- never a password, hash, token or reset link.

At `AUDIT_MAX_BYTES` (default 20 MB) the file is renamed `audit.<UTC time>.jsonl` and a new one starts.
**The app never deletes an archive**, so the trail only grows.
The weekly security digest carries one counts-only line: archives, their size in MB, the age of the oldest line in days and the current file's share of its limit.

## Why it is hash-chained

Each line carries `prev` (the hash of the line before, across files) and `line_hash` (its own hash).
An edited, removed or reordered line breaks the chain, and the Audit page's verify, the nightly backup check and the digest all report it.
That is what makes the trail evidence and not just a log.

## The tension

Deleting an account removes the row in `auth.db`, but the audit lines naming that person (as actor or target) stay.
A username is personal data, so the right to erasure (LGPD art. 18, GDPR art. 17) pulls one way, and the interest in an accountable record of security-relevant acts pulls the other.
Deleting or editing a line also breaks the chain.

## Legal question for counsel

**Needs legal review (LGPD/GDPR retention and erasure):**
1. Is there a legal basis (legitimate interest, security, legal obligation) to keep audit lines that name a person after their account is deleted, and for how long?
2. Is a stable pseudonym in place of the username enough to count as erased, given that a key or the user list could re-identify it?
3. Must a deleted person be told, on request, that audit lines remain?
4. Which period, if any, is acceptable for the archives, and does it differ by kind of line (failed sign-ins against role changes)?

## Options

Each states how the chain stays verifiable.

### A. Keep everything (today)
Nothing is deleted; archives stay as long as the host keeps them.
Chain: untouched, verifiable end to end.
Cost: growth without bound (one 20 MB archive per rotation); personal data kept indefinitely, the weakest answer to an erasure request.

### B. Archive, then delete archives older than N years
Move old archives off the host, then delete those older than N years (N is an assumption for counsel, not decided).
Chain: the oldest remaining archive's first line points to a `prev` that no longer exists.
Verification then starts from a **signed checkpoint** (the hash of the last deleted line, signed and stored), so the rest still verifies from that anchor.
Whole archives are removed, never single lines, so no remaining line changes.
Cost: a checkpoint and a deletion routine, both needing tests; the history before N years is gone.

### C. Keep the chain, pseudonymise a deleted person
When a person is deleted, replace their username in old lines with a stable pseudonym (the same one every time, so patterns stay readable).
Editing a line changes its hash, so every line after it would break.
Chain: re-chain only through a **signed checkpoint** that records, for each rewritten range, the old and the new hashes, so a verifier can show the rewrite was the sanctioned one and nothing else changed.
Cost: the most complex option; it rewrites a trail meant to be append-only, and the pseudonym may still be personal data if it can be re-linked.

## Recommendation

For now keep everything (A) until counsel answers, and watch the digest's line (archives, MB, oldest age).
Then B if counsel accepts a period (whole-archive deletion keeps the chain simplest), or C if counsel requires names erased but the history kept.
This weighs engineering risk only: the legal choice, and any period, is for counsel and the product owner.
