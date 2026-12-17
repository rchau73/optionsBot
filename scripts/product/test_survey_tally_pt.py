"""Tests of the PT-BR survey kit and its tally (#989). Every answer here is synthetic, made inside the test.
python3 -m unittest discover -s scripts/product -p 'test_*.py'"""
import json
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import price_block  # noqa: E402
import survey_tally as st  # noqa: E402
from test_survey_tally import SECRET_MAIL, SECRET_TEXT, row, tally_csv, to_csv  # noqa: E402

DOCS = os.path.join(os.path.dirname(os.path.dirname(HERE)), "docs", "product", "discovery")
TABLE_ROW = re.compile(r"^\|\s*([SQ]\d+)\s*\|.*\|\s*([^|]*?)\s*\|\s*$")
F1_LINE = re.compile(r"^- \*\*F1\.\*\*.* — (.*)$")


def options_in(cell):
    """The options of a table cell: split on ' · ', without the '(skip to …)' notes."""
    return [re.sub(r"\s*\([^)]*\)$", "", o.strip(" *_")).strip() for o in cell.split(" · ")]


def doc_options(*names):
    """{item ID: [options]} read from the option columns (and the F1 line) of the given discovery files."""
    out = {}
    for name in names:
        with open(os.path.join(DOCS, name), encoding="utf-8") as f:
            for line in f:
                m = TABLE_ROW.match(line.rstrip("\n"))
                if m:
                    out[m.group(1)] = options_in(m.group(2))
                m = F1_LINE.match(line.rstrip("\n"))
                if m:
                    out["F1"] = options_in(m.group(1))
    return out


def translate(rows, lang):
    """The rows with every choice answer written in `lang` ('en' or 'pt'), by option position."""
    table = st.OPTIONS if lang == "en" else st.OPTIONS_PT
    out = []
    for r in rows:
        r = dict(r)
        for item, opts in st.OPTIONS.items():
            if r.get(item):
                parts = [p.strip() for p in r[item].split(";")]
                r[item] = "; ".join(table[item][opts.index(p)] for p in parts)
        if lang == "pt" and r.get("Q9") == "cannot say":
            r["Q9"] = "não sei dizer"
        out.append(r)
    return out


def every_option_export():
    """Synthetic rows that between them use every option of every choice item, plus free text and e-mails."""
    base = {"S1": "both", "S2": "2018-2021", "S3": "kept them", "S4": "dual investment", "S5": "never",
            "S6": "no", "S7": "no", "S8": "yes", "Q1": "dual investment", "Q2": "in the last month",
            "Q3": "yes, stopped", "Q5": "my own spreadsheet", "Q6": "no", "Q7": "no", "Q8": "nothing",
            "N1": "8", "F1": "no", "Q9": "5", "Q10": "10", "Q11": "20", "Q12": "40"}
    rows = []
    for item, opts in st.OPTIONS.items():
        for opt in opts:
            rows.append(row(base, **{item: opt}))
    rows.append(row(base, S4="exchange \"earn\" / savings; staking", Q8="signals; a tool subscription",
                    Q4=SECRET_TEXT, F2=SECRET_TEXT, F1="yes, add me", F1_email=SECRET_MAIL, Q9="cannot say"))
    rows.append(row(base, F1="yes, add me"))
    for i, r in enumerate(rows, 1):
        r["ID"] = f"P{i:03d}"
    return rows


class DocsTest(unittest.TestCase):
    def test_every_english_item_and_option_has_a_pt_br_counterpart_the_script_knows(self):
        en = doc_options("screener.md", "survey.md")
        pt = doc_options("screener.pt-br.md", "survey.pt-br.md")
        for item, opts in st.OPTIONS.items():
            self.assertIn(item, en, f"{item}: not in the English documents")
            self.assertIn(item, pt, f"{item}: no PT-BR counterpart in the PT-BR documents")
            self.assertEqual(len(en[item]), len(pt[item]), f"{item}: option count differs between EN and PT-BR")
            for i, opt in enumerate(opts):
                self.assertLess(i, len(st.OPTIONS_PT[item]), f"{item} {opt!r}: no PT-BR option in the script")
                self.assertEqual(st.norm(en[item][i]), st.norm(opt), f"{item} {opt!r}: English document differs")
                self.assertEqual(st.norm(pt[item][i]), st.norm(st.OPTIONS_PT[item][i]),
                                 f"{item} {opt!r}: the PT-BR document option {pt[item][i]!r} is not the script's")
                self.assertEqual(st.match_option(item, pt[item][i]), opt,
                                 f"{item} {opt!r}: the script does not recognise {pt[item][i]!r}")

    def test_same_ids_in_the_same_order(self):
        for en_name, pt_name in (("survey.md", "survey.pt-br.md"), ("screener.md", "screener.pt-br.md")):
            self.assertEqual(list(doc_options(en_name)), list(doc_options(pt_name)), pt_name)
        # the price block: both ask for a figure or "cannot say"
        en, pt = doc_options("survey.md"), doc_options("survey.pt-br.md")
        for q in ("Q4", "Q9", "Q10", "Q11", "Q12"):
            self.assertEqual(len(en[q]), len(pt[q]), q)
        self.assertEqual(price_block.parse_figure(pt["Q9"][1]), price_block.CANNOT_SAY)

    def test_a_missing_translation_fails_naming_item_and_option(self):
        saved = st.OPTIONS_PT["Q7"]
        st.OPTIONS_PT["Q7"] = saved[:2]  # the third option has no PT-BR counterpart
        try:
            with self.assertRaises(AssertionError) as ctx:
                self.test_every_english_item_and_option_has_a_pt_br_counterpart_the_script_knows()
            self.assertIn("Q7", str(ctx.exception))
        finally:
            st.OPTIONS_PT["Q7"] = saved

    def test_pt_br_files_are_marked_draft_and_need_legal_review(self):
        for name, ids in (("consent.pt-br.md", ("L13",)), ("survey.pt-br.md", ("L9", "L13")),
                          ("screener.pt-br.md", ("L13",))):
            with open(os.path.join(DOCS, name), encoding="utf-8") as f:
                head = f.read()[:900].lower()
            self.assertIn("rascunho", head, name)
            self.assertIn("não usar fora do time", head.replace("não devem ser usados fora do time", "não usar fora do time"), name)
            for i in ids:
                self.assertIn(i.lower(), head, f"{name}: {i}")

    def test_pt_br_files_hold_no_email_or_amount(self):
        email = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}")
        money = re.compile(r"(?i)(r\$|[$€£])\s?\d|\d\s?(usd|usdc|usdt|brl|eur|btc|eth)\b")
        for name in ("consent.pt-br.md", "screener.pt-br.md", "survey.pt-br.md"):
            with open(os.path.join(DOCS, name), encoding="utf-8") as f:
                doc = f.read()
            self.assertIsNone(email.search(doc), name)
            self.assertIsNone(money.search(doc), name)


class TallyTest(unittest.TestCase):
    def test_a_portuguese_export_tallies_like_an_english_one(self):
        rows = every_option_export()
        en = tally_csv(to_csv(translate(rows, "en")))
        pt = tally_csv(to_csv(translate(rows, "pt")))
        self.assertEqual(en, pt)
        self.assertGreater(en["qualified"], 10)
        self.assertEqual(pt["questions"]["Q6"]["options"].get(st.UNRECOGNISED), None)

    def test_every_pt_br_choice_answer_is_recognised(self):
        pt = translate(every_option_export(), "pt")
        seen = total = 0
        for r in pt:
            for item in st.OPTIONS:
                for opt in st.answers_of(item, r.get(item, "")):
                    total += 1
                    seen += opt != st.UNRECOGNISED
        self.assertGreater(total, 0)
        self.assertEqual(seen, total)  # 100 %

    def test_a_mixed_export_counts_every_row_under_the_same_options(self):
        rows = every_option_export()
        mixed = [r for i, r in enumerate(translate(rows, "pt")) if i % 2] + \
                [r for i, r in enumerate(translate(rows, "en")) if not i % 2]
        mixed.sort(key=lambda r: r["ID"])
        self.assertEqual(tally_csv(to_csv(mixed)), tally_csv(to_csv(translate(rows, "en"))))

    def test_accents_and_case_do_not_matter(self):
        self.assertEqual(st.match_option("S3", "NAO TINHA NA EPOCA"), "did not hold then")
        self.assertEqual(st.match_option("F1", "Sim, me inclua (deixe um e-mail)"), "yes, add me")
        self.assertEqual(st.match_option("Q1", "Nunca tentei (pule para a Q6)"), "never tried")
        self.assertEqual(st.match_option("S2", "2018–2021"), "2018-2021")
        self.assertEqual(st.match_option("Q2", "Há 1–6 meses"), "1-6 months ago")
        self.assertEqual(st.match_option("S1", "Nenhum"), "neither")

    def test_pt_br_rows_keep_free_text_and_emails_private(self):
        pt = translate(every_option_export(), "pt")
        t = tally_csv(to_csv(pt))
        for text in (st.render_markdown(t), json.dumps(t, ensure_ascii=False)):
            self.assertNotIn(SECRET_TEXT, text)
            self.assertNotIn(SECRET_MAIL, text)
        self.assertEqual(t["free_text_answers"], {"Q4": 1, "F2": 1})

    def test_the_pt_br_cannot_say_counts_like_the_english_one(self):
        self.assertEqual(price_block.parse_figure("Não sei dizer"), price_block.CANNOT_SAY)
        self.assertEqual(price_block.parse_figure("12"), 12.0)

    def test_pt_options_are_unique_per_item(self):
        for item, opts in st.OPTIONS_PT.items():
            self.assertEqual(len(opts), len(st.OPTIONS[item]), item)
            self.assertEqual(len({st.norm(o) for o in opts}), len(opts), item)


if __name__ == "__main__":
    unittest.main()
