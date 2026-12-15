#!/usr/bin/env python3
"""The Dev agent's RESULT, read from its answer (#1088).

The skill asks for a last line `RESULT: done` or `RESULT: needs_human`, but
runs print variants: `RESULT: DONE`, `RESULT: success — …`, `RESULT: done — …`,
or a `RESULT` line with `status: done` under it. Read strictly, each finished
run was parked as "needs a person" with its commits on a branch and no PR.

Prints `done`, `needs_human`, or nothing (no RESULT at all, or a word this
does not know: the run is treated as not finished, as before).

Usage: agent_result.py <agent.md>
"""
import re
import sys

DONE = {"done", "success", "succeeded", "complete", "completed", "ok"}
HUMAN = {"needs_human", "needs-human", "needs_person", "needs-person", "blocked", "needs"}

_WORD = re.compile(r"[a-z_\-]+")


def _word(text):
    m = _WORD.match(text.strip().strip("*`").strip().lower())
    return m.group(0) if m else ""


def classify(word):
    word = word.lower()
    if word in DONE:
        return "done"
    if word in HUMAN:
        return "needs_human"
    return ""


def parse(text):
    """The first RESULT in text: 'done', 'needs_human' or ''."""
    lines = text.splitlines()
    for i, raw in enumerate(lines):
        line = raw.strip().strip("*`").strip()
        if not line.upper().startswith("RESULT"):
            continue
        rest = line[len("RESULT"):]
        if rest.startswith(":"):
            got = classify(_word(rest[1:]))
            if got or _word(rest[1:]):
                return got
            continue
        if rest.strip():
            continue  # "RESULTS of the tests…": not the marker
        # A bare RESULT line: the block's `status:` line follows.
        for nxt in lines[i + 1:i + 4]:
            n = nxt.strip().strip("*`").strip()
            if n.lower().startswith("status:"):
                return classify(_word(n.split(":", 1)[1]))
        return ""
    return ""


def main(argv):
    if len(argv) != 2:
        print(__doc__.strip().splitlines()[-1], file=sys.stderr)
        return 2
    with open(argv[1], encoding="utf-8", errors="replace") as f:
        print(parse(f.read()))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
