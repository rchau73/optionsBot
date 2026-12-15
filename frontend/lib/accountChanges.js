// Changes to your account (#1077, E7): when someone else resets a person's
// password, sets it with a reset link, changes their role or signs out every
// session of theirs, the bell tells that person (Needs you) until they open
// Active sessions. Pure: the server (lib/accountChangesServer.js) reads the
// audit lines and words them with these functions. No new store: the audit
// trail is the source, read for the signed-in username only.

import { formatDateTime } from "./format";

/** The audit actions that are changes to a person's account made by someone else. */
export const ACCOUNT_CHANGE_ACTIONS = ["password_reset", "password_reset_by_link", "role_changed", "signed_out_everywhere"];

/** The most items the bell lists, newest first (lib/accountChangesServer.js). */
export const MAX_ACCOUNT_CHANGES = 5;

/** What every item ends with: what to do about a change the person did not make. */
export const NOT_EXPECTED = "If you did not expect this, tell an admin.";

const ROLE_ARTICLES = { admin: "an admin", manager: "a manager", user: "a user" };
const USERNAME = /^[a-z0-9._-]{1,64}$/;

/** "an admin (ana)"; a role or name that is not a known shape reads "someone". */
function actorPhrase(role, name) {
  const who = ROLE_ARTICLES[role];
  if (!who) return "someone";
  return USERNAME.test(name ?? "") ? `${who} (${name})` : who;
}

const capital = (s) => s.charAt(0).toUpperCase() + s.slice(1);
const roleWord = (r) => (Object.hasOwn(ROLE_ARTICLES, r) ? r : "another role");

/**
 * Whether an audit line is a change to `username`'s account made by someone
 * else: an admin action naming them as `target` (not their own action), or a
 * reset by link on their own row (`username`, made by the link's creator).
 */
export function isAccountChangeFor(entry, username) {
  if (!entry || typeof entry !== "object" || !username) return false;
  if (!ACCOUNT_CHANGE_ACTIONS.includes(entry.action)) return false;
  if (!Number.isFinite(Date.parse(entry.time))) return false;
  if (entry.action === "password_reset_by_link") return entry.username === username;
  return entry.target === username && entry.username !== username;
}

/** The title and text of a change, in plain words: what changed, who did it (name and role) and when. */
function words(entry) {
  const when = formatDateTime(entry.time);
  switch (entry.action) {
    case "password_reset":
      return { title: "Your password was reset", text: `${capital(actorPhrase(entry.role, entry.username))} reset your password on ${when}.` };
    case "password_reset_by_link":
      // Only admins make reset links (lib/auth/routeRoles.js); the line names the link's creator in `by`.
      return { title: "Your password was reset with a link", text: `A reset link from ${actorPhrase("admin", entry.by)} was used to set your password on ${when}.` };
    case "role_changed":
      return {
        title: "Your role changed",
        text: `Your role changed from ${roleWord(entry.from)} to ${roleWord(entry.to)} on ${when}. It was done by ${actorPhrase(entry.role, entry.username)}.`,
      };
    default:
      return { title: "All your sessions were signed out", text: `${capital(actorPhrase(entry.role, entry.username))} signed out all your sessions on ${when}.` };
  }
}

/**
 * An account change (an audit line passing isAccountChangeFor) as the bell's
 * Needs you item. Its id is the action and the line's time, so each change is
 * read once. Never a token, a link, a password or an address: only the
 * action, the actor's name and role, the roles and the time are used.
 */
export function accountChangeItem(entry) {
  const { title, text } = words(entry);
  return {
    id: `account:${entry.action}:${Date.parse(entry.time)}`,
    kind: "account_change",
    change: entry.action,
    ts: new Date(Date.parse(entry.time)).toISOString(),
    title,
    text: `${text} ${NOT_EXPECTED}`,
  };
}

/**
 * Where the person's list starts (ms): their previous sign-in, never before
 * their account was made (a username used before, then deleted, belonged to
 * someone else). A first sign-in starts at the account's creation.
 */
export function accountChangesSince({ previousSignInSec = null, createdAtSec = null } = {}) {
  return Math.max(previousSignInSec ?? 0, createdAtSec ?? 0) * 1000;
}
