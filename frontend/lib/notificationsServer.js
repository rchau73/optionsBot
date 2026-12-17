// Server-side only: the notification bell's list for one signed-in person
// and the page's bot (#447). Reads what already exists — the NPS due rule on
// the user's row (#446), the person's requests and their review status
// (#409), the sign-in summary (#803), the changes to the person's account
// in the audit trail (#1077), the bot's recent journal events (/api/events, with their plain
// sentence) and the release notes — and the person's read marks and
// settings in auth.db. Stores no item: the list is rebuilt on every read.
// An admin's list also has the latest weekly usage report's engagement
// alerts (#1113).
import path from "node:path";
import { accountChangeItems } from "@/lib/accountChangesServer";
import { auditPath } from "@/lib/auth/audit";
import { authDbPath } from "@/lib/auth/server";
import { authLog } from "@/lib/auth/log";
import { losingWeek, npsNotDueReason } from "@/lib/analytics/nps";
import { myRequests, readLines, requestsPath, statusPath } from "@/lib/assistant/requests";
import { configuredBots } from "@/lib/bots";
import { analyticsSalt } from "@/lib/analytics/config";
import { listWeeks, readReport, reportsDir } from "@/lib/analytics/reports";
import { REPORT_ENVS } from "@/lib/analytics/usageView";
import { engagementItem } from "@/lib/engagementAlert";
import { botEventItem, buildNotifications, releaseItem, requestItem, settingsOf, surveyItem } from "@/lib/notifications";
import { readReleaseNotes } from "@/lib/releases";
import { securityItem } from "@/lib/signInSummary";

const TIMEOUT_MS = 2000;
/** The bot keeps its last 500 journal events in memory (orders.RecentEvents); all are read. */
const EVENT_LIMIT = 500;

/** GET <bot url>/api/<endpoint> as JSON; throws on a failure or a non-2xx answer. */
async function botJson(bot, endpoint) {
  const res = await fetch(`${bot.url}/api/${endpoint}`, { cache: "no-store", signal: AbortSignal.timeout(TIMEOUT_MS) });
  if (!res.ok) throw new Error(`${res.status}`);
  return res.json();
}

/**
 * Whether the survey item is listed: #446's rule on the user's row, then the
 * losing-week rule on the sign of each bot's last 7 days (read here, never
 * stored) — the same two rules the Ask button's badge uses.
 */
async function surveyDue(state, nowMs, getJson) {
  if (!state || npsNotDueReason(state, nowMs) !== null) return false;
  const performances = await Promise.all(configuredBots().map((b) => getJson(b, "performance?range=7d").catch(() => null)));
  return !losingWeek(performances);
}

/** The page's bot's journal events → { items, error } (error: why they could not be read, the rest still listed). */
async function botItems(botName, getJson) {
  const bot = configuredBots().find((b) => b.name === botName);
  if (!bot) return { items: [], error: null };
  try {
    const { events } = await getJson(bot, `events?since=0&limit=${EVENT_LIMIT}`);
    return { items: (Array.isArray(events) ? events : []).map((ev) => botEventItem(bot.name, ev)), error: null };
  } catch (e) {
    authLog("WARN", "notifications: bot events unreadable", { component: "notifications", bot: bot.name, error: e.message });
    return { items: [], error: `bot ${bot.name} is unreachable` };
  }
}

/**
 * The latest weekly usage report of this monitor's environment
 * (MONITOR_DEPLOYMENT), as cmd/usage wrote it, or null: analytics off, no
 * environment, or no report yet.
 */
export async function latestUsageReport(env = process.env.MONITOR_DEPLOYMENT ?? null) {
  if (!analyticsSalt() || !REPORT_ENVS.includes(env)) return null;
  const dir = path.join(reportsDir(), env);
  const week = (await listWeeks(dir)).at(-1);
  if (!week) return null;
  return (await readReport(dir, week))?.report ?? null;
}

/**
 * The engagement alert (#1113) for an admin, or null: never for a manager
 * or a user, whose list does not change. An unreadable report is logged and
 * leaves the rest of the list as it is.
 */
async function engagementAlertItem(user, readLatest) {
  if (user?.role !== "admin") return null;
  const env = process.env.MONITOR_DEPLOYMENT ?? null;
  try {
    return engagementItem(await readLatest(env), env);
  } catch (e) {
    authLog("WARN", "notifications: usage report unreadable", { component: "notifications", env, error: e.message });
    return null;
  }
}

/**
 * Every item of the person's list before their read marks and settings
 * apply → { items, errors }. bot: the page's bot (null: no bot updates).
 * auth: the AuthService, for the sign-in summary's item (null: none).
 * auditFile: the audit trail the account changes are read from (null: none).
 * readLatest: the latest usage report of an environment (the admin's engagement alert).
 */
export async function collectItems({ store, auth = null, user, bot = null, nowMs, getJson = botJson, auditFile = auditPath(authDbPath()), readLatest = latestUsageReport }) {
  const errors = {};
  const items = [];

  // A weekly figure fell past the usage report's threshold (#1113): admins only.
  items.push(await engagementAlertItem(user, readLatest));

  // Wrong passwords since the previous sign-in (#803): one item until Active sessions is opened.
  if (auth) items.push(securityItem(auth.signInSummary(user), nowMs));

  // Changes to the account made by someone else (#1077): one item each until Active sessions is opened.
  try {
    items.push(...(await accountChangeItems({ file: auditFile, user, state: store.signInState(user.id) })));
  } catch (e) {
    authLog("WARN", "notifications: account changes unreadable", { component: "notifications", username: user.username, error: e.message });
    errors.account_changes = "the changes to your account could not be read";
  }

  const state = store.npsState(user.id);
  if (await surveyDue(state, nowMs, getJson)) items.push(surveyItem(state.lastShownSec, nowMs));

  const file = requestsPath(authDbPath());
  if (file) items.push(...myRequests(readLines(file), readLines(statusPath(file)), user.username).map(requestItem));

  const events = await botItems(bot, getJson);
  items.push(...events.items);
  if (events.error) errors.bot_events = events.error;

  items.push(...readReleaseNotes().map(releaseItem));
  return { items: items.filter(Boolean), errors };
}

/**
 * The person's view: { items, needs_you, settings, errors } — read marks and
 * settings from auth.db, so every device of theirs shows the same.
 */
export async function notificationsView({ store, auth = null, user, bot = null, nowMs, getJson = botJson, auditFile = auditPath(authDbPath()), readLatest = latestUsageReport }) {
  const { items, errors } = await collectItems({ store, auth, user, bot, nowMs, getJson, auditFile, readLatest });
  const stored = store.notificationSettings(user.id);
  const view = buildNotifications(items, { readIds: store.notificationReads(user.id), settings: stored }, nowMs);
  return { ...view, settings: settingsOf(stored), errors };
}
