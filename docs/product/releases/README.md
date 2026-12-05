# What's new notes

One short note per promoted release, shown once as a *What's new* item of the monitor's notification bell (#447, `frontend/lib/releases.js`).
A person writes it; `scripts/promote.sh` does not write it, and the agents never publish one.

The file is `<tag>.md` (for example `v0.3.0.md`; any other name is not listed):

```markdown
---
date: 2026-10-30
title: Notifications in the menu bar
---
One or two plain sentences on what changed for the person using the monitor.
```

- `date` is the promotion day (UTC, `YYYY-MM-DD`); the bell lists a note for 90 days from it.
- `title` is one short line; the body is at most 600 characters, plain words, no amounts, nothing promotional and no "act now".
- A note without a date, a title or a body is not listed.
- An HTML comment (`<!-- … -->`) is never shown: the draft's list of PRs may stay in the file.

## From draft to the bell (#979)

1. **Draft.** After a healthy release, `scripts/agents/release.sh` writes `data/agents/release/notes/<tag>.md` (gitignored, on the runner) in this format and notifies once with its path.
   Its comment lists the merged PRs since the previous release that change what a person sees (the monitor's screens under `frontend/`, the monitor guide, the glossary), by their titles; a PR by anyone but the owner is counted, never quoted; amounts are removed.
   A release with nothing a person sees gets a draft that says so: no note is needed, and the usage report does not count it as missing one.
2. **Write.** A person replaces the `TODO` title and text and merges the file here as `docs/product/releases/<tag>.md`.
3. **Deliver.** Each tick copies this folder's `<tag>.md` files from `origin/main` to `<envs>/history/releases/` (`release_notes.sh`, which runs `release_notes.py deliver`), which compose mounts read-only for both environments.
   So a note merged after the release shows on stable's bell at the next tick, without a new release; a note deleted on main leaves the bell too.
   A fetch that fails changes nothing there and logs why (`data/agents/tick-release-notes.log`).
4. **Measure.** The weekly usage report on the E13 epic ends with one line: releases in the last 90 days, how many have a note, how many had nothing to see, how many miss one (counts only).

The monitor reads the folder at `RELEASE_NOTES_DIR` (compose: `<envs>/history/releases`), default `../docs/product/releases` from `frontend/` when run outside compose.
