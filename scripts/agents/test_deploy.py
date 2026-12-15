"""End-to-end tests of deploy.sh's failure path (#204): the real script against
a throwaway origin and mvp clone, a fake monitor, and stub docker/gh/sleep.
python3 -m unittest discover -s scripts/agents -p 'test_*.py'"""
import datetime as dt
import http.server
import json
import os
import shutil
import subprocess
import tempfile
import threading
import unittest

SCRIPTS = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TOKEN = "redactme-redactme"  # fake, low-entropy: CI's gitleaks must not take it for a key

DOCKER = """#!/usr/bin/env bash
# docker compose … up|logs — logs each call with the commit the clone is on.
state="$DEPLOY_TEST_DIR"; ver="$(cat app.txt 2>/dev/null)"
echo "$* @ $ver" >> "$state/docker.log"
case " $* " in
  *" config --services "*) printf 'bot-btc\\nmonitor\\n'; exit 0 ;;
  *" build "*)
    # build_oom: how many builds of the monitor the VM kills for memory.
    n="$(cat "$state/build_oom" 2>/dev/null || echo 0)"
    if [[ " $* " == *" monitor "* && "$n" -gt 0 ]]; then
      echo $((n - 1)) > "$state/build_oom"
      echo "npm error signal SIGKILL"
      echo "failed to solve: ResourceExhausted: process \\"/bin/sh -c npm run build\\" did not complete successfully: cannot allocate memory"
      exit 1
    fi
    grep -qx "$ver" "$state/build_fails" 2>/dev/null && { echo "src/app.go:1: syntax error in $ver"; exit 1; }
    exit 0 ;;
  *" up "*) grep -qx "$ver" "$state/compose_fails" 2>/dev/null && { echo "build error in $ver"; exit 1; }; exit 0 ;;
  *" exec "*) cat "$state/df" 2>/dev/null; exit 0 ;;
  *" system df"*) echo "Images 3 1 9GB 6GB (66%)"; exit 0 ;;
  *" logs "*) [[ -f "$state/logs" ]] && { cat "$state/logs"; exit 0; }; echo "bot-btc | panic: $ver is broken"; echo "monitor | Authorization: Bearer $(sed -n 's/^MONITOR_API_TOKEN=//p' .env)"; exit 0 ;;
esac
"""

GH = """#!/usr/bin/env bash
state="$DEPLOY_TEST_DIR"; echo "$*" >> "$state/gh.log"
case "$1 $2" in
  "repo view") echo owner/repo ;;
  "issue list") cat "$state/issues.json" 2>/dev/null || echo '[]' ;;
  "issue create")
    [[ -f "$state/gh_down" ]] && exit 1
    while [[ $# -gt 0 ]]; do
      case "$1" in --body-file) cp "$2" "$state/body.md"; shift ;; --title) echo "$2" > "$state/title.txt"; shift ;; esac
      shift
    done
    echo https://github.com/owner/repo/issues/999 ;;
  # The board (#958): open.json answers merged_close.py's query, board.json
  # board_json's, with the issues closed so far marked CLOSED.
  "api graphql")
    if [[ "$*" == *closedByPullRequestsReferences* ]]; then cat "$state/open.json" 2>/dev/null || exit 1
    else [[ -f "$state/board.json" ]] || exit 1
      python3 -c 'import json,sys
d = json.load(open(sys.argv[1])); closed = open(sys.argv[2]).read().split() if sys.argv[2] else []
for i in d["data"]["repository"]["issues"]["nodes"]:
    if str(i["number"]) in closed: i["state"] = "CLOSED"
json.dump(d, sys.stdout)' "$state/board.json" "$( [[ -f "$state/closed.txt" ]] && echo "$state/closed.txt")"
    fi ;;
  "issue close") echo "$3" >> "$state/closed.txt" ;;
  "issue comment"|"project item-edit") ;;
esac
"""


class Monitor(http.server.BaseHTTPRequestHandler):
    """/api/bots and /api/bots/btc/status: fresh loop_at only while the mvp
    clone holds a commit listed in healthy (the bots came up)."""
    environment = "testnet"
    healthy = set()
    clone = ""

    def do_GET(self):
        if self.path == "/api/bots":
            out = {"bots": [{"name": "btc"}]}
        else:
            with open(os.path.join(self.clone, "app.txt")) as f:
                ver = f.read().strip()
            at = dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=0 if ver in self.healthy else 30)
            out = {"environment": self.environment, "loop_at": at.isoformat()}
        body = json.dumps(out).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *a):
        pass


def git(*args, cwd=None):
    return subprocess.run(["git", *args], cwd=cwd, check=True, capture_output=True, text=True).stdout.strip()


class Deploy(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)
        t = lambda *p: os.path.join(self.tmp, *p)
        os.environ.update(GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@t", GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@t")
        # The agents' scripts, as the mvp clone would hold them.
        shutil.copytree(SCRIPTS, t("repo", "scripts"))
        # origin with A, mvp cloned at A and deployed, then main moves to B.
        git("init", "-q", "--bare", "-b", "main", t("envs", "origin.git"))
        git("clone", "-q", t("envs", "origin.git"), t("work"))
        self.a = self._commit("A")
        git("clone", "-q", t("envs", "origin.git"), t("envs", "mvp"))
        self.b = self._commit("B")
        with open(t("envs", "mvp", ".env"), "w") as f:
            f.write(f"DERIBIT_CLIENT_ID=mvpmvpmvp\nMONITOR_API_TOKEN={TOKEN}\n")
        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Monitor)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.addCleanup(self.server.shutdown)
        with open(t("envs", "mvp", "deploy.env"), "w") as f:
            f.write(f"OPTIONSBOT_ENV=mvp\nMONITOR_PORT={self.server.server_address[1]}\n")
        os.makedirs(t("envs", "history"))
        self._write(t("envs", "history", "mvp.deployed"), self.a + "\n")
        Monitor.environment, Monitor.healthy, Monitor.clone = "testnet", {"A"}, t("envs", "mvp")
        # Stubs: docker, gh, a fast sleep (wait_healthy polls every 15 s).
        os.makedirs(t("bin"))
        for name, text in (("docker", DOCKER), ("gh", GH), ("sleep", "#!/bin/sh\nexec /bin/sleep 0.05\n")):
            self._write(t("bin", name), text)
            os.chmod(t("bin", name), 0o755)
        self.env = dict(os.environ, PATH=t("bin") + os.pathsep + os.environ["PATH"], OPTIONSBOT_ENVS=t("envs"),
                                                # 3 s: wait_healthy's loop runs at least once whatever the clock
                        DEPLOY_TEST_DIR=self.tmp, AGENT_NOTIFY="0", DEPLOY_HEALTH_TIMEOUT_SEC="3",
                        DEPLOY_OUTAGE_WAIT_SEC="3")
        for k in ("MONITOR_URL", "MVP_MONITOR_URL", "MONITOR_TOKEN", "MVP_MONITOR_TOKEN", "DEPLOY_ENABLED"):
            self.env.pop(k, None)
        self.t = t

    def _write(self, path, text):
        with open(path, "w") as f:
            f.write(text)

    def _commit(self, ver):
        w = os.path.join(self.tmp, "work")
        self._write(os.path.join(w, "app.txt"), ver + "\n")
        git("add", "app.txt", cwd=w)
        git("commit", "-q", "-m", f"Version {ver}", cwd=w)
        git("push", "-q", "origin", "HEAD:main", cwd=w)
        return git("rev-parse", "HEAD", cwd=w)

    def run_deploy(self):
        p = subprocess.run(["bash", self.t("repo", "scripts", "agents", "deploy.sh")], env=self.env,
                           capture_output=True, text=True, timeout=120)
        self.output = p.stdout + p.stderr
        return p.returncode

    def read(self, *p):
        try:
            with open(self.t(*p)) as f:
                return f.read()
        except FileNotFoundError:
            return ""

    def mvp_head(self):
        return git("rev-parse", "HEAD", cwd=self.t("envs", "mvp"))

    def ups(self):
        return [l for l in self.read("docker.log").splitlines() if " up " in f" {l} "]

    def creates(self):
        return [l for l in self.read("gh.log").splitlines() if l.startswith("issue create")]

    # Scenario: health check fails
    def test_health_check_fails_rolls_back_and_files_one_bug(self):
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertEqual(self.mvp_head(), self.a)
        self.assertEqual(git("rev-parse", "--abbrev-ref", "HEAD", cwd=self.t("envs", "mvp")), "main")
        self.assertEqual(self.read("envs", "history", "mvp.failed").strip(), self.b)
        self.assertEqual(self.read("envs", "history", "mvp.deployed").strip(), self.a)
        self.assertEqual([u.split(" @ ")[1] for u in self.ups()], ["B", "A"])  # B, then the rollback to A
        self.assertIn(f"\tmvp\t{self.a}\trollback", self.read("envs", "history", "deploys.tsv"))
        self.assertEqual(len(self.creates()), 1)
        self.assertIn("--label bug", self.creates()[0])
        self.assertEqual(self.read("title.txt").strip(), f"[E6] mvp deploy failed: {self.b[:7]} (Version B)")
        body = self.read("body.md")
        self.assertIn("panic: B is broken", body)
        self.assertIn("health check", body)
        self.assertIn(f"rolled back to `{self.a[:7]}`, healthy", body)
        self.assertIn(f"{self.b[:7]} Version B", body)  # the commit range
        # Scenario: no secret in the ticket
        self.assertNotIn(TOKEN, body)
        self.assertIn("[redacted MONITOR_API_TOKEN]", body)

    def test_compose_failure_rolls_back_too(self):
        self._write(self.t("compose_fails"), "B\n")
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertEqual(self.mvp_head(), self.a)
        self.assertIn("**Failed step:** docker compose up", self.read("body.md"))
        self.assertIn("build error in B", self.read("body.md"))
        self.assertEqual(len(self.creates()), 1)

    # #892: the images are built one at a time, then started.
    def builds(self):
        return [l.split(" @ ")[0].split(" build", 1)[1].strip() + " @ " + l.split(" @ ")[1]
                for l in self.read("docker.log").splitlines() if " build " in f" {l} " and " up " not in f" {l} "]

    # Scenario: Given a main commit that changes only backend code, When deploy.sh
    # builds mvp, Then the monitor build finishes within the host's memory and the deploy succeeds.
    def test_images_are_built_one_service_at_a_time_then_started(self):
        Monitor.healthy = {"A", "B"}
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.builds(), ["bot-btc @ B", "monitor @ B"])
        self.assertEqual([u.split(" @ ")[1] for u in self.ups()], ["B"])
        self.assertEqual(self.ledger_ends(), [("deployed", self.b[:7])])

    # #903: `up --build` after the one-at-a-time builds built every image again,
    # all at once. Scenario: an mvp deploy of main builds the monitor once, then starts it.
    def test_up_starts_the_built_images_without_building_again(self):
        Monitor.healthy = {"A", "B"}
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.ups(), [u for u in self.ups() if "up -d --no-build @ " in u])
        self.assertNotIn(" --build", self.read("docker.log"))  # " --no-build" does not match

    def test_the_rollback_builds_one_image_at_a_time_then_starts(self):
        self.assertEqual(self.run_deploy(), 1, self.output)  # B unhealthy
        self.assertEqual(self.builds(), ["bot-btc @ B", "monitor @ B", "bot-btc @ A", "monitor @ A"])
        self.assertEqual(self.ups(), [u for u in self.ups() if "up -d --no-build @ " in u])
        self.assertEqual([u.split(" @ ")[1] for u in self.ups()], ["B", "A"])

    def test_a_build_killed_for_memory_is_built_once_more_and_deploys(self):
        Monitor.healthy = {"A", "B"}
        self._write(self.t("build_oom"), "1")
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertIn("killed for memory (npm error signal SIGKILL) — building once more, one image at a time", self.output)
        self.assertIn("the second build passed", self.output)
        self.assertEqual(self.builds(), ["bot-btc @ B", "monitor @ B", "bot-btc @ B", "monitor @ B"])
        self.assertEqual(self.mvp_head(), self.b)
        self.assertEqual(self.read("envs", "history", "mvp.deployed").strip(), self.b)
        self.assertEqual(self.read("envs", "history", "mvp.failed"), "")
        self.assertEqual(self.creates(), [])

    def test_killed_for_memory_twice_rolls_back_as_today(self):
        Monitor.healthy = {"A", "B"}
        self._write(self.t("build_oom"), "2")
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertEqual(len(self.builds()), 6)  # one retry, never a loop; then the rollback's two
        self.assertEqual(self.mvp_head(), self.a)
        self.assertEqual(self.read("envs", "history", "mvp.failed").strip(), self.b)
        self.assertEqual([u.split(" @ ")[1] for u in self.ups()], ["A"])  # only the rollback
        body = self.read("body.md")
        self.assertIn("**Failed step:** docker compose build", body)
        self.assertIn("cannot allocate memory", body)
        self.assertEqual(len(self.creates()), 1)
        self.assertEqual(self.ledger_ends(), [("rolled_back", self.b[:7])])

    def test_a_build_error_is_not_retried(self):
        Monitor.healthy = {"A", "B"}
        self._write(self.t("build_fails"), "B\n")
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertNotIn("building once more", self.output)
        self.assertEqual(self.builds(), ["bot-btc @ B", "bot-btc @ A", "monitor @ A"])  # stopped at the first failing image, then the rollback
        self.assertEqual(self.mvp_head(), self.a)
        self.assertIn("syntax error in B", self.read("body.md"))
        self.assertEqual(len(self.creates()), 1)

    def test_rollback_unhealthy_too_stops_loudly(self):
        Monitor.healthy = set()
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertIn("ROLLBACK", self.output)
        self.assertEqual(self.mvp_head(), self.a)
        self.assertEqual(self.read("envs", "history", "mvp.failed").strip(), self.b)
        self.assertNotIn("rollback", self.read("envs", "history", "deploys.tsv"))
        self.assertEqual(len(self.ups()), 2)  # no retry loop
        self.assertIn("**FAILED**", self.read("body.md"))

    # Scenario: no duplicate ticket
    def test_no_duplicate_ticket_and_no_redeploy(self):
        self.assertEqual(self.run_deploy(), 1, self.output)
        self._write(self.t("issues.json"), json.dumps([{"number": 999, "title": self.read("title.txt").strip()}]))
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(len(self.creates()), 1)
        self.assertEqual(len(self.ups()), 2)  # B is not deployed again
        self.assertEqual(self.mvp_head(), self.a)

    def test_existing_issue_for_the_sha_is_not_filed_again(self):
        title = f"[E6] mvp deploy failed: {self.b[:7]} (Version B)"
        self._write(self.t("issues.json"), json.dumps([{"number": 5, "title": title}]))
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertEqual(self.creates(), [])
        self.assertEqual(self.mvp_head(), self.a)

    def test_issue_is_filed_on_a_later_tick_when_github_was_down(self):
        self._write(self.t("gh_down"), "")
        self.assertEqual(self.run_deploy(), 1, self.output)
        os.remove(self.t("gh_down"))
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.read("title.txt").strip(), f"[E6] mvp deploy failed: {self.b[:7]} (Version B)")
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(len(self.creates()), 2)  # the refused one and the filed one, then nothing
        self.assertEqual(len(self.ups()), 2)

    # Scenario: live bots
    def test_live_bots_exit_before_any_deploy_or_rollback(self):
        Monitor.environment = "live"
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.ups(), [])
        self.assertEqual(self.mvp_head(), self.a)
        self.assertEqual(self.read("envs", "history", "mvp.failed"), "")
        self.assertEqual(self.creates(), [])

    def test_healthy_deploy_is_unchanged(self):
        Monitor.healthy = {"A", "B"}
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.mvp_head(), self.b)
        self.assertEqual(self.read("envs", "history", "mvp.deployed").strip(), self.b)
        self.assertEqual(self.read("envs", "history", "mvp.failed"), "")
        lines = self.read("envs", "history", "deploys.tsv").splitlines()
        self.assertEqual([l.split("\t")[1:] for l in lines], [["mvp", self.b]])
        self.assertEqual(self.creates(), [])
        self.assertEqual(self.ledger_ends(), [("deployed", self.b[:7])])

    # #631: Deribit testnet answering 502 to every connect is not a bad commit.
    def deribit_logs(self, status="502 Bad Gateway"):
        err = ("gateway connect: websocket dial wss://test.deribit.com/ws/api/v2: "
               f"websocket: bad handshake (HTTP {status}: error code: {status[:3]})")
        line = '{"time":"t","level":"ERROR","msg":"bot exited with error","err":"%s"}' % err
        self._write(self.t("logs"), f"monitor-1 | ready\nbot-btc-1  | {line}\nbot-eth-1  | {line}\n")

    def outage_marker(self):
        return self.t("repo", "data", "agents", "deploy", "failed", f"{self.b}.outage")

    # Scenario: Given the testnet returns 502 on connect, When the health check runs,
    # Then the deploy reports an exchange outage and does not mark the commit as failed.
    def test_exchange_outage_is_not_a_failed_commit(self):
        self.deribit_logs()
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertIn("not the commit; waiting up to 3 s more", self.output)
        self.assertIn("Deribit unreachable: HTTP 502 on connect, 2 bot exits — exchange outage, not a bad commit", self.output)
        self.assertEqual(self.read("docker.log").count(" logs "), 2)  # looked again after the extra wait
        self.assertEqual(self.mvp_head(), self.b)  # no rollback: A could not connect either
        self.assertEqual(self.read("envs", "history", "mvp.failed"), "")
        self.assertEqual(self.read("envs", "history", "mvp.deployed").strip(), self.a)
        self.assertEqual(self.read("envs", "history", "deploys.tsv"), "")  # no rollback line for cmd/dora
        self.assertEqual([u.split(" @ ")[1] for u in self.ups()], ["B"])
        self.assertEqual(self.creates(), [])
        self.assertEqual(self.ledger_ends(), [("exchange_outage", self.b[:7])])
        self.assertTrue(os.path.exists(self.outage_marker()))  # notified once per commit

    def test_after_the_outage_the_next_tick_deploys_the_commit(self):
        self.deribit_logs()
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertEqual(self.run_deploy(), 1, self.output)  # still down: tried again, not skipped
        Monitor.healthy = {"A", "B"}
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.read("envs", "history", "mvp.deployed").strip(), self.b)
        self.assertEqual(self.ledger_ends(), [("exchange_outage", self.b[:7])] * 2 + [("deployed", self.b[:7])])
        self.assertFalse(os.path.exists(self.outage_marker()))
        self.assertEqual(self.creates(), [])

    # Scenario: Given the bot exits for any other reason, Then the rollback behaves as today.
    def test_a_4xx_handshake_is_the_commit_and_rolls_back(self):
        self.deribit_logs("404 Not Found")
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertNotIn("waiting up to", self.output)
        self.assertEqual(self.mvp_head(), self.a)
        self.assertEqual(self.read("envs", "history", "mvp.failed").strip(), self.b)
        self.assertEqual(len(self.creates()), 1)
        self.assertEqual(self.ledger_ends(), [("rolled_back", self.b[:7])])

    # #548: after a deploy, no untagged image and no build cache older than 72 h.
    def prunes(self):
        return [l.split(" @ ")[0] for l in self.read("docker.log").splitlines() if "prune" in l]

    def df(self, pct):
        self._write(self.t("df"), "Filesystem 1024-blocks Used Available Capacity Mounted on\n"
                                  f"/dev/vda1 61255492 1000 1000 {pct}% /app/data/monitor\n")

    def test_healthy_deploy_prunes_images_and_old_build_cache_never_volumes(self):
        Monitor.healthy = {"A", "B"}
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.prunes(), ["image prune -f", "builder prune -f --filter until=72h"])
        self.assertNotIn("volume", self.read("docker.log"))
        self.assertNotIn("system prune", self.read("docker.log"))

    def test_failed_deploy_prunes_nothing(self):
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertEqual(self.prunes(), [])

    # A test covers the disk warning threshold.
    def test_disk_over_85_pct_warns_with_one_ticket(self):
        Monitor.healthy = {"A", "B"}
        self.df(91)
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertIn("Docker disk is 91 % full", self.output)
        self.assertEqual(len(self.creates()), 1)
        self.assertIn("--label bug", self.creates()[0])
        self.assertEqual(self.read("title.txt").strip(), "[E6] Docker disk over 85 % full (91 %)")
        body = self.read("body.md")
        self.assertIn("**91 %** full", body)
        self.assertIn("/app/data/monitor", body)
        self.assertIn("Images 3 1 9GB", body)
        self.assertEqual(self.ledger_ends(), [("deployed", self.b[:7])])  # still a healthy deploy

    def test_disk_warning_is_not_filed_twice(self):
        Monitor.healthy = {"A", "B", "C"}
        self.df(95)
        self._write(self.t("issues.json"), json.dumps([{"number": 12, "title": "[E6] Docker disk over 85 % full (90 %)"}]))
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertIn("#12 already warns", self.output)
        self.assertEqual(self.creates(), [])

    def test_disk_at_85_pct_or_unknown_files_nothing(self):
        Monitor.healthy = {"A", "B"}
        self.df(85)
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.creates(), [])
        self.assertNotIn("WARNING", self.output)

    # #958: GitHub missed the auto-close of an issue whose PR merged.
    def board(self, *cards):
        """cards: (issue, status, prs) with prs [(number, merged)]; the board is project 7."""
        cache = self.t("repo", "data", "agents", "project.json")
        os.makedirs(os.path.dirname(cache), exist_ok=True)
        self._write(cache, json.dumps({"number": 7, "id": "P", "status_field": "F", "priority_field": None,
                                       "priority_options": {}, "options": {"Done": "D", "In review": "R"}}))
        item = lambda n, st: {"id": f"I{n}", "project": {"number": 7}, "status": {"name": st}, "priority": None}
        self._write(self.t("open.json"), json.dumps({"data": {"repository": {"issues": {"nodes": [
            {"number": n, "projectItems": {"nodes": [item(n, st)]}, "closedByPullRequestsReferences": {"nodes": [
                {"number": p, "merged": m, "baseRefName": "main", "repository": {"nameWithOwner": "owner/repo"}}
                for p, m in prs]}} for n, st, prs in cards]}}}}))
        self._write(self.t("board.json"), json.dumps({"data": {"repository": {"issues": {"nodes": [
            {"id": f"N{n}", "number": n, "title": "t", "body": "", "state": "OPEN", "updatedAt": "2026-12-01T00:00:00Z",
             "labels": {"nodes": []}, "parent": None, "projectItems": {"nodes": [item(n, st)]}} for n, st, _ in cards]}}}}))

    def gh_calls(self, prefix):
        return [l for l in self.read("gh.log").splitlines() if l.startswith(prefix)]

    # Scenario: merged PR + open issue → closed and Done; open PR → untouched.
    def test_open_issue_whose_pr_merged_is_closed_and_done(self):
        Monitor.healthy = {"A", "B"}
        self.board((620, "In review", [(626, True)]), (700, "In review", [(701, False)]))
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.read("closed.txt").split(), ["620"])
        close = self.gh_calls("issue close")
        self.assertEqual(len(close), 1)
        self.assertIn("620 -R owner/repo --reason completed --comment 🚀 Closed: its pull request #626 merged", close[0])
        self.assertIn("#620 open although PR #626 merged — closed", self.output)
        edits = self.gh_calls("project item-edit")
        self.assertEqual(edits, ["project item-edit --id I620 --project-id P --field-id F --single-select-option-id D"])
        self.assertIn("#620 (In review, closed) → Done", self.output)
        self.assertEqual(len(self.gh_calls("issue comment 620")), 1)  # the deploy note, as for any card closed by a merge
        self.assertEqual(self.gh_calls("issue comment 700"), [])

    def test_up_to_date_tick_closes_it_too(self):
        Monitor.healthy = {"A", "B"}
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.board((620, "In progress", [(626, True)]))
        self.assertEqual(self.run_deploy(), 0, self.output)  # nothing to deploy, the sweep still runs
        self.assertEqual(self.read("closed.txt").split(), ["620"])
        self.assertIn("#620 (In progress, closed) → Done", self.output)
        self.assertEqual(self.gh_calls("issue comment"), [])  # no deploy note without a deploy

    def test_board_unreadable_closes_nothing_and_the_deploy_still_succeeds(self):
        Monitor.healthy = {"A", "B"}
        self.assertEqual(self.run_deploy(), 0, self.output)  # no board files: every graphql call fails
        self.assertEqual(self.gh_calls("issue close"), [])
        self.assertEqual(self.read("envs", "history", "mvp.deployed").strip(), self.b)

    # The run ledger (#206): one start and one end line per deploy attempt.
    def ledger_ends(self):
        lines = [json.loads(l) for l in self.read("envs", "history", "agent_runs.jsonl").splitlines()]
        self.assertTrue(all(l["agent"] == "deploy" for l in lines))
        starts = [l["run_id"] for l in lines if l["event"] == "start"]
        self.assertEqual(starts, [l["run_id"] for l in lines if l["event"] == "end"])  # every run ended
        for l in lines:
            self.assertTrue(l["log"].startswith("data/agents/deploy/"), l)
        return [(l["outcome"], l["commit"]) for l in lines if l["event"] == "end"]

    def test_ledger_records_the_rollback(self):
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertEqual(self.ledger_ends(), [("rolled_back", self.b[:7])])

    def test_ledger_records_a_failed_rollback(self):
        Monitor.healthy = set()
        self.assertEqual(self.run_deploy(), 1, self.output)
        self.assertEqual(self.ledger_ends(), [("failed", self.b[:7])])

    def test_ledger_records_a_live_skip(self):
        Monitor.environment = "live"
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.ledger_ends(), [("skipped", self.b[:7])])

    def test_ledger_has_no_line_when_up_to_date(self):
        Monitor.healthy = {"A", "B"}
        self.assertEqual(self.run_deploy(), 0, self.output)
        self.assertEqual(self.run_deploy(), 0, self.output)  # nothing new: not a run
        self.assertEqual(self.ledger_ends(), [("deployed", self.b[:7])])


if __name__ == "__main__":
    unittest.main()
