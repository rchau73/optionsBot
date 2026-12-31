"""Price-sensitivity block (#976, epic E5): the Van Westendorp four questions → crossing ranges.

Shared by survey_tally.py (Q9–Q12) and interview_tally.py (wtp_* columns). Pure functions, standard library.

Each person types four monthly figures in the order too cheap < bargain < getting expensive < too expensive,
or answers "cannot say" to any of them. Only answers with all four figures, in that order, are counted (n).
Below MIN_N qualified cycle holders nothing but "not enough answers" is returned: no range, no figure.
Figures are private: callers print the ranges and counts only, and write them only under data/product/.
"""
import re
import unicodedata

MIN_N = 15  # qualified cycle holders with a usable answer (screener.md §5)
STEPS = ("too_cheap", "bargain", "expensive", "too_expensive")
POINTS = (("pmc", "Point of marginal cheapness"), ("opp", "Optimal price point"),
          ("ipp", "Indifference price point"), ("pme", "Point of marginal expensiveness"))
NOT_ENOUGH = "not enough answers"
CANNOT_SAY = "cannot say"
FIGURE = re.compile(r"\d{1,6}(?:\.\d{1,2})?")


def parse_figure(raw):
    """A float, CANNOT_SAY, None when blank, or "invalid" for anything else (never echoed)."""
    text = (raw or "").strip()
    if not text:
        return None
    folded = "".join(c for c in unicodedata.normalize("NFKD", text.lower()) if not unicodedata.combining(c))
    if re.sub(r"[\s_-]+", " ", folded) in ("cannot say", "can not say", "cant say", "can't say",
                                           "nao sei dizer", "nao sei"):  # the last two: PT-BR (#989)
        return CANNOT_SAY
    return float(text) if FIGURE.fullmatch(text) else "invalid"


def usable(raws):
    """The four figures as floats when all are given and ascending, else None."""
    got = [parse_figure(r) for r in raws]
    if not all(isinstance(g, float) for g in got):
        return None
    return tuple(got) if all(a <= b for a, b in zip(got, got[1:])) else None


def _crossing(grid, a, b):
    """The first price interval (low, high) where curve a meets or passes curve b; None when they never do."""
    prev = None
    for g in grid:
        d = a(g) - b(g)
        if d == 0:
            return (g, g)
        if prev is not None and (prev[1] < 0) != (d < 0):
            return (prev[0], g)
        prev = (g, d)
    return None


def tally(answers, min_n=MIN_N):
    """answers: one 4-tuple of raw cells per qualified cycle holder.

    Returns {"n", "asked", "unusable", "status", "points"}; points only when n >= min_n.
    """
    asked = [a for a in answers if any((c or "").strip() for c in a)]
    rows = [u for u in (usable(a) for a in asked) if u]
    n = len(rows)
    out = {"asked": len(asked), "n": n, "unusable": len(asked) - n, "min_n": min_n}
    if n < min_n:
        out.update(status=NOT_ENOUGH, points=None)
        return out
    grid = sorted({v for r in rows for v in r})
    too_cheap = lambda p: sum(1 for r in rows if r[0] >= p)          # noqa: E731 descending
    cheap = lambda p: sum(1 for r in rows if r[1] >= p)              # noqa: E731 descending
    expensive = lambda p: sum(1 for r in rows if r[2] <= p)          # noqa: E731 ascending
    too_expensive = lambda p: sum(1 for r in rows if r[3] <= p)      # noqa: E731 ascending
    not_cheap = lambda p: n - cheap(p)                               # noqa: E731
    not_expensive = lambda p: n - expensive(p)                       # noqa: E731
    pairs = {"pmc": (too_cheap, not_cheap), "opp": (too_cheap, too_expensive),
             "ipp": (cheap, expensive), "pme": (too_expensive, not_expensive)}
    points = {}
    for key, (a, b) in pairs.items():
        c = _crossing(grid, a, b)
        points[key] = None if c is None else {"low": c[0], "high": c[1]}
    out.update(status="ok", points=points)
    return out


def render(t, unit="units per month"):
    """Markdown lines: the n and the four ranges, or "not enough answers" and nothing else."""
    out = ["", f"n = {t['n']} qualified cycle holders with a usable answer "
           f"({t['unusable']} of {t['asked']} unusable: a figure missing, 'cannot say', or out of order)."]
    if t["status"] != "ok":
        out += ["", f"{NOT_ENOUGH}: at least {t['min_n']} are needed before any range is shown."]
        return out
    out += ["", f"| Crossing point | Range ({unit}) |", "|---|---|"]
    for key, name in POINTS:
        p = t["points"][key]
        out.append(f"| {name} | " + ("no crossing in the answers" if p is None else
                                     f"{p['low']:g} to {p['high']:g}") + " |")
    return out
