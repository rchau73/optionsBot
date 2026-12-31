"""The Production gate's rules (soak_gate.decide), without GitHub or git."""
import datetime as dt
import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import soak_gate  # noqa: E402

NOW = dt.datetime(2027, 1, 10, 12, 0, tzinfo=dt.timezone.utc)
# History: a ← b ← c (c is the newest commit on main).
ORDER = ["a", "b", "c"]


def contains(commit):
    return lambda sha: ORDER.index(commit) <= ORDER.index(sha)


def dep(sha, created_at, state="success"):
    return {"sha": sha, "created_at": created_at, "state": state}


class DecideTest(unittest.TestCase):
    def decide(self, commit, staging, production=(), **kw):
        return soak_gate.decide(commit, staging, list(production), contains(commit), NOW, 3, **kw)

    def test_soaked_three_days_passes(self):
        ok, msg = self.decide("b", [dep("b", "2027-01-07T11:00:00Z")])
        self.assertTrue(ok, msg)

    def test_under_three_days_fails_with_the_end(self):
        ok, msg = self.decide("b", [dep("b", "2027-01-08T12:00:00Z")])
        self.assertFalse(ok)
        self.assertIn("2027-01-11 12:00", msg)

    def test_a_later_deploy_carries_the_soak_from_the_first(self):
        # b itself was never deployed alone; c (which contains b) ran 4 days ago.
        ok, msg = self.decide("b", [dep("c", "2027-01-06T12:00:00Z"), dep("c", "2027-01-09T12:00:00Z")])
        self.assertTrue(ok, msg)

    def test_an_older_commit_does_not_count(self):
        ok, _ = self.decide("b", [dep("a", "2027-01-01T00:00:00Z")])
        self.assertFalse(ok)

    def test_a_failed_staging_deploy_does_not_count(self):
        ok, _ = self.decide("b", [dep("b", "2027-01-01T00:00:00Z", "failure")])
        self.assertFalse(ok)

    def test_never_in_staging_fails_even_escalated(self):
        ok, msg = self.decide("b", [], escalate="stop-loss bug")
        self.assertFalse(ok)
        self.assertIn("never ran in staging", msg)

    def test_escalation_skips_only_the_soak(self):
        ok, msg = self.decide("b", [dep("b", "2027-01-10T11:00:00Z")], escalate="stop-loss bug")
        self.assertTrue(ok)
        self.assertIn("stop-loss bug", msg)

    def test_rollback_to_a_release_production_ran(self):
        ok, msg = self.decide("a", [], production=[dep("a", "2026-12-20T00:00:00Z")])
        self.assertTrue(ok)
        self.assertIn("rollback", msg)

    def test_a_rollback_goes_even_with_a_not_fixed_issue(self):
        ok, msg = self.decide("a", [], production=[dep("a", "2026-12-20T00:00:00Z")], not_fixed=[812])
        self.assertTrue(ok, msg)

    def test_not_fixed_issue_blocks_every_new_release(self):
        for kw in ({}, {"escalate": "urgent"}):
            ok, msg = self.decide("b", [dep("b", "2027-01-01T00:00:00Z")], not_fixed=[812], **kw)
            self.assertFalse(ok)
            self.assertIn("#812", msg)


if __name__ == "__main__":
    unittest.main()
