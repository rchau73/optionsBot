"""Tests of the price-sensitivity block (#976). Every figure is a made-up round unit, built inside the test;
the assertions check the output's shape, never a price.
python3 -m unittest discover -s scripts/product -p 'test_*.py'"""
import csv
import io
import json
import os
import re
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import interview_tally as it  # noqa: E402
import price_block as pb  # noqa: E402
import survey_tally as st  # noqa: E402

REPO = os.path.dirname(os.path.dirname(HERE))
HOLDER = {"S1": "both", "S2": "2018–2021", "S3": "kept them", "S4": "dual investment", "S5": "never",
          "S6": "no", "S7": "no", "S8": "yes"}


def figures(i):
    """A coherent, made-up answer: round steps that differ a little by person."""
    base = 10 * (1 + i % 5)
    return [str(base), str(base * 2), str(base * 3), str(base * 4)]


def survey_rows(n, price_of=figures):
    rows = []
    for i in range(n):
        r = {item: "" for item in st.ITEMS}
        r.update(HOLDER, ID=f"P{i + 1:02d}", Q1="dual investment", Q6="no", F1="no")
        r.update(dict(zip(st.PRICE_ITEMS, price_of(i))))
        rows.append(r)
    return rows


def to_csv(rows, columns=None):
    buf = io.StringIO()
    w = csv.DictWriter(buf, fieldnames=columns or st.ITEMS, extrasaction="ignore")
    w.writeheader()
    w.writerows(rows)
    return buf.getvalue()


def run_survey(rows, *extra):
    with tempfile.TemporaryDirectory() as d:
        path = os.path.join(d, "export.csv")
        with open(path, "w", encoding="utf-8") as f:
            f.write(to_csv(rows))
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = st.main([path, *extra])
        return code, out.getvalue(), err.getvalue()


class PriceBlockTest(unittest.TestCase):
    def test_fifteen_print_four_ranges_and_n(self):
        t = pb.tally([figures(i) for i in range(15)])
        self.assertEqual((t["status"], t["n"]), ("ok", 15))
        self.assertEqual(set(t["points"]), {"pmc", "opp", "ipp", "pme"})
        for p in t["points"].values():
            if p is not None:
                self.assertLessEqual(p["low"], p["high"])
        text = "\n".join(pb.render(t))
        self.assertIn("n = 15", text)
        for _, name in pb.POINTS:
            self.assertIn(name, text)

    def test_fourteen_print_no_range(self):
        t = pb.tally([figures(i) for i in range(14)])
        self.assertEqual((t["status"], t["points"]), (pb.NOT_ENOUGH, None))
        text = "\n".join(pb.render(t))
        self.assertIn("not enough answers", text)
        self.assertNotIn("| Optimal", text)
        self.assertNotRegex(text, r" to \d")

    def test_unusable_answers_are_counted_apart(self):
        rows = [figures(i) for i in range(15)]
        rows += [["cannot say", "20", "30", "40"], ["40", "30", "20", "10"], ["10", "x", "30", "40"], ["", "", "", ""]]
        t = pb.tally(rows)
        self.assertEqual((t["n"], t["asked"], t["unusable"]), (15, 18, 3))  # a blank row was never asked

    def test_a_cannot_say_answer_does_not_count_toward_the_minimum(self):
        rows = [figures(i) for i in range(14)] + [["cannot say"] * 4]
        self.assertEqual(pb.tally(rows)["status"], pb.NOT_ENOUGH)

    def test_parse_figure(self):
        self.assertEqual(pb.parse_figure(" 20 "), 20.0)
        self.assertEqual(pb.parse_figure("Cannot say"), pb.CANNOT_SAY)
        self.assertIsNone(pb.parse_figure(""))
        for bad in ("$20", "20 usd", "-5", "1e3", "twenty"):
            self.assertEqual(pb.parse_figure(bad), "invalid", bad)


class SurveyTest(unittest.TestCase):
    def test_survey_prints_ranges(self):
        code, out, _ = run_survey(survey_rows(15))
        self.assertEqual(code, 0)
        self.assertIn("## Price sensitivity", out)
        self.assertIn("n = 15", out)
        self.assertIn("Optimal price point", out)

    def test_out_outside_the_private_dir_is_refused(self):
        with tempfile.TemporaryDirectory() as d:
            code, _, err = run_survey(survey_rows(15), "-out", os.path.join(d, "tally.md"))
            self.assertEqual(code, 2)
            self.assertIn("refused", err)

    def test_survey_with_14_says_not_enough(self):
        code, out, _ = run_survey(survey_rows(14))
        self.assertEqual(code, 0)
        self.assertIn("not enough answers", out)
        self.assertNotIn("| Optimal", out)

    def test_traders_do_not_count_as_cycle_holders(self):
        rows = survey_rows(15)
        for r in rows[:3]:
            r["S5"] = "monthly"
        _, out, _ = run_survey(rows)
        self.assertIn("not enough answers", out)  # 12 holders

    def test_json_shape(self):
        _, out, _ = run_survey(survey_rows(15), "-json")
        t = json.loads(out)["price_block"]
        self.assertEqual((t["status"], t["n"]), ("ok", 15))

    def test_export_without_price_columns_still_reads(self):
        cols = [c for c in st.ITEMS if c not in st.PRICE_ITEMS]
        t = st.tally(st.read_rows(io.StringIO(to_csv(survey_rows(3), cols))))
        self.assertEqual(t["price_block"]["n"], 0)


def sheet(n, price_of=figures):
    cols = list(it.COLUMNS) + list(it.OPTIONAL_COLUMNS)
    buf = io.StringIO()
    w = csv.DictWriter(buf, fieldnames=cols)
    w.writeheader()
    for i in range(n):
        r = dict(participant=f"I{i + 1:02d}", date="2026-11-02", qualified="yes", delegation="no",
                 pain_codes="", pain_happened="no", would_pay_bucket="unsure", trusted_testnet_trial="unsure",
                 stopped_paying="yes", packaging="per_account")
        r.update(dict(zip(it.PRICE_COLUMNS, price_of(i))))
        w.writerow(r)
    return buf.getvalue()


class InterviewTest(unittest.TestCase):
    def test_fifteen_and_fourteen(self):
        t = it.tally(it.read_rows(io.StringIO(sheet(15))))
        self.assertEqual((t["price_block"]["status"], t["price_block"]["n"]), ("ok", 15))
        self.assertEqual(t["packaging"]["options"]["per_account"]["count"], 15)
        t = it.tally(it.read_rows(io.StringIO(sheet(14))))
        self.assertEqual(t["price_block"]["status"], pb.NOT_ENOUGH)
        self.assertIn("not enough answers", it.render_markdown(t))

    def test_a_money_looking_figure_is_refused_without_echo(self):
        bad = sheet(2, lambda i: ["10", "20", "30", "40 usd"])
        with self.assertRaises(it.TallyError) as cm:
            it.read_rows(io.StringIO(bad))
        self.assertIn("row 2, column wtp_too_expensive", str(cm.exception))
        self.assertNotIn("usd", str(cm.exception))

    def test_out_is_limited_to_the_private_dir(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "interviews.csv")
            with open(path, "w", encoding="utf-8") as f:
                f.write(sheet(15))
            err = io.StringIO()
            with redirect_stderr(err), redirect_stdout(io.StringIO()):
                self.assertEqual(it.main([path, "-out", os.path.join(d, "out.md")]), 2)
            self.assertIn("refused", err.getvalue())


class PublicFilesHoldNoPriceTest(unittest.TestCase):
    """No currency amount in any file this story changes (the fixtures above use bare made-up units)."""
    MONEY = re.compile(r"[$€£]\s?\d|\bR\$|\d\s?(?:usd|usdc|eur|brl|gbp|reais|dollars?|euros?)\b"
                       r"|\d\s?(?:/|per)\s?(?:month|mo)\b", re.I)
    FILES = ("docs/product/discovery/survey.md", "docs/product/discovery/interview-guide.md",
             "docs/product/discovery/synthesis.md", "docs/product/go-no-go.md", "scripts/product/README.md",
             "scripts/product/price_block.py", "scripts/product/survey_tally.py", "scripts/product/interview_tally.py")

    def test_no_currency_amount(self):
        for rel in self.FILES:
            with open(os.path.join(REPO, rel), encoding="utf-8") as f:
                text = f.read()
            self.assertIsNone(self.MONEY.search(text), rel)


class DocsTest(unittest.TestCase):
    def read(self, rel):
        with open(os.path.join(REPO, rel), encoding="utf-8") as f:
            return f.read()

    def test_survey_block_sits_between_q8_and_part_d(self):
        s = self.read("docs/product/discovery/survey.md")
        ids = re.findall(r"^\| (Q\d+) \|", s, re.M)
        self.assertEqual(ids[7:], ["Q8", "Q9", "Q10", "Q11", "Q12"])
        notice = s.index("research, nothing is for sale and no price is an offer")
        self.assertLess(notice, s.index("| Q9 |"))
        self.assertLess(s.index("| Q12 |"), s.index("## 5. Fake door"))
        for line in re.findall(r"^\| Q(?:9|10|11|12) \|.*$", s, re.M):
            self.assertIn("cannot say", line)

    def test_go_no_go_row_tells_the_truth(self):
        g = self.read("docs/product/go-no-go.md")
        row = next(l for l in g.splitlines() if l.startswith("| **Willingness to pay**"))
        self.assertIn("instrument ready, no data", row.lower())
        self.assertIn("data/product/", row)
        self.assertNotIn("**Assumption**", row)


if __name__ == "__main__":
    unittest.main()
