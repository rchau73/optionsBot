"""Tests of the What's new notes from draft to stable (#979): release_notes.py's
pure rules, the draft and the delivery on throwaway git repositories, and the
usage report's count.
python3 -m unittest discover -s scripts/agents -p 'test_*.py'"""
import datetime as dt
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import release_notes as rn  # noqa: E402

NOW = dt.datetime(2026, 12, 3, 12, 0, tzinfo=dt.timezone.utc)
NOTE = "---\ndate: 2026-12-01\ntitle: The bell\n---\nA bell in the menu bar.\n"


def git(*args, cwd=None):
    return subprocess.run(["git", *args], cwd=cwd, check=True, capture_output=True, text=True).stdout.strip()


class Repo(unittest.TestCase):
    """origin (bare) and a work clone; merges are --no-ff with GitHub's message."""

    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)
        os.environ.update(GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@t", GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@t")
        self.origin = os.path.join(self.tmp, "origin.git")
        git("init", "-q", "--bare", "-b", "main", self.origin)
        self.work = os.path.join(self.tmp, "work")
        git("clone", "-q", self.origin, self.work)
        git("symbolic-ref", "HEAD", "refs/heads/main", cwd=self.work)  # whatever init.defaultBranch says
        self.base = self.commit({"app.txt": "A\n"}, "A")
        git("push", "-q", "origin", "HEAD:main", cwd=self.work)

    def write(self, rel, text, root=None):
        p = os.path.join(root or self.work, rel)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        with open(p, "w") as f:
            f.write(text)

    def commit(self, files, msg):
        for rel, text in files.items():
            if text is None:
                git("rm", "-q", rel, cwd=self.work)
            else:
                self.write(rel, text)
                git("add", rel, cwd=self.work)
        git("commit", "-q", "-m", msg, cwd=self.work)
        return git("rev-parse", "HEAD", cwd=self.work)

    def merge_pr(self, n, login, title, files):
        git("checkout", "-q", "-b", f"b{n}", cwd=self.work)
        self.commit(files, f"work {n}")
        git("checkout", "-q", "main", cwd=self.work)
        git("merge", "-q", "--no-ff", f"b{n}", "-m", f"Merge pull request #{n} from {login}/agent/issue-{n}\n\n{title}", cwd=self.work)
        git("push", "-q", "origin", "HEAD:main", cwd=self.work)
        return git("rev-parse", "HEAD", cwd=self.work)


class Rules(unittest.TestCase):
    def test_visible_paths_are_the_screens_the_guide_and_the_glossary(self):
        for p in ("frontend/app/page.jsx", "frontend/components/Bell.jsx", "frontend/content/monitor-guide.md",
                  "frontend/content/glossary.json", "frontend/lib/releases.js"):
            self.assertTrue(rn.is_visible(p), p)
        for p in ("frontend/__tests__/x.test.js", "frontend/docs/menu.md", "internal/strategy/x.go",
                  "scripts/agents/release.sh", "frontend/e2e/phone.spec.js", "docs/product/PRD.md"):
            self.assertFalse(rn.is_visible(p), p)

    def test_parse_merges_keeps_only_pr_merges_with_their_title(self):
        sep, rs = rn.SEP_FIELD, rn.SEP_RECORD
        log = (f"aaa{sep}Merge pull request #12 from rchau73/agent/issue-9{sep}\n[E13] The bell\n{rs}\n"
               f"bbb{sep}Fix a typo{sep}{rs}\n"
               f"ccc{sep}Merge pull request #13 from someone/patch{sep}Theirs{rs}")
        self.assertEqual(rn.parse_merges(log), [("aaa", 12, "rchau73", "[E13] The bell"), ("ccc", 13, "someone", "Theirs")])

    def test_titles_lose_amounts_and_comment_markers(self):
        self.assertEqual(rn.clean_title("Show  $1,200 and 0.5 BTC --> here"), "Show an amount and an amount  here")

    def test_a_pr_by_anyone_else_is_counted_not_quoted(self):
        merges = [("a", 2, "owner", "Mine"), ("b", 3, "stranger", "Buy now!"), ("c", 4, "owner", "Backend only")]
        files = {"a": ["frontend/app/x.jsx"], "b": ["frontend/components/y.jsx"], "c": ["internal/x.go"]}
        got, others = rn.candidates(merges, files.get, "Owner")
        self.assertEqual(got, [(2, "Mine"), (3, None)])
        self.assertEqual(others, 1)
        text = rn.draft_text("v0.3.6", "2026-12-03", "v0.3.5", got)
        self.assertIn("- #2 Mine", text)
        self.assertNotIn("Buy now", text)

    def test_delivery_plan_writes_changed_notes_and_removes_deleted_ones(self):
        write, remove = rn.plan({"v0.1.0.md": "new", "v0.2.0.md": "same", "README.md": "x"},
                                {"v0.2.0.md": "same", "v0.0.9.md": "gone", "v0.1.0.md": "old", "notes.txt": "keep"})
        self.assertEqual((write, remove), (["v0.1.0.md"], ["v0.0.9.md"]))

    def test_releases_since_counts_each_tag_once_from_its_first_promotion(self):
        tsv = ("2026-08-01T00:00:00Z\tv0.1.0\ta\n2026-11-01T00:00:00Z\tv0.2.0\tb\n"
               "2026-11-20T00:00:00Z\tv0.3.0\tc\n2026-11-21T00:00:00Z\tv0.2.0\tb\nbad line\n")
        self.assertEqual(rn.releases_since(tsv, NOW), ["v0.2.0", "v0.3.0"])


class Draft(Repo):
    def draft(self, since, commit, tag="v0.1.1"):
        out = os.path.join(self.tmp, "notes")
        path = rn.draft(self.work, since, commit, tag, "rchau73", out, NOW)
        with open(path) as f:
            text = f.read()
        with open(os.path.join(out, f"{tag}.json")) as f:
            return path, text, json.load(f)

    def test_scenario_a_release_gets_a_draft(self):
        self.merge_pr(5, "rchau73", "[E13] Bell shows What's new", {"frontend/components/Bell.jsx": "x\n"})
        self.merge_pr(6, "rchau73", "[E1] Faster reconnect", {"internal/gateway/x.go": "x\n"})
        head = self.merge_pr(7, "rchau73", "[E13] Guide section for the bell", {"frontend/content/monitor-guide.md": "x\n"})
        path, text, rec = self.draft(self.base, head)
        self.assertTrue(path.endswith("notes/v0.1.1.md"))
        self.assertIn("- #5 [E13] Bell shows What's new", text)
        self.assertIn("- #7 [E13] Guide section for the bell", text)
        self.assertNotIn("Faster reconnect", text)
        self.assertTrue(text.startswith("---\ndate: 2026-12-03\ntitle: "))
        self.assertEqual((rec["prs"], rec["visible"]), (3, 2))

    def test_scenario_a_release_with_nothing_visible(self):
        head = self.merge_pr(6, "rchau73", "[E1] Faster reconnect", {"internal/gateway/x.go": "x\n"})
        _, text, rec = self.draft(self.base, head)
        self.assertIn("changes nothing on the monitor's screens", text)
        self.assertIn("no note is needed", text)
        self.assertEqual(rec["visible"], 0)


class Deliver(Repo):
    def setUp(self):
        super().setUp()
        self.clone = os.path.join(self.tmp, "mvp")
        git("clone", "-q", self.origin, self.clone)
        self.dest = os.path.join(self.tmp, "history", "releases")
        self.logs = []

    def deliver(self):
        return rn.deliver(self.clone, self.dest, self.logs.append)

    def test_scenario_a_note_merged_after_the_release_reaches_the_folder_the_bell_reads(self):
        self.assertEqual(self.deliver(), 0)  # nothing on main yet: an empty folder
        self.assertEqual(os.listdir(self.dest), [])
        self.merge_pr(8, "rchau73", "What's new for v0.1.1", {"docs/product/releases/v0.1.1.md": NOTE,
                                                              "docs/product/releases/README.md": "readme\n"})
        self.assertEqual(self.deliver(), 1)
        self.assertEqual(sorted(os.listdir(self.dest)), ["v0.1.1.md"])
        with open(os.path.join(self.dest, "v0.1.1.md")) as f:
            self.assertEqual(f.read(), NOTE)
        self.assertEqual(self.deliver(), 0)  # unchanged: nothing written
        self.commit({"docs/product/releases/v0.1.1.md": None}, "drop the note")
        git("push", "-q", "origin", "HEAD:main", cwd=self.work)
        self.assertEqual(self.deliver(), 1)
        self.assertEqual(os.listdir(self.dest), [])

    def test_scenario_the_copy_fails_the_delivered_notes_stay(self):
        self.write("v0.1.0.md", NOTE, root=self.dest)
        git("remote", "set-url", "origin", os.path.join(self.tmp, "nowhere.git"), cwd=self.clone)
        self.assertIsNone(self.deliver())
        self.assertEqual(os.listdir(self.dest), ["v0.1.0.md"])
        self.assertEqual(len(self.logs), 1)
        self.assertIn("could not fetch origin", self.logs[0])
        self.assertIn("already delivered stay", self.logs[0])

    def test_the_command_line_always_exits_0(self):
        git("remote", "set-url", "origin", os.path.join(self.tmp, "nowhere.git"), cwd=self.clone)
        r = subprocess.run([sys.executable, rn.__file__, "deliver", "--repo", self.clone, "--dest", self.dest],
                           capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn("could not fetch origin", r.stdout)

    def test_tick_delivers_every_tick_and_compose_mounts_the_folder(self):
        here = os.path.dirname(os.path.abspath(__file__))
        with open(os.path.join(here, "tick.sh")) as f:
            self.assertIn('bash "$dir/release_notes.sh" >> "$logs/tick-release-notes.log"', f.read())
        with open(os.path.join(here, "release_notes.sh")) as f:
            self.assertIn('release_notes.py" deliver --repo "$AGENT_REPO_DIR"', f.read())
        with open(os.path.join(here, "..", "..", "docker-compose.yml")) as f:
            self.assertIn("- ../history/releases:/app/data/releases:ro", f.read())

    def _wrapper(self, state, **extra):
        """release_notes.sh run from the clone's own scripts, as the tick runs it."""
        here = os.path.dirname(os.path.abspath(__file__))
        shutil.copytree(os.path.join(here, ".."), os.path.join(self.clone, "scripts"))
        env = dict(os.environ, OPTIONSBOT_ENVS=self.tmp, AGENT_STATE_DIR=state,
                   AGENT_WORK_DIR=os.path.join(self.tmp, "wt"), AGENT_NOTIFY="0", **extra)
        return subprocess.run(["bash", os.path.join(self.clone, "scripts", "agents", "release_notes.sh")],
                              env=env, capture_output=True, text=True, timeout=60)

    def test_the_tick_step_delivers_under_the_git_mutex_and_releases_it(self):
        self.merge_pr(8, "rchau73", "What's new for v0.1.1", {"docs/product/releases/v0.1.1.md": NOTE})
        state = os.path.join(self.tmp, "state")
        # A stub python3 records whether the git mutex is held while deliver runs.
        bin_dir = os.path.join(self.tmp, "bin")
        os.makedirs(bin_dir)
        probe = os.path.join(self.tmp, "held")
        self.write("python3", f"#!/bin/sh\n[ -d {state}/git.mutex ] && echo yes > {probe}\nexec {sys.executable} \"$@\"\n",
                   root=bin_dir)
        os.chmod(os.path.join(bin_dir, "python3"), 0o755)
        r = self._wrapper(state, PATH=bin_dir + os.pathsep + os.environ["PATH"])
        self.assertEqual(r.returncode, 0, r.stderr + r.stdout)
        self.assertEqual(os.listdir(self.dest), ["v0.1.1.md"])
        with open(probe) as f:
            self.assertEqual(f.read().strip(), "yes")
        self.assertFalse(os.path.exists(os.path.join(state, "git.mutex")))  # released for the agents


class Coverage(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.notes = os.path.join(self.tmp, "releases")
        self.drafts = os.path.join(self.tmp, "drafts")
        os.makedirs(self.notes)
        os.makedirs(self.drafts)
        self.promotions = os.path.join(self.tmp, "promotions.tsv")
        with open(self.promotions, "w") as f:
            f.write("2026-11-10T00:00:00Z\tv0.3.1\ta\n2026-11-17T00:00:00Z\tv0.3.2\tb\n2026-11-24T00:00:00Z\tv0.3.3\tc\n")

    def run_cli(self):
        r = subprocess.run([sys.executable, rn.__file__, "coverage", "--promotions", self.promotions, "--notes", self.notes,
                            "--drafts", self.drafts, "--now", "2026-12-03T00:00:00Z"], capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        return r.stdout.strip()

    def test_scenario_nothing_visible_is_not_missing_a_note(self):
        with open(os.path.join(self.notes, "v0.3.1.md"), "w") as f:
            f.write(NOTE)
        for tag, visible in (("v0.3.2", 0), ("v0.3.3", 2)):
            with open(os.path.join(self.drafts, f"{tag}.json"), "w") as f:
                json.dump({"tag": tag, "visible": visible}, f)
        line = self.run_cli()
        self.assertEqual(line, "**What's new notes** (#979): 3 release(s) in the last 90 days, "
                               "1 with a note, 1 with nothing a person sees, 1 missing a note.")
        self.assertNotIn("v0.3", line)  # counts only

    def test_no_release_says_so(self):
        os.remove(self.promotions)
        self.assertIn("no release in the last 90 days", self.run_cli())


if __name__ == "__main__":
    unittest.main()
