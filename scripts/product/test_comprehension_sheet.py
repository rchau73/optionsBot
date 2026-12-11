"""Tests of the comprehension round's score sheet, tip sheet and run sheet (#1048). Every answer is synthetic.
python3 -m unittest discover -s scripts/product -p 'test_*.py'"""
import csv
import io
import os
import re
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import comprehension_score as cs  # noqa: E402
import comprehension_sheet as sheet  # noqa: E402
import comprehension_tipsheet as tipsheet  # noqa: E402

EDUCATION = os.path.join(cs.REPO, "docs", "product", "education")
TEMPLATE = os.path.join(EDUCATION, "comprehension-sheet.csv")
EXAMPLE = os.path.join(EDUCATION, "comprehension-sheet-example.csv")
TASKS = sheet.read_tasks()


def read(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def person(code, segment="holder", scores=None, seconds=60, how="tip", rnd="R1"):
    """One participant's rows: every task of the segment scored 2 unless scores says otherwise."""
    return [{"participant": code, "segment": segment, "task": t, "score": str((scores or {}).get(t, 2)),
             "seconds": str(seconds), "how": how, "round": rnd} for t in sheet.tasks_of(segment, TASKS)]


def round_of(*failing, seconds=60, people=5):
    """A round of cycle holders; the ones numbered in failing miss T1."""
    return [r for i in range(1, people + 1)
            for r in person(f"P{i:02d}", scores={"T1": 0} if i in failing else None, seconds=seconds)]


def report(rows):
    return cs.sheet_report(rows, cs.known_keys(), TASKS)


class ExampleSheetTest(unittest.TestCase):
    # Scenario: score a synthetic round — the filled example sheet gives the pass bar result and the tips to rewrite
    def test_score_a_synthetic_round(self):
        rep = report(cs.read_table(EXAMPLE))
        bar = rep["pass_bar"]
        self.assertEqual((bar["result"], bar["participants"], bar["participants_passing"]), ("fail", 5, 3))
        self.assertEqual((bar["median_timed_seconds"], bar["time_bar_met"]), (295, True))
        self.assertEqual(bar["segments"], {"holder": 3, "manager": 2})
        self.assertEqual(bar["self_service_pct"], 83.3)
        self.assertEqual(bar["per_task"]["T3"], {"participants": 5, "share_scored_2_pct": 40.0})
        self.assertEqual([r["key"] for r in rep["rewrite"]], ["stop-loss", "strangle", "worst case"])
        md = cs.render_markdown(rep)
        for want in ("**Result: fail**", "3 of 5 participants (bar: 4 of 5), not met",
                     "Median time for T1-T4: 4:55 (bar: 5:00 or less), met", "## Tips to rewrite"):
            self.assertIn(want, md)

    def test_the_posted_block_has_no_participant_code(self):
        posted = cs.render_markdown(report(cs.read_table(EXAMPLE))).split("## Per participant")[0]
        self.assertNotRegex(posted, r"\bP0\d\b")

    def test_the_command_scores_the_example(self):
        os.makedirs(cs.PRIVATE_DIR, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=cs.PRIVATE_DIR) as d:
            out, err = io.StringIO(), io.StringIO()
            with redirect_stdout(out), redirect_stderr(err):
                code = cs.main([EXAMPLE, "--out-dir", d])
            self.assertEqual(code, 0, err.getvalue())
            self.assertIn("**Result: fail**", read(os.path.join(d, "score.md")))

    def test_the_template_is_accepted_once_filled(self):
        rows = cs.read_table(TEMPLATE)
        with self.assertRaisesRegex(sheet.ScoreError, "'score' is empty"):
            report(rows)
        filled = [dict(r, score="2", seconds="60", how="tip") for r in rows]
        self.assertEqual(report(filled)["pass_bar"]["result"], "pass")


class PassBarTest(unittest.TestCase):
    def test_the_bar_at_its_edges(self):
        cases = [
            ("all pass", round_of(), "pass"),
            ("4 of 5 pass", round_of(1), "pass"),
            ("3 of 5 pass", round_of(1, 2), "fail"),
            ("median at 5:00", round_of(seconds=75), "pass"),
            ("median over 5:00", round_of(seconds=76), "fail"),
            ("4 people", round_of(people=4), "not enough people"),
        ]
        for name, rows, want in cases:
            with self.subTest(name):
                self.assertEqual(report(rows)["pass_bar"]["result"], want)

    def test_a_manager_passes_with_five_of_six_and_t5_t6_are_not_timed(self):
        rows = person("P01", "manager", scores={"T6": 1})
        bar = report(rows)["pass_bar"]["per_participant"]["P01"]
        self.assertEqual((bar["passes"], bar["timed_seconds"]), (True, 4 * 60))

    def test_a_key_of_two_tasks_keeps_the_worse_score(self):
        rows = sheet.tip_rows(sheet.validate_sheet(person("P01", scores={"T3": 0}), TASKS), TASKS)
        got = {r["key"]: r["answer"] for r in rows}
        self.assertEqual((got["strangle"], got["position"], got["worst case"]), ("wrong", "correct", "wrong"))


class RefusalTest(unittest.TestCase):
    # Scenario: privacy — a sheet with a name column is refused
    def test_a_sheet_with_a_name_column_is_refused(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "sheet.csv")
            with open(path, "w", encoding="utf-8", newline="") as f:
                w = csv.DictWriter(f, fieldnames=[*sheet.SHEET_COLUMNS, "name"])
                w.writeheader()
                w.writerows(dict(r, name="Ana") for r in person("P01"))
            out, err = io.StringIO(), io.StringIO()
            with redirect_stdout(out), redirect_stderr(err):
                code = cs.main([path, "--out-dir", os.path.join(d, "x")])
            self.assertEqual(code, 2)
            self.assertIn("unknown column 'name'", err.getvalue())
            self.assertNotIn("Ana", err.getvalue())
            self.assertEqual(out.getvalue(), "")
            self.assertEqual(os.listdir(d), ["sheet.csv"])

    def test_an_extra_cell_without_a_header_is_refused(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "sheet.csv")
            with open(path, "w", encoding="utf-8") as f:
                f.write(",".join(sheet.SHEET_COLUMNS) + "\nP01,holder,T1,2,60,tip,R1,Ana\n")
            with self.assertRaisesRegex(sheet.ScoreError, "unnamed extra column"):
                cs.read_table(path)

    def test_bad_rows(self):
        base = person("P01")
        cases = [
            ("a name as participant", {"participant": "Ana"}, "must be a code"),
            ("unknown segment", {"segment": "investor"}, "segment must be"),
            ("unknown task", {"task": "T9"}, "not a task of segment holder"),
            ("a holder on a manager's task", {"task": "T5"}, "not a task of segment holder"),
            ("score 3", {"score": "3"}, "score must be 0, 1 or 2"),
            ("time as text", {"seconds": "1:20"}, "seconds must be a whole number"),
            ("unknown code", {"how": "video"}, "how must be"),
            ("not answered but scored", {"how": "none"}, "scores 0"),
            ("empty round", {"round": ""}, "'round' is empty"),
        ]
        for name, change, want in cases:
            with self.subTest(name), self.assertRaisesRegex(sheet.ScoreError, want):
                report([dict(base[0], **change), *base[1:]])

    def test_a_task_missing_twice_or_two_segments_is_refused(self):
        base = person("P01")
        for rows, want in ((base[:-1], "no row for T4"), (base + [base[0]], "twice"),
                           (base + [person("P01", "manager")[-1]], "two segments"), ([], "no rows")):
            with self.subTest(want), self.assertRaisesRegex(sheet.ScoreError, want):
                report(rows)


class TipSheetTest(unittest.TestCase):
    glossary = tipsheet.load(cs.GLOSSARY_PATH)
    tips = tipsheet.load(cs.TIPS_PATH)

    # Scenario: tip sheet — it holds the text of every glossary key the tasks name
    def test_it_holds_the_text_of_every_key_the_tasks_name(self):
        keys = tipsheet.task_keys(TASKS)
        self.assertEqual(len(TASKS), 6)
        out = io.StringIO()
        with redirect_stdout(out):
            self.assertEqual(tipsheet.main([]), 0)
        text = out.getvalue()
        for key in keys:
            with self.subTest(key):
                self.assertIn(f"## {tipsheet.heading(key)}\n", text)
                self.assertIn(self.glossary[key]["short"], text)
                self.assertIn(self.glossary[key]["risk_income"], text)
                if key in self.tips:
                    self.assertIn(self.tips[key]["meaning"], text)

    # Scenario: tip sheet — a missing key fails
    def test_a_missing_key_fails_naming_it(self):
        with self.assertRaisesRegex(sheet.ScoreError, "'no such term'"):
            tipsheet.render(["strangle", "no such term"], self.glossary, self.tips)

    def test_out_writes_the_file(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "new", "tip-sheet.md")
            self.assertEqual(tipsheet.main(["--out", path]), 0)
            self.assertIn("## Strangle", read(path))


class RunSheetTest(unittest.TestCase):
    def test_it_reads_the_protocols_prompts_word_for_word(self):
        run_sheet = read(os.path.join(EDUCATION, "comprehension-run-sheet.md"))
        prompts = re.findall(r'^- \*\*Prompt:\*\* (".+")$', read(sheet.PROTOCOL_PATH), flags=re.M)
        self.assertEqual(len(prompts), len(TASKS))
        for task, prompt in zip(TASKS, prompts):
            with self.subTest(task):
                self.assertIn(f"| {task} | {prompt} |", run_sheet)

    def test_it_names_the_one_command_and_marks_consent_for_legal_review(self):
        run_sheet = read(os.path.join(EDUCATION, "comprehension-run-sheet.md"))
        self.assertIn("scripts/usability_round.sh comprehension", run_sheet)
        consent = run_sheet.split("## 3. Consent")[1].split("\n## ")[0]
        self.assertIn("**Needs legal review:**", consent)


if __name__ == "__main__":
    unittest.main()
