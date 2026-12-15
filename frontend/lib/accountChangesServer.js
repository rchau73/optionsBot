// Server-side only: the changes to the signed-in person's account (#1077),
// read from the audit trail (lib/auth/auditread.js, newest first) since their
// previous sign-in. Read-only, the trail is the source: nothing is stored.
import { accountChangeItem, accountChangesSince, isAccountChangeFor, MAX_ACCOUNT_CHANGES } from "./accountChanges";
import { trailEntries } from "./auth/auditread";

/**
 * The bell's account-change items for `user` → newest first, at most
 * MAX_ACCOUNT_CHANGES. `file`: the audit trail (null = off: none). `state`:
 * the user's signInState. Stops at the first line older than the start, so
 * only the lines since the previous sign-in are read. Throws when the trail
 * cannot be read; damaged lines are skipped.
 */
export async function accountChangeItems({ file, user, state }) {
  if (!file || !user || !state) return [];
  const sinceMs = accountChangesSince(state);
  const from = new Date(sinceMs).toISOString().slice(0, 10);
  const found = [];
  for await (const { entry, damaged } of trailEntries(file, { user: null, action: null, from, to: null, before: null })) {
    if (damaged) continue;
    const t = Date.parse(entry.time);
    // Lines are appended in time order: an older one ends the search.
    if (Number.isFinite(t) && t < sinceMs) break;
    if (!isAccountChangeFor(entry, user.username)) continue;
    found.push(accountChangeItem(entry));
    if (found.length === MAX_ACCOUNT_CHANGES) break;
  }
  return found;
}
