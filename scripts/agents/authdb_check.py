#!/usr/bin/env python3
"""authdb_check.py — the restore check of the monitor's users database (#1047).

    python3 scripts/agents/authdb_check.py <copy>/auth.db [--previous <earlier copy>/auth.db]

backup_data.sh runs it on the night's copy of auth.db, and the restore steps
(docs/operations.md "Nightly backup and restore") run it first on the copy to
restore. It opens the copy read-only with Python's own sqlite3 (no new
dependency, nothing native to build: the runner already needs python3; the
monitor's sql.js store needs node_modules, which a clone may not have) and
fails, naming auth.db, when the file:
  - does not open as SQLite or fails PRAGMA integrity_check (torn, truncated, not a database);
  - lacks a table or column the monitor's sign-in reads (REQUIRED, from frontend/lib/auth/store.js);
  - holds no admin (nobody could manage the users after a restore).
With --previous (backup_data.sh passes the newest earlier copy whose auth.db
passes this check on its own: a torn or admin-less copy is never the baseline):
  - users that fell to zero, or an admin of that copy who is gone or no longer
    an admin, fails; other changes are printed as counts. An admin is the same
    account only with the same id, username and created_at (kept in memory,
    never printed): a wiped database whose new first admin got id 1 again is
    not the old admin. A previous copy that cannot be read is said
    (previous=unreadable) and not compared.
Prints counts only — never a username, email, id or hash:
    RESULT users=3 admin=1 manager=1 user=1 vs_previous=users+1,user+1
On failure: one line on stderr, exit 1. Never writes to the file."""
import argparse
import os
import sqlite3
import sys
import urllib.parse

ROLES = ("admin", "manager", "user")
# What the monitor's sign-in needs from the file (frontend/lib/auth/store.js
# SCHEMA): the users, sessions and lockout tables, and reset links. Tables the
# store added later (surveys, notifications, account links) it creates itself
# on open, so a copy older than them still restores.
REQUIRED = {
    "users": ("id", "username", "password_hash", "role", "created_at"),
    "refresh_tokens": ("token_hash", "user_id", "expires_at"),
    "login_failures": ("username", "at"),
    "login_locks": ("username", "until"),
    "reset_tokens": ("token_hash", "user_id", "expires_at"),
}


class CheckError(Exception):
    """The copy cannot be restored; the message names no user."""


def read(path):
    """Opens auth.db read-only and checks it → {"roles": {role: n}, "users": n, "admins": {(id, username, created_at)}}.

    The admins' identities stay in memory to compare two copies; nothing prints them."""
    if not os.path.isfile(path):
        raise CheckError("auth.db: no such file")
    uri = "file:" + urllib.parse.quote(os.path.abspath(path)) + "?mode=ro"
    try:
        con = sqlite3.connect(uri, uri=True)
    except sqlite3.Error as e:
        raise CheckError(f"auth.db does not open as SQLite: {e}") from None
    try:
        try:
            result = [r[0] for r in con.execute("PRAGMA integrity_check")]
        except sqlite3.Error as e:
            raise CheckError(f"auth.db does not open as SQLite: {e}") from None
        if result != ["ok"]:
            raise CheckError(f"auth.db fails the integrity check ({len(result)} problem(s))")
        for table, cols in REQUIRED.items():
            have = {r[1] for r in con.execute(f"PRAGMA table_info({table})")}
            if not have:
                raise CheckError(f"auth.db has no {table} table")
            missing = [c for c in cols if c not in have]
            if missing:
                raise CheckError(f"auth.db {table} lacks column(s) {', '.join(missing)}")
        roles = {role: n for role, n in con.execute("SELECT role, COUNT(*) FROM users GROUP BY role")}
        admins = set(con.execute("SELECT id, username, created_at FROM users WHERE role = 'admin'"))
    except sqlite3.Error as e:
        raise CheckError(f"auth.db cannot be read: {e}") from None
    finally:
        con.close()
    return {"roles": roles, "users": sum(roles.values()), "admins": admins}


def counts(db):
    """'users=3 admin=1 manager=1 user=1' (+ other=n for a role the monitor does not know)."""
    parts = [f"users={db['users']}"] + [f"{r}={db['roles'].get(r, 0)}" for r in ROLES]
    other = sum(n for r, n in db["roles"].items() if r not in ROLES)
    return " ".join(parts + ([f"other={other}"] if other else []))


def delta(now, before):
    """'users+1,user+1', or 'none' when every count is the same."""
    out = []
    for name, a, b in [("users", now["users"], before["users"])] + [
            (r, now["roles"].get(r, 0), before["roles"].get(r, 0)) for r in ROLES]:
        if a != b:
            out.append(f"{name}{a - b:+d}")
    return ",".join(out) or "none"


def check(path, previous=None):
    """→ the RESULT line; raises CheckError when the copy must fail the backup."""
    db = read(path)
    if db["users"] == 0 or not db["admins"]:
        before = ""
        if previous:
            try:
                before = f" (the previous copy had {read(previous)['users']} user(s))"
            except CheckError:
                pass
        if db["users"] == 0:
            raise CheckError(f"auth.db holds no user{before}")
        raise CheckError(f"auth.db holds no admin ({counts(db)})")
    line = f"RESULT {counts(db)}"
    if previous:
        try:
            prev = read(previous)
        except CheckError:
            return line + " previous=unreadable"
        gone = prev["admins"] - db["admins"]
        if gone:
            raise CheckError(f"auth.db: {len(gone)} admin(s) of the previous copy gone or no longer admin ({counts(db)})")
        line += f" vs_previous={delta(db, prev)}"
    return line


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("db", help="the copied auth.db")
    ap.add_argument("--previous", help="the same file in the newest earlier copy that holds it")
    args = ap.parse_args(argv)
    try:
        print(check(args.db, args.previous))
    except CheckError as e:
        print(f"authdb_check: {e}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
