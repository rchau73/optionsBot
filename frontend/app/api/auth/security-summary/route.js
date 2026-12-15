import { accountChangeItems } from "@/lib/accountChangesServer";
import { ownAccess, readAccounts } from "@/lib/auth/accountLinks";
import { auditPath } from "@/lib/auth/audit";
import { authLog } from "@/lib/auth/log";
import { authDbPath, requireRole } from "@/lib/auth/server";

export const dynamic = "force-dynamic";

/**
 * GET /api/auth/security-summary → 200 {"previous_sign_in", "first_sign_in",
 * "failed_since", "notice_id", "locked_until"?, "access", "account_changes"} (#803): the signed-in
 * person's previous sign-in and the wrong passwords typed for their username
 * since. Any role, their own row only; never an IP, a browser, a token or
 * another person's data. The live session is re-read like
 * GET /api/auth/sessions, so an ended session hears 401.
 * access (#968): { role, accounts: [{ account_id, name }] } — the accounts a
 * manager is linked to (lib/auth/accountLinks.js ownAccess), for the Account
 * page's "Accounts you can act on" card; null when the links cannot be read
 * (a WARN), so the card says so instead of guessing.
 * account_changes (#1077): the bell's "Changes to your account" items
 * ({ id, kind, change, ts, title, text, read }, newest first, at most 5) —
 * Active sessions shows them and marks them read; null when the audit trail
 * cannot be read (a WARN).
 */
export async function GET(request) {
  const { auth, user, response } = await requireRole(request, "user");
  if (response) return response;
  const summary = auth.signInSummary(user);
  if (!summary) return Response.json({ error: "sign in required" }, { status: 401 });
  return Response.json(
    { ...summary, access: readOwnAccess(auth, user), account_changes: await readAccountChanges(auth, user) },
    { headers: { "Cache-Control": "no-store" } },
  );
}

/** The person's own access, or null with a WARN when their links cannot be read. */
function readOwnAccess(auth, user) {
  try {
    const links = user.role === "manager" ? auth.store.accountLinks(user.id) : [];
    return ownAccess(user, links, () => readAccounts());
  } catch (err) {
    authLog("WARN", "own account links unavailable", { username: user.username, role: user.role, error: err.message });
    return null;
  }
}

/** The changes to the person's own account with their read marks, or null with a WARN when the trail cannot be read. */
async function readAccountChanges(auth, user) {
  try {
    const items = await accountChangeItems({ file: auditPath(authDbPath()), user, state: auth.store.signInState(user.id) });
    const read = auth.store.notificationReads(user.id);
    return items.map((i) => ({ ...i, read: read.has(i.id) }));
  } catch (err) {
    authLog("WARN", "account changes unavailable", { username: user.username, error: err.message });
    return null;
  }
}
