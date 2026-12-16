"""release_notes.py — the bell's What's new notes from draft to stable (#979).

  release_notes.py draft --git DIR --since SHA --commit SHA --tag TAG --owner OWNER
                         --out DIR [--now ISO]
      After a healthy release (release.sh): <out>/<tag>.md, a draft note in the
      format of docs/product/releases/README.md whose candidate lines are the
      merged PRs between the previous release (since) and this one (commit)
      that change what a person sees (VISIBLE), and <out>/<tag>.json, the
      count the usage report reads. Prints the draft's path. A person edits
      the draft and merges it as docs/product/releases/<tag>.md: the agents
      never publish it.
  release_notes.py deliver --repo DIR --dest DIR
      Each tick (tick.sh): fetches origin and mirrors origin/main's
      docs/product/releases/<tag>.md into dest (<envs>/history/releases/,
      which compose mounts as the bell's folder), so a note merged after a
      release reaches stable without waiting for the next tag. A fetch or
      read that fails changes nothing in dest and says why; exit 0 always.
  release_notes.py coverage --promotions F --notes DIR --drafts DIR [--now ISO]
      One line for the weekly usage report: releases in the last 90 days and
      how many have a note (counts only). A release whose draft found nothing
      a person sees is not counted as missing one.

Only the owner's text (#575): a candidate line is the title of a merge commit
"Merge pull request #N from <owner>/<branch>" (GitHub writes the PR title as
its body); a PR from anyone else is counted, never quoted. Amounts are
replaced by "an amount" (requests.py's patterns). No Claude, no GitHub call.
"""
import argparse
import datetime as dt
import json
import os
import re
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import requests as request_rules  # noqa: E402  (the local requests.py: AMOUNT_PATTERNS)

TAG_FILE = re.compile(r"^v\d+\.\d+\.\d+\.md$")  # the files the bell lists (frontend/lib/releases.js)
NOTES_PATH = "docs/product/releases"
WINDOW_DAYS = 90  # the bell lists a note for 90 days from its date
MERGE = re.compile(r"^Merge pull request #(\d+) from ([^/\s]+)/\S+$")
# What a person sees in the monitor: its screens, their code and its words
# (the monitor guide and the glossary are in frontend/content/).
VISIBLE = ("frontend/app/", "frontend/components/", "frontend/hooks/", "frontend/lib/",
           "frontend/content/", "frontend/public/")
COMMENT = re.compile(r"<!--|-->")
SEP_FIELD, SEP_RECORD = "\x1f", "\x1e"


# ── Draft ───────────────────────────────────────────────────────────────────

def parse_merges(log_text):
    """`git log --first-parent --format=%H<US>%s<US>%b<RS>` →
    [(sha, PR number, author login, title)] of the PR merge commits, in log order."""
    out = []
    for rec in log_text.split(SEP_RECORD):
        parts = rec.strip("\n").split(SEP_FIELD)
        if len(parts) < 3:
            continue
        sha, subject, body = parts[0].strip(), parts[1].strip(), parts[2]
        m = MERGE.match(subject)
        if not m:
            continue
        title = next((l.strip() for l in body.splitlines() if l.strip()), "")
        out.append((sha, int(m.group(1)), m.group(2), title))
    return out


def is_visible(path):
    return path.startswith(VISIBLE)


def clean_title(title):
    """A PR title as a candidate line: amounts and comment markers out, one line."""
    text = " ".join(str(title or "").split())
    for p in request_rules.AMOUNT_PATTERNS:
        text = p.sub("an amount", text)
    return COMMENT.sub("", text).strip()


def candidates(merges, files_of, owner):
    """The visible PRs → ([(PR, line)], others): line is the owner's title, or
    None for a PR from anyone else (counted, not quoted)."""
    out, others = [], 0
    for sha, pr, login, title in merges:
        if not any(is_visible(f) for f in files_of(sha)):
            continue
        if login.lower() == owner.lower():
            out.append((pr, clean_title(title) or f"PR #{pr}"))
        else:
            out.append((pr, None))
            others += 1
    return sorted(out), others


def draft_text(tag, day, previous, cands):
    """The draft note: the README's format, with the candidates in a comment
    the bell never shows (frontend/lib/releases.js drops comments)."""
    head = ["---", f"date: {day}"]
    if not cands:
        head += [f"title: Nothing new to see in {tag}", "---",
                 "This release changes nothing on the monitor's screens.", "",
                 f"<!-- Draft for {tag} (scripts/agents/release.sh, #979). No merged PR since {previous} "
                 "changes what a person sees (frontend screens, the monitor guide, the glossary): "
                 "no note is needed. Merge it as docs/product/releases/" + tag + ".md only if you want one. -->"]
        return "\n".join(head) + "\n"
    lines = [f"- #{pr} {text}" if text else f"- #{pr} (not by the owner: read the PR)" for pr, text in cands]
    head += ["title: TODO one short line on what changed", "---",
             "TODO one or two plain sentences on what changed for the person using the monitor "
             "(at most 600 characters, no amounts, nothing promotional).", "",
             f"<!-- Draft for {tag} (scripts/agents/release.sh, #979): edit the title and the text above, "
             f"then merge it as docs/product/releases/{tag}.md; the bell lists it on stable at the next tick.",
             f"The merged PRs since {previous} that change what a person sees:"] + lines + ["-->"]
    return "\n".join(head) + "\n"


def git(repo, *args):
    return subprocess.run(["git", "-C", repo, *args], capture_output=True, text=True, check=True).stdout


def draft(repo, since, commit, tag, owner, out_dir, now):
    log_text = git(repo, "log", "--first-parent", f"--format=%H{SEP_FIELD}%s{SEP_FIELD}%b{SEP_RECORD}", f"{since}..{commit}")
    merges = parse_merges(log_text)
    files_of = lambda sha: git(repo, "diff", "--name-only", f"{sha}^1", sha).split()
    cands, others = candidates(merges, files_of, owner)
    previous = describe(repo, since)
    os.makedirs(out_dir, exist_ok=True)
    path = os.path.join(out_dir, f"{tag}.md")
    with open(path, "w", encoding="utf-8") as f:
        f.write(draft_text(tag, now.strftime("%Y-%m-%d"), previous, cands))
    with open(os.path.join(out_dir, f"{tag}.json"), "w", encoding="utf-8") as f:
        json.dump({"tag": tag, "date": now.strftime("%Y-%m-%d"), "prs": len(merges),
                   "visible": len(cands), "not_owner": others}, f)
        f.write("\n")
    return path


def describe(repo, sha):
    """The release tag on sha, else its short sha."""
    try:
        tags = [t for t in git(repo, "tag", "--points-at", sha).split() if t.startswith("v")]
    except subprocess.CalledProcessError:
        tags = []
    return sorted(tags)[-1] if tags else sha[:7]


# ── Delivery ────────────────────────────────────────────────────────────────

def plan(main_files, dest_files):
    """main_files, dest_files: {name: text} → (names to write, names to remove).
    Only <tag>.md names count; a note deleted on main leaves the bell too."""
    main = {n: t for n, t in main_files.items() if TAG_FILE.match(n)}
    write = sorted(n for n, t in main.items() if dest_files.get(n) != t)
    remove = sorted(n for n in dest_files if TAG_FILE.match(n) and n not in main)
    return write, remove


def read_dir(path):
    out = {}
    try:
        names = os.listdir(path)
    except FileNotFoundError:
        return out
    for n in names:
        if TAG_FILE.match(n):
            try:
                with open(os.path.join(path, n), encoding="utf-8") as f:
                    out[n] = f.read()
            except OSError:
                out[n] = None  # unreadable: rewritten from main
    return out


def deliver(repo, dest, log=print):
    """Mirror origin/main's notes into dest. → the number of files changed, or
    None when nothing was touched (the reason is logged)."""
    try:
        git(repo, "fetch", "-q", "origin", "main")
    except (subprocess.CalledProcessError, OSError) as e:
        log(f"release notes: could not fetch origin ({_why(e)}): the notes already delivered stay")
        return None
    try:
        names = git(repo, "ls-tree", "--name-only", "origin/main", NOTES_PATH + "/").split()
        main_files = {}
        for full in names:
            name = os.path.basename(full)
            if TAG_FILE.match(name):
                main_files[name] = git(repo, "show", f"origin/main:{NOTES_PATH}/{name}")
    except (subprocess.CalledProcessError, OSError) as e:
        log(f"release notes: could not read {NOTES_PATH} on origin/main ({_why(e)}): the notes already delivered stay")
        return None
    os.makedirs(dest, exist_ok=True)
    write, remove = plan(main_files, read_dir(dest))
    for n in write:
        tmp = os.path.join(dest, f".{n}.tmp")
        with open(tmp, "w", encoding="utf-8") as f:
            f.write(main_files[n])
        os.replace(tmp, os.path.join(dest, n))  # the monitor never reads half a file
    for n in remove:
        os.remove(os.path.join(dest, n))
    if write or remove:
        log(f"release notes: {len(main_files)} on main → {dest}: wrote {', '.join(write) or 'none'}; removed {', '.join(remove) or 'none'}")
    return len(write) + len(remove)


def _why(e):
    text = getattr(e, "stderr", "") or str(e)
    return " ".join(str(text).split())[:200] or type(e).__name__


# ── Coverage (the usage report's line) ──────────────────────────────────────

def releases_since(promotions_text, now, days=WINDOW_DAYS):
    """promotions.tsv → the tags first promoted within days of now, oldest first."""
    first = {}
    for line in promotions_text.splitlines():
        p = line.split("\t")
        if len(p) < 2:
            continue
        try:
            at = dt.datetime.strptime(p[0].strip(), "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=dt.timezone.utc)
        except ValueError:
            continue
        tag = p[1].strip()
        if tag and tag not in first:
            first[tag] = at
    return [t for t, at in sorted(first.items(), key=lambda kv: kv[1]) if now - at <= dt.timedelta(days=days)]


def coverage(tags, has_note, nothing_visible):
    """→ {releases, with_note, nothing_to_see, missing}: a release with a
    note counts as with_note; one whose draft found nothing visible needs none."""
    with_note = sum(1 for t in tags if has_note(t))
    nothing = sum(1 for t in tags if not has_note(t) and nothing_visible(t))
    return {"releases": len(tags), "with_note": with_note, "nothing_to_see": nothing,
            "missing": len(tags) - with_note - nothing}


def coverage_line(c):
    if c["releases"] == 0:
        return "**What's new notes** (#979): no release in the last 90 days."
    return (f"**What's new notes** (#979): {c['releases']} release(s) in the last 90 days, "
            f"{c['with_note']} with a note, {c['nothing_to_see']} with nothing a person sees, {c['missing']} missing a note.")


def _nothing_visible(drafts_dir):
    def f(tag):
        try:
            with open(os.path.join(drafts_dir, f"{tag}.json"), encoding="utf-8") as fh:
                return json.load(fh).get("visible") == 0
        except (OSError, ValueError, AttributeError):
            return False  # no draft record: a note is expected
    return f


def read(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read()
    except FileNotFoundError:
        return ""


def main(argv):
    ap = argparse.ArgumentParser()
    ap.add_argument("cmd", choices=["draft", "deliver", "coverage"])
    for f in ("git", "since", "commit", "tag", "owner", "out", "now", "repo", "dest", "promotions", "notes", "drafts"):
        ap.add_argument("--" + f)
    a = ap.parse_args(argv)
    now = dt.datetime.strptime(a.now, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=dt.timezone.utc) if a.now \
        else dt.datetime.now(dt.timezone.utc)
    if a.cmd == "draft":
        print(draft(a.git, a.since, a.commit, a.tag, a.owner, a.out, now))
    elif a.cmd == "deliver":
        deliver(a.repo, a.dest)
    else:
        tags = releases_since(read(a.promotions), now)
        c = coverage(tags, lambda t: os.path.isfile(os.path.join(a.notes, f"{t}.md")), _nothing_visible(a.drafts))
        print(coverage_line(c))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
