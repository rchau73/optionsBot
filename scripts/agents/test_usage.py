"""Tests of the weekly usage job (#340, #341, #252): usage_week.py's pure parts,
and usage.sh end to end against throwaway env clones with stub go/gh.
python3 -m unittest discover -s scripts/agents -p 'test_*.py'"""
import datetime as dt
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(__file__))
import usage_week  # noqa: E402

SCRIPTS = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
NOW = dt.datetime(2026, 10, 26, 0, 10, tzinfo=dt.timezone.utc)
WEEK = "2026-W43"


def report(**over):
    """A cmd/usage .json with the figures the comment reads."""
    r = {
        "week": WEEK, "events_in_week": 120,
        "active": {"week": {"users": 20, "by_role": {"user": 20}}},
        "cohorts": [
            {"week": "2026-W38", "users": 12, "status": "flattening",
             "retained": [{"offset": o, "users": n, "pct": 100 * n / 12} for o, n in ((1, 8), (2, 7), (3, 7), (4, 7), (5, 6))]},
            {"week": "2026-W41", "users": 12, "retained": [{"offset": 1, "users": 9, "pct": 75.0}, {"offset": 2, "users": 6, "pct": 50.0}]},
            {"week": "2026-W42", "users": 10, "retained": [{"offset": 1, "users": 4, "pct": 40.0}]},
            {"week": "2026-W43", "users": 3, "retained": []},
        ],
        "first_answers": {"first_sessions": 3, "with_answers": 2, "pct": 66.666},
        "activation": {"window_hours": 24, "min_users": 10, "weeks": [
            {"week": "2026-W42", "users": 4, "activated": 1, "note": "too few to judge"},
            {"week": WEEK, "users": 12, "overview": 10, "activated": 8, "pct": 66.666, "median_minutes": 9.0},
        ]},
        "help": {"tips": {"tip.gamma_flip": 5}, "videos_played": {"video.read_monitor": 2}, "answers": 4, "helped": 3, "helped_pct": 75.0},
    }
    r.update(over)
    return r


def drops(*ds, missing=(), prev_active=40):
    return {"week": WEEK, "weeks": [{"week": "2026-W42", "active_users": prev_active, "missing": prev_active is None},
                                    {"week": WEEK, "active_users": 20, "missing": False}],
            "missing": list(missing), "drops": list(ds), "skipped": []}


ACTIVE_DROP = {"metric": "active_users", "kind": "count", "current": 20, "base": 40, "change_pct": -50}
LAPSED_DROP = {"metric": "lapsed_share", "kind": "share", "current": 45, "base": 15, "change_pts": 30, "starts": 40, "base_starts": 120}
ACTIVATION_DROP = {"metric": "activation", "kind": "funnel", "current": 25, "base": 60, "change_pts": -35, "starts": 12, "base_starts": 40}
CLOSE_DROP = {"metric": "manual_close", "kind": "funnel", "current": 50, "base": 80, "change_pts": -30, "starts": 10, "base_starts": 30}


def write(path, text):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        f.write(text)


class Pure(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.envs = os.path.join(self.tmp, "envs")
        self.state = os.path.join(self.tmp, "state")

    def put(self, env, r, d=None, dotenv="DERIBIT_ENV=testnet\n"):
        write(os.path.join(self.envs, env, ".env"), dotenv)
        write(os.path.join(self.envs, env, "data", "monitor", "reports", f"{WEEK}.json"), json.dumps(r))
        if d is not None:
            write(os.path.join(self.state, f"{env}.drops.json"), json.dumps(d))

    def comment(self, envs=("stable", "mvp")):
        return usage_week.comment(WEEK, self.envs, self.state, envs)

    def test_week_is_the_last_complete_iso_week(self):
        self.assertEqual(usage_week.previous_week(dt.date(2026, 10, 26)), WEEK)

    def test_comment_has_counts_and_percentages(self):
        self.put("mvp", report(), drops())
        text = self.comment()
        self.assertTrue(text.startswith("🤖 **Usage report** — week 2026-W43"))
        row = next(l for l in text.splitlines() if l.startswith("| mvp"))
        # 20 active, −50 % vs 40, W42's cohort +1 = 4 of 10, 2 of 3 first answers, 5 tips + 2 videos, 4 answers.
        self.assertEqual(row, "| mvp | 20 | -50 % | 4 of 10 (40 %, 2026-W42) | flattening (2026-W38) | 2 of 3 (67 %) | 8 of 12 (67 %, median 9 min) | 7 | 4 (75 %) | 0 | `mvp/data/monitor/reports/2026-W43.md` |")
        self.assertNotIn("| stable", text)  # no report: left out

    def test_scenario_activation_too_few_or_no_events_is_said_in_words(self):
        """#620: under 10 new people the cell says too few to judge (no share); a week without events is not a zero."""
        r = report()
        r["activation"]["weeks"][-1] = {"week": WEEK, "users": 6, "activated": 3, "note": "too few to judge"}
        self.put("mvp", r, drops())
        self.put("stable", r, drops(), dotenv="DERIBIT_ENV=live\n")
        text = self.comment()
        self.assertIn("| 3 of 6 (too few to judge) |", next(l for l in text.splitlines() if l.startswith("| mvp")))
        self.assertIn("| too few to judge |", next(l for l in text.splitlines() if l.startswith("| stable (live)")))
        r["activation"]["weeks"][-1] = {"week": WEEK, "users": 0, "activated": 0, "no_events": True, "note": "too few to judge"}
        self.put("mvp", r, drops())
        self.assertIn("| — (no events) |", self.comment())
        del r["activation"]
        self.put("mvp", r, drops())
        self.assertIn("| 2 of 3 (67 %) | — | 7 |", self.comment())

    def test_scenario_retention_by_activation_line(self):
        """#818: one line per env from the pooled week 4, 'association, not proof' beside it; live: shares only;
        a group under 10 is too few to judge; no cohort with an ended week 4 is said in words; absent block → no line."""
        r = report(activation_retention={"pooled": [
            {"offset": 4, "cohorts": 3, "activated": 14, "activated_back": 9, "activated_pct": 64.28,
             "not_activated": 22, "not_activated_back": 7, "not_activated_pct": 31.8}]})
        self.put("mvp", r, drops())
        self.put("stable", r, drops(), dotenv="DERIBIT_ENV=live\n")
        text = self.comment()
        self.assertIn("**Retention by activation**", text)
        self.assertIn("- mvp: activated come back 64 % in week 4, not activated 32 % (n = 14 / 22) — association, not proof", text)
        self.assertIn("- stable: activated come back 64 % in week 4, not activated 32 % — association, not proof", text)
        r["activation_retention"]["pooled"][0].update(not_activated=4, not_activated_note="too few to judge")
        del r["activation_retention"]["pooled"][0]["not_activated_pct"]
        self.put("mvp", r, drops())
        self.assertIn("- mvp: activated come back 64 % in week 4, not activated too few to judge (n = 14 / 4)", self.comment())
        r["activation_retention"]["pooled"][0] = {"offset": 4, "cohorts": 0, "activated": 0, "not_activated": 0}
        self.put("mvp", r, drops())
        self.assertIn("- mvp: no cohort has an ended week 4 yet (association, not proof)", self.comment())
        self.put("mvp", report(), drops())
        self.put("stable", report(), drops())
        self.assertNotIn("Retention by activation", self.comment())

    def test_curve_is_the_latest_cohort_with_four_ended_weeks(self):
        """#607: the newest cohort that can be judged by time gives the curve; its status only, from the fixed list."""
        r = report()
        r["cohorts"].insert(1, {"week": "2026-W39", "users": 6, "status": "too few to judge",
                                "retained": [{"offset": o, "users": 3, "pct": 50.0} for o in (1, 2, 3, 4)]})
        self.put("mvp", r, drops())
        row = next(l for l in self.comment().splitlines() if l.startswith("| mvp"))
        self.assertIn("| too few to judge (2026-W39) |", row)

    def test_no_cohort_with_four_ended_weeks_says_so(self):
        r = report()
        r["cohorts"] = r["cohorts"][1:]  # W41 has 2 ended weeks at most
        self.put("mvp", r, drops())
        self.assertIn("| — (no cohort has 4 ended weeks) |", self.comment())

    def test_scenario_privacy_unchanged_a_status_outside_the_list_is_not_copied(self):
        """#607: privacy is unchanged — the curve is one of the fixed statuses, never the report's text."""
        r = report()
        r["cohorts"][0]["status"] = "alice a0a0a0a0a0a0a0a0 1234.5678"
        self.put("mvp", r, drops())
        text = self.comment()
        self.assertIn("| — (2026-W38) |", text)
        for leak in ("alice", "a0a0a0a0a0a0a0a0", "1234.5678"):
            self.assertNotIn(leak, text)

    def test_no_events_in_the_week_leaves_the_env_out(self):
        self.put("stable", report(events_in_week=0), drops())
        self.put("mvp", report(), drops())
        text = self.comment()
        self.assertNotIn("| stable", text)
        self.assertIn("| mvp", text)

    def test_scenario_user_session_and_amount_fields_are_not_in_the_comment(self):
        r = report(user="alice", user_id="a0a0a0a0a0a0a0a0", session_id="b" * 32, amount=1234.5678)
        r["active"]["week"]["user"] = "bob"
        r["cohorts"][2]["session"] = "c" * 32
        r["help"]["amount"] = 98765.4321
        d = drops(dict(ACTIVE_DROP, user="carol", amount=5555.55))
        self.put("mvp", r, d)
        text = self.comment()
        title_body = usage_week.issue(WEEK, self.envs, self.state, [], NOW)[1]
        for out in (text, title_body[0], title_body[1]):
            for leak in ("alice", "bob", "carol", "a0a0a0a0a0a0a0a0", "b" * 32, "c" * 32, "1234.5678", "98765.4321", "5555.55",
                         "user_id", "session_id", "amount"):
                self.assertNotIn(leak, out)

    def test_live_env_shows_percentages_only(self):
        self.put("stable", report(), drops(ACTIVE_DROP, CLOSE_DROP), dotenv="DERIBIT_ENV=live\n")
        self.put("mvp", report(), drops())
        text = self.comment()
        row = next(l for l in text.splitlines() if l.startswith("| stable (live)"))
        self.assertEqual(row, "| stable (live) | — | -50 % | 40 % (2026-W42) | flattening (2026-W38) | 67 % | 67 % | — | 75 % | 2 | `stable/data/monitor/reports/2026-W43.md` |")
        live_drops = [l for l in text.splitlines() if l.startswith("- stable:")]
        self.assertEqual(live_drops, ["- stable: weekly active users: -50 % against the mean of the base weeks",
                                      "- stable: manual-close dialogs confirmed: 50 % of starts, was 80 % (-30 pts)"])
        self.assertIn("live account — percentages only", text)
        body = usage_week.issue(WEEK, self.envs, self.state, [], NOW)[1][1]
        self.assertNotIn("starts this week", body)
        self.assertNotIn("mean of the base weeks 40", body)

    def nps_survey(self):
        return {"surveys": [{"survey_id": "nps", "shown": 4, "answered": 3, "dismissed": 1, "response_pct": 75.0}],
                "nps": {"answers": 3}, "why": {"explains_trades": 1, "clear_risk": 1, "hard_to_find": 1},
                "why_best": {"explains_trades": 1, "clear_risk": 1, "secret-free-text": 9},
                "why_improve": {"hard_to_find": 1}}

    def test_scenario_report_counts_both_nps_lists(self):
        # #446: answers 10 explains_trades, 9 clear_risk, 5 hard_to_find.
        self.put("mvp", report(survey=self.nps_survey()), drops())
        text = self.comment()
        self.assertIn("**NPS** (each person's latest answer; the two lists counted apart):", text)
        self.assertIn("- mvp: 3 answers, response 75 %; what we do best (9–10): clear_risk 1, explains_trades 1; "
                      "what to improve first (0–8): hard_to_find 1", text)
        self.assertNotIn("secret-free-text", text)  # only the fixed codes are copied

    def test_nps_live_env_shows_percentages_only(self):
        self.put("stable", report(survey=self.nps_survey()), drops(), dotenv="DERIBIT_ENV=live\n")
        text = self.comment()
        self.assertIn("- stable: response 75 %; what we do best (9–10): clear_risk 50 %, explains_trades 50 %; "
                      "what to improve first (0–8): hard_to_find 100 %", text)
        self.assertNotIn("3 answers", text)

    def test_no_nps_event_has_no_nps_block(self):
        self.put("mvp", report(), drops())
        self.assertNotIn("**NPS**", self.comment())

    def test_missing_week_is_noted(self):
        self.put("mvp", report(), drops(missing=["2026-W41"], prev_active=None))
        text = self.comment()
        self.assertIn("- mvp: no events in 2026-W41 — left out of the base, never counted as zero", text)
        self.assertIn("| mvp | 20 | — (no events the week before) |", text)

    def test_drop_files_one_issue_for_the_week_with_every_metric(self):
        self.put("stable", report(), drops(ACTIVE_DROP))
        self.put("mvp", report(), drops(ACTIVE_DROP, CLOSE_DROP))
        line, filing = usage_week.issue(WEEK, self.envs, self.state, [], NOW)
        title, body = filing
        self.assertEqual(title, "[E13] Engagement drop: active_users, manual_close 2026-W43")
        # One heading per environment, its falling metrics listed under it.
        self.assertIn("**mvp**\n- weekly active users: 20, mean of the base weeks 40.0 (-50 %)\n"
                      "- manual-close dialogs confirmed: 50 % of starts, was 80 % (-30 pts) — 10 starts this week, 30 in the base weeks", body)
        self.assertIn("**stable**\n- weekly active users: 20, mean of the base weeks 40.0 (-50 %)", body)
        self.assertIn("filing", line)

    def test_scenario_the_same_drop_already_filed_this_week_files_nothing(self):
        self.put("mvp", report(), drops(ACTIVE_DROP))
        for issues in ([{"number": 7, "title": "[E13] Engagement drop: active_users 2026-W43", "state": "OPEN"}],
                       [{"number": 8, "title": "[E13] Engagement drop: help_used 2026-W43", "state": "CLOSED",
                         "closedAt": "2026-10-26T00:00:00Z"}]):
            line, filing = usage_week.issue(WEEK, self.envs, self.state, issues, NOW)
            self.assertIsNone(filing)
            self.assertIn("already reports it", line)
        # Another week's issue, or one closed long ago, is no duplicate.
        old = [{"number": 9, "title": "[E13] Engagement drop: active_users 2026-W42", "state": "OPEN"},
               {"number": 10, "title": "[E13] Engagement drop: active_users 2026-W43", "state": "CLOSED", "closedAt": "2026-09-01T00:00:00Z"}]
        self.assertIsNotNone(usage_week.issue(WEEK, self.envs, self.state, old, NOW)[1])

    def test_scenario_a_rising_lapsed_share_raises_the_weekly_drop_issue_once(self):
        # #569: the lapsed share is named in words; a second run within DEDUP_DAYS files nothing.
        self.put("mvp", report(), drops(LAPSED_DROP))
        line, filing = usage_week.issue(WEEK, self.envs, self.state, [], NOW)
        title, body = filing
        self.assertEqual(title, "[E13] Engagement drop: lapsed_share 2026-W43")
        self.assertIn("- people who stopped coming back: 45 % of the people who visited in the 4 weeks before, was 15 % (+30 pts)"
                      " — 40 people this week, 120 in the base weeks", body)
        filed = [{"number": 11, "title": title, "state": "CLOSED", "closedAt": (NOW - dt.timedelta(days=usage_week.DEDUP_DAYS - 1)).isoformat()}]
        line, again = usage_week.issue(WEEK, self.envs, self.state, filed, NOW)
        self.assertIsNone(again)
        self.assertIn("#11 already reports it", line)

    def test_scenario_activation_falls_names_it_in_the_monday_issue(self):
        # #918: 60 % of 40 new people → 25 % of 12: the title names activation, the body counts new people.
        self.put("mvp", report(), drops(ACTIVATION_DROP))
        title, body = usage_week.issue(WEEK, self.envs, self.state, [], NOW)[1]
        self.assertEqual(title, "[E13] Engagement drop: activation 2026-W43")
        self.assertIn("- new people activated in their first day: 25 % of new people, was 60 % (-35 pts)"
                      " — 12 new people this week, 40 in the base weeks", body)
        self.assertEqual(usage_week.drop_text(ACTIVATION_DROP, True),
                         "new people activated in their first day: 25 % of new people, was 60 % (-35 pts)")

    def test_lapsed_drop_live_env_shows_percentages_only(self):
        text = usage_week.drop_text(LAPSED_DROP, True)
        self.assertEqual(text, "people who stopped coming back: 45 % of the people who visited in the 4 weeks before, was 15 % (+30 pts)")

    def test_no_drop_files_nothing(self):
        self.put("mvp", report(), drops())
        self.assertEqual(usage_week.issue(WEEK, self.envs, self.state, [], NOW), ("no engagement drop", None))


def pains_block(*pains):
    """cmd/usage's repeated_pains block (#1031) with the given (survey, code, people[, share])."""
    return {"weeks": ["2026-W40", "2026-W41", "2026-W42", WEEK], "floor": 5, "pains": [
        {"survey": p[0], "code": p[1], "words": "from the report", "people": p[2],
         "share_pct": p[3] if len(p) > 3 else 50.0} for p in pains]}


class RepeatedPains(unittest.TestCase):
    """#1031: a survey pain code chosen by 5 people becomes a notification and, switched on, one ticket."""

    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.envs = os.path.join(self.tmp, "envs")
        self.state = os.path.join(self.tmp, "state")

    def put(self, env, block, dotenv="DERIBIT_ENV=testnet\n"):
        write(os.path.join(self.envs, env, ".env"), dotenv)
        write(os.path.join(self.envs, env, "data", "monitor", "reports", f"{WEEK}.json"),
              json.dumps(report(repeated_pains=block)))

    def rows(self):
        return usage_week.pains(WEEK, self.envs, self.state)

    def test_scenario_below_the_floor_notifies_and_files_nothing(self):
        # cmd/usage keeps a code under 5 out; a block that carried one anyway is not trusted.
        self.put("mvp", pains_block(("nps", "too_complex", 4)))
        self.assertEqual(self.rows(), [])
        self.assertEqual(usage_week.pain_notice(WEEK, self.rows()), "")
        self.assertEqual(usage_week.pain_issues(WEEK, self.rows(), [], NOW), ([], []))

    def test_scenario_repeated_pain_notice_names_it(self):
        self.put("mvp", pains_block(("nps", "too_complex", 5)))
        notice = usage_week.pain_notice(WEEK, self.rows())
        self.assertIn("Repeated pain over 2026-W40 … 2026-W43: nps too_complex (mvp: 5 people)", notice)
        self.assertNotIn("\n", notice)

    def test_scenario_switch_on_one_issue_then_none(self):
        self.put("mvp", pains_block(("nps", "too_complex", 6)))
        self.put("stable", pains_block(("nps", "too_complex", 5, 40.0)), dotenv="DERIBIT_ENV=live\n")
        logs, filings = usage_week.pain_issues(WEEK, self.rows(), [], NOW)
        self.assertEqual(len(filings), 1, logs)
        title, body = filings[0]
        self.assertEqual(title, "[E13] Repeated pain: nps too_complex")
        for s in ('"too hard to understand"', "2026-W40 … 2026-W43", "  - mvp: 6 people",
                  "  - stable (live): 40 % of the people who answered", "<!-- repeated-pain: nps too_complex -->"):
            self.assertIn(s, body)
        self.assertNotIn("stable (live): 5", body)  # a live env: the share only
        self.assertNotIn("from the report", body)   # words come from the fixed table
        issues = [{"number": 7, "title": title, "state": "OPEN"}]
        self.assertEqual(usage_week.pain_issues(WEEK, self.rows(), issues, NOW)[1], [])

    def test_filed_body_is_an_agent_text_the_pm_does_not_answer(self):
        # #1031 review: without an agent marker pm_answer.sh read the body as a person's message.
        import pm_board
        self.put("mvp", pains_block(("nps", "too_complex", 5)))
        body = usage_week.pain_issues(WEEK, self.rows(), [], NOW)[1][0][1]
        self.assertTrue(pm_board.is_agent_comment(body))
        self.assertFalse(pm_board.PM_COMMENT.search(body))  # a person's later comment is still picked up

    def test_env_without_events_in_the_week_still_counts(self):
        # #1031 review: the fifth exit reason can arrive in a week with no other event.
        write(os.path.join(self.envs, "mvp", ".env"), "DERIBIT_ENV=testnet\n")
        path = os.path.join(self.envs, "mvp", "data", "monitor", "reports", f"{WEEK}.json")
        write(path, json.dumps(report(events_in_week=0, repeated_pains=pains_block(("exit", "too_complex", 5)))))
        self.assertEqual([(s, c) for s, c, _ in self.rows()], [("exit", "too_complex")])

    def test_closed_within_90_days_is_a_duplicate_after_is_not(self):
        self.put("mvp", pains_block(("answers", "worst_case", 5)))
        title = "[E13] Repeated pain: answers worst_case"
        recent = [{"number": 3, "title": title, "state": "CLOSED", "closedAt": (NOW - dt.timedelta(days=89)).isoformat()}]
        old = [{"number": 3, "title": title, "state": "CLOSED", "closedAt": (NOW - dt.timedelta(days=91)).isoformat()}]
        other = [{"number": 4, "title": "[E13] Repeated pain: exit worst_case", "state": "OPEN"}]
        self.assertEqual(usage_week.pain_issues(WEEK, self.rows(), recent, NOW)[1], [])
        self.assertEqual(len(usage_week.pain_issues(WEEK, self.rows(), old, NOW)[1]), 1)
        self.assertEqual(len(usage_week.pain_issues(WEEK, self.rows(), other, NOW)[1]), 1)

    def test_other_none_and_unknown_codes_or_surveys_file_nothing(self):
        self.put("mvp", pains_block(("nps", "other", 9), ("answers", "none", 9), ("nps", "alice wrote this", 9),
                                    ("free_text", "price", 9), ("exit", "price", "9")))
        self.assertEqual(self.rows(), [])

    def test_one_row_per_survey_and_code_most_people_first(self):
        self.put("mvp", pains_block(("exit", "too_complex", 5), ("nps", "too_complex", 8)))
        self.assertEqual([(s, c) for s, c, _ in self.rows()], [("nps", "too_complex"), ("exit", "too_complex")])

    def test_window_crosses_the_year(self):
        self.assertEqual(usage_week.pain_weeks("2027-W02"), ["2026-W52", "2026-W53", "2027-W01", "2027-W02"])


AR_SUMMARY = {
    "answers": 10, "skipped_lines": 1, "flagged": 2, "flag_pct": 20.0, "answered_pct": 60.0,
    "by_outcome": [{"kind": "answered", "answers": 6, "flagged": 1, "flag_pct": 16.7},
                   {"kind": "dont_know", "answers": 2, "flagged": 1, "flag_pct": 50.0},
                   {"kind": "refused", "answers": 1, "flagged": 0, "flag_pct": 0.0},
                   {"kind": "rejected", "answers": 1, "flagged": 0, "flag_pct": 0.0},
                   {"kind": "What did alice ask about 0.5 BTC?", "answers": 99, "flagged": 0}],
    "guard_reasons": [{"reason": "advice", "answers": 1}, {"reason": "forecast", "answers": 0},
                      {"reason": "secret question text", "answers": 7}],
    "review_items": 3, "late_flags": 0, "gap_groups": 1, "no_passage_close": 1,
    "flagged_total": 4, "closed": 1, "open": 3, "overdue": 1,
    "closed_by_how": {"help_fix": 1, "golden_case": 0, "answer_was_right": 0},
    "question": "What did alice ask about 0.5 BTC?", "user": "alice",
}


class AssistantComment(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)

    def put(self, env, s, dotenv="DERIBIT_ENV=testnet\n"):
        write(os.path.join(self.tmp, env, ".env"), dotenv)
        write(os.path.join(self.tmp, env, "data", "monitor", "assistant_reviews", f"{WEEK}.summary.json"), json.dumps(s))

    def test_counts_and_percentages(self):
        self.put("mvp", AR_SUMMARY)
        c = usage_week.assistant_comment(WEEK, self.tmp)
        self.assertIn(f"Assistant quality review** — week {WEEK}", c)
        self.assertIn("| mvp | 10 | 6 (60 %) | 2 (20 %) | 2 (20 %) | 1 (10 %) | 1 (10 %) | 3 | 1 | 1 |", c)
        self.assertIn("- mvp: advice 1", c)
        self.assertIn("flag rate by kind: answered 17 %, dont_know 50 %", c)

    def test_scenario_overdue_rows_ask_a_person_to_read_the_private_list(self):
        """#704: the overdue count is in the row, and a line appears only when there are some."""
        self.put("mvp", AR_SUMMARY)
        self.assertIn("**Overdue in mvp:**", usage_week.assistant_comment(WEEK, self.tmp))
        self.assertIn("A person reads the private review list", usage_week.assistant_comment(WEEK, self.tmp))
        self.put("mvp", dict(AR_SUMMARY, overdue=0))
        c = usage_week.assistant_comment(WEEK, self.tmp)
        self.assertIn("| 3 | 1 | 0 |", c)
        self.assertNotIn("Overdue in", c)

    def test_scenario_a_week_without_answers_still_shows_open_rows(self):
        """#704: an open row never drops out because nobody asked anything."""
        self.put("mvp", {"answers": 0, "flagged_total": 2, "open": 2, "overdue": 1})
        c = usage_week.assistant_comment(WEEK, self.tmp)
        self.assertIn("| mvp | 0 |", c)
        self.assertIn("**Overdue in mvp:**", c)
        self.assertEqual(usage_week.assistant_open(usage_week.assistant_summary(self.tmp, "mvp", WEEK)), 2)

    def test_scenario_no_free_text_reaches_the_comment(self):
        """Only named fields and the fixed kinds and reasons are read: a stray text field never reaches GitHub."""
        self.put("mvp", AR_SUMMARY)
        c = usage_week.assistant_comment(WEEK, self.tmp)
        for leak in ("alice", "0.5 BTC", "secret question", "99"):
            self.assertNotIn(leak, c)

    def test_live_env_shows_percentages_only(self):
        self.put("stable", AR_SUMMARY, dotenv="DERIBIT_ENV=live\n")
        c = usage_week.assistant_comment(WEEK, self.tmp)
        self.assertIn("| stable (live) | — | 60 % | 20 % | 20 % | 10 % | 10 % | — | — | 25 % |", c)
        self.assertIn("advice 10 %", c)
        self.assertIn("percentages only", c)
        self.assertIn("**Overdue in stable:**", c)

    def test_env_without_answers_or_open_rows_is_left_out(self):
        self.put("mvp", dict(AR_SUMMARY, answers=0, open=0))
        self.assertNotIn("| mvp |", usage_week.assistant_comment(WEEK, self.tmp))
        self.assertEqual(usage_week.assistant_answers(usage_week.assistant_summary(self.tmp, "stable", WEEK)), 0)


GO = """#!/usr/bin/env bash
if [[ "$*" == *cmd/assistantreview* ]]; then
  # go run ./cmd/assistantreview -log L -week W -out O → O/W.summary.json
  echo "$*" >> "$US_TEST_DIR/ar.log"
  while [[ $# -gt 0 ]]; do
    case "$1" in -log) alog="$2"; shift ;; -week) week="$2"; shift ;; -out) out="$2"; shift ;; esac
    shift
  done
  mkdir -p "$out"
  if grep -q OLD "$alog"; then echo '{"answers": 0}' > "$out/$week.summary.json"
  elif grep -q CARRIED "$alog"; then echo '{"answers": 0, "flagged_total": 1, "open": 1, "overdue": 1}' > "$out/$week.summary.json"
  else cp "$US_TEST_DIR/ar_summary.json" "$out/$week.summary.json"; fi
  exit 0
fi
if [[ "$*" == *cmd/labstats* ]]; then
  # go run ./cmd/labstats -compare D → the lab usage section on stdout
  echo "$*" >> "$US_TEST_DIR/lab.log"
  [[ -f "$US_TEST_DIR/lab_fail" ]] && { echo "labstats: broken" >&2; exit 1; }
  printf '## Lab usage\\n\\n| Requests | 4 |\\n'
  exit 0
fi
if [[ "$*" == *cmd/labfollow* ]]; then
  # go run ./cmd/labfollow -all -compare D -root R → the lab follow-up section on stdout
  echo "$*" >> "$US_TEST_DIR/labfollow.log"
  [[ -f "$US_TEST_DIR/labfollow_fail" ]] && { echo "labfollow: broken" >&2; exit 1; }
  printf '## Lab follow-up\\n\\n### Run 20261104T230000Z\\n'
  exit 0
fi
# go run ./cmd/usage -events E -week W -out O -alert → O/W.{md,json}, a DROPS line
echo "$*" >> "$US_TEST_DIR/go.log"
while [[ $# -gt 0 ]]; do
  case "$1" in -events) events="$2"; shift ;; -week) week="$2"; shift ;; -out) out="$2"; shift ;; esac
  shift
done
grep -q FAIL "$events" && { echo "usage: broken"; exit 1; }
mkdir -p "$out"
if grep -q OLD "$events"; then echo '{"events_in_week": 0}' > "$out/$week.json"; else cp "$US_TEST_DIR/report.json" "$out/$week.json"; fi
echo "# usage $week" > "$out/$week.md"
echo "$week: some events"
echo "DROPS $(cat "$US_TEST_DIR/drops.json")"
"""

GH = """#!/usr/bin/env bash
echo "$*" >> "$US_TEST_DIR/gh.log"
case "$1 $2" in
  "repo view") echo owner/repo ;;
  "issue list")
    if [[ "$*" == *"--label epic"* ]]; then echo 164; else cat "$US_TEST_DIR/issues.json" 2>/dev/null || echo '[]'; fi ;;
  "issue create")
    n="$(ls "$US_TEST_DIR" | grep -c '^title-' || true)"
    while [[ $# -gt 0 ]]; do
      case "$1" in --body-file) cp "$2" "$US_TEST_DIR/body-$n.md"; shift ;; --title) echo "$2" > "$US_TEST_DIR/title-$n.txt"; shift ;; esac
      shift
    done
    python3 - "$US_TEST_DIR/issues.json" "$US_TEST_DIR/title-$n.txt" "$((900 + n))" <<'PY'
import json, sys
try:
    issues = json.load(open(sys.argv[1]))
except OSError:
    issues = []
issues.append({"number": int(sys.argv[3]), "title": open(sys.argv[2]).read().strip(), "state": "OPEN"})
json.dump(issues, open(sys.argv[1], "w"))
PY
    echo "https://github.com/owner/repo/issues/$((900 + n))" ;;
  "issue comment")
    [[ -f "$US_TEST_DIR/gh_down" ]] && exit 1
    n="$(ls "$US_TEST_DIR" | grep -c '^comment-' || true)"
    while [[ $# -gt 0 ]]; do [[ "$1" == --body-file ]] && cp "$2" "$US_TEST_DIR/comment-$n.md"; shift; done ;;
  *) exit 1 ;;
esac
"""


class UsageScript(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.tmp, True)
        t = lambda *p: os.path.join(self.tmp, *p)
        shutil.copytree(SCRIPTS, t("repo", "scripts"))
        for env, port in (("stable", 3000), ("mvp", 3100)):
            write(t("envs", env, ".env"), f"DERIBIT_CLIENT_ID={env}id\nDERIBIT_ENV=testnet\n")
            write(t("envs", env, "deploy.env"), f"OPTIONSBOT_ENV={env}\nMONITOR_PORT={port}\n")
        write(t("report.json"), json.dumps(report()))
        write(t("drops.json"), json.dumps(drops(ACTIVE_DROP)))
        write(t("ar_summary.json"), json.dumps(AR_SUMMARY))
        for name, text in (("go", GO), ("gh", GH)):
            write(t("bin", name), text)
            os.chmod(t("bin", name), 0o755)
        self.env = dict(os.environ, PATH=t("bin") + os.pathsep + os.environ["PATH"], OPTIONSBOT_ENVS=t("envs"),
                        US_TEST_DIR=self.tmp, AGENT_NOTIFY="0")
        for k in ("MONITOR_URL", "MVP_MONITOR_URL", "MONITOR_TOKEN", "MVP_MONITOR_TOKEN", "AGENT_STATE_DIR", "AGENT_RUNS_FILE"):
            self.env.pop(k, None)
        self.t = t
        self.week = usage_week.previous_week(dt.datetime.now(dt.timezone.utc).date())

    def events(self, env, text="{}\n"):
        write(self.t("envs", env, "data", "monitor", "events.jsonl"), text)

    def run_script(self):
        p = subprocess.run(["bash", self.t("repo", "scripts", "agents", "usage.sh")], env=self.env,
                           capture_output=True, text=True, timeout=120)
        self.output = p.stdout + p.stderr
        self.assertEqual(p.returncode, 0, self.output)

    def read(self, *p):
        try:
            with open(self.t(*p)) as f:
                return f.read()
        except FileNotFoundError:
            return ""

    def files(self, prefix):
        return [self.read(n) for n in sorted(os.listdir(self.tmp)) if n.startswith(prefix)]

    def done(self):
        return os.path.exists(self.t("repo", "data", "agents", "usage", self.week + ".done"))

    def ledger(self):
        return [json.loads(l) for l in self.read("envs", "history", "agent_runs.jsonl").splitlines() if l.strip()]

    def test_scenario_first_monday_tick_reports_comments_files_and_marks_done(self):
        self.events("mvp")
        self.run_script()
        go = self.read("go.log").splitlines()
        self.assertEqual(len(go), 1, self.output)  # stable has no events file
        self.assertIn(f"-week {self.week}", go[0])
        self.assertIn("-alert", go[0])
        self.assertIn("-events " + self.t("envs", "mvp", "data", "monitor", "events.jsonl"), go[0])
        self.assertIn("-env mvp", go[0])  # the north star's running days are that clone's (#801)
        self.assertTrue(os.path.exists(self.t("envs", "mvp", "data", "monitor", "reports", self.week + ".md")))
        comments = self.files("comment-")
        self.assertEqual(len(comments), 1)
        self.assertIn(f"week {self.week}", comments[0])
        self.assertIn("| mvp | 20 |", comments[0])
        self.assertIn("issue comment 164", self.read("gh.log"))
        self.assertEqual(self.files("title-"), [f"[E13] Engagement drop: active_users {self.week}\n"])
        self.assertTrue(self.done())
        runs = self.ledger()
        self.assertEqual([r["event"] for r in runs], ["start", "end"])
        self.assertEqual(runs[0]["agent"], "usage")
        self.assertEqual(runs[1]["outcome"], "posted")

    def test_scenario_the_comment_ends_with_the_whats_new_coverage(self):
        # Three releases in 90 days: one with a note delivered, one whose draft found
        # nothing visible (release.sh's $state/notes), one missing; one older is left out.
        now = dt.datetime.now(dt.timezone.utc)
        ago = lambda d: (now - dt.timedelta(days=d)).strftime("%Y-%m-%dT%H:%M:%SZ")
        write(self.t("envs", "history", "promotions.tsv"),
              f"{ago(200)}\tv0.0.9\ta\n{ago(30)}\tv0.1.0\tb\n{ago(20)}\tv0.1.1\tc\n{ago(10)}\tv0.1.2\td\n")
        write(self.t("envs", "history", "releases", "v0.1.0.md"), "---\ndate: x\ntitle: y\n---\nz\n")
        write(self.t("repo", "data", "agents", "release", "notes", "v0.1.1.json"), json.dumps({"visible": 0}))
        self.events("mvp")
        self.run_script()
        comments = self.files("comment-")
        self.assertEqual(len(comments), 1, self.output)
        self.assertIn("**What's new notes** (#979): 3 release(s) in the last 90 days, 1 with a note, "
                      "1 with nothing a person sees, 1 missing a note.", comments[0])

    def test_scenario_the_marker_exists_nothing_runs_nothing_posted(self):
        self.events("mvp")
        write(self.t("repo", "data", "agents", "usage", self.week + ".done"), "x\n")
        self.run_script()
        self.assertEqual(self.read("go.log"), "")
        self.assertEqual(self.read("gh.log"), "")

    def test_scenario_missing_or_empty_events_file_posts_nothing_no_marker(self):
        self.events("stable", "")  # empty; mvp has none
        self.run_script()
        self.assertIn("nothing to report", self.output)
        self.assertEqual(self.read("go.log"), "")
        self.assertEqual(self.read("gh.log"), "")
        self.assertFalse(self.done())

    def test_scenario_no_events_in_the_week_posts_nothing_no_marker(self):
        self.events("mvp", "OLD\n")
        self.run_script()
        self.assertIn("no event in", self.output)
        self.assertEqual(self.files("comment-"), [])
        self.assertEqual(self.files("title-"), [])
        self.assertFalse(self.done())
        self.assertEqual(self.ledger()[-1]["outcome"], "skipped")
        self.run_script()  # the next tick, within the hour: not looked at again
        self.assertEqual(len(self.read("go.log").splitlines()), 1)

    def with_pain(self, people=5):
        write(self.t("report.json"), json.dumps(report(repeated_pains=pains_block(("nps", "too_complex", people)))))
        write(self.t("drops.json"), json.dumps(drops()))  # no engagement drop: only pain issues can be filed

    def test_scenario_pain_below_the_floor_nothing_notified_or_filed(self):
        self.with_pain(4)
        self.env["USAGE_PAIN_ISSUES"] = "1"
        self.events("mvp")
        self.run_script()
        self.assertIn("repeated pains: below the floor", self.output)
        self.assertEqual(self.read("repo", "data", "agents", "usage", self.week, "pains.notified"), "")
        self.assertEqual(self.files("title-"), [])

    def test_scenario_repeated_pain_switch_off_notifies_and_files_nothing(self):
        self.with_pain()
        self.events("mvp")
        self.run_script()
        notice = self.read("repo", "data", "agents", "usage", self.week, "pains.notified")
        self.assertIn("nps too_complex (mvp: 5 people)", notice)
        self.assertIn("USAGE_PAIN_ISSUES is off", self.output)
        self.assertEqual(self.files("title-"), [])
        self.assertNotIn("Repeated pain in:title", self.read("gh.log"))
        self.assertNotIn("too_complex", self.files("comment-")[0])  # nothing of it on GitHub

    def test_scenario_repeated_pain_switch_on_files_one_issue_and_a_rerun_none(self):
        self.with_pain()
        self.env["USAGE_PAIN_ISSUES"] = "1"
        self.events("mvp")
        self.run_script()
        self.assertEqual(self.files("title-"), ["[E13] Repeated pain: nps too_complex\n"], self.output)
        self.assertIn("--label agent:pm --label agent:needs-human", self.read("gh.log"))
        self.assertIn("1 repeated pain(s) filed", self.read("envs", "history", "agent_runs.jsonl"))
        os.remove(self.t("repo", "data", "agents", "usage", self.week + ".done"))
        self.run_script()  # the issue is open now: nothing more
        self.assertEqual(len(self.files("title-")), 1)
        self.assertIn("#900 already reports it", self.output)

    def test_scenario_drop_already_filed_this_week_no_second_issue(self):
        self.events("mvp")
        write(self.t("issues.json"), json.dumps([{"number": 5, "title": f"[E13] Engagement drop: active_users {self.week}", "state": "OPEN"}]))
        self.run_script()
        self.assertEqual(self.files("title-"), [])
        self.assertIn("#5 already reports it", self.output)
        self.assertEqual(len(self.files("comment-")), 1)

    def test_one_env_failing_keeps_going(self):
        self.events("stable", "FAIL\n")
        self.events("mvp")
        self.run_script()
        self.assertIn("stable: cmd/usage failed", self.output)
        self.assertIn("| mvp |", self.files("comment-")[0])
        self.assertTrue(self.done())

    def test_a_failed_post_is_retried_once_then_the_week_is_done(self):
        self.events("mvp")
        write(self.t("gh_down"), "")
        self.run_script()
        self.assertFalse(self.done())
        self.run_script()
        self.assertTrue(self.done())
        self.run_script()  # a third tick: nothing more
        self.assertEqual(len(self.read("go.log").splitlines()), 2)
        self.assertEqual(len(self.files("title-")), 1)  # the retry finds the first attempt's issue

    def assistant_log(self, env, text='{"kind":"answer","id":"a"}\n'):
        write(self.t("envs", env, "data", "monitor", "assistant.jsonl"), text)

    def ar_done(self):
        return os.path.exists(self.t("repo", "data", "agents", "assistant_review", self.week + ".done"))

    def test_scenario_assistant_review_posts_its_summary_on_the_e10_epic(self):
        """#438: the review runs in the usage job's tick, posts the summary on E10 and marks its week done."""
        self.events("mvp")
        self.assistant_log("mvp")
        self.run_script()
        ar = self.read("ar.log").splitlines()
        self.assertEqual(len(ar), 1, self.output)
        self.assertIn(f"-week {self.week}", ar[0])
        self.assertIn("-out " + self.t("envs", "mvp", "data", "monitor", "assistant_reviews"), ar[0])
        comments = self.files("comment-")
        self.assertEqual(len(comments), 2, self.output)  # the assistant review's and the usage report's
        review = [c for c in comments if "Assistant quality review" in c]
        self.assertEqual(len(review), 1)
        self.assertIn("| mvp | 10 |", review[0])
        self.assertNotIn("alice", review[0])
        self.assertTrue(self.ar_done())
        self.assertTrue(self.done())
        agents = [(r["agent"], r["event"]) for r in self.ledger()]
        self.assertIn(("assistant_review", "end"), agents)
        self.run_script()  # done: not run again
        self.assertEqual(len(self.read("ar.log").splitlines()), 1)

    def test_scenario_a_quiet_week_posts_nothing_and_writes_no_marker(self):
        """Given no assistant lines in the week, nothing is posted and no marker is written."""
        self.assistant_log("mvp", "OLD\n")
        self.run_script()
        self.assertIn("no answer in", self.output)
        self.assertEqual(self.files("comment-"), [])
        self.assertFalse(self.ar_done())
        self.assertEqual([r["outcome"] for r in self.ledger() if r["event"] == "end"], ["skipped"])

    def test_scenario_a_week_with_no_answers_but_open_rows_still_posts(self):
        """#704: only no answers and no open rows stay quiet."""
        self.assistant_log("mvp", "CARRIED\n")
        self.run_script()
        comments = self.files("comment-")
        self.assertEqual(len(comments), 1, self.output)
        self.assertIn("**Overdue in mvp:**", comments[0])
        self.assertTrue(self.ar_done())

    def test_no_assistant_log_runs_nothing(self):
        self.events("mvp")
        self.run_script()
        self.assertEqual(self.read("ar.log"), "")
        self.assertNotIn("assistant_review", [r["agent"] for r in self.ledger()])

    def test_scenario_the_security_digest_is_the_reports_security_section(self):
        """#717: security.sh's digest of the week is appended to the env's report, once."""
        self.events("mvp")
        write(self.t("repo", "data", "agents", "security", self.week, "mvp", "digest.md"), "## Security\n\nAudit chain intact — 3 lines checked.\n")
        self.run_script()
        md = self.read("envs", "mvp", "data", "monitor", "reports", self.week + ".md")
        self.assertTrue(md.startswith(f"# usage {self.week}\n"), md)
        self.assertEqual(md.count("## Security"), 1, md)
        self.assertIn("Audit chain intact", md)

    def test_scenario_the_lab_usage_is_the_reports_lab_section(self):
        """#824: an env with a lab queue gets cmd/labstats' report appended once; one without none."""
        self.events("mvp")
        self.events("stable")
        os.makedirs(self.t("envs", "mvp", "data", "compare", "requests"))
        # #876: lab.sh's line per request the tick started; one is too old, one is another queue's.
        now = dt.datetime.now(dt.timezone.utc)
        stamp = lambda days: (now - dt.timedelta(days=days)).strftime("%Y-%m-%dT%H:%M:%SZ")
        mvp_queue = self.t("envs", "mvp", "data", "compare", "requests")
        write(self.t("repo", "data", "agents", "lab", "started.jsonl"), "".join(json.dumps(d) + "\n" for d in (
            {"ts": stamp(1), "queue": mvp_queue, "id": "20261120T000000Z-a1b2c3d4"},
            {"ts": stamp(2), "queue": mvp_queue, "id": "20261119T000000Z-a1b2c3d5"},
            {"ts": stamp(40), "queue": mvp_queue, "id": "20261010T000000Z-a1b2c3d6"},
            {"ts": stamp(1), "queue": "/elsewhere/requests", "id": "20261120T000000Z-a1b2c3d7"})))
        self.run_script()
        lab = self.read("lab.log").splitlines()
        self.assertEqual(lab, ["run ./cmd/labstats -compare " + self.t("envs", "mvp", "data", "compare")], self.output)
        md = self.read("envs", "mvp", "data", "monitor", "reports", self.week + ".md")
        self.assertEqual(md.count("## Lab usage"), 1, md)
        self.assertIn("| Requests | 4 |", md)
        self.assertIn("- Requests the agents' tick started (last 28 days): 2\n", md)
        self.assertNotIn("## Lab usage", self.read("envs", "stable", "data", "monitor", "reports", self.week + ".md"))
        self.assertTrue(self.done())

    def test_a_failed_lab_report_never_stops_the_usage_report(self):
        self.events("mvp")
        os.makedirs(self.t("envs", "mvp", "data", "compare", "requests"))
        write(self.t("lab_fail"), "")
        self.run_script()
        self.assertIn("lab usage report failed", self.output)
        self.assertNotIn("## Lab usage", self.read("envs", "mvp", "data", "monitor", "reports", self.week + ".md"))
        self.assertEqual(len(self.files("comment-")), 1)
        self.assertTrue(self.done())

    def test_the_lab_follow_up_is_the_reports_section_when_a_change_is_recorded(self):
        """#855, #1050: an env with a recorded change gets cmd/labfollow -all -detect-live appended once
        (its live day read from the journal, none needed on file); one without a record none."""
        self.events("mvp")
        self.events("stable")
        compare = self.t("envs", "mvp", "data", "compare")
        write(os.path.join(compare, "applied", "20261104T230000Z.json"), "{}\n")  # no .live: detected
        write(self.t("envs", "stable", "data", "compare", "requests", "x.json"), "{}\n")  # a lab, no record
        self.run_script()
        calls = self.read("labfollow.log").splitlines()
        self.assertEqual(calls, ["run ./cmd/labfollow -all -detect-live -compare " + compare + " -root " + self.t("envs", "mvp")], self.output)
        md = self.read("envs", "mvp", "data", "monitor", "reports", self.week + ".md")
        self.assertEqual(md.count("## Lab follow-up"), 1, md)
        self.assertIn("### Run 20261104T230000Z", md)
        self.assertNotIn("## Lab follow-up", self.read("envs", "stable", "data", "monitor", "reports", self.week + ".md"))
        self.assertTrue(self.done())

    def test_a_failed_lab_follow_up_never_stops_the_usage_report(self):
        self.events("mvp")
        write(self.t("envs", "mvp", "data", "compare", "applied", "20261104T230000Z.json"), "{}\n")
        write(self.t("labfollow_fail"), "")
        self.run_script()
        self.assertIn("lab follow-up failed", self.output)
        self.assertNotIn("## Lab follow-up", self.read("envs", "mvp", "data", "monitor", "reports", self.week + ".md"))
        self.assertEqual(len(self.files("comment-")), 1)
        self.assertTrue(self.done())

    def test_tick_starts_usage(self):
        with open(os.path.join(SCRIPTS, "agents", "tick.sh")) as f:
            self.assertIn("start usage.sh 1", f.read())


if __name__ == "__main__":
    unittest.main()
