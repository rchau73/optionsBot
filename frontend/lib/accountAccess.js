// The Account page's "Accounts you can act on" card in words (#968): which
// exchange accounts the signed-in person may act on, from the `access` field
// of GET /api/auth/security-summary (lib/auth/accountLinks.js ownAccess).
// Client-safe: no server import.

export const ACCESS_TITLE = "Accounts you can act on";
export const ACCESS_LOADING = "Reading your accounts…";
export const ACCESS_ERROR = "We could not read your accounts. Try again.";
export const ACCESS_ALL = "All accounts.";
export const ACCESS_NO_LINKS = "All accounts (no links set).";
export const ACCESS_LINKED_NOTE = "Actions on any other account are refused. An admin changes this on the Users page.";
export const ACCESS_USER = "You can look, not change. Ask a manager or an admin.";

/**
 * What the card says for `access` ({ role, accounts: [{ account_id, name }] }):
 * { accounts: [name], lines: [sentence] }, or null when the read is not
 * usable (missing, unknown role, malformed accounts) — the card then shows
 * ACCESS_ERROR, never a guess.
 */
export function accessWords(access) {
  if (!access || typeof access !== "object" || !Array.isArray(access.accounts)) return null;
  const names = access.accounts.map((a) => (typeof a?.name === "string" && a.name ? a.name : a?.account_id));
  if (!names.every((n) => typeof n === "string" && n)) return null;
  switch (access.role) {
    case "admin":
      return { accounts: [], lines: [ACCESS_ALL] };
    case "manager":
      return names.length > 0 ? { accounts: names, lines: [ACCESS_LINKED_NOTE] } : { accounts: [], lines: [ACCESS_NO_LINKS] };
    case "user":
      return { accounts: [], lines: [ACCESS_USER] };
    default:
      return null;
  }
}
