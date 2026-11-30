"""Tests of limit_reset.py and the reset-aware pause in limit_lib.sh (#943):
python3 -m unittest discover -s scripts/agents -p 'test_*.py'"""
import datetime as dt
import os
import subprocess
import sys
import tempfile
import time
import unittest
from zoneinfo import ZoneInfo

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import limit_reset  # noqa: E402

SP = ZoneInfo("America/Sao_Paulo")  # UTC−3, no DST since 2019
NOW = dt.datetime(2026, 11, 24, 3, 23, tzinfo=SP)  # the first limit run of #943 (local)
M = limit_reset.RESET_MARGIN_SEC


def epoch(*args, tz=SP):
    return int(dt.datetime(*args, tzinfo=tz).timestamp()) + M


class ResetAtTest(unittest.TestCase):
    def test_weekly_limit_with_zone(self):
        """Scenario: the weekly wording — resets at the next 11pm in the named zone."""
        text = open(os.path.join(HERE, "testdata", "agent_weekly_limit.md"), encoding="utf-8").read()
        self.assertEqual(limit_reset.reset_at(text, NOW), epoch(2026, 11, 24, 23, 0))

    def test_time_already_passed_today_is_tomorrow(self):
        self.assertEqual(limit_reset.reset_at("5-hour limit reached ∙ resets 3am", NOW), epoch(2026, 11, 25, 3, 0))

    def test_minutes_and_reset_at(self):
        self.assertEqual(limit_reset.reset_at("Session limit reached · resets 10:30am", NOW), epoch(2026, 11, 24, 10, 30))
        self.assertEqual(limit_reset.reset_at("Your limit will reset at 10am (Europe/London)", NOW),
                         epoch(2026, 11, 24, 10, 0, tz=ZoneInfo("Europe/London")))
        self.assertEqual(limit_reset.reset_at("resets 12am", NOW), epoch(2026, 11, 25, 0, 0))
        self.assertEqual(limit_reset.reset_at("resets 12pm", NOW), epoch(2026, 11, 24, 12, 0))
        self.assertEqual(limit_reset.reset_at("limit · resets 18:05", NOW), epoch(2026, 11, 24, 18, 5))

    def test_a_date(self):
        self.assertEqual(limit_reset.reset_at("weekly limit · resets Nov 27, 9am (America/Sao_Paulo)", NOW),
                         epoch(2026, 11, 27, 9, 0))
        new_year = dt.datetime(2026, 12, 30, 12, 0, tzinfo=SP)
        self.assertEqual(limit_reset.reset_at("resets Jan 2 at 1pm", new_year), epoch(2027, 1, 2, 13, 0))

    def test_old_cli_epoch(self):
        at = int(NOW.timestamp()) + 3600
        self.assertEqual(limit_reset.reset_at(f"Claude AI usage limit reached|{at}", NOW), at + M)

    def test_unknown_zone_uses_the_default(self):
        self.assertEqual(limit_reset.reset_at("resets 11pm (Mars/Olympus)", NOW), epoch(2026, 11, 24, 23, 0))

    def test_unknown_or_untrusted_is_none(self):
        """Scenario: no reset time — None, so the fixed 30-minute pause applies."""
        for text in ("", "API Error: 429 rate limit", "Overloaded", "it resets 5 cards to Ready",
                     "resets 13pm", "resets 25:00", "resets Feb 30, 9am",
                     "resets Dec 20, 9am",  # 26 days ahead: more than 8
                     f"usage limit reached|{int(NOW.timestamp()) - 60}"):  # already past
            with self.subTest(text=text):
                self.assertIsNone(limit_reset.reset_at(text, NOW))

    def test_first_readable_time_wins(self):
        self.assertEqual(limit_reset.reset_at("resets 5 cards\nweekly limit · resets 4pm", NOW),
                         epoch(2026, 11, 24, 16, 0))

    def test_cli_prints_epoch_or_nothing(self):
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "agent.md")
            open(p, "w", encoding="utf-8").write("usage limit · resets 11:59pm\n")
            out = subprocess.run([sys.executable, os.path.join(HERE, "limit_reset.py"), p],
                                 capture_output=True, text=True, check=True).stdout.strip()
            self.assertTrue(out.isdigit())
            self.assertGreater(int(out), time.time())
            open(p, "w", encoding="utf-8").write("rate limit\n")
            out = subprocess.run([sys.executable, os.path.join(HERE, "limit_reset.py"), p],
                                 capture_output=True, text=True, check=True).stdout
            self.assertEqual(out, "")


class ResetPauseTest(unittest.TestCase):
    """parallel_max honours the reset the limit named (limit_lib.sh)."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.limit_file = os.path.join(self.tmp.name, "limit_hit")
        self.until_file = self.limit_file + "_until"
        self.env_file = os.path.join(self.tmp.name, "agents.env")
        open(self.env_file, "w").close()

    def tearDown(self):
        self.tmp.cleanup()

    def shell(self, script):
        env = {k: v for k, v in os.environ.items()
               if k not in ("AGENTS_PAUSED", "AGENT_HOURS", "AGENT_MAX_RUNS_PER_DAY", "LIMIT_UNTIL_FILE")}
        cmd = (f'log() {{ :; }}; LIMIT_FILE="{self.limit_file}"; AGENTS_ENV_FILE="{self.env_file}"; '
               f'BUDGET_FILE="{self.tmp.name}/claude_runs"; source "{HERE}/limit_lib.sh"; {script}')
        p = subprocess.run(["bash", "-c", cmd], capture_output=True, text=True, env=env)
        return p.returncode, p.stdout.strip()

    def write(self, name, value):
        open(os.path.join(self.tmp.name, name), "w").write(f"{value}\n")

    def test_limit_with_reset_pauses_until_it(self):
        """Scenario: a limit naming its reset — no run until then, the file holds the reset."""
        p = os.path.join(self.tmp.name, "agent.md")
        open(p, "w", encoding="utf-8").write("You've hit your session limit · resets 11:59pm\n")
        rc, _ = self.shell(f'note_limit "{p}"')
        self.assertEqual(rc, 0)
        self.assertGreater(int(open(self.until_file).read()), time.time())

    def test_ordinary_limit_writes_no_reset(self):
        p = os.path.join(self.tmp.name, "agent.md")
        open(p, "w", encoding="utf-8").write("API Error: 429 rate limit\n")
        rc, _ = self.shell(f'note_limit "{p}"')
        self.assertEqual(rc, 0)
        self.assertFalse(os.path.exists(self.until_file))

    def test_before_the_reset_nothing_starts(self):
        """Scenario: 7 h limit (#943) — 2 h after the hit, the reset 5 h away: still 0 (the 30-min rule alone gave 1)."""
        now = int(time.time())
        self.write("limit_hit", now - 2 * 3600)
        self.write("limit_hit_until", now + 5 * 3600)
        self.assertEqual(self.shell("parallel_max 3")[1], "0")

    def test_after_the_reset_one_at_a_time_for_an_hour(self):
        """Scenario: the reset passed — one run for an hour from it, then the configured count."""
        now = int(time.time())
        self.write("limit_hit", now - 7 * 3600)
        self.write("limit_hit_until", now - 600)
        self.assertEqual(self.shell("parallel_max 3")[1], "1")
        self.write("limit_hit_until", now - 3700)
        self.assertEqual(self.shell("parallel_max 3")[1], "3")

    def test_a_reset_of_an_earlier_limit_is_ignored(self):
        """A newer hit with no reset: the old reset (before it) does not apply; the 30-min pause does."""
        now = int(time.time())
        self.write("limit_hit", now - 60)
        self.write("limit_hit_until", now - 120)
        self.assertEqual(self.shell("parallel_max 3")[1], "0")
        self.write("limit_hit", now - 2000)
        self.assertEqual(self.shell("parallel_max 3")[1], "1")  # the old rule's hour of one at a time

    def test_garbage_files_count_as_none(self):
        self.write("limit_hit", "x")
        self.write("limit_hit_until", "soon")
        self.assertEqual(self.shell("parallel_max 2")[1], "2")


if __name__ == "__main__":
    unittest.main()
