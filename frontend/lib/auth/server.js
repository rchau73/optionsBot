// Server-side only: the monitor's one AuthService (database opened once,
// first admin created on first use) and the helpers the routes share.
import path from "node:path";
import { AuthService } from "./service";
import { AuthStore } from "./store";
import { auditPath, fileAudit } from "./audit";
import { readAccounts } from "./accountLinks";
import { analyticsSalt, eventsPath } from "../analytics/config.js";
import { userEventsEraser } from "../analytics/retention.js";
import { exitCounter, exitCountsEnabled, exitCountsPath } from "../analytics/exitCounter.js";
import { ACCESS_COOKIE, authKey, readCookie, roleRequired, sessionRequired } from "./tokens";

/** AUTH_DB_PATH, default data/monitor/auth.db (a volume of its own in compose). */
export function authDbPath(raw = process.env.AUTH_DB_PATH) {
  return raw || path.join(process.cwd(), "data", "monitor", "auth.db");
}

// Kept on globalThis so dev-mode reloads reuse one database handle.
const KEY = Symbol.for("optionsbot.monitor.auth");

/** The shared AuthService; rejects when AUTH_SECRET is missing or short. */
export function getAuth() {
  globalThis[KEY] ??= (async () => {
    const db = authDbPath();
    const service = new AuthService({
      store: await AuthStore.open(db),
      key: authKey(),
      audit: fileAudit(auditPath(db)),
      deleteEvents: userEventsEraser(eventsPath(db), analyticsSalt()),
      countExit: exitCountsEnabled() && exitCountsPath(db) ? exitCounter(exitCountsPath(db)) : null,
    });
    await service.bootstrapAdmin();
    return service;
  })().catch((err) => {
    globalThis[KEY] = undefined;
    throw err;
  });
  return globalThis[KEY];
}

/** Drops the shared instance (tests). */
export function resetAuth() {
  globalThis[KEY] = undefined;
}

/** The client's IP as Next's server forwards it (first X-Forwarded-For entry). */
export function clientIp(request) {
  const fwd = request.headers.get("x-forwarded-for");
  return (fwd?.split(",")[0] || request.headers.get("x-real-ip") || "unknown").trim();
}

/** True for a same-origin request (Origin header matches Host). */
export function sameOrigin(request) {
  const origin = request.headers.get("origin");
  const host = request.headers.get("host");
  if (!origin || !host) return false;
  try {
    return new URL(origin).host === host;
  } catch {
    return false;
  }
}

/**
 * For a state-changing route: the person behind the request, re-read from the
 * database (live session, existing user, current role ≥ need — never the
 * token's word alone, #171). → { auth, user, sid } or { response } (401 / 403 / 503)
 * to return as is.
 */
export async function requireRole(request, need) {
  let auth;
  try {
    auth = await getAuth();
  } catch {
    return { response: Response.json({ error: "sign-in is unavailable: see the monitor's logs" }, { status: 503 }) };
  }
  const r = await auth.actingUser(readCookie(request, ACCESS_COOKIE), need);
  if (r.ok) return { auth, user: r.user, sid: r.sid };
  return { response: r.status === 403 ? roleRequired(need) : sessionRequired() };
}

/**
 * For a state-changing route that targets a bot, after requireRole: a 403
 * response with the reason in plain words when `user` is a manager linked to
 * other accounts than the bot's (#760), else null. The bot is not called and
 * nothing is audited on a refusal.
 */
export function refuseOtherAccount(auth, user, bot) {
  const problem = auth.accountRefusal(user, bot, readAccounts);
  return problem ? Response.json({ error: problem }, { status: 403 }) : null;
}

/** The signed-in user of a request, or null (state-changing routes check it again behind proxy.js). */
export async function sessionUser(request) {
  try {
    return await (await getAuth()).user(readCookie(request, ACCESS_COOKIE));
  } catch {
    return null;
  }
}
