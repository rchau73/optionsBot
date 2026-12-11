"""Tests of the users database's restore check (authdb_check.py, #1047):
python3 -m unittest discover -s scripts/agents -p 'test_authdb_check.py'

The fixture tests/testdata/backup_auth/auth.db was written by the monitor's own
store (frontend/lib/auth/store.js): one admin, one manager, one user. The
restore drill that signs in with it is frontend/__tests__/auth-restore-drill.test.js."""
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
sys.path.insert(0, HERE)
import authdb_check  # noqa: E402

FIXTURE = os.path.join(REPO, "tests", "testdata", "backup_auth", "auth.db")
STORE_JS = os.path.join(REPO, "frontend", "lib", "auth", "store.js")
# What may never be printed (#1047 privacy): the fixture's usernames, email and hashes.
PRIVATE = ("drill-", "example.com", "$argon2")


class AuthDbCheckTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)

    def copy(self, name="auth.db"):
        path = os.path.join(self.tmp, name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        shutil.copyfile(FIXTURE, path)
        return path

    def edit(self, path, *sql):
        con = sqlite3.connect(path)
        for s in sql:
            con.execute(s)
        con.commit()
        con.close()

    def run_cli(self, *args):
        p = subprocess.run([sys.executable, os.path.join(HERE, "authdb_check.py"), *args],
                           capture_output=True, text=True, timeout=30)
        out = p.stdout + p.stderr
        for private in PRIVATE:
            self.assertNotIn(private, out)
        return p.returncode, out

    def test_scenario_good_copy(self):
        """Then the backup log says the users database is intact, with counts per role."""
        db = self.copy()
        with open(db, "rb") as f:
            before = f.read()
        rc, out = self.run_cli(db)
        self.assertEqual(rc, 0, out)
        self.assertEqual(out.strip(), "RESULT users=3 admin=1 manager=1 user=1")
        # Read-only: the copy is unchanged and no journal was left beside it.
        with open(db, "rb") as f:
            self.assertEqual(f.read(), before)
        self.assertEqual(os.listdir(self.tmp), ["auth.db"])

    def test_scenario_truncated_copy(self):
        """Then the backup fails and names auth.db — torn half-way, emptied, or not a database at all."""
        size = os.path.getsize(FIXTURE)
        for name, cut in (("half", size // 2), ("one page short", size - 4096), ("torn header", 50), ("empty", 0)):
            with self.subTest(name):
                db = self.copy(f"{name}/auth.db")
                with open(db, "r+b") as f:
                    f.truncate(cut)
                rc, out = self.run_cli(db)
                self.assertEqual(rc, 1, out)
                self.assertIn("auth.db", out)
        db = os.path.join(self.tmp, "text", "auth.db")
        os.makedirs(os.path.dirname(db))
        with open(db, "w") as f:
            f.write("users")
        rc, out = self.run_cli(db)
        self.assertEqual(rc, 1, out)
        self.assertIn("auth.db does not open as SQLite", out)

    def test_scenario_no_admin(self):
        """Then the backup fails."""
        db = self.copy()
        self.edit(db, "UPDATE users SET role = 'manager' WHERE role = 'admin'")
        rc, out = self.run_cli(db)
        self.assertEqual(rc, 1, out)
        self.assertIn("auth.db holds no admin (users=3 admin=0 manager=2 user=1)", out)

    def test_users_fell_to_zero(self):
        prev = self.copy("prev/auth.db")
        db = self.copy()
        self.edit(db, "DELETE FROM users")
        rc, out = self.run_cli(db, "--previous", prev)
        self.assertEqual(rc, 1, out)
        self.assertIn("auth.db holds no user (the previous copy had 3 user(s))", out)

    def test_an_admin_gone_since_the_previous_copy_fails_even_with_another(self):
        prev = self.copy("prev/auth.db")
        db = self.copy()
        self.edit(db, "UPDATE users SET role = 'user' WHERE role = 'admin'", "UPDATE users SET role = 'admin' WHERE role = 'manager'")
        rc, out = self.run_cli(db, "--previous", prev)
        self.assertEqual(rc, 1, out)
        self.assertIn("1 admin(s) of the previous copy gone or no longer admin", out)

    def test_a_recreated_database_whose_new_admin_has_the_old_id_fails(self):
        """Review of #1057: the volume lost, the monitor starts on an empty file and its first admin gets id 1
        again — another account (another name, or the same name created anew), so the old admin is gone."""
        prev = self.copy("prev/auth.db")
        pcon = sqlite3.connect(prev)
        old = pcon.execute("SELECT username FROM users WHERE id = 1").fetchone()[0]
        pcon.close()
        for name, username, created in (("another name", "drill-other", 1796083200), ("same name, new account", None, 1796169600)):
            with self.subTest(name):
                db = self.copy(f"{name}/auth.db")
                self.edit(db, "DELETE FROM users", "DELETE FROM sqlite_sequence")
                con = sqlite3.connect(db)
                con.execute("INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES (1, ?, 'h', 'admin', ?, ?)",
                            (username or old, created, created))
                con.commit()
                con.close()
                rc, out = self.run_cli(db, "--previous", prev)
                self.assertEqual(rc, 1, out)
                self.assertIn("1 admin(s) of the previous copy gone or no longer admin (users=1 admin=1 manager=0 user=0)", out)

    def test_other_changes_are_counts(self):
        prev = self.copy("prev/auth.db")
        db = self.copy()
        self.edit(db, "INSERT INTO users (username, password_hash, role, created_at, updated_at) VALUES ('drill-new', 'h', 'user', 1, 1)")
        rc, out = self.run_cli(db, "--previous", prev)
        self.assertEqual(rc, 0, out)
        self.assertEqual(out.strip(), "RESULT users=4 admin=1 manager=1 user=2 vs_previous=users+1,user+1")
        rc, out = self.run_cli(prev, "--previous", prev)
        self.assertEqual(out.strip(), "RESULT users=3 admin=1 manager=1 user=1 vs_previous=none")

    def test_an_unreadable_previous_copy_is_said_not_compared(self):
        prev = os.path.join(self.tmp, "prev", "auth.db")
        os.makedirs(os.path.dirname(prev))
        with open(prev, "w") as f:
            f.write("torn")
        rc, out = self.run_cli(self.copy(), "--previous", prev)
        self.assertEqual(rc, 0, out)
        self.assertEqual(out.strip(), "RESULT users=3 admin=1 manager=1 user=1 previous=unreadable")

    def test_a_missing_table_or_column_fails(self):
        db = self.copy()
        self.edit(db, "DROP TABLE login_locks")
        rc, out = self.run_cli(db)
        self.assertEqual((rc, out.strip()), (1, "authdb_check: auth.db has no login_locks table"))
        db = os.path.join(self.tmp, "cols", "auth.db")
        os.makedirs(os.path.dirname(db))
        self.edit(db, "CREATE TABLE users (id INTEGER, username TEXT, role TEXT)")
        rc, out = self.run_cli(db)
        self.assertIn("auth.db users lacks column(s) password_hash", out)

    def test_a_missing_file_fails(self):
        rc, out = self.run_cli(os.path.join(self.tmp, "auth.db"))
        self.assertEqual((rc, out.strip()), (1, "authdb_check: auth.db: no such file"))

    def test_required_tables_are_the_monitors(self):
        """REQUIRED names only tables and columns the monitor's store creates (store.js SCHEMA)."""
        with open(STORE_JS) as f:
            js = f.read()
        tables = {m.group(1): m.group(2) for m in re.finditer(r"CREATE TABLE IF NOT EXISTS (\w+) \((.*?)\n\);", js, re.S)}
        for table, cols in authdb_check.REQUIRED.items():
            self.assertIn(table, tables)
            for col in cols:
                self.assertRegex(tables[table], rf"(?m)^\s*{col}\s", f"{table}.{col}")


if __name__ == "__main__":
    unittest.main()
