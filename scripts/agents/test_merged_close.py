"""Tests of merged_close.py (#958): an open issue whose closing PR merged is closed.
python3 -m unittest discover -s scripts/agents -p 'test_*.py'"""
import json
import os
import subprocess
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import merged_close  # noqa: E402

SLUG = "owner/repo"
PROJECT = 7


def pr(number, merged=True, base="main", repo=SLUG):
    return {"number": number, "merged": merged, "baseRefName": base, "repository": {"nameWithOwner": repo}}


def issue(number, status="In review", prs=(), project=PROJECT):
    items = [] if status is None else [{"project": {"number": project}, "status": {"name": status} if status != "-" else None}]
    return {"number": number, "projectItems": {"nodes": items}, "closedByPullRequestsReferences": {"nodes": list(prs)}}


def data(*issues):
    return {"data": {"repository": {"issues": {"nodes": list(issues)}}}}


class Pick(unittest.TestCase):
    def pick(self, *issues):
        return merged_close.pick(data(*issues), PROJECT, SLUG)

    # Scenario: #620 — In review, its PR #626 merged into main, the issue still open.
    def test_merged_pr_closes_the_issue(self):
        self.assertEqual(self.pick(issue(620, prs=[pr(626)])), [(620, 626)])

    def test_in_progress_counts_too(self):
        self.assertEqual(self.pick(issue(5, "In progress", [pr(6)])), [(5, 6)])

    # Scenario: the PR is still open (or closed unmerged) → untouched.
    def test_open_or_unmerged_pr_is_left(self):
        self.assertEqual(self.pick(issue(1, prs=[pr(2, merged=False)])), [])
        self.assertEqual(self.pick(issue(1)), [])

    def test_merged_into_another_branch_is_left(self):
        self.assertEqual(self.pick(issue(1, prs=[pr(2, base="agent/issue-1")])), [])

    def test_pr_of_another_repository_is_left(self):
        self.assertEqual(self.pick(issue(1, prs=[pr(2, repo="someone/fork")])), [])
        self.assertEqual(self.pick(issue(1, prs=[pr(2, repo="OWNER/Repo")])), [(1, 2)])  # case-insensitive

    def test_other_columns_and_cards_off_the_board_are_left(self):
        for st in ("Ready", "Triage", "Blocked", "Done", "-", None):
            self.assertEqual(self.pick(issue(1, st, [pr(2)])), [], st)
        self.assertEqual(self.pick(issue(1, prs=[pr(2)], project=99)), [])

    def test_one_line_per_issue_the_lowest_merged_pr(self):
        self.assertEqual(self.pick(issue(3, prs=[pr(9, merged=False), pr(8), pr(4)]), issue(1, prs=[pr(2)])),
                         [(1, 2), (3, 4)])

    def test_malformed_or_empty_answer_picks_nothing(self):
        for d in (None, {}, {"data": None}, {"data": {"repository": None}}, data()):
            self.assertEqual(merged_close.pick(d, PROJECT, SLUG), [])
        bare = {"number": 1, "projectItems": None, "closedByPullRequestsReferences": {"nodes": [None]}}
        self.assertEqual(self.pick(bare), [])

    def test_comment_names_the_pr(self):
        c = merged_close.comment(626)
        self.assertIn("#626", c)
        self.assertTrue(c.startswith("🚀"))  # an agent's comment, not a person's (metrics, pm_answer)

    def test_query_reads_open_issues_and_their_closing_prs(self):
        self.assertIn("states: [OPEN]", merged_close.QUERY)
        self.assertIn("closedByPullRequestsReferences", merged_close.QUERY)
        self.assertIn("includeClosedPrs: true", merged_close.QUERY)

    def test_cli(self):
        script = os.path.join(os.path.dirname(os.path.abspath(__file__)), "merged_close.py")
        out = subprocess.run([sys.executable, script, "pick", str(PROJECT), SLUG], input=json.dumps(data(issue(620, prs=[pr(626)]))),
                             capture_output=True, text=True, check=True).stdout
        self.assertEqual(out, "620 626\n")
        self.assertNotEqual(subprocess.run([sys.executable, script, "bogus"], capture_output=True).returncode, 0)


if __name__ == "__main__":
    unittest.main()
