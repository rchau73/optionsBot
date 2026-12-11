#!/usr/bin/env python3
"""The printable tip sheet of a comprehension round (#1048, epic E11).

Before the tip screens exist, the protocol (docs/product/education/comprehension-test.md,
section 4) gives the participant the glossary text on paper. This prints it for every
glossary key the tasks name, with the setting's tip from tips.json where there is one.
Terms are in alphabetical order, not grouped by task, so the sheet gives no answer away.

    python3 scripts/product/comprehension_tipsheet.py                       # to the terminal
    python3 scripts/product/comprehension_tipsheet.py --out data/product/comprehension/tip-sheet.md

A key the tasks name that the glossary does not have stops it (exit 2), naming the key.
Standard library only.
"""
import argparse
import json
import os
import sys

import comprehension_sheet as sheet
from comprehension_score import GLOSSARY_PATH, TIPS_PATH


def task_keys(tasks):
    return sorted({k for t in tasks.values() for k in t["keys"]})


def heading(key):
    """A setting keeps its exact name (the task reads it out); a term is capitalised, P&L in capitals."""
    if "_" in key:
        return key
    return (key[0].upper() + key[1:]).replace("P&l", "P&L").replace("p&l", "P&L")


def render(keys, glossary, tips):
    """The sheet as markdown: for each key, the glossary's text and the setting's tip."""
    missing = [k for k in keys if not (glossary.get(k, {}).get("short") and glossary.get(k, {}).get("risk_income"))]
    if missing:
        raise sheet.ScoreError(f"no glossary text for {', '.join(repr(k) for k in missing)} (frontend/content/glossary.json)")
    out = ["# Words used on this screen", "", "Read any of these whenever you like.", ""]
    for key in keys:
        entry = glossary[key]
        out += [f"## {heading(key)}", "",entry["short"], "", f"Risk and income: {entry['risk_income']}", ""]
        tip = tips.get(key)
        if tip:
            out += [f"- {tip['meaning']}", f"- Unit: {tip['unit']}.", f"- Risk: {tip['raise_risk']}",
                    f"- Income: {tip['raise_income']}"]
            if tip.get("policy_note"):
                out.append(f"- {tip['policy_note']}")
            out.append("")
    out.append("An educational study with practice money. Not investment advice.")
    return "\n".join(out) + "\n"


def load(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def main(argv=None):
    ap = argparse.ArgumentParser(description="Print the tip sheet of a comprehension round.")
    ap.add_argument("--out", help="write the sheet to this file (default: print it)")
    args = ap.parse_args(argv)
    try:
        text = render(task_keys(sheet.read_tasks()), load(GLOSSARY_PATH), load(TIPS_PATH))
        if args.out:
            os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
            with open(args.out, "w", encoding="utf-8") as f:
                f.write(text)
        else:
            sys.stdout.write(text)
    except (sheet.ScoreError, OSError, json.JSONDecodeError) as e:
        print(f"comprehension_tipsheet: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
