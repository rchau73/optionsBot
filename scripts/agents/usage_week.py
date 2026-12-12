#!/usr/bin/env python3
"""usage_week.py — the pure parts of the weekly usage job (#340, #341, #252):
usage.sh runs `cmd/usage -alert` for every environment with an events file,
this reads what it wrote and builds the E13 epic comment and the drop issue.

    usage_week.py week [<YYYY-MM-DD>]       → the last complete ISO week before that day (today, UTC)
    usage_week.py events <report.json>      → the report's events_in_week (0 when unreadable)
    usage_week.py comment <week> <envs dir> <state dir> [envs]
                                            → the epic comment (Markdown) on stdout
    usage_week.py issue <week> <envs dir> <state dir> <issues.json> <out dir> [envs]
                                            → <out dir>/drop.title and .body when a drop is
                                              new this week; a log line on stdout
    usage_week.py pain-notice <week> <envs dir> <state dir> [envs]
                                            → the repeated pains' local notification (#1031), "" when none
    usage_week.py pain-issues <week> <envs dir> <state dir> <issues.json> <out dir> [envs]
                                            → <out dir>/pain-<k>.title and .body per survey and code not
                                              filed in 90 days; log lines on stdout
    usage_week.py assistant-answers <envs dir> <env> <week>
                                            → the answers in that env's assistant review summary (#438)
    usage_week.py assistant-comment <week> <envs dir> [envs]
                                            → the E10 epic comment of the assistant quality review

<envs dir> holds one clone per environment; each report is
<env>/data/monitor/reports/<week>.json (cmd/usage). <state dir> holds
<env>.drops.json, the JSON of cmd/usage's DROPS line. An environment with no
report, or none with events in the week, is left out. issues.json: gh issue
list --state all --json number,title,state,closedAt.

Counts and percentages only, read from named fields: nothing else of the
report is copied, so a user, session or amount field can never reach GitHub.
An environment whose .env says DERIBIT_ENV=live gets percentages only (the
rule of evidence_week.py). One drop issue per week, every falling metric of
every environment inside; an open issue, or one closed in the last
DEDUP_DAYS days, whose title ends with the week is a duplicate.

Standard library only: launchd runs it with the system python3.
"""
import datetime as dt
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from evidence_week import is_live  # noqa: E402  DERIBIT_ENV=live in the clone's .env
from metrics import previous_week  # noqa: E402  the same "last complete week"

HEADER = "🤖 **Usage report**"
TITLE_PREFIX = "[E13] Engagement drop:"
DEDUP_DAYS = 14

METRIC_NAMES = {
    "active_users": "weekly active users",
    "help_used": "help used (tips opened + videos played)",
    "first_answers": "first sessions that saw the four answers",
    "manual_close": "manual-close dialogs confirmed",
    "rebalance": "rebalances confirmed after a preview",
    "lapsed_share": "people who stopped coming back",
    "activation": "new people activated in their first day",
}

# internal/usage/flatten.go (#607): a cohort's curve is judged on its last
# FLAT_WEEKS ended weeks, each against the one before. Only these statuses are
# copied, so no other text of the report can reach the comment.
FLAT_WEEKS = 3
CURVE_STATUSES = ("flattening", "falling", "rising", "too few to judge")


def load_json(path):
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return None


def num(v):
    """An int or float from the report, else None (never a string: an id is never a figure)."""
    return v if isinstance(v, (int, float)) and not isinstance(v, bool) else None


def events_in_week(report):
    return num((report or {}).get("events_in_week")) or 0


def pct(v):
    return "—" if v is None else f"{v:.0f} %"


def signed_pct(v):
    return "—" if v is None else f"{v:+.0f} %"


def share(n, of):
    return None if not of else 100 * n / of


def figures(report, drops):
    """The comment's figures from named fields only: (counts, shares)."""
    active = num(((report.get("active") or {}).get("week") or {}).get("users")) or 0
    prev = None
    weeks = (drops or {}).get("weeks") or []
    if len(weeks) >= 2 and not weeks[-2].get("missing"):
        prev = num(weeks[-2].get("active_users"))
    wow = share(active - prev, prev) if prev else None

    # Week-1 retention of the latest cohort that has a +1 week.
    ret_users = ret_pct = cohort = cohort_users = None
    for c in reversed(report.get("cohorts") or []):
        r1 = next((r for r in c.get("retained") or [] if r.get("offset") == 1), None)
        if r1 is not None:
            cohort, cohort_users = str(c.get("week", ""))[:10], num(c.get("users"))
            ret_users, ret_pct = num(r1.get("users")), num(r1.get("pct"))
            break

    # The curve of the latest cohort with enough ended weeks to judge (#607).
    curve = curve_cohort = None
    for c in reversed(report.get("cohorts") or []):
        if len(c.get("retained") or []) >= FLAT_WEEKS + 1:
            curve = c.get("status") if c.get("status") in CURVE_STATUSES else None
            curve_cohort = str(c.get("week", ""))[:10]
            break

    # Activation of the report's own week (#620): its last entry.
    act_weeks = (report.get("activation") or {}).get("weeks") or []
    act = act_weeks[-1] if act_weeks and isinstance(act_weeks[-1], dict) else None

    fa = report.get("first_answers") or {}
    helped = report.get("help") or {}
    help_opened = sum(num(v) or 0 for k in ("tips", "videos_played") for v in (helped.get(k) or {}).values())
    return {
        "active": active, "prev": prev, "wow": wow,
        "cohort": cohort, "cohort_users": cohort_users, "ret_users": ret_users, "ret_pct": ret_pct,
        "curve": curve, "curve_cohort": curve_cohort,
        "fa_n": num(fa.get("with_answers")) or 0, "fa_of": num(fa.get("first_sessions")) or 0, "fa_pct": num(fa.get("pct")),
        "act": act,
        "help_opened": help_opened, "help_answers": num(helped.get("answers")) or 0, "helped_pct": num(helped.get("helped_pct")),
    }


def activation_cell(act, live):
    """The week's activation (#620): 'n of m (share, median min)'; live: the share only.
    Too few new people or no event is said in words, never a share or a zero."""
    if act is None:
        return "—"
    if act.get("no_events"):
        return "— (no events)"
    n, of = num(act.get("activated")) or 0, num(act.get("users")) or 0
    if act.get("note"):
        return "too few to judge" if live else f"{n} of {of} (too few to judge)"
    share_text = pct(num(act.get("pct")))
    if live:
        return share_text
    med = num(act.get("median_minutes"))
    return f"{n} of {of} ({share_text}" + ("" if med is None else f", median {med:.0f} min") + ")"


# internal/usage/activation_retention.go (#818): the week after the cohort's
# that the line reads, and the note said beside it.
RETENTION_WEEK = 4
ASSOCIATION = "association, not proof"


def retention_line(env, live, report):
    """The env's retention-by-activation line (#818) from the pooled week
    RETENTION_WEEK; live: shares only. None when the report has no such block."""
    pooled = (report.get("activation_retention") or {}).get("pooled")
    if not isinstance(pooled, list):
        return None
    p = next((p for p in pooled if isinstance(p, dict) and p.get("offset") == RETENTION_WEEK), None)
    if p is None:
        return None
    if not num(p.get("cohorts")):
        return f"- {env}: no cohort has an ended week {RETENTION_WEEK} yet ({ASSOCIATION})"

    def side(key):
        return "too few to judge" if p.get(f"{key}_note") else pct(num(p.get(f"{key}_pct")))

    n = "" if live else f" (n = {num(p.get('activated')) or 0} / {num(p.get('not_activated')) or 0})"
    return (f"- {env}: activated come back {side('activated')} in week {RETENTION_WEEK}, "
            f"not activated {side('not_activated')}{n} — {ASSOCIATION}")


def drop_text(d, live):
    """One drop in words. Live: shares and the change only."""
    name = METRIC_NAMES.get(d.get("metric"), "a metric")
    cur, base = num(d.get("current")), num(d.get("base"))
    if d.get("kind") == "share":  # rising is bad: lapsed_share (#569)
        text = (f"{name}: {pct(cur)} of the people who visited in the 4 weeks before, "
                f"was {pct(base)} ({num(d.get('change_pts')) or 0:+.0f} pts)")
        if not live:
            text += f" — {num(d.get('starts')) or 0} people this week, {num(d.get('base_starts')) or 0} in the base weeks"
        return text
    if d.get("kind") == "funnel":
        of = "new people" if d.get("metric") == "activation" else "starts"  # #918
        text = f"{name}: {pct(cur)} of {of}, was {pct(base)} ({num(d.get('change_pts')) or 0:+.0f} pts)"
        if not live:
            text += f" — {num(d.get('starts')) or 0} {of} this week, {num(d.get('base_starts')) or 0} in the base weeks"
        return text
    change = signed_pct(num(d.get("change_pct")))
    if live:
        return f"{name}: {change} against the mean of the base weeks"
    return f"{name}: {cur or 0:.0f}, mean of the base weeks {base or 0:.1f} ({change})"


# surveys.md §4: the NPS reason codes by the band asked (#446). Only these
# names are copied, so no other key of the report can reach the comment.
NPS_WHAT_WORKS = ("steady_income", "easy_to_follow", "saves_time", "clear_risk", "explains_trades", "trust_numbers", "helpful_answers", "other")
NPS_TO_IMPROVE = ("value_unclear", "losses", "too_complex", "price", "trust", "hard_to_find", "missing_feature", "other")


def code_list(tally, allowed, live):
    """'code n, …' most first (ties by code), the fixed codes only; live: % of the band."""
    counts = [(c, num((tally or {}).get(c)) or 0) for c in allowed]
    counts = sorted(((c, n) for c, n in counts if n > 0), key=lambda cn: (-cn[1], cn[0]))
    if not counts:
        return "none"
    total = sum(n for _, n in counts)
    return ", ".join(f"{c} {pct(share(n, total)) if live else n}" for c, n in counts)


def nps_line(env, live, report):
    """The env's NPS line (#446): answers, response rate, what works and what to improve, apart; None without an NPS event."""
    survey = report.get("survey")
    if not isinstance(survey, dict):
        return None
    funnel = next((f for f in survey.get("surveys") or [] if isinstance(f, dict) and f.get("survey_id") == "nps"), {})
    if not (num(funnel.get("shown")) or num(funnel.get("answered"))):
        return None
    answers = num((survey.get("nps") or {}).get("answers")) or 0
    head = f"response {pct(num(funnel.get('response_pct')))}" if live else \
        f"{answers} answers, response {pct(num(funnel.get('response_pct')))}"
    return (f"- {env}: {head}; what we do best (9–10): {code_list(survey.get('why_best'), NPS_WHAT_WORKS, live)}; "
            f"what to improve first (0–8): {code_list(survey.get('why_improve'), NPS_TO_IMPROVE, live)}")


def env_reports(week, envs_dir, state_dir, envs):
    """[(env, live, report, drops)] for every env with events in the week."""
    out = []
    for env in envs:
        root = os.path.join(envs_dir, env)
        report = load_json(os.path.join(root, "data", "monitor", "reports", f"{week}.json"))
        if not isinstance(report, dict) or events_in_week(report) == 0:
            continue
        drops = load_json(os.path.join(state_dir, f"{env}.drops.json"))
        out.append((env, is_live(root), report, drops if isinstance(drops, dict) else None))
    return out


def comment(week, envs_dir, state_dir, envs=("stable", "mvp")):
    rows = env_reports(week, envs_dir, state_dir, envs)
    out = [f"{HEADER} — week {week} (`scripts/agents/usage.sh`, #340)", "",
           "From `cmd/usage` over each environment's `data/monitor/events.jsonl` (README \"Usage report\"). "
           "Counts and percentages only: no user or session id.", "",
           "| env | active users | vs last week | week-1 retention (latest cohort) | curve (latest cohort with 4 ended weeks) | first answers found | activated in the first day | help used | help answers (helped) | drops | report |",
           "|---|---|---|---|---|---|---|---|---|---|---|"]
    live_envs, drop_lines, notes, nps, retention = [], [], [], [], []
    for env, live, report, drops in rows:
        f = figures(report, drops)
        line = nps_line(env, live, report)
        if line:
            nps.append(line)
        line = retention_line(env, live, report)
        if line:
            retention.append(line)
        label = env + (" (live)" if live else "")
        if live:
            live_envs.append(env)
        if f["cohort"] is None:
            ret = "— (no cohort has a full week after it)"
        elif live:
            ret = f"{pct(f['ret_pct'])} ({f['cohort']})"
        else:
            ret = f"{f['ret_users']} of {f['cohort_users']} ({pct(f['ret_pct'])}, {f['cohort']})"
        wow = signed_pct(f["wow"]) if f["prev"] else "— (no events the week before)"
        if f["curve_cohort"] is None:
            curve = "— (no cohort has 4 ended weeks)"
        else:
            curve = f"{f['curve'] or '—'} ({f['curve_cohort']})"
        if live:
            cells = ["—", wow, ret, curve, pct(f["fa_pct"]), activation_cell(f["act"], True), "—", pct(f["helped_pct"])]
        else:
            cells = [str(f["active"]), wow, ret, curve, f"{f['fa_n']} of {f['fa_of']} ({pct(f['fa_pct'])})",
                     activation_cell(f["act"], False), str(f["help_opened"]), f"{f['help_answers']} ({pct(f['helped_pct'])})"]
        if drops is None:
            n_drops = "— (drop check did not run)"
        else:
            ds = drops.get("drops") or []
            n_drops = str(len(ds))
            drop_lines += [f"- {env}: {drop_text(d, live)}" for d in ds]
            missing = [str(w)[:10] for w in drops.get("missing") or []]
            if missing:
                notes.append(f"- {env}: no events in {', '.join(missing)} — left out of the base, never counted as zero")
        out.append("| " + " | ".join([label] + cells + [n_drops, f"`{env}/data/monitor/reports/{week}.md`"]) + " |")
    if retention:
        out += ["", f"**Retention by activation** (week {RETENTION_WEEK} after the first, the cohorts of the last 12 weeks pooled; "
                    "activated = a useful answer within 24 h):", ""] + retention
    if nps:
        out += ["", "**NPS** (each person's latest answer; the two lists counted apart):", ""] + nps
    if drop_lines:
        out += ["", "**Engagement drops** (one issue in Triage for the week):", ""] + drop_lines
    if notes:
        out += ["", "**Missing weeks:**", ""] + notes
    if live_envs:
        out += ["", f"_{', '.join(live_envs)}: live account — percentages only; counts are in the report files._"]
    return "\n".join(out) + "\n"


def _parse_time(s):
    try:
        return dt.datetime.fromisoformat((s or "").replace("Z", "+00:00"))
    except ValueError:
        return None


def find(week, issues, now):
    """Number of an issue that already reports this week's drop: open, or
    closed in the last DEDUP_DAYS days; None otherwise."""
    since = now - dt.timedelta(days=DEDUP_DAYS)
    for i in issues:
        t = i.get("title", "").rstrip()
        if not (t.startswith(TITLE_PREFIX) and t.endswith(" " + week)):
            continue
        if i.get("state", "OPEN").upper() == "OPEN":
            return i["number"]
        closed = _parse_time(i.get("closedAt"))
        if closed is None or closed >= since:
            return i["number"]
    return None


def issue(week, envs_dir, state_dir, issues, now, envs=("stable", "mvp")):
    """(log line, (title, body) or None)."""
    rows = [(env, live, (drops or {}).get("drops") or []) for env, live, _, drops in env_reports(week, envs_dir, state_dir, envs)]
    rows = [r for r in rows if r[2]]
    if not rows:
        return "no engagement drop", None
    n = find(week, issues, now)
    if n is not None:
        return f"engagement drop {week}: #{n} already reports it, nothing filed", None
    metrics = []
    for _, _, ds in rows:
        for d in ds:
            if d.get("metric") not in metrics:
                metrics.append(d.get("metric"))
    title = f"{TITLE_PREFIX} {', '.join(str(m) for m in metrics)} {week}"
    lines = [f"📉 **Engagement drop** — week {week}, against the weeks before it (`cmd/usage -alert`, #341).", ""]
    for env, live, ds in rows:
        lines.append(f"**{env}**" + (" (live: percentages only)" if live else ""))
        lines += [f"- {drop_text(d, live)}" for d in ds]
        lines.append("")
    lines += [
        "**Rules** (fixed in `internal/usage/drops.go`): a count (weekly active users, help used) at least 30 % under "
        "the mean of the 3 weeks before; a funnel's completion share at least 20 points under theirs; "
        "the share of people who stopped coming back at least 20 points over theirs. "
        "A base under 10 users, 10 funnel starts or 10 people active in the 4 weeks before is too few to judge; a week with no events is left out.",
        "",
        "Find the why while it is fresh: a broken flow, a release (the report's `app_version`), or nobody signed in. "
        f"The week's reports: `<env>/data/monitor/reports/{week}.md`.",
        "",
        "Filed by `scripts/agents/usage.sh`, the weekly usage report (#340). Counts and percentages only.",
        f"<!-- engagement-drop: {week} -->",
    ]
    return f"engagement drop {week}: filing ({', '.join(str(m) for m in metrics)})", (title, "\n".join(lines) + "\n")


# Repeated pains (#1031, internal/usage/pains.go): a survey pain code chosen by
# PAIN_FLOOR people or more over the PAIN_WEEKS weeks ending with the report's.
# Only these surveys and codes are read, and their words come from this table,
# never from the report: no other text of it can reach a notice or an issue.
PAIN_FLOOR = 5
PAIN_WEEKS = 4
PAIN_TITLE_PREFIX = "[E13] Repeated pain:"
PAIN_DEDUP_DAYS = 90
PAIN_SURVEYS = {
    "nps": "NPS \"What should we improve first?\" (scores 0–8)",
    "answers": "the four answers' \"What was hardest to find?\"",
    "exit": "the exit question \"what is the main reason?\" (the anonymous counter)",
}
PAIN_WORDS = {  # surveys.md §2 and §4; `other` and `none` are never a pain
    "value_unclear": "I don't see the value", "losses": "risk or losses", "too_complex": "too hard to understand",
    "price": "price", "trust": "I don't trust what I see", "hard_to_find": "hard to find what I need",
    "missing_feature": "something I need is missing", "switched": "switched to another product",
    "holding": "what it holds", "income": "making or losing", "worst_case": "the worst case", "last_action": "why the last trade",
}


def pain_weeks(week):
    """The PAIN_WEEKS ISO weeks ending with week, oldest first."""
    y, w = week.split("-W")
    monday = dt.date.fromisocalendar(int(y), int(w), 1)
    out = []
    for k in range(PAIN_WEEKS - 1, -1, -1):
        iy, iw, _ = (monday - dt.timedelta(weeks=k)).isocalendar()
        out.append(f"{iy}-W{iw:02d}")
    return out


def pains(week, envs_dir, state_dir, envs=("stable", "mvp")):
    """[(survey, code, [(env, live, people, share)])] at or over the floor, in
    a stable order (most people first, then survey and code). Every env's
    report is read, even one with no event in the week: the window is 4 weeks,
    and the pain that reaches the floor may come from the exit counter alone."""
    found = {}
    for env in envs:
        root = os.path.join(envs_dir, env)
        report = load_json(os.path.join(root, "data", "monitor", "reports", f"{week}.json"))
        if not isinstance(report, dict):
            continue
        live = is_live(root)
        block = report.get("repeated_pains")
        if not isinstance(block, dict):
            continue
        for p in block.get("pains") or []:
            if not isinstance(p, dict):
                continue
            survey, code, people = p.get("survey"), p.get("code"), num(p.get("people"))
            if survey not in PAIN_SURVEYS or code not in PAIN_WORDS or people is None or people < PAIN_FLOOR:
                continue
            found.setdefault((survey, code), []).append((env, live, int(people), num(p.get("share_pct"))))
    rows = [(s, c, sorted(e)) for (s, c), e in found.items()]
    rows.sort(key=lambda r: (-max(x[2] for x in r[2]), r[0], r[1]))
    return rows


def pain_env_text(env, live, people, share_pct):
    """One env's figure: a count, or for a live env the share only."""
    if live:
        return f"{env} (live): {pct(share_pct)} of the people who answered"
    return f"{env}: {people} people"


def pain_notice(week, rows):
    """The local notification (one line), or "" when no code reached the floor."""
    if not rows:
        return ""
    weeks = pain_weeks(week)
    parts = [f"{s} {c} ({', '.join(pain_env_text(*e) for e in envs)})" for s, c, envs in rows]
    return (f"Repeated pain over {weeks[0]} … {weeks[-1]}: {'; '.join(parts)}. "
            f"Decide within 14 days; the report's \"Repeated pains\" section: <env>/data/monitor/reports/{week}.md")


def pain_title(survey, code):
    return f"{PAIN_TITLE_PREFIX} {survey} {code}"


def find_pain(title, issues, now):
    """Number of an issue with this title open, or closed in PAIN_DEDUP_DAYS days (or at an unknown time)."""
    since = now - dt.timedelta(days=PAIN_DEDUP_DAYS)
    for i in issues:
        if i.get("title", "").strip() != title:
            continue
        if i.get("state", "OPEN").upper() == "OPEN":
            return i["number"]
        closed = _parse_time(i.get("closedAt"))
        if closed is None or closed >= since:
            return i["number"]
    return None


def pain_issues(week, rows, issues, now):
    """([log line], [(title, body)]): one issue per survey and code not filed
    in the last PAIN_DEDUP_DAYS days. Codes, plain words, window and counts
    only (shares only for a live env): no free text, id or amount."""
    weeks = pain_weeks(week)
    logs, out = [], []
    for survey, code, envs in rows:
        title = pain_title(survey, code)
        n = find_pain(title, issues, now)
        if n is not None:
            logs.append(f"repeated pain {survey} {code}: #{n} already reports it, nothing filed")
            continue
        lines = [
            f"😣 **Repeated pain** — {survey} `{code}`: \"{PAIN_WORDS[code]}\"", "",
            f"- **Question:** {PAIN_SURVEYS[survey]}",
            f"- **Window:** {weeks[0]} … {weeks[-1]} ({PAIN_WEEKS} complete ISO weeks, the usage report of {week})",
            f"- **Distinct people** (each counted once per code; the floor is {PAIN_FLOOR}):",
        ]
        lines += [f"  - {pain_env_text(*e)}" for e in envs]
        lines += [
            "",
            "surveys.md §4: the top codes become roadmap items. A person decides within 14 days: "
            "a story in an epic, a fix, or \"not now\" with the reason, and closes this ticket.",
            "",
            f"Filed by `scripts/agents/usage.sh` (#1031, `USAGE_PAIN_ISSUES=1`). Codes and counts only: "
            f"no free text, user id or amount. The week's reports: `<env>/data/monitor/reports/{week}.md`.",
            f"<!-- repeated-pain: {survey} {code} -->",
            # An agent's text, not a person's: pm_answer.sh (pm_board.AGENT_COMMENT)
            # must not run the PM agent on a freshly filed ticket (#1031 review).
            "<!-- agent:pm-filed -->",
        ]
        logs.append(f"repeated pain {survey} {code}: filing")
        out.append((title, "\n".join(lines) + "\n"))
    return logs, out


ASSISTANT_HEADER = "🤖 **Assistant quality review**"
ASSISTANT_KINDS = ("answered", "dont_know", "refused", "no_citation", "rejected", "model_error", "needs_info", "draft", "other")
GUARD_REASONS = ("no_citation", "unknown_citation", "ungrounded_number", "advice", "forecast", "points_to_document", "language")


def assistant_summary(envs_dir, env, week):
    """The env's cmd/assistantreview <week>.summary.json, or None."""
    s = load_json(os.path.join(envs_dir, env, "data", "monitor", "assistant_reviews", f"{week}.summary.json"))
    return s if isinstance(s, dict) else None


def assistant_answers(summary):
    return num((summary or {}).get("answers")) or 0


def assistant_open(summary):
    return num((summary or {}).get("open")) or 0


def _by(items, key, allowed):
    """{name: item} for the items whose key is one of the fixed names (never free text)."""
    return {i.get(key): i for i in items or [] if isinstance(i, dict) and i.get(key) in allowed}


def assistant_comment(week, envs_dir, envs=("stable", "mvp")):
    """The E10 epic comment from each env's summary (#438): named count and
    percentage fields only, kinds and reasons from the fixed lists; a live env
    gets percentages only. No question, answer, user or answer id can be in it:
    the summary has none, and nothing else is read. An env with no answer in
    the week still shows while it has open rows (#704)."""
    out = [f"{ASSISTANT_HEADER} — week {week} (`scripts/agents/usage.sh`, #438)", "",
           "From `cmd/assistantreview` over each environment's `data/monitor/assistant.jsonl` "
           "(docs/product/assistant/README.md \"Weekly quality review\"). Counts and percentages only: "
           "the questions and answers stay in the private review file.", "",
           "| env | answers | answered | flagged | dont_know | refused | guard rejected (fallback / no citation) | review list | no passage close | overdue | review file |",
           "|---|---|---|---|---|---|---|---|---|---|---|"]
    live_envs, reasons, overdue_envs = [], [], []
    for env in envs:
        s = assistant_summary(envs_dir, env, week)
        if assistant_answers(s) == 0 and assistant_open(s) == 0:
            continue
        live = is_live(os.path.join(envs_dir, env))
        if live:
            live_envs.append(env)
        kinds = _by(s.get("by_outcome"), "kind", ASSISTANT_KINDS)
        n = assistant_answers(s)

        def cell(count, p):
            return pct(p) if live else f"{count} ({pct(p)})"

        def kind_cell(k):
            c = num((kinds.get(k) or {}).get("answers")) or 0
            return cell(c, share(c, n))

        overdue = num(s.get("overdue")) or 0
        if overdue:
            overdue_envs.append(env)
        rejected = sum(num((kinds.get(k) or {}).get("answers")) or 0 for k in ("rejected", "no_citation"))
        cells = ["—" if live else str(n), cell(num(kinds.get("answered", {}).get("answers")) or 0, num(s.get("answered_pct"))),
                 cell(num(s.get("flagged")) or 0, num(s.get("flag_pct"))), kind_cell("dont_know"), kind_cell("refused"),
                 cell(rejected, share(rejected, n)),
                 "—" if live else str(num(s.get("review_items")) or 0),
                 "—" if live else str(num(s.get("no_passage_close")) or 0),
                 pct(share(overdue, num(s.get("flagged_total")))) if live else str(overdue),
                 f"`{env}/data/monitor/assistant_reviews/{week}.md`"]
        out.append("| " + " | ".join([env + (" (live)" if live else "")] + cells) + " |")
        hit = [(r, num(i.get("answers")) or 0) for r, i in _by(s.get("guard_reasons"), "reason", GUARD_REASONS).items()]
        hit = [f"{r} {pct(share(c, n)) if live else c}" for r, c in sorted(hit) if c]
        if hit:
            reasons.append(f"- {env}: " + ", ".join(hit))
        flags = [(k, i) for k, i in kinds.items() if num(i.get("flagged"))]
        if flags:
            reasons.append(f"- {env} flag rate by kind: " + ", ".join(
                f"{k} {pct(num(i.get('flag_pct')))}" for k, i in sorted(flags)))
    if reasons:
        out += ["", "**Guard reasons and flags:**", ""] + reasons
    out += ["", "Every flagged answer ends as a help-source fix, a golden-set case or a recorded \"answer was right\" within 7 days."]
    if overdue_envs:
        out += ["", f"**Overdue in {', '.join(overdue_envs)}:** answers open more than 7 days. "
                    "A person reads the private review list and closes them; nothing of it is posted here."]
    if live_envs:
        out += ["", f"_{', '.join(live_envs)}: live account — percentages only; counts are in the review files._"]
    return "\n".join(out) + "\n"


def main(argv):
    cmd = argv[1] if len(argv) > 1 else ""
    if cmd == "assistant-answers" and len(argv) == 5:
        print(assistant_answers(assistant_summary(argv[2], argv[3], argv[4])))
        return
    if cmd == "assistant-open" and len(argv) == 5:
        print(assistant_open(assistant_summary(argv[2], argv[3], argv[4])))
        return
    if cmd == "assistant-comment" and len(argv) in (4, 5):
        envs = tuple(argv[4].split(",")) if len(argv) == 5 else ("stable", "mvp")
        sys.stdout.write(assistant_comment(argv[2], argv[3], envs))
        return
    if cmd == "pain-notice" and len(argv) in (5, 6):
        envs = tuple(argv[5].split(",")) if len(argv) == 6 else ("stable", "mvp")
        print(pain_notice(argv[2], pains(argv[2], argv[3], argv[4], envs)))
        return
    if cmd == "pain-issues" and len(argv) in (7, 8):
        week, envs_dir, state_dir, issues_path, out_dir = argv[2:7]
        envs = tuple(argv[7].split(",")) if len(argv) == 8 else ("stable", "mvp")
        issues = load_json(issues_path) or []
        logs, filings = pain_issues(week, pains(week, envs_dir, state_dir, envs), issues, dt.datetime.now(dt.timezone.utc))
        os.makedirs(out_dir, exist_ok=True)
        for k, (title, body) in enumerate(filings):
            for ext, text in (("title", title), ("body", body)):
                with open(os.path.join(out_dir, f"pain-{k}.{ext}"), "w", encoding="utf-8") as f:
                    f.write(text)
        print("\n".join(logs) or "no repeated pain")
        return
    if cmd == "week":
        day = dt.date.fromisoformat(argv[2]) if len(argv) > 2 else dt.datetime.now(dt.timezone.utc).date()
        print(previous_week(day))
    elif cmd == "events" and len(argv) == 3:
        print(events_in_week(load_json(argv[2])))
    elif cmd == "comment" and len(argv) in (5, 6):
        envs = tuple(argv[5].split(",")) if len(argv) == 6 else ("stable", "mvp")
        sys.stdout.write(comment(argv[2], argv[3], argv[4], envs))
    elif cmd == "issue" and len(argv) in (7, 8):
        week, envs_dir, state_dir, issues_path, out_dir = argv[2:7]
        envs = tuple(argv[7].split(",")) if len(argv) == 8 else ("stable", "mvp")
        issues = load_json(issues_path) or []
        line, filing = issue(week, envs_dir, state_dir, issues, dt.datetime.now(dt.timezone.utc), envs)
        if filing:
            os.makedirs(out_dir, exist_ok=True)
            for ext, text in zip(("title", "body"), filing):
                with open(os.path.join(out_dir, f"drop.{ext}"), "w", encoding="utf-8") as f:
                    f.write(text)
        print(line)
    else:
        raise SystemExit(__doc__)


if __name__ == "__main__":
    main(sys.argv)
