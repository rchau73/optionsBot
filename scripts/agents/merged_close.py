"""merged_close.py — open issues whose closing pull request already merged (#958).

GitHub closes an issue when a PR whose body says "Closes #n" merges into the
default branch — usually. #620 sat In review for 27 days after its PR #626
merged: no `closed` event ever came, and deploy.sh moves only closed issues to
Done. deploy.sh's board sweep (close_out) reads the open issues with their
board card and the PRs linked to close them (one GraphQL query, QUERY below),
and this picks the cards to close: an open issue In review or In progress
with a PR of this repository merged into main. deploy.sh closes each as
completed with a comment naming the PR; the same sweep then moves the card to
Done. Pure: no GitHub call here.

  python3 merged_close.py pick <project number> <owner/repo> < query.json
      → one line "ISSUE PR" per issue to close
  python3 merged_close.py comment <pr>   → the closing comment
  python3 merged_close.py query          → the GraphQL query deploy.sh sends
"""
import json
import sys

BASE = "main"
# Only cards the workflow expects a PR for: Ready/Triage/Blocked are left to
# a person (a card there with a merged PR is not this bug).
STATUSES = ("In review", "In progress")

# Open issues only: an issue untouched for weeks (#620) may fall out of the
# board's 100 most recently updated issues, never out of the open ones.
QUERY = """
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    issues(first: 100, states: [OPEN], orderBy: {field: UPDATED_AT, direction: DESC}) {
      nodes { number
        projectItems(first: 10) { nodes { project { number }
          status: fieldValueByName(name: "Status") { ... on ProjectV2ItemFieldSingleSelectValue { name } } } }
        closedByPullRequestsReferences(first: 10, includeClosedPrs: true) {
          nodes { number merged baseRefName repository { nameWithOwner } } } }
    }
  }
}"""


def _status(issue, project):
    for it in ((issue.get("projectItems") or {}).get("nodes") or []):
        if ((it.get("project") or {}).get("number")) == project:
            return (it.get("status") or {}).get("name") or "-"
    return None  # not on the board


def merged_pr(issue, slug, base=BASE):
    """The lowest-numbered PR of <slug> merged into <base> that closes the issue, else None."""
    prs = [p["number"] for p in ((issue.get("closedByPullRequestsReferences") or {}).get("nodes") or [])
           if p and p.get("merged") and p.get("baseRefName") == base
           and ((p.get("repository") or {}).get("nameWithOwner") or "").lower() == slug.lower()]
    return min(prs) if prs else None


def pick(data, project, slug, base=BASE):
    """[(issue, pr)] of the open issues In review/In progress on the board whose PR merged."""
    out = []
    nodes = ((((data or {}).get("data") or {}).get("repository") or {}).get("issues") or {}).get("nodes") or []
    for i in nodes:
        if _status(i, project) not in STATUSES:
            continue
        pr = merged_pr(i, slug, base)
        if pr is not None:
            out.append((i["number"], pr))
    return sorted(out)


def comment(pr):
    return (f"🚀 Closed: its pull request #{pr} merged into `{BASE}`, but GitHub did not close this issue. "
            "The deploy sweep closes it as completed and moves the card to **Done** (#958).")


def main(argv):
    if len(argv) >= 2 and argv[1] == "query":
        print(QUERY)
    elif len(argv) == 4 and argv[1] == "pick":
        for issue, pr in pick(json.load(sys.stdin), int(argv[2]), argv[3]):
            print(issue, pr)
    elif len(argv) == 3 and argv[1] == "comment":
        print(comment(int(argv[2])))
    else:
        print(__doc__, file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
