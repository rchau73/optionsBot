"""Tests of the nightly backup (backup_data.sh, #328), end to end on throwaway
environments: python3 -m unittest discover -s scripts/agents -p 'test_*.py'

The restore check itself (internal/backup) is tested in tests/backup_check_test.go;
here it runs as the real cmd/backupcheck, built once."""
import datetime
import hashlib
import json
import os
import shutil
import sqlite3
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
SECRET = "s3cr3t-client-id-value"
LINE = '{"timestamp":"2026-10-23T00:00:00Z","event":"skip","detail":"x"}\n'
# A chained audit trail as the monitor writes it (#619), shared with
# tests/backup_check_test.go and frontend __tests__/audit-chain.test.js.
AUDIT_FIXTURE = os.path.join(REPO, "tests", "testdata", "audit_chain")
AUDIT_ARCHIVE = "audit.20261104T031433123Z.jsonl"
# A users database written by the monitor's own store (#1047), shared with
# test_authdb_check.py and frontend __tests__/auth-restore-drill.test.js.
AUTH_DB_FIXTURE = os.path.join(REPO, "tests", "testdata", "backup_auth", "auth.db")
# The monitor files the backup may copy (#650): a change to it is a change to this list.
MONITOR_ALLOW_LIST = ["assistant.jsonl", "audit.jsonl", AUDIT_ARCHIVE, "auth.db", "events.jsonl",
                      "requests.jsonl", "requests_status.jsonl"]

# A fake docker on PATH (#650): `compose … ps -q --status running monitor`
# prints a container id while <env dir>/.fake-volume exists (the monitor-auth
# volume, the cwd being the environment's clone), and `compose … cp
# monitor:/app/data/monitor/. <dest>` copies it out. Every call is logged.
FAKE_DOCKER = """#!/usr/bin/env bash
echo "$*" >> "$FAKE_DOCKER_LOG"
vol="$PWD/.fake-volume"
for a in "$@"; do
  case "$a" in
    ps) [[ -d "$vol" ]] && echo 0f1e2d3c; exit 0 ;;
    cp) [[ -d "$vol" ]] || { echo "service monitor is not running" >&2; exit 1; }
        cp -R "$vol/." "${!#}"; exit 0 ;;
  esac
done
exit 1
"""
FAKE_OSASCRIPT = '#!/usr/bin/env bash\necho "$*" >> "$FAKE_NOTIFY_LOG"\n'
# gh (#942): `repo view` names the repo, `issue list` prints $FAKE_GH_OPEN (the
# open titles), `issue create` writes its arguments and body to
# $FAKE_GH_CREATED. Every call is logged; anything else (the board) fails.
FAKE_GH = """#!/usr/bin/env bash
echo "$*" >> "$FAKE_GH_LOG"
case "$1 $2" in
  "repo view") echo owner/repo ;;
  "issue list") cat "$FAKE_GH_OPEN" 2>/dev/null || true ;;
  "issue create")
    echo "ARGS $*" >> "$FAKE_GH_CREATED"
    while [[ $# -gt 0 ]]; do
      [[ "$1" == "--body-file" ]] && cat "$2" >> "$FAKE_GH_CREATED"
      shift
    done
    echo "https://github.com/owner/repo/issues/950" ;;
  *) exit 1 ;;
esac
"""
# The assistant log's damage of 2026-10-29 (#942): an append cut short, the next answer on its line.
TORN_MID = '{"kind":"answer","id":"a"}\n{"kind":"answer","id":"b","sources":["live:{"kind":"answer","id":"c"}\n'


def today():
    return datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d")


class BackupTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.bin_dir = tempfile.mkdtemp()
        cls.check = os.path.join(cls.bin_dir, "backupcheck")
        subprocess.run(["go", "build", "-o", cls.check, "./cmd/backupcheck"], cwd=REPO, check=True)
        cls.fake_bin = os.path.join(cls.bin_dir, "fake")
        os.makedirs(cls.fake_bin)
        for name, text in (("docker", FAKE_DOCKER), ("osascript", FAKE_OSASCRIPT), ("gh", FAKE_GH)):
            path = os.path.join(cls.fake_bin, name)
            with open(path, "w") as f:
                f.write(text)
            os.chmod(path, 0o755)

    @classmethod
    def tearDownClass(cls):
        shutil.rmtree(cls.bin_dir, True)

    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.envs = os.path.join(self.tmp, "envs")
        self.state = os.path.join(self.tmp, "state")
        self.ledger = os.path.join(self.tmp, "agent_runs.jsonl")
        self.backups = os.path.join(self.envs, "history", "backups")
        for env in ("stable", "mvp"):
            self.write(f"{env}/.env", f"DERIBIT_CLIENT_ID={SECRET}\nMONITOR_API_TOKEN={SECRET}\n")
            self.bot(env, "btc", 3)

    def write(self, rel, text):
        path = os.path.join(self.envs, rel)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w") as f:
            f.write(text)

    def bot(self, env, bot, events):
        self.write(f"{env}/data/{bot}/orders.log", LINE * events)
        for name in ("pnl_history", "regime_history", "direction_history"):
            self.write(f"{env}/data/{bot}/data/{name}.jsonl", '{"t":1}\n')

    def audit_trail(self, rel):
        """The shared chained trail (an archive, then audit.jsonl) into envs/<rel>."""
        for name in (AUDIT_ARCHIVE, "audit.jsonl"):
            with open(os.path.join(AUDIT_FIXTURE, name)) as f:
                self.write(f"{rel}/{name}", f.read())

    def users_db(self, rel, *sql):
        """The fixture users database (one admin, manager and user, made by the monitor's store) into
        envs/<rel>/auth.db, with sql run on that copy → its path."""
        path = os.path.join(self.envs, rel, "auth.db")
        os.makedirs(os.path.dirname(path), exist_ok=True)
        shutil.copyfile(AUTH_DB_FIXTURE, path)
        if sql:
            con = sqlite3.connect(path)
            for s in sql:
                con.execute(s)
            con.commit()
            con.close()
        return path

    def assertPrivate(self):
        """#1047 Scenario: privacy — no output, log or filed issue holds a username, email or hash of the users database."""
        texts = [self.output, self.created()]
        log = os.path.join(self.state, "backup", f"{today()}.log")
        if os.path.exists(log):
            with open(log) as f:
                texts.append(f.read())
        for text in texts:
            for private in ("drill-", "example.com", "$argon2"):
                self.assertNotIn(private, text)

    def assertSameAsFixture(self, dst):
        for name in (AUDIT_ARCHIVE, "audit.jsonl"):
            with open(os.path.join(AUDIT_FIXTURE, name), "rb") as a, open(os.path.join(dst, name), "rb") as b:
                self.assertEqual(a.read(), b.read(), name)

    def deployed(self, env):
        """A deployed stack: deploy.env beside .env, and a running monitor whose volume is <env>/.fake-volume."""
        self.write(f"{env}/deploy.env", f"OPTIONSBOT_ENV={env}\nMONITOR_PORT=3100\n")
        os.makedirs(os.path.join(self.envs, env, ".fake-volume"), exist_ok=True)
        return f"{env}/.fake-volume"

    def docker_calls(self):
        if not os.path.exists(self.docker_log):
            return []
        with open(self.docker_log) as f:
            return f.read().splitlines()

    def run_backup(self, notify=False, bots="btc eth"):
        """bots: BACKUP_BOTS, or None for each environment's own (env_bots, #1004)."""
        env = {k: v for k, v in os.environ.items()
               if k not in ("MONITOR_URL", "MVP_MONITOR_URL", "MONITOR_TOKEN", "MVP_MONITOR_TOKEN", "BACKUP_BOTS")}
        self.docker_log = os.path.join(self.tmp, "docker.log")
        self.notify_log = os.path.join(self.tmp, "notify.log")
        self.gh_log = os.path.join(self.tmp, "gh.log")
        self.gh_created = os.path.join(self.tmp, "gh_created.log")
        self.gh_open = os.path.join(self.tmp, "gh_open.txt")
        env.update(FAKE_GH_LOG=self.gh_log, FAKE_GH_CREATED=self.gh_created, FAKE_GH_OPEN=self.gh_open)
        env.update(OPTIONSBOT_ENVS=self.envs, AGENT_STATE_DIR=self.state, AGENT_RUNS_FILE=self.ledger,
                   AGENT_NOTIFY="1" if notify else "0", BACKUP_CHECK_BIN=self.check,
                   AGENTS_ENV_FILE=os.path.join(self.tmp, "agents.env"),
                   PATH=self.fake_bin + os.pathsep + os.environ["PATH"],
                   FAKE_DOCKER_LOG=self.docker_log, FAKE_NOTIFY_LOG=self.notify_log)
        if bots is not None:
            env["BACKUP_BOTS"] = bots
        p = subprocess.run(["bash", os.path.join(HERE, "backup_data.sh")], env=env,
                           capture_output=True, text=True, timeout=120)
        self.output = p.stdout + p.stderr
        return p.returncode

    def ledger_lines(self):
        if not os.path.exists(self.ledger):
            return []
        with open(self.ledger) as f:
            return [json.loads(l) for l in f if l.strip()]

    def dated(self):
        return sorted(d for d in os.listdir(self.backups) if len(d) == 10) if os.path.isdir(self.backups) else []

    def test_an_environment_with_bot_linear_backs_up_sol_and_xrp(self):
        """#1004 Scenario: an environment with BOT_LINEAR=1 — each of BTC, ETH, SOL and XRP has a checked backup copy."""
        self.write("mvp/deploy.env", "OPTIONSBOT_ENV=mvp\nMONITOR_PORT=3100\nBOT_LINEAR=1\n")
        for bot in ("eth", "sol", "xrp"):
            self.bot("mvp", bot, 2)
        self.assertEqual(self.run_backup(bots=None), 0, self.output)
        day = today()
        for bot in ("btc", "eth", "sol", "xrp"):
            check = os.path.join(self.backups, day, "mvp", bot, "check.json")
            self.assertTrue(os.path.isfile(check), f"mvp {bot}\n{self.output}")
        self.assertEqual(json.load(open(os.path.join(self.backups, day, "mvp", "sol", "check.json")))["events"], 2)
        self.assertIn("backed_up", [r.get("outcome") for r in self.ledger_lines()])

    def test_an_environment_without_bot_linear_backs_up_btc_and_eth_only(self):
        """#1004 Scenario: an environment without BOT_LINEAR — only BTC and ETH, nothing failed for SOL or XRP."""
        self.write("stable/deploy.env", "OPTIONSBOT_ENV=stable\nMONITOR_PORT=3000\n")
        self.bot("stable", "sol", 2)  # a folder left from elsewhere: not a bot this stack runs
        self.assertEqual(self.run_backup(bots=None), 0, self.output)
        day = today()
        self.assertTrue(os.path.isfile(os.path.join(self.backups, day, "stable", "btc", "check.json")), self.output)
        self.assertFalse(os.path.exists(os.path.join(self.backups, day, "stable", "sol")))
        self.assertNotIn("stable sol", self.output)
        self.assertFalse(os.path.exists(self.gh_created))

    def test_nightly_backup_is_made(self):
        """Scenario: A nightly backup is made."""
        self.assertEqual(self.run_backup(), 0, self.output)
        day = today()
        for env in ("stable", "mvp"):
            dst = os.path.join(self.backups, day, env, "btc")
            for f in ("orders.log", "pnl_history.jsonl", "regime_history.jsonl", "direction_history.jsonl", "check.json"):
                self.assertTrue(os.path.isfile(os.path.join(dst, f)), f"{env} {f}\n{self.output}")
            self.assertEqual(json.load(open(os.path.join(dst, "check.json")))["events"], 3)
        self.assertFalse(os.path.exists(os.path.join(self.backups, day, "stable", "eth")))  # no eth folder: skipped
        self.assertTrue(os.path.isfile(os.path.join(self.state, "backup", f"{day}.done")))
        ends = [r for r in self.ledger_lines() if r["event"] == "end"]
        self.assertEqual([(r["agent"], r["outcome"]) for r in ends], [("backup", "backed_up")])
        # A second tick the same day makes no new copy (and no ledger line).
        self.write("stable/data/btc/orders.log", LINE * 9)
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertEqual(json.load(open(os.path.join(self.backups, day, "stable", "btc", "check.json")))["events"], 3)
        self.assertEqual(len(self.ledger_lines()), 2)
        # The live files are untouched.
        with open(os.path.join(self.envs, "stable", "data", "btc", "orders.log")) as f:
            self.assertEqual(f.read(), LINE * 9)

    def test_archive_is_copied(self):
        """--reset-history's data/archive/ is part of the copy."""
        self.write("stable/data/btc/data/archive/20261001T000000Z/orders.log", LINE * 2)
        self.assertEqual(self.run_backup(), 0, self.output)
        check = json.load(open(os.path.join(self.backups, today(), "stable", "btc", "check.json")))
        self.assertEqual(check["archived_events"], 2)

    def test_monitor_request_queue_is_copied(self):
        """The assistant's private request queue (#409) and the account store (#650) are in the backup; nothing off the allow-list."""
        self.write("mvp/data/monitor/requests.jsonl", '{"id":"R-0001"}\n')
        self.write("mvp/data/monitor/requests_status.jsonl", '{"id":"R-0001","status":"filed"}\n')
        self.users_db("mvp/data/monitor")
        self.write("mvp/data/monitor/notes.txt", "not on the list")
        self.assertEqual(self.run_backup(), 0, self.output)
        dst = os.path.join(self.backups, today(), "mvp", "monitor")
        self.assertEqual(sorted(os.listdir(dst)), ["auth.db", "requests.jsonl", "requests_status.jsonl"])
        self.assertFalse(os.path.exists(os.path.join(self.backups, today(), "stable", "monitor")))

    def test_audit_trail_and_its_archives_are_copied(self):
        """#619: audit.jsonl and every rotated archive audit.<UTC time>.jsonl are in the backup, as they are."""
        self.audit_trail("mvp/data/monitor")
        self.assertEqual(self.run_backup(), 0, self.output)
        dst = os.path.join(self.backups, today(), "mvp", "monitor")
        self.assertEqual(sorted(os.listdir(dst)), [AUDIT_ARCHIVE, "audit.jsonl"])
        self.assertSameAsFixture(dst)
        self.assertIn("mvp audit chain intact — checked=4", self.output)
        self.assertFalse(os.path.exists(os.path.join(self.backups, today(), "stable", "monitor")))

    def test_scenario_the_assistant_log_is_backed_up(self):
        """#438: data/monitor/assistant.jsonl is copied to <date>/<env>/monitor/ and its lines checked."""
        self.write("mvp/data/monitor/assistant.jsonl", '{"kind":"answer","id":"a"}\n{"kind":"flag","id":"a"}\n')
        self.assertEqual(self.run_backup(), 0, self.output)
        dst = os.path.join(self.backups, today(), "mvp", "monitor")
        self.assertEqual(os.listdir(dst), ["assistant.jsonl"])
        self.assertIn("mvp assistant.jsonl ok — lines=2 skipped=0", self.output)

    def test_scenario_the_review_closures_are_backed_up_from_the_clone(self):
        """#704: closures.jsonl, a person's record in the clone, joins the env's monitor files and its lines are checked."""
        self.write("mvp/data/monitor/assistant_reviews/closures.jsonl", '{"answer_id":"a","how":"help_fix"}\n')
        self.write("mvp/data/monitor/assistant_reviews/2026-W44.md", "private question text\n")
        self.assertEqual(self.run_backup(), 0, self.output)
        dst = os.path.join(self.backups, today(), "mvp", "monitor")
        self.assertEqual(os.listdir(dst), ["closures.jsonl"])
        self.assertIn("mvp closures.jsonl ok — lines=1 skipped=0", self.output)

    def test_scenario_an_unparseable_assistant_log_fails_the_check(self):
        self.write("stable/data/monitor/assistant.jsonl", '{"kind":"answer","id":"a"}\nnot json\n{"kind":"flag","id":"a"}\n')
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("stable monitor failed: assistant.jsonl check", self.output)
        self.assertTrue(os.path.isdir(os.path.join(self.backups, f"{today()}.failed")))

    def test_scenario_a_file_exists_only_in_the_volume(self):
        """#650: the monitor container holds audit.jsonl in its volume and the clone's data/monitor has none."""
        vol = self.deployed("mvp")
        # audit.jsonl alone (the fixture's links to its archive): a trail of one line.
        self.write(f"{vol}/audit.jsonl", self.chain_of_one())
        self.assertEqual(self.run_backup(), 0, self.output)
        dst = os.path.join(self.backups, today(), "mvp", "monitor")
        self.assertEqual(os.listdir(dst), ["audit.jsonl"])
        self.assertIn("mvp monitor files from the monitor-auth volume", self.output)
        self.assertIn("mvp audit chain intact — checked=1", self.output)
        self.assertFalse(os.path.exists(os.path.join(self.envs, "mvp", "data", "monitor")))
        ends = [r for r in self.ledger_lines() if r["event"] == "end"]
        self.assertEqual([r["outcome"] for r in ends], ["backed_up"])

    def chain_of_one(self):
        """A one-line trail sealed as frontend/lib/auth/auditchain.js sealLine does."""
        body = json.dumps({"time": "2026-11-05T00:00:00.000Z", "action": "signed_in", "prev": ""}, separators=(",", ":"))
        return body[:-1] + ',"line_hash":"' + hashlib.sha256(body.encode()).hexdigest() + '"}\n'

    def test_scenario_rotated_audit_archives_are_included(self):
        """#650: the volume holds audit.jsonl and audit.20261104T031433123Z.jsonl → both copied unchanged, the chain check passes."""
        vol = self.deployed("stable")
        self.audit_trail(vol)
        self.write("stable/data/monitor/audit.jsonl", '{"stale":"clone copy"}\n')  # the clone's folder is not read
        self.assertEqual(self.run_backup(), 0, self.output)
        dst = os.path.join(self.backups, today(), "stable", "monitor")
        self.assertEqual(sorted(os.listdir(dst)), [AUDIT_ARCHIVE, "audit.jsonl"])
        self.assertSameAsFixture(dst)
        self.assertIn("stable audit chain intact — checked=4", self.output)
        # Read-only on the volume: only `ps` and a copy out of the container, and the volume is unchanged.
        calls = self.docker_calls()
        self.assertTrue(calls, self.output)
        for call in calls:
            self.assertRegex(call, r"^compose --env-file \.env --env-file deploy\.env (ps -q --status running monitor|cp monitor:/app/data/monitor/\. \S+)$")
        self.assertSameAsFixture(os.path.join(self.envs, vol))
        self.assertFalse(os.path.exists(os.path.join(self.state, "backup", ".volume-stable")))  # the temporary copy is gone

    def test_scenario_a_secret_never_leaves_the_volume(self):
        """#650: a file of the volume that is not on the allow-list is not in the backup."""
        vol = self.deployed("mvp")
        self.audit_trail(vol)
        self.users_db(vol)
        for name in ("assistant.jsonl", "events.jsonl", "requests.jsonl", "requests_status.jsonl"):
            self.write(f"{vol}/{name}", '{"ok":1}\n')
        for name in (".env", "session.key", "tokens.json", "auth.db-journal", "audit.old.jsonl", "secrets/x.jsonl"):
            self.write(f"{vol}/{name}", f"AUTH_SECRET={SECRET}\n")
        os.symlink(os.path.join(self.envs, "mvp", ".env"), os.path.join(self.envs, vol, "events.jsonl.link"))
        self.assertEqual(self.run_backup(), 0, self.output)
        dst = os.path.join(self.backups, today(), "mvp", "monitor")
        self.assertEqual(sorted(os.listdir(dst)), sorted(MONITOR_ALLOW_LIST))
        for root, _, files in os.walk(self.backups):
            for f in files:
                with open(os.path.join(root, f), errors="replace") as fh:
                    self.assertNotIn(SECRET, fh.read(), os.path.join(root, f))

    def test_scenario_a_damaged_audit_chain_fails_the_backup(self):
        """#650: the volume's audit.jsonl has an altered line → <date>.failed, a notification, earlier backups untouched."""
        good = os.path.join(self.backups, "2026-01-01", "mvp", "monitor")
        os.makedirs(good)
        with open(os.path.join(good, "audit.jsonl"), "w") as f:
            f.write("earlier\n")
        vol = self.deployed("mvp")
        self.audit_trail(vol)
        path = os.path.join(self.envs, vol, "audit.jsonl")
        with open(path) as f:
            text = f.read()
        with open(path, "w") as f:
            f.write(text.replace('"username":"bob"', '"username":"eve"'))
        self.assertNotEqual(self.run_backup(notify=True), 0, self.output)
        self.assertIn("mvp monitor failed: audit chain check", self.output)
        with open(os.path.join(self.state, "backup", f"{today()}.log")) as f:
            self.assertIn("audit.jsonl line 2: edited", f.read())
        self.assertTrue(os.path.isfile(os.path.join(self.backups, f"{today()}.failed", "mvp", "monitor", "audit.jsonl")))
        self.assertFalse(os.path.exists(os.path.join(self.backups, today())))
        with open(os.path.join(good, "audit.jsonl")) as f:
            self.assertEqual(f.read(), "earlier\n")
        with open(self.notify_log) as f:
            self.assertIn("optionsBot backup failed", f.read())
        ends = [r for r in self.ledger_lines() if r["event"] == "end"]
        self.assertEqual([r["outcome"] for r in ends], ["failed"])

    def created(self):
        if not os.path.exists(self.gh_created):
            return ""
        with open(self.gh_created) as f:
            return f.read()

    def test_scenario_damage_already_in_the_previous_copy_is_backed_up(self):
        """#942: the live assistant log and audit trail carry old damage, which the previous night's
        failed copy held too → the backup completes and is verified, the damage logged as known."""
        unchained = '{"time":"2026-11-04T13:18:07.241Z","action":"events_pruned","username":"system"}'
        # Yesterday's failed copy, as the nightly run left it.
        yday = os.path.join(self.backups, "2026-01-02.failed", "mvp", "monitor")
        os.makedirs(yday)
        with open(os.path.join(AUDIT_FIXTURE, "audit.jsonl")) as f:
            trail = f.read() + unchained + "\n"
        with open(os.path.join(AUDIT_FIXTURE, AUDIT_ARCHIVE)) as f:
            archive = f.read()
        for name, text in (("assistant.jsonl", TORN_MID), ("audit.jsonl", trail), (AUDIT_ARCHIVE, archive)):
            with open(os.path.join(yday, name), "w") as f:
                f.write(text)
        # An older good backup: the bots' comparison is with it.
        os.makedirs(os.path.join(self.backups, "2026-01-01", "mvp", "btc"))
        vol = self.deployed("mvp")
        body = json.dumps({"time": "2026-11-04T14:27:40.547Z", "action": "events_pruned",
                           "prev": hashlib.sha256(unchained.encode()).hexdigest()}, separators=(",", ":"))
        sealed = body[:-1] + ',"line_hash":"' + hashlib.sha256(body.encode()).hexdigest() + '"}\n'
        self.write(f"{vol}/audit.jsonl", trail + sealed)
        self.write(f"{vol}/{AUDIT_ARCHIVE}", archive)
        self.write(f"{vol}/assistant.jsonl", TORN_MID + '{"kind":"flag","id":"a"}\n')
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp assistant.jsonl ok — lines=2 skipped=0 known=1", self.output)
        self.assertIn("mvp audit chain intact — checked=5 legacy=0 skipped=0 known=1", self.output)
        self.assertIn("already in the 2026-01-02.failed copy", self.output)
        dst = os.path.join(self.backups, today(), "mvp", "monitor")
        self.assertEqual(sorted(os.listdir(dst)), sorted(["assistant.jsonl", "audit.jsonl", AUDIT_ARCHIVE]))
        self.assertFalse(os.path.exists(os.path.join(self.backups, f"{today()}.failed")))
        ends = [r for r in self.ledger_lines() if r["event"] == "end"]
        self.assertEqual([r["outcome"] for r in ends], ["backed_up"])
        self.assertEqual(self.created(), "")  # nothing filed

    def damaged_copy(self, name):
        """An earlier copy (<name>) holding mvp's monitor files with a torn assistant line and an unchained
        audit line; returns the live audit trail that carries the same damage, sealed on after it."""
        unchained = '{"time":"2026-11-04T13:18:07.241Z","action":"events_pruned","username":"system"}'
        old = os.path.join(self.backups, name, "mvp", "monitor")
        os.makedirs(old)
        with open(os.path.join(AUDIT_FIXTURE, "audit.jsonl")) as f:
            trail = f.read() + unchained + "\n"
        with open(os.path.join(AUDIT_FIXTURE, AUDIT_ARCHIVE)) as f:
            self.archive = f.read()
        for n, text in (("assistant.jsonl", TORN_MID), ("audit.jsonl", trail), (AUDIT_ARCHIVE, self.archive)):
            with open(os.path.join(old, n), "w") as f:
                f.write(text)
        body = json.dumps({"time": "2026-11-04T14:27:40.547Z", "action": "events_pruned",
                           "prev": hashlib.sha256(unchained.encode()).hexdigest()}, separators=(",", ":"))
        return trail + body[:-1] + ',"line_hash":"' + hashlib.sha256(body.encode()).hexdigest() + '"}\n'

    def newest_copy_without_monitor(self, name):
        """The night the monitors were down (2026-12-09): a good copy with the bots and no monitor files."""
        os.makedirs(os.path.join(self.backups, name, "mvp", "btc"))
        os.makedirs(os.path.join(self.backups, name, "stable", "btc"))

    def test_scenario_known_damage_stays_known_after_a_night_without_monitor_files(self):
        """#1044 Scenario: the newest earlier copy has no monitor files → each file is compared with the
        newest earlier copy that holds it; the old damage is known and the backup passes."""
        live = self.damaged_copy("2026-01-01.failed")
        self.newest_copy_without_monitor("2026-01-02")
        self.write("mvp/data/monitor/audit.jsonl", live)
        self.write(f"mvp/data/monitor/{AUDIT_ARCHIVE}", self.archive)
        self.write("mvp/data/monitor/assistant.jsonl", TORN_MID + '{"kind":"flag","id":"a"}\n')
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp assistant.jsonl ok — lines=2 skipped=0 known=1 (compared with 2026-01-01.failed)", self.output)
        self.assertIn("mvp audit chain intact — checked=5 legacy=0 skipped=0 known=1 (compared with 2026-01-01.failed)", self.output)
        self.assertIn("already in the 2026-01-01.failed copy", self.output)
        self.assertTrue(os.path.isdir(os.path.join(self.backups, today(), "mvp", "monitor")))
        self.assertEqual(self.created(), "")

    def test_scenario_the_newest_copy_holding_the_file_wins(self):
        """#1044: an older copy with the damage and a newer one holding the file clean → compared with the newer one."""
        self.damaged_copy("2026-01-01")
        newer = os.path.join(self.backups, "2026-01-02", "mvp", "monitor")
        os.makedirs(newer)
        with open(os.path.join(newer, "assistant.jsonl"), "w") as f:
            f.write('{"kind":"answer","id":"a"}\n')
        self.newest_copy_without_monitor("2026-01-03")
        self.write("mvp/data/monitor/assistant.jsonl", TORN_MID)
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp monitor failed: assistant.jsonl check", self.output)

    def test_scenario_new_damage_still_fails_after_a_night_without_monitor_files(self):
        """#1044 Scenario: the same earlier copies, and a monitor file with damage the compared copy did not have."""
        live = self.damaged_copy("2026-01-01.failed")
        self.newest_copy_without_monitor("2026-01-02")
        self.write("mvp/data/monitor/audit.jsonl", live)
        self.write(f"mvp/data/monitor/{AUDIT_ARCHIVE}", self.archive)
        self.write("mvp/data/monitor/assistant.jsonl", TORN_MID + "not json\n" + '{"kind":"flag","id":"a"}\n')
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp monitor failed: assistant.jsonl check", self.output)
        self.assertIn(f"--title [E6] Backup failed: {today()}", self.created())
        self.assertIn("- `mvp/monitor`", self.created())

    def test_scenario_new_audit_damage_still_fails_after_a_night_without_monitor_files(self):
        """#1044: the audit chain uses the same baseline rule — a new break fails."""
        live = self.damaged_copy("2026-01-01.failed")
        self.newest_copy_without_monitor("2026-01-02")
        self.write("mvp/data/monitor/audit.jsonl", live.replace('"username":"bob"', '"username":"eve"'))
        self.write(f"mvp/data/monitor/{AUDIT_ARCHIVE}", self.archive)
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp monitor failed: audit chain check", self.output)

    def test_scenario_no_monitor_files_could_be_copied(self):
        """#1044 Scenario: an earlier copy holds mvp's monitor files, the monitor is not running and the
        clone has none → the log says so; the backup does not fail for it."""
        self.damaged_copy("2026-01-01")
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp no monitor files backed up", self.output)
        self.assertIn("the 2026-01-01 copy has them", self.output)
        with open(os.path.join(self.state, "backup", f"{today()}.log")) as f:
            self.assertIn("mvp monitor: no monitor files backed up", f.read())
        self.assertNotIn("stable no monitor files", self.output)  # no earlier copy had stable's: nothing to say

    def test_scenario_new_damage_fails_and_files_one_issue(self):
        """#942: damage the previous copy did not hold fails the night and alerts within that run —
        a notification and one bug in Triage naming the date and env/bot only."""
        prev = os.path.join(self.backups, "2026-01-01", "mvp", "monitor")
        os.makedirs(prev)
        with open(os.path.join(prev, "assistant.jsonl"), "w") as f:
            f.write('{"kind":"answer","id":"a"}\n')
        self.write("mvp/data/monitor/assistant.jsonl", TORN_MID)
        self.assertNotEqual(self.run_backup(notify=True), 0, self.output)
        self.assertIn("mvp monitor failed: assistant.jsonl check", self.output)
        with open(self.notify_log) as f:
            self.assertIn("optionsBot backup failed", f.read())
        created = self.created()
        self.assertIn(f"--title [E6] Backup failed: {today()}", created)
        self.assertIn("--label bug --label E6", created)
        self.assertIn("- `mvp/monitor`", created)
        self.assertIn("attempt 1 of 2", created)
        issue_body = "\n".join(l for l in created.splitlines() if not l.startswith("ARGS "))
        for private in (self.tmp, SECRET, "not JSON", '"kind"'):  # no path, secret or line of a file
            self.assertNotIn(private, issue_body)
        self.assertIn("put on the board", self.output)  # the fake board fails: logged, the run goes on
        # The retry on a later tick fails too; an open issue means none is filed again.
        with open(self.gh_open, "w") as f:
            f.write(f"[E6] Backup failed: {today()}\n")
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("a backup-failed issue is already open, none filed", self.output)
        self.assertEqual(self.created().count("ARGS issue create"), 1)

    def test_scenario_the_monitor_container_is_down(self):
        """#650: no running monitor → the clone's data/monitor is used, the log names it, the backup does not fail for that."""
        self.deployed("mvp")
        os.rmdir(os.path.join(self.envs, "mvp", ".fake-volume"))  # stack set up, container not running
        self.audit_trail("mvp/data/monitor")
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp monitor not running, monitor files from the clone's", self.output)
        dst = os.path.join(self.backups, today(), "mvp", "monitor")
        self.assertSameAsFixture(dst)
        self.assertTrue(any(" ps " in f" {c} " for c in self.docker_calls()))
        self.assertFalse(any(" cp " in f" {c} " for c in self.docker_calls()))
        ends = [r for r in self.ledger_lines() if r["event"] == "end"]
        self.assertEqual([r["outcome"] for r in ends], ["backed_up"])

    def test_scenario_users_database_good_copy(self):
        """#1047 Scenario: good copy — the log says the users database is intact, with counts per role;
        read from the running monitor's volume, which is left unchanged."""
        vol = self.deployed("mvp")
        live = self.users_db(vol)
        with open(live, "rb") as f:
            before = f.read()
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp users database (auth.db) intact — users=3 admin=1 manager=1 user=1", self.output)
        with open(live, "rb") as f:
            self.assertEqual(f.read(), before)
        self.assertTrue(os.path.isfile(os.path.join(self.backups, today(), "mvp", "monitor", "auth.db")))
        self.assertPrivate()

    def test_scenario_users_database_truncated_copy(self):
        """#1047 Scenario: truncated copy — the backup fails and names auth.db; one issue, a .failed copy."""
        path = self.users_db("mvp/data/monitor")
        with open(path, "r+b") as f:
            f.truncate(os.path.getsize(path) // 2)
        self.assertNotEqual(self.run_backup(notify=True), 0, self.output)
        self.assertIn("mvp monitor failed: auth.db check: authdb_check: auth.db", self.output)
        self.assertTrue(os.path.isfile(os.path.join(self.backups, f"{today()}.failed", "mvp", "monitor", "auth.db")))
        self.assertFalse(os.path.exists(os.path.join(self.backups, today())))
        self.assertIn(f"--title [E6] Backup failed: {today()}", self.created())
        with open(self.notify_log) as f:
            self.assertIn("optionsBot backup failed", f.read())
        self.assertPrivate()

    def test_scenario_users_database_no_admin(self):
        """#1047 Scenario: no admin — the backup fails."""
        self.users_db("stable/data/monitor", "UPDATE users SET role = 'user' WHERE role = 'admin'")
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("stable monitor failed: auth.db check: authdb_check: auth.db holds no admin (users=3 admin=0 manager=1 user=2)", self.output)
        self.assertPrivate()

    def test_users_database_admin_gone_since_the_earlier_copy(self):
        """#1047: an admin of the newest earlier copy holding auth.db (one without monitor files in between) is gone → fails;
        other changes are logged as counts."""
        old =os.path.join(self.backups, "2026-01-01", "mvp", "monitor")
        os.makedirs(old)
        shutil.copyfile(AUTH_DB_FIXTURE, os.path.join(old, "auth.db"))
        self.newest_copy_without_monitor("2026-01-02")
        self.users_db("mvp/data/monitor", "INSERT INTO users (username, password_hash, role, created_at, updated_at) VALUES ('drill-new', 'h', 'user', 1, 1)")
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp users database (auth.db) intact — users=4 admin=1 manager=1 user=2 vs_previous=users+1,user+1 (compared with 2026-01-01)", self.output)
        shutil.rmtree(os.path.join(self.backups, today()))
        os.remove(os.path.join(self.state, "backup", f"{today()}.done"))
        os.remove(os.path.join(self.state, "backup", f"{today()}.attempts"))
        self.users_db("mvp/data/monitor", "UPDATE users SET role = 'admin' WHERE role = 'manager'", "DELETE FROM users WHERE id = 1")
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp monitor failed: auth.db check: authdb_check: auth.db: 1 admin(s) of the previous copy gone", self.output)
        self.assertPrivate()

    def earlier_users_db(self, name, *sql):
        """The fixture users database as <backups>/<name>/mvp/monitor/auth.db, with sql run on it → its path."""
        return self.users_db(os.path.relpath(os.path.join(self.backups, name, "mvp", "monitor"), self.envs), *sql)

    def test_users_database_a_torn_failed_copy_is_never_the_baseline(self):
        """#1057 review: night 1 good, night 2's auth.db torn (kept .failed), tonight an admin of night 1 gone
        → compared with night 1, not skipped as an unreadable previous copy."""
        self.earlier_users_db("2026-01-01", "UPDATE users SET role = 'admin' WHERE role = 'manager'")
        torn = self.earlier_users_db("2026-01-02.failed")
        with open(torn, "r+b") as f:
            f.truncate(os.path.getsize(torn) // 2)
        self.users_db("mvp/data/monitor", "UPDATE users SET role = 'admin' WHERE role = 'manager'", "DELETE FROM users WHERE id = 1")
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp monitor failed: auth.db check: authdb_check: auth.db: 1 admin(s) of the previous copy gone", self.output)
        self.assertNotIn("previous=unreadable", self.output)
        # Tonight's own copy sound again: compared with night 1, never night 2.
        shutil.rmtree(os.path.join(self.backups, f"{today()}.failed"))
        for name in ("done", "attempts"):
            path = os.path.join(self.state, "backup", f"{today()}.{name}")
            if os.path.exists(path):
                os.remove(path)
        self.users_db("mvp/data/monitor", "UPDATE users SET role = 'admin' WHERE role = 'manager'")
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp users database (auth.db) intact — users=3 admin=2 manager=0 user=1 vs_previous=none (compared with 2026-01-01)", self.output)
        self.assertPrivate()

    def test_users_database_is_checked_when_an_earlier_check_failed(self):
        """#1057 review: a bot journal fails tonight and an admin was removed from mvp the same day
        → the auth.db failure is in the same run, so the unchecked copy never hides it."""
        self.earlier_users_db("2026-01-01")
        self.write("stable/data/btc/orders.log", LINE + "not json at all\n" + LINE)
        self.users_db("mvp/data/monitor", "UPDATE users SET role = 'admin' WHERE role = 'manager'", "DELETE FROM users WHERE id = 1")
        self.assertNotEqual(self.run_backup(), 0, self.output)
        with open(os.path.join(self.state, "backup", f"{today()}.log")) as f:
            log = f.read()
        self.assertIn("stable btc: restore check", log)
        self.assertIn("mvp monitor: auth.db check: authdb_check: auth.db: 1 admin(s) of the previous copy gone", log)
        self.assertPrivate()

    def test_users_database_gone_from_the_running_monitors_volume_fails(self):
        """#1057 review: the monitor is running, its volume holds no auth.db and an earlier copy has one → fails."""
        self.earlier_users_db("2026-01-01")
        self.audit_trail(self.deployed("mvp"))
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp monitor failed: auth.db check: the running monitor's volume holds no auth.db (the 2026-01-01 copy has one)", self.output)

    def test_scenario_monitor_never_set_up(self):
        """#1047 Scenario: monitor never set up — no auth.db → the backup passes and says there is none."""
        self.assertEqual(self.run_backup(), 0, self.output)
        for env in ("stable", "mvp"):
            self.assertIn(f"{env} no users database (auth.db) — the monitor was never set up", self.output)
        ends = [r for r in self.ledger_lines() if r["event"] == "end"]
        self.assertEqual([r["outcome"] for r in ends], ["backed_up"])

    def test_users_database_not_copied_tonight_is_said(self):
        """#1047: an earlier copy has mvp's auth.db and tonight none could be copied → logged, not failed (#1044)."""
        old = os.path.join(self.backups, "2026-01-01", "mvp", "monitor")
        os.makedirs(old)
        shutil.copyfile(AUTH_DB_FIXTURE, os.path.join(old, "auth.db"))
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp no users database (auth.db) backed up", self.output)
        self.assertIn("the 2026-01-01 copy has one", self.output)

    def test_corrupt_journal_is_caught(self):
        """Scenario: A corrupt journal is caught."""
        good = os.path.join(self.backups, "2026-01-01", "stable", "btc")
        os.makedirs(good)
        with open(os.path.join(good, "orders.log"), "w") as f:
            f.write(LINE * 3)
        self.write("stable/data/btc/orders.log", LINE + "not json at all\n" + LINE)
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("restore check failed", self.output)
        day = today()
        self.assertFalse(os.path.exists(os.path.join(self.backups, day)))
        self.assertTrue(os.path.isdir(os.path.join(self.backups, f"{day}.failed")))
        self.assertTrue(os.path.isfile(os.path.join(good, "orders.log")))  # the previous good backup is kept
        ends = [r for r in self.ledger_lines() if r["event"] == "end"]
        self.assertEqual([r["outcome"] for r in ends], ["failed"])
        # Not done yet: retried once on a later tick, then done whatever happened.
        self.assertFalse(os.path.exists(os.path.join(self.state, "backup", f"{day}.done")))
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertTrue(os.path.exists(os.path.join(self.state, "backup", f"{day}.done")))

    def test_fewer_events_than_the_day_before_fails(self):
        """Scenario: A corrupt journal is caught — the journal shrank since the previous backup."""
        prev = os.path.join(self.backups, "2026-01-01", "stable", "btc")
        os.makedirs(prev)
        with open(os.path.join(prev, "check.json"), "w") as f:
            json.dump({"events": 50, "archived_events": 0, "skipped": 0}, f)
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("shrank", open(os.path.join(self.state, "backup", f"{today()}.log")).read())

    def test_vanished_bot_folder_fails(self):
        """A bot the previous good backup had, whose folder is now gone, fails the check."""
        os.makedirs(os.path.join(self.backups, "2026-01-01", "mvp", "eth"))
        self.assertNotEqual(self.run_backup(), 0, self.output)
        self.assertIn("mvp eth", open(os.path.join(self.state, "backup", f"{today()}.log")).read())

    def test_old_backups_are_pruned(self):
        """Scenario: Old backups are pruned — 15 daily backups → the newest 14 remain."""
        start = datetime.date(2026, 1, 1)
        for i in range(14):
            os.makedirs(os.path.join(self.backups, (start + datetime.timedelta(days=i)).isoformat()))
        self.assertEqual(self.run_backup(), 0, self.output)  # today's is the 15th
        kept = self.dated()
        self.assertEqual(len(kept), 14)
        self.assertNotIn("2026-01-01", kept)
        self.assertEqual(kept[-1], today())

    def test_no_secrets(self):
        """Scenario: No secrets — no .env file or secret value is copied."""
        self.write("stable/data/btc/data/archive/x/.env", f"DERIBIT_CLIENT_SECRET={SECRET}\n")
        self.write("stable/data/btc/.env", f"DERIBIT_CLIENT_SECRET={SECRET}\n")
        self.assertEqual(self.run_backup(), 0, self.output)
        for root, _, files in os.walk(self.backups):
            for f in files:
                self.assertFalse(f.startswith(".env"), os.path.join(root, f))
                with open(os.path.join(root, f), errors="replace") as fh:
                    self.assertNotIn(SECRET, fh.read(), os.path.join(root, f))

    def test_nothing_to_back_up_writes_no_run(self):
        """No bot folder anywhere: no copy and no ledger line."""
        shutil.rmtree(os.path.join(self.envs, "stable", "data"))
        shutil.rmtree(os.path.join(self.envs, "mvp", "data"))
        self.assertEqual(self.run_backup(), 0, self.output)
        self.assertEqual(self.ledger_lines(), [])
        self.assertEqual(self.dated(), [])


if __name__ == "__main__":
    unittest.main()
