#!/usr/bin/env python3
"""Interview progress (#962, epic E5): counts only, toward the ~15 qualified interviews.

Reads data/product/interviews/interviews.csv (gitignored), the sheet interview_tally.py reads, and prints:

    invited     given with --invited N (the sheet has no row for a person who was only invited)
    scheduled   rows dated after today (the call is still to come)
    held        rows dated today or earlier
    qualified   held rows with qualified = yes, "N of 15 qualified" (a sample under 15 is noted)

    python3 scripts/product/interview_progress.py --invited 22
    python3 scripts/product/interview_progress.py path/to/interviews.csv --today 2026-12-10

A row is added when the call is booked, with the screener's answer in `qualified` and the call's date.
No file → prints "missing", exit 0. A sheet interview_tally.py would refuse (an e-mail-shaped or
amount-shaped cell, an unknown code, a missing or extra column) is refused here too: exit 2, naming the
row and the column, never the cell. Standard library only; no name, contact or amount is ever printed.
"""
import argparse
import csv
import datetime
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import interview_tally as it  # noqa: E402


def progress(rows, today, invited=None):
    """The counts for rows already validated by interview_tally.read_rows. today is an ISO date string."""
    held = [r for r in rows if r["date"] <= today]
    qualified = sum(1 for r in held if r["qualified"] == "yes")
    return {"invited": invited, "scheduled": len(rows) - len(held), "held": len(held),
            "qualified": qualified, "target": it.TARGET, "small_sample": qualified < it.TARGET}


def render(p):
    invited = "not recorded" if p["invited"] is None else p["invited"]
    out = [f"Invited: {invited}", f"Scheduled (still to come): {p['scheduled']}", f"Held: {p['held']}",
           f"{p['qualified']} of {p['target']} qualified"]
    if p["small_sample"]:
        out.append(f"Small sample: fewer than {p['target']} qualified — read the counts, not the shares.")
    return "\n".join(out) + "\n"


def main(argv=None):
    ap = argparse.ArgumentParser(description="Counts-only progress toward the qualified interviews.")
    ap.add_argument("sheet", nargs="?", default=it.DEFAULT_CSV, help="interviews.csv (default: data/product/interviews/)")
    ap.add_argument("--invited", type=int, default=None, help="how many people were invited (a count, kept by hand)")
    ap.add_argument("--today", default=None, help="YYYY-MM-DD, default today (UTC)")
    args = ap.parse_args(argv)
    today = args.today or datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d")
    if not it.DATE.fullmatch(today) or (args.invited is not None and args.invited < 0):
        print("interview_progress: --today must be YYYY-MM-DD and --invited a count", file=sys.stderr)
        return 2
    if not os.path.exists(args.sheet):
        print("missing")
        return 0
    try:
        with open(args.sheet, encoding="utf-8-sig", newline="") as f:
            rows = it.read_rows(f)
    except (it.TallyError, OSError, csv.Error) as e:
        print(f"interview_progress: {e}", file=sys.stderr)
        return 2
    sys.stdout.write(render(progress(rows, today, args.invited)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
