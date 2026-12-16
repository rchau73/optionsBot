"""Tests of the interview progress line (#962): python3 -m unittest discover -s scripts/product -p 'test_*.py'"""
import io
import os
import re
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import interview_progress as ip  # noqa: E402
import interview_tally as it  # noqa: E402

REPO = os.path.dirname(os.path.dirname(HERE))
SHEET = os.path.join(REPO, "docs", "product", "discovery", "interviews-sheet.csv")
RECRUITING = os.path.join(REPO, "docs", "product", "discovery", "recruiting.md")
HEADER = ",".join(it.COLUMNS)


def row(n, date, qualified="yes"):
    return f"I{n:02d},{date},{qualified},,,,,"


def run(text, *extra):
    with tempfile.TemporaryDirectory() as d:
        path = os.path.join(d, "interviews.csv")
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = ip.main([path, "--today", "2026-12-10", *extra])
        return code, out.getvalue(), err.getvalue()


class ProgressTest(unittest.TestCase):
    def test_nine_qualified_of_twelve_held(self):
        rows = [row(n, "2026-12-01") for n in range(1, 10)] + [row(n, "2026-12-02", "no") for n in range(10, 13)]
        rows += [row(13, "2026-12-20"), row(14, "2026-12-21")]
        code, out, _ = run("\n".join([HEADER, *rows]) + "\n", "--invited", "30")
        self.assertEqual(code, 0)
        self.assertIn("Invited: 30", out)
        self.assertIn("Scheduled (still to come): 2", out)
        self.assertIn("Held: 12", out)
        self.assertIn("9 of 15 qualified", out)
        self.assertIn("Small sample", out)
        self.assertNotIn("I01", out)

    def test_invited_not_recorded_and_no_small_note_at_target(self):
        rows = [row(n, "2026-12-01") for n in range(1, 16)]
        _, out, _ = run("\n".join([HEADER, *rows]) + "\n")
        self.assertIn("Invited: not recorded", out)
        self.assertIn("15 of 15 qualified", out)
        self.assertNotIn("Small sample", out)

    def test_header_only_is_zero(self):
        code, out, _ = run(HEADER + "\n")
        self.assertEqual(code, 0)
        self.assertIn("0 of 15 qualified", out)

    def test_missing_file(self):
        out = io.StringIO()
        with redirect_stdout(out):
            code = ip.main(["/nonexistent/interviews.csv"])
        self.assertEqual((code, out.getvalue().strip()), (0, "missing"))

    def test_email_shaped_cell_refused_and_not_echoed(self):
        code, out, err = run("\n".join([HEADER, "I01,2026-12-01,yes,,,,,ana@example.com"]) + "\n")
        self.assertEqual(code, 2)
        self.assertEqual(out, "")
        self.assertIn("column trusted_testnet_trial", err)
        self.assertNotIn("ana@", err)

    def test_email_in_count_column_refused(self):
        code, _, err = run("\n".join([HEADER, "I01,2026-12-01,ana@example.com,,,,,"]) + "\n")
        self.assertEqual(code, 2)
        self.assertNotIn("ana@", err)

    def test_amount_and_extra_column_refused(self):
        self.assertEqual(run("\n".join([HEADER, "I01,2026-12-01,yes,,,,,$5"]) + "\n")[0], 2)
        self.assertEqual(run(HEADER + ",name\nI01,2026-12-01,yes,,,,,,Ana\n")[0], 2)

    def test_bad_arguments(self):
        self.assertEqual(run(HEADER + "\n", "--invited", "-1")[0], 2)


class KitTest(unittest.TestCase):
    def test_sheet_template_is_the_tally_header_only(self):
        with open(SHEET, encoding="utf-8") as f:
            text = f.read()
        self.assertEqual(text.strip(), HEADER)
        self.assertEqual(it.tally(it.read_rows(io.StringIO(text)))["qualified"], 0)

    def test_recruiting_page_is_a_draft_with_safe_invitations(self):
        with open(RECRUITING, encoding="utf-8") as f:
            text = f.read()
        self.assertIn("needs legal review", text.lower())
        for heading in ("## 3. Invitation (English)", "## 4. Convite (português)"):
            self.assertIn(heading, text)
            section = text.split(heading)[1].split("\n## ")[0]
            quoted = " ".join(l for l in section.splitlines() if l.startswith(">")).lower()
            self.assertTrue(quoted, heading)
            self.assertIsNone(re.search(r"[$€£%]|r\$|\b(return|profit|price|preço|retorno|lucro|rendimento)\b", quoted), heading)
            self.assertRegex(quoted, r"rather not|preferir não")
            self.assertRegex(quoted, r"months|meses")


if __name__ == "__main__":
    unittest.main()
