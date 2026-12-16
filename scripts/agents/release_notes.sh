#!/usr/bin/env bash
# release_notes.sh — the tick's What's new delivery (#979): mirrors origin/main's
# docs/product/releases/<tag>.md into <envs>/history/releases/ (compose's bell
# folder) with release_notes.py deliver, holding the shared clone's `git` mutex
# (lib.sh) so its fetch never races an agent's git_locked fetch for a ref lock.
# A failed fetch keeps the notes already delivered; the release is unaffected.
set -uo pipefail
# shellcheck source=lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
mutex git || { log "release notes: the git mutex is busy, next tick"; exit 0; }
rc=0
python3 "$AGENT_REPO_DIR/scripts/agents/release_notes.py" deliver --repo "$AGENT_REPO_DIR" \
  --dest "$ENV_HISTORY/releases" || rc=$?
unmutex git
exit "$rc"
