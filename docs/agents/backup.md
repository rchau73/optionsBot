# Nightly backup

Part of [Agentic development](../../AGENTIC.md).

The journal is the bots' only history, so the tick copies it every night (#328, epic E6).
On the first tick after 00:00 UTC, [`backup_data.sh`](../../scripts/agents/backup_data.sh) copies, for each environment (stable, mvp) and bot it runs (`env_bots`: `btc eth`, plus `sol xrp` with `BOT_LINEAR=1`, #1004; `BACKUP_BOTS` overrides it) whose folder exists,
`orders.log`, `data/pnl_history.jsonl`, `data/regime_history.jsonl`, `data/direction_history.jsonl`, `data/shadow_legs.jsonl` and `data/archive/`
to `<envs>/history/backups/<date>/<env>/<bot>/`.
Each environment's monitor files go to `<date>/<env>/monitor/` (#650), read from the running monitor's `monitor-auth` volume through `scripts/envctl.sh <env> cp monitor:/app/data/monitor/. <temp>` (read-only), else — the monitor not running, the log naming the source — from the clone's `data/monitor/`.
The monitor's allow-list (`MONITOR_FILES` in the script, pinned by `test_backup.py`): `auth.db` (users), `events.jsonl` (analytics), `assistant.jsonl` (#438), `requests.jsonl` and `requests_status.jsonl` (#409), `audit.jsonl` and its archives `audit.<UTC time>.jsonl` (#619); plain files only, nothing else of the volume.
The assistant review's `closures.jsonl` (#704) joins them from the clone's `data/monitor/assistant_reviews/`: a person's record, which the weekly job cannot rebuild.
Every copied `.jsonl` must parse (`backupcheck -lines`; a torn last line is allowed) and the audit trail's hash chain must hold on the copy (`backupcheck -audit`, `internal/backup.CheckAuditChain`: the Audit page's `verifyChain`, both tested on `tests/testdata/audit_chain/`).
**Damage the live file already held** (#942) is not a new failure: each monitor file is compared with the newest copy before today, good or `.failed`, that holds that file of that environment (`backupcheck -lines|-audit … -previous …`, `CheckLinesSince`, `CheckAuditChainSince`).
The audit chain is compared, per environment, with the newest earlier copy holding that environment's `audit.jsonl` or one of its archives; the log line names the copy compared with.
Why per file (#1044): on 2026-12-09 neither monitor was running and the clones had no monitor files, so that night's copy held none; on 2026-12-10, compared with it, mvp's old damage counted as new and the night failed.
An environment whose monitor files an earlier copy has and tonight's copy has none is logged ("no monitor files backed up"), not failed: the monitor may be down.
A damaged line, or a break in the chain, whose bytes up to and including that line start a file of that copy (an archive counts: after a rotation it is yesterday's `audit.jsonl`) is counted as `known=` in the log line, logged once more as "already in the <date> copy", and passes; the chain goes on from that line.
New damage fails its night, with the alert below, and is known the next night.
Why: a torn append of the assistant log on 2026-10-29 and an unchained audit line written by the pre-chain monitor during the 2026-11-04 13:20 rollback deploy were in every later copy, so every night failed from 2026-11-06 and no backup was kept, the bots' journals included.
The Audit page still shows that break; the backup only stops failing on it.
Named files only: no `.env`, no secret (an `.env*` found in the archive is dropped).
It reads the live files and never writes to them or to the volume.
No Claude call, no git, no order; `gh` only to file a failure.

**Restore check:** `go run ./cmd/backupcheck` (`internal/backup.Check`) replays each copied journal, archived ones included, with `orders.ReplayFile`.
It fails on an unreadable line (a torn last line, a copy racing an append, is allowed) or when the copy holds fewer events than the previous good backup (its `check.json`; an archived journal counts, so `--reset-history` is not a loss).
A bot folder the previous backup had and that is now gone fails too.

**Users database** (#1047): `auth.db` is opened, not only copied, by [`authdb_check.py`](../../scripts/agents/authdb_check.py) on the night's copy.
It opens the copy read-only (`mode=ro`) with Python's own `sqlite3`: no new dependency and nothing native to build, where the monitor's store (sql.js) would need the frontend's `node_modules` on the runner.
It fails, naming `auth.db`, when the copy is not SQLite or fails `PRAGMA integrity_check` (torn, truncated, empty), lacks a table or column the monitor's sign-in reads (`REQUIRED`, pinned to `frontend/lib/auth/store.js` by `test_authdb_check.py`), or holds no admin.
It is compared with the newest earlier copy, good or `.failed`, whose `auth.db` passes the check on its own (`good_authdb`; a torn or admin-less copy is never the baseline, #1057 review): users falling to zero, or an admin of that copy deleted or no longer admin, fails; other changes are logged as counts (`vs_previous=users+1,user+1`).
An admin is the same account only with the same id, username and creation time (kept in memory, never printed): a database wiped and re-created, whose new first admin got id 1 again, fails.
Why a `.failed` copy may be the baseline: an admin removed on purpose fails one night and is the baseline the next, instead of failing every night.
`auth.db` is checked even on a night another check failed, so an unchecked copy kept in `.failed` never becomes a baseline that hides a removed admin.
The log line counts users per role (`users database (auth.db) intact — users=3 admin=1 manager=1 user=1`); never a username, email, id or hash.
No `auth.db` tonight passes and is said: "the monitor was never set up", or, when an earlier copy has one and the files came from the clone (the monitor down), "no users database (auth.db) backed up".
A running monitor whose volume holds no `auth.db` while an earlier copy has one fails: the users are gone from the live volume.
The fixture `tests/testdata/backup_auth/auth.db` was written by the monitor's own store; `frontend/__tests__/auth-restore-drill.test.js` restores it into an empty folder, runs the check and signs in with its admin.
The copy is built in `.<date>.partial` and becomes `<date>` only when every check passes; then the newest `BACKUP_KEEP_DAYS` (14) are kept.
A failure keeps the copy as `<date>.failed`, notifies, files one `bug` `E6` issue `[E6] Backup failed: <date>` in Triage, ends the run `failed`, prunes nothing, and is retried once on a later tick; `data/agents/backup/<date>.done` marks the day done after a success or the second attempt.
The issue is filed within the failing run (#942: the desktop notification alone went unseen for 24 nights), none while one is open, and holds the date, the attempt and the env/bot names only — never a path, a line of a file or a secret.
Run ledger: agent `backup`, outcome `backed_up` or `failed`, only when there was something to copy.
Log: `data/agents/backup/<date>.log`.
Tests: `test_backup.py` (end to end on throwaway environments), `test_authdb_check.py`, `frontend/__tests__/auth-restore-drill.test.js` and `tests/backup_check_test.go`.
Restore steps: [operations](../operations.md#nightly-backup-and-restore).
