// Server-side only: the assistant's shared pieces for its routes (#191) — the
// help index (built once from content/help-index.json), the rate limiter and
// the model client. Kept on globalThis so dev-mode reloads reuse them; tests
// swap the model with setAssistantModel.
import helpIndex from "@/content/help-index.json";
import { authLog } from "@/lib/auth/log";
import { roleAtLeast } from "@/lib/auth/roles";
import { configuredBots } from "@/lib/bots";
import { compareDir } from "@/lib/compare";
import { listRuns } from "@/lib/lab";
import { pendingRequests, queueDir, readRequests } from "@/lib/labrequests";
import { QuestionLimiter } from "./limit";
import { anthropicClient } from "./model";
import { HelpIndex } from "./search";
import {
  JOURNAL_CACHE_MS,
  JOURNAL_DAYS,
  LAB_CACHE_MS,
  LIVE_CACHE_MS,
  PERF_CACHE_MS,
  accessPassages,
  balancePassage,
  bookPassage,
  explainPassages,
  hedgePassage,
  journalPassages,
  labPassages,
  livePassages,
  perfPassages,
  pnlPassages,
  worstCasePassage,
} from "./service";

const KEY = Symbol.for("optionsbot.monitor.assistant");
// A week of orders.log is read back by the bot: allow it more than a ring read.
const JOURNAL_TIMEOUT_MS = 5000;
// The live routes are built from memory: a slow answer means the bot is in trouble.
const LIVE_TIMEOUT_MS = 3000;

function shared() {
  globalThis[KEY] ??= { index: null, limiter: new QuestionLimiter(), model: undefined, journals: new Map(), lives: new Map(), perfs: new Map(), hedges: new Map(), summaries: new Map(), balances: new Map(), lab: null };
  return globalThis[KEY];
}

export function assistantIndex() {
  const s = shared();
  s.index ??= new HelpIndex(helpIndex.chunks);
  return s.index;
}

export function assistantLimiter() {
  return shared().limiter;
}

/** The model client, or null when ANTHROPIC_API_KEY is not set. */
export function assistantModel() {
  const s = shared();
  return s.model === undefined ? anthropicClient() : s.model;
}

/** Tests: a fake model (undefined = back to the real client), a fresh limiter and no cached journal, live, performance, hedge, summary, balance or lab data. */
export function setAssistantModel(model) {
  const s = shared();
  s.model = model;
  s.limiter = new QuestionLimiter();
  s.journals = new Map();
  s.lives = new Map();
  s.perfs = new Map();
  s.hedges = new Map();
  s.summaries = new Map();
  s.balances = new Map();
  s.lab = null;
}

/** GET <bot>/<path> as JSON; throws on a failed read or a non-2xx answer. */
async function readBot(target, path) {
  const res = await fetch(`${target.url}${path}`, { cache: "no-store", signal: AbortSignal.timeout(LIVE_TIMEOUT_MS) });
  if (!res.ok) throw new Error(`${path}: status ${res.status}`);
  return res.json();
}

/**
 * A configured bot's page routes (#427): its /api/status, /api/positions and
 * /api/strangles/payoff, read together and kept LIVE_CACHE_MS per bot — the
 * live passages and the book passage (#719) read the same answers. Without
 * the payoff it is null; without status or positions → { error } with a
 * WARN (not cached: the next question tries again). null for a bot that is
 * not configured.
 */
async function botPages(bot, nowMs) {
  const target = configuredBots().find((b) => b.name === bot);
  if (!target) return null;
  const s = shared();
  const cached = s.lives.get(bot);
  if (cached && nowMs - cached.at < LIVE_CACHE_MS) return cached.pages;
  try {
    const [status, positions, payoff] = await Promise.all([
      readBot(target, "/api/status"),
      readBot(target, "/api/positions"),
      readBot(target, "/api/strangles/payoff").catch((err) => {
        authLog("WARN", "assistant: bot payoff unavailable", { component: "assistant", bot, error: err.message });
        return null;
      }),
    ]);
    const pages = { status, positions, payoff };
    s.lives.set(bot, { at: nowMs, pages });
    return pages;
  } catch (err) {
    authLog("WARN", "assistant: bot live data unavailable", { component: "assistant", bot, error: err.message });
    return { error: err.message };
  }
}

/**
 * A configured bot's live page data (#427) as passages (livePassages), from
 * botPages. Without the payoff the exit lines read "unknown"; without status
 * or positions the bot is down → [] (the help and the journal still answer).
 * null for a bot that is not configured.
 */
export async function botLive(bot, nowMs = Date.now()) {
  const pages = await botPages(bot, nowMs);
  if (!pages) return null;
  if (pages.error) return [];
  // Built once per read, so a cached read hands back the same passages.
  pages.live ??= livePassages(bot, pages);
  return pages.live;
}

/**
 * A configured bot's book now (#719) as one passage (bookPassage), from
 * botPages and the journal passages of the same question (botJournal): a bot
 * that does not answer gets the passage that says its book is unknown and
 * why, so the answer invents no reason. null for a bot that is not configured.
 */
export async function botBook(bot, journal = [], nowMs = Date.now()) {
  const pages = await botPages(bot, nowMs);
  if (!pages) return null;
  if (pages.error) return [bookPassage(bot, { error: "the bot's status route did not answer" })];
  return [bookPassage(bot, { status: pages.status, positions: pages.positions, journal })];
}

/**
 * A configured bot's futures hedge now (#877) as one passage (hedgePassage),
 * from its GET /api/hedge, read once and kept LIVE_CACHE_MS per bot, and the
 * journal passages of the same question (botJournal). A bot that does not
 * answer gets the passage that says the hedge is unknown and why, with a WARN
 * (not cached: the next question tries again). null for a bot that is not
 * configured.
 */
export async function botHedge(bot, journal = [], nowMs = Date.now()) {
  const target = configuredBots().find((b) => b.name === bot);
  if (!target) return null;
  const s = shared();
  const cached = s.hedges.get(bot);
  let route = cached && nowMs - cached.at < LIVE_CACHE_MS ? cached.route : null;
  if (!route) {
    try {
      route = await readBot(target, "/api/hedge");
      s.hedges.set(bot, { at: nowMs, route });
    } catch (err) {
      authLog("WARN", "assistant: bot hedge unavailable", { component: "assistant", bot, error: err.message });
      return [hedgePassage(bot, { error: "the bot's hedge route did not answer", nowMs })];
    }
  }
  return [hedgePassage(bot, { route, journal, nowMs })];
}

/**
 * A configured bot's worst case now (#983) as one passage (worstCasePassage),
 * from its GET /api/summary, read once and kept LIVE_CACHE_MS per bot. A bot
 * that does not answer gets the passage that says the worst case is unknown
 * and why, with a WARN (not cached: the next question tries again). null for
 * a bot that is not configured.
 */
export async function botWorstCase(bot, nowMs = Date.now()) {
  const target = configuredBots().find((b) => b.name === bot);
  if (!target) return null;
  const s = shared();
  const cached = s.summaries.get(bot);
  let summary = cached && nowMs - cached.at < LIVE_CACHE_MS ? cached.summary : null;
  if (!summary) {
    try {
      summary = await readBot(target, "/api/summary");
      s.summaries.set(bot, { at: nowMs, summary });
    } catch (err) {
      authLog("WARN", "assistant: bot summary unavailable", { component: "assistant", bot, error: err.message });
      return [worstCasePassage(bot, { error: "the bot's summary route did not answer", nowMs })];
    }
  }
  return [worstCasePassage(bot, { summary, nowMs })];
}

/**
 * A configured bot's account balance now (#1097) as one passage
 * (balancePassage), from its GET /api/balance — the Overview balance card's
 * route — read once and kept LIVE_CACHE_MS per bot. A bot that does not
 * answer gets the passage that says the balance is unknown and why, with a
 * WARN (not cached: the next question tries again). null for a bot that is
 * not configured.
 */
export async function botBalance(bot, nowMs = Date.now()) {
  const target = configuredBots().find((b) => b.name === bot);
  if (!target) return null;
  const s = shared();
  s.balances ??= new Map(); // a cache made before #1097 by a dev-mode reload
  const cached = s.balances.get(bot);
  let balance = cached && nowMs - cached.at < LIVE_CACHE_MS ? cached.balance : null;
  if (!balance) {
    try {
      balance = await readBot(target, "/api/balance");
      s.balances.set(bot, { at: nowMs, balance });
    } catch (err) {
      authLog("WARN", "assistant: bot balance unavailable", { component: "assistant", bot, error: err.message });
      return [balancePassage(bot, { error: "the bot's balance route did not answer", nowMs })];
    }
  }
  return [balancePassage(bot, { balance, nowMs })];
}

/**
 * A configured bot's performance over the last 7 and 30 days (#648) as
 * passages (perfPassages): /api/performance?range=7d and ?range=30d, read
 * together and kept PERF_CACHE_MS per bot. A bot that does not answer
 * either → [] with a WARN (not cached: the help, the live data and the
 * journal still answer). null for a bot that is not configured.
 */
export async function botPerformance(bot, nowMs = Date.now()) {
  const target = configuredBots().find((b) => b.name === bot);
  if (!target) return null;
  const s = shared();
  const cached = s.perfs.get(bot);
  if (cached && nowMs - cached.at < PERF_CACHE_MS) return cached.passages;
  try {
    const [perf7, perf30] = await Promise.all([readBot(target, "/api/performance?range=7d"), readBot(target, "/api/performance?range=30d")]);
    const passages = perfPassages(bot, perf7, perf30);
    s.perfs.set(bot, { at: nowMs, passages });
    return passages;
  } catch (err) {
    authLog("WARN", "assistant: bot performance unavailable", { component: "assistant", bot, error: err.message });
    return [];
  }
}

/**
 * The asking person's own access (#911) as passages (accessPassages): their
 * session role and, for a manager, the account ids linked to them — read for
 * that person only (auth.store.accountLinks of their own id), never anyone
 * else's row, and no username or email. A manager's links read that fails →
 * [] with a WARN: a manager's passages without their links would say they act
 * on every account, which may be wrong.
 */
export function myAccess(auth, user) {
  let links = [];
  if (user?.role === "manager") {
    try {
      links = auth.store.accountLinks(user.id);
    } catch (err) {
      authLog("WARN", "assistant: account links unavailable", { component: "assistant", error: err.message });
      return [];
    }
  }
  return accessPassages({ role: user?.role, links });
}

/**
 * The lab's latest comparisons (#742) as passages (labPassages), for a
 * manager or an admin only — the roles of /api/lab/runs; anyone else gets []
 * and nothing is read. The run list and the requests not run yet are read
 * from COMPARE_DIR as /api/lab/runs reads them, kept LAB_CACHE_MS (the same
 * for every manager); a read that fails → [] with a WARN (not cached).
 */
export function labRuns(user, nowMs = Date.now()) {
  if (!roleAtLeast(user?.role, "manager")) return [];
  const s = shared();
  if (s.lab && nowMs - s.lab.at < LAB_CACHE_MS) return s.lab.passages;
  try {
    const dir = compareDir();
    const { runs, skipped } = listRuns(dir);
    if (skipped.length) authLog("WARN", "assistant: lab runs unreadable", { component: "assistant", ids: skipped });
    const requests = pendingRequests(
      readRequests(queueDir(dir)),
      runs.map((r) => r.id),
      nowMs,
    );
    const passages = labPassages({ runs, requests });
    s.lab = { at: nowMs, passages };
    return passages;
  } catch (err) {
    authLog("WARN", "assistant: lab runs unavailable", { component: "assistant", error: err.message });
    return [];
  }
}

/**
 * A configured bot's journal of the last JOURNAL_DAYS and the whole history
 * of the instruments it holds (/api/journal?held=1, #417, #427) as
 * passages, kept JOURNAL_CACHE_MS per bot (one read a minute, not one per
 * question); [] when the bot is unreachable (the question is still answered
 * from the help, WARN logged; not cached, so the next question tries again).
 * null for a bot that is not configured.
 */
export async function botJournal(bot, nowMs = Date.now()) {
  const target = configuredBots().find((b) => b.name === bot);
  if (!target) return null;
  const s = shared();
  const cached = s.journals.get(bot);
  if (cached && nowMs - cached.at < JOURNAL_CACHE_MS) return cached.passages;
  try {
    const res = await fetch(`${target.url}/api/journal?days=${JOURNAL_DAYS}&held=1`, {
      cache: "no-store",
      signal: AbortSignal.timeout(JOURNAL_TIMEOUT_MS),
    });
    if (!res.ok) throw new Error(`status ${res.status}`);
    const body = await res.json();
    const passages = journalPassages(bot, body.items, body.held);
    s.journals.set(bot, { at: nowMs, passages });
    return passages;
  } catch (err) {
    authLog("WARN", "assistant: bot journal unavailable", { component: "assistant", bot, error: err.message });
    return [];
  }
}

/**
 * A configured bot's P&L history of the last day (GET /api/pnl/history) as
 * passages for a report's request check (#409); [] when the bot is
 * unreachable (the check runs on the help and the journal, WARN logged).
 */
export async function botPnl(bot) {
  const target = configuredBots().find((b) => b.name === bot);
  if (!target) return [];
  try {
    const res = await fetch(`${target.url}/api/pnl/history?range=1d`, {
      cache: "no-store",
      signal: AbortSignal.timeout(JOURNAL_TIMEOUT_MS),
    });
    if (!res.ok) throw new Error(`status ${res.status}`);
    return pnlPassages(bot, (await res.json()).points);
  } catch (err) {
    authLog("WARN", "assistant: bot P&L history unavailable", { component: "assistant", bot, error: err.message });
    return [];
  }
}

/**
 * The facts the journal recorded about one event of a configured bot
 * (GET /api/explain?seq=, #314) as passages — the panel's "Why?" on a trade.
 * [] when the bot is unreachable or the event left its recent history (the
 * question is still answered from the latest journal and the help).
 */
export async function botExplain(bot, seq) {
  const target = configuredBots().find((b) => b.name === bot);
  if (!target) return [];
  try {
    const res = await fetch(`${target.url}/api/explain?seq=${seq}`, {
      cache: "no-store",
      signal: AbortSignal.timeout(JOURNAL_TIMEOUT_MS),
    });
    if (!res.ok) throw new Error(`status ${res.status}`);
    return explainPassages(bot, await res.json());
  } catch (err) {
    authLog("WARN", "assistant: event facts unavailable", { component: "assistant", bot, seq, error: err.message });
    return [];
  }
}
