"""The comprehension round's score sheet (#1048, epic E11): one row per participant and task.

docs/product/education/comprehension-sheet.csv is the template:

    participant  P01, P02… (a code, never a name)
    segment      holder (does T1-T4) | manager (does every task)
    task         T1…, a task of comprehension-test.md
    score        0 | 1 | 2 (section 3 of the protocol)
    seconds      whole seconds to the answer
    how          tip | hint | none (section 4)
    round        round id, e.g. 2026-R1

The tasks, who does them and their glossary keys are read from the protocol itself.
This module turns a sheet into the rows comprehension_score.py scores per tip, and
applies the protocol's pass bar (section 5). Standard library only.
"""
import os
import re
import statistics

REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
PROTOCOL_PATH = os.path.join(REPO, "docs", "product", "education", "comprehension-test.md")

SHEET_COLUMNS = ("participant", "segment", "task", "score", "seconds", "how", "round")
SEGMENTS = ("holder", "manager")
HOW = ("tip", "hint", "none")
ANSWER_OF = {2: "correct", 1: "partly", 0: "wrong"}
CODE = re.compile(r"^P\d{2,}$")  # same participant-code rule as the survey tally (P01…)

# comprehension-test.md §5 (the share of tasks scored 2 is comprehension_score.PASS_BAR_PCT).
ROUND_PEOPLE = 5
PEOPLE_BAR = (4, 5)  # at least 4 of 5 participants pass
TIMED_TASKS = ("T1", "T2", "T3", "T4")
MEDIAN_LIMIT_SECONDS = 5 * 60


class ScoreError(ValueError):
    """The table cannot be scored as given."""


def read_tasks(path=PROTOCOL_PATH):
    """{task id: {"managers_only": bool, "keys": [glossary key]}} from the protocol's task sections."""
    with open(path, encoding="utf-8") as f:
        text = f.read()
    tasks = {}
    for block in re.split(r"^### (?=T\d)", text, flags=re.M)[1:]:
        title = block.split("\n", 1)[0]
        task = title.split()[0]
        keys = re.search(r"^- \*\*Glossary keys:\*\* (.+)$", block, flags=re.M)
        if not keys:
            raise ScoreError(f"{path}: task {task} names no glossary keys")
        tasks[task] = {"managers_only": "(manager)" in title, "keys": re.findall(r"`([^`]+)`", keys.group(1))}
    if not tasks:
        raise ScoreError(f"{path}: no task section (### T1 …)")
    return tasks


def tasks_of(segment, tasks):
    return [t for t, d in tasks.items() if segment == "manager" or not d["managers_only"]]


def _whole(n, row, col):
    if not row[col].isdigit():
        raise ScoreError(f"row {n}: {col} must be a whole number, not {row[col]!r}")
    return int(row[col])


def validate_sheet(rows, tasks):
    """Checks every row, and that each participant has every task of their segment once."""
    clean, seen, segments = [], set(), {}
    for n, r in enumerate(rows, 1):
        r = {c: r.get(c, "").strip() for c in SHEET_COLUMNS}
        for col in SHEET_COLUMNS:
            if not r[col]:
                raise ScoreError(f"row {n}: column {col!r} is empty")
        if not CODE.match(r["participant"]):
            # The cell is not echoed: it may be a name.
            raise ScoreError(f"row {n}: participant must be a code like P01")
        segment, task, how = r["segment"].lower(), r["task"].upper(), r["how"].lower()
        if segment not in SEGMENTS:
            raise ScoreError(f"row {n}: segment must be one of {', '.join(SEGMENTS)}")
        if task not in tasks_of(segment, tasks):
            raise ScoreError(f"row {n}: task {task!r} is not a task of segment {segment} "
                             f"({', '.join(tasks_of(segment, tasks))})")
        score = _whole(n, r, "score")
        if score not in ANSWER_OF:
            raise ScoreError(f"row {n}: score must be 0, 1 or 2, not {score}")
        if how not in HOW:
            raise ScoreError(f"row {n}: how must be one of {', '.join(HOW)}")
        if how == "none" and score != 0:
            raise ScoreError(f"row {n}: a task not answered (how none) scores 0, not {score}")
        who = (r["round"], r["participant"])
        if segments.setdefault(who, segment) != segment:
            raise ScoreError(f"row {n}: {r['participant']} is in two segments in round {r['round']}")
        if (who, task) in seen:
            raise ScoreError(f"row {n}: {r['participant']} has {task} twice in round {r['round']}")
        seen.add((who, task))
        clean.append({"participant": r["participant"], "segment": segment, "task": task, "score": score,
                      "seconds": _whole(n, r, "seconds"), "how": how, "round": r["round"]})
    if not clean:
        raise ScoreError("the sheet has no rows")
    for (rnd, person), segment in sorted(segments.items()):
        missing = [t for t in tasks_of(segment, tasks) if ((rnd, person), t) not in seen]
        if missing:
            raise ScoreError(f"{person} has no row for {', '.join(missing)} in round {rnd}: "
                             "a task not answered scores 0, how none")
    return clean


def tip_rows(rows, tasks):
    """One row per participant and glossary key: a key asked by two tasks keeps the worse score."""
    worst = {}
    for r in rows:
        for key in tasks[r["task"]]["keys"]:
            ident = (r["round"], r["participant"], key)
            worst[ident] = min(r["score"], worst.get(ident, r["score"]))
    return [{"participant": p, "key": k, "answer": ANSWER_OF[s], "seconds": None, "round": rnd}
            for (rnd, p, k), s in sorted(worst.items())]


def _pct(part, whole):
    return round(100.0 * part / whole, 1) if whole else None


def pass_bar(rows, bar_pct):
    """The protocol's result for one round's rows: per participant, per task, the times and the verdict."""
    people = {}
    for p in sorted({r["participant"] for r in rows}):
        mine = [r for r in rows if r["participant"] == p]
        right = sum(1 for r in mine if r["score"] == 2)
        people[p] = {"segment": mine[0]["segment"], "tasks": len(mine), "scored_2": right,
                     "share_scored_2_pct": _pct(right, len(mine)),
                     "passes": 100 * right >= bar_pct * len(mine),
                     "timed_seconds": sum(r["seconds"] for r in mine if r["task"] in TIMED_TASKS)}
    n = len(people)
    passing = sum(1 for p in people.values() if p["passes"])
    median = statistics.median(p["timed_seconds"] for p in people.values())
    need, of = PEOPLE_BAR
    people_ok = passing * of >= n * need
    time_ok = median <= MEDIAN_LIMIT_SECONDS
    if n < ROUND_PEOPLE:
        result = "not enough people"
    else:
        result = "pass" if people_ok and time_ok else "fail"
    per_task = {}
    for task in sorted({r["task"] for r in rows}):
        got = [r["score"] for r in rows if r["task"] == task]
        per_task[task] = {"participants": len(got), "share_scored_2_pct": _pct(got.count(2), len(got))}
    return {
        "result": result,
        "participants": n,
        "segments": {s: sum(1 for p in people.values() if p["segment"] == s) for s in SEGMENTS},
        "participants_passing": passing,
        "participants_bar_met": people_ok,
        "median_timed_seconds": median,
        "median_limit_seconds": MEDIAN_LIMIT_SECONDS,
        "time_bar_met": time_ok,
        "self_service_pct": _pct(sum(1 for r in rows if r["how"] == "tip"), len(rows)),
        "per_task": per_task,
        "per_participant": people,
    }


def _clock(seconds):
    return f"{int(seconds // 60)}:{int(seconds % 60):02d}"


def render_pass_bar(bar, bar_pct):
    """Markdown: the aggregate that may be posted, then the per-participant table that stays private."""
    need, of = PEOPLE_BAR
    met = {True: "met", False: "not met"}
    segments = ", ".join(f"{s} {c}" for s, c in bar["segments"].items())
    out = ["## Pass bar (post this part on the E11 epic)", "",
           f"**Result: {bar['result']}**" + (f" (a round is {ROUND_PEOPLE} people)" if bar["participants"] < ROUND_PEOPLE else ""), "",
           f"- Participants: {bar['participants']} ({segments})",
           f"- At least {bar_pct} % of tasks scored 2: {bar['participants_passing']} of {bar['participants']} participants "
           f"(bar: {need} of {of}), {met[bar['participants_bar_met']]}",
           f"- Median time for T1-T4: {_clock(bar['median_timed_seconds'])} "
           f"(bar: {_clock(bar['median_limit_seconds'])} or less), {met[bar['time_bar_met']]}",
           f"- Self-service understanding (answered with the tips alone): {bar['self_service_pct']:g} %", "",
           "| Task | Asked | Scored 2 |", "|---|---|---|"]
    out += [f"| {t} | {d['participants']} | {d['share_scored_2_pct']:g} % |" for t, d in bar["per_task"].items()]
    out += ["", "## Per participant (stays private)", "",
            "| Participant | Segment | Scored 2 | T1-T4 | Passes |", "|---|---|---|---|---|"]
    out += [f"| {code} | {p['segment']} | {p['scored_2']} of {p['tasks']} | {_clock(p['timed_seconds'])} | "
            f"{'yes' if p['passes'] else 'no'} |" for code, p in bar["per_participant"].items()]
    return "\n".join(out) + "\n"
