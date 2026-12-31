#!/usr/bin/env python3
"""soak_gate.py — may this commit go to Production? The CD workflow's gate
(docs/cloud.md), with promote.sh's rules (#360, #471):

    soak_gate.py <repo owner/name> <commit> [--days 3] [--escalate REASON]

- A commit Production ran before (a successful `production` deployment of the
  same commit) passes: that is a rollback, or a redeploy of the live release.
- Otherwise the commit must have run in Staging: the first successful
  `staging` deployment of it or of a later commit (one that contains it) is at
  least --days old. Every later Staging deploy contains it, so the soak counts
  from the first.
- --escalate skips only the soak (the reason goes to the job summary and the
  deploy record): the commit must still have run in Staging.
- No open issue may carry `sme:not-fixed` (a merged fix that did not work),
  escalation or not — a rollback always may go.

Reads GitHub's deployments of the repository's environments (the CD jobs
create them) with `gh api`, and the commits' ancestry with git (a full clone).
Exit 0 and the reason on stdout when it may go; exit 1 and why not otherwise.
Standard library only.
"""
import argparse
import datetime as dt
import json
import subprocess
import sys

NOT_FIXED = "sme:not-fixed"


def parse_time(s):
    return dt.datetime.fromisoformat(s.replace("Z", "+00:00"))


def first_containing(deploys, contains):
    """The oldest successful deployment whose commit contains `contains`'s
    target (contains(sha) → bool), or None. deploys: dicts with sha,
    created_at and state ("success" or anything else)."""
    hits = [d for d in deploys if d["state"] == "success" and contains(d["sha"])]
    return min(hits, key=lambda d: parse_time(d["created_at"]), default=None)


def decide(commit, staging, production, contains, now, days, escalate="", not_fixed=()):
    """(ok, message) for one commit. Pure: the caller fetched the deployments,
    the open not-fixed issue numbers and the ancestry test."""
    if any(d["state"] == "success" and d["sha"] == commit for d in production):
        return True, "%s ran in production before: rollback or redeploy, no soak" % commit[:7]
    if not_fixed:
        nums = ", ".join("#%d" % n for n in not_fixed)
        return False, "open %s issue(s) %s: a merged fix did not work; nothing new is promoted until it is" % (NOT_FIXED, nums)
    first = first_containing(staging, contains)
    if first is None:
        return False, "%s never ran in staging: it goes to production only after a staging deploy" % commit[:7]
    if escalate.strip():
        return True, "escalation, soak skipped: %s" % escalate.strip()
    since = parse_time(first["created_at"])
    ready = since + dt.timedelta(days=days)
    if now >= ready:
        age = (now - since).total_seconds() / 86400
        return True, "%s in staging since %s (%.1f days, soak %d)" % (commit[:7], first["created_at"], age, days)
    return False, "%s in staging since %s: the %d-day soak ends %s UTC" % (
        commit[:7], first["created_at"], days, ready.strftime("%Y-%m-%d %H:%M"))


# ── GitHub and git ───────────────────────────────────────────────────────────

def gh_json(*args):
    out = subprocess.run(["gh", *args], check=True, capture_output=True, text=True).stdout
    return json.loads(out) if out.strip() else []


def deployments(repo, environment):
    """Every deployment of the environment with its latest state, oldest first."""
    pages = gh_json("api", "--paginate", "--slurp",
                    "repos/%s/deployments?environment=%s&per_page=100" % (repo, environment))
    out = []
    for d in (d for page in pages for d in page):
        statuses = gh_json("api", "repos/%s/deployments/%d/statuses?per_page=1" % (repo, d["id"]))
        state = statuses[0]["state"] if statuses else "unknown"
        out.append({"sha": d["sha"], "created_at": d["created_at"], "state": state})
    return sorted(out, key=lambda d: parse_time(d["created_at"]))


def not_fixed_issues(repo):
    return [i["number"] for i in gh_json("issue", "list", "--repo", repo, "--label", NOT_FIXED,
                                          "--state", "open", "--json", "number")]


def ancestry(commit):
    cache = {}

    def contains(sha):
        if sha not in cache:
            r = subprocess.run(["git", "merge-base", "--is-ancestor", commit, sha], capture_output=True)
            cache[sha] = r.returncode == 0
        return cache[sha]
    return contains


def main(argv):
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("repo")
    p.add_argument("commit")
    p.add_argument("--days", type=int, default=3)
    p.add_argument("--escalate", default="")
    a = p.parse_args(argv)
    ok, msg = decide(a.commit, deployments(a.repo, "staging"), deployments(a.repo, "production"),
                     ancestry(a.commit), dt.datetime.now(dt.timezone.utc), a.days, a.escalate,
                     not_fixed_issues(a.repo))
    print(msg)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
