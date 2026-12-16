import { authDbPath, requireRole, sameOrigin } from "@/lib/auth/server";
import { authLog } from "@/lib/auth/log";
import { assistantLogPath } from "@/lib/assistant/log";
import { QUESTIONS_PER_HOUR } from "@/lib/assistant/limit";
import { assistantIndex, assistantLimiter, assistantModel, botBalance, botBook, botExplain, botHedge, botJournal, botLive, botPerformance, botPnl, botWorstCase, labRuns, myAccess } from "@/lib/assistant/server";
import { answerQuestion, asksAboutAccess, asksAboutBalance, asksAboutHedge, asksAboutIdle, asksAboutLab, asksAboutResults, asksAboutWorstCase, mergePassages, retrievalQuestion, validPreviousQuestion, validQuestion } from "@/lib/assistant/service";

export const dynamic = "force-dynamic";

const MAX_BODY = 2048;
const NO_STORE = { "Cache-Control": "no-store" };

/** Why the assistant is off in this environment, or null when it is on. */
function offReason() {
  if (!assistantModel()) return "the assistant is off: ANTHROPIC_API_KEY is not set";
  if (!assistantLogPath(authDbPath())) return "the assistant is off: no log file (ASSISTANT_LOG_PATH)";
  return null;
}

/**
 * The assistant panel's state (#408): GET /api/assistant → { enabled,
 * remaining, per_hour } for the signed-in person; 503 { enabled: false,
 * error } while the assistant is off, so the Ask button can say so before
 * anyone asks. Counts nothing.
 */
export async function GET(request) {
  const { user, response } = await requireRole(request, "user");
  if (response) return response;
  const off = offReason();
  if (off) return Response.json({ enabled: false, error: off }, { status: 503, headers: NO_STORE });
  const remaining = assistantLimiter().remaining(user.id, Date.now());
  return Response.json({ enabled: true, remaining, per_hour: QUESTIONS_PER_HOUR }, { headers: NO_STORE });
}

/**
 * The help assistant (#191, E10): POST /api/assistant {"question", "bot"?,
 * "seq"?, "previous_question"?} from a signed-in person (any role, re-read from the user database;
 * 401 without a session). Answers from the help index and, with "bot", that
 * bot's live page data (#427: open legs, the market now) and its journal
 * facts (the last week and its held legs' whole history), and for a question
 * about results its 7- and 30-day performance (#648), for a question about
 * an idle book or unused margin its book now (#719), for a question about the
 * futures hedge or the perpetual its hedge now (#877), for a question about
 * what could be lost now its modelled worst case (#983); for a manager's or an
 * admin's question about a comparison, with or without "bot", the lab's
 * latest runs and requests (#742, percentages only); for a question about
 * access, the person's own role and what it may do (#911, myAccess); with "seq" too (the panel's "Why?" on a trade,
 * #408) also the facts the journal recorded about that event
 * (GET /api/explain). The answer must cite them, else it is replaced by
 * "I don't know" (no citation) or the fallback reply (advice, forecast, a
 * number from nowhere). A question that reads as a bug report or a wish runs
 * the request check instead (#409, lib/assistant/request.js; with "bot" the
 * bot's last day of P&L history is a source too): needs_info with the
 * checklist, answered, or a draft the person may send with
 * POST /api/assistant/requests — nothing is queued here.
 * "previous_question" (#1073: the person's preceding question in this tab, a
 * string of at most 500 characters, else 400) joins a short follow-up's
 * retrieval only (retrievalQuestion); the model never sees it.
 * Every question is logged in data/monitor/assistant.jsonl.
 * Off (503) until ANTHROPIC_API_KEY is in the monitor's .env; a person may
 * ask QUESTIONS_PER_HOUR an hour (429 with Retry-After). Every answer carries
 * `remaining`, the questions left this hour.
 */
export async function POST(request) {
  const { auth, user, response } = await requireRole(request, "user");
  if (response) return response;
  if (!sameOrigin(request)) return Response.json({ error: "cross-origin request refused" }, { status: 403 });
  if (!(request.headers.get("content-type") ?? "").startsWith("application/json")) {
    return Response.json({ error: "JSON body required" }, { status: 415 });
  }

  const off = offReason();
  if (off) return Response.json({ error: off }, { status: 503 });
  const model = assistantModel();
  const file = assistantLogPath(authDbPath());

  const text = await request.text();
  if (text.length > MAX_BODY) return Response.json({ error: "question too large" }, { status: 413 });
  let body;
  try {
    body = JSON.parse(text);
  } catch {
    body = null;
  }
  const valid = validQuestion(body);
  if (valid.error) return Response.json({ error: valid.error }, { status: 400 });
  // The person's preceding question in this tab (#1073): retrieval only, never the prompt.
  const prev = validPreviousQuestion(body);
  if (prev.error) return Response.json({ error: prev.error }, { status: 400 });
  const bot = body.bot ?? null;
  if (bot !== null && typeof bot !== "string") return Response.json({ error: "bot must be a bot's name" }, { status: 400 });
  const seq = body.seq ?? null;
  if (seq !== null && (bot === null || !Number.isSafeInteger(seq) || seq <= 0)) {
    return Response.json({ error: "seq must be a journal sequence number, with bot" }, { status: 400 });
  }

  const limiter = assistantLimiter();
  const wait = limiter.take(user.id, Date.now());
  if (wait > 0) {
    return Response.json(
      { error: "too many questions: try again later", retry_after: wait, remaining: 0 },
      { status: 429, headers: { "Retry-After": String(wait), ...NO_STORE } },
    );
  }
  let journal = [];
  let live = [];
  let perf = [];
  let book = [];
  let hedge = [];
  let worstCase = [];
  let balance = [];
  // A follow-up's triggers read the previous question's words too (#1073): "and this month?" after a results question reads the performance.
  const about = retrievalQuestion(valid.question, prev.previous, assistantIndex()).text;
  if (bot !== null) {
    // The performance figures are read only for a question about results (#648).
    const results = asksAboutResults(about);
    [journal, live, perf] = await Promise.all([botJournal(bot), botLive(bot), results ? botPerformance(bot) : []]);
    if (journal === null) return Response.json({ error: "unknown bot" }, { status: 404 });
    // The book now, only for a question about an idle book or unused margin (#719); the status read is botLive's, cached.
    if (asksAboutIdle(about)) book = (await botBook(bot, journal)) ?? [];
    // The futures hedge now, only for a question about the hedge or the perpetual (#877): one /api/hedge read, cached.
    if (asksAboutHedge(about)) hedge = (await botHedge(bot, journal)) ?? [];
    // The modelled worst case now, only for a question about what could be lost (#983): one /api/summary read, cached.
    if (asksAboutWorstCase(about)) worstCase = (await botWorstCase(bot)) ?? [];
    // The account balance and its changes net of transfers, only for a question about the balance (#1097): one /api/balance read, cached.
    if (asksAboutBalance(about)) balance = (await botBalance(bot)) ?? [];
    if (seq !== null) journal = mergePassages(await botExplain(bot, seq), journal);
  }
  // The lab's comparisons, only for a question about one and only for a manager or an admin (#742): labRuns reads nothing for anyone else.
  const lab = asksAboutLab(about) ? labRuns(user) : [];
  // The person's own role and what it may do, only for a question about access (#911): their session role and, for a manager, their own links.
  const access = asksAboutAccess(about) ? myAccess(auth, user) : [];

  const { status, body: out } = await answerQuestion({
    question: valid.question,
    previousQuestion: prev.previous,
    bot,
    journal,
    live: live ?? [],
    perf: perf ?? [],
    book,
    hedge,
    worstCase,
    balance,
    lab,
    access,
    reportPassages: async () => (bot !== null ? botPnl(bot) : []),
    // The one more try of a rejected answer is a model call too (#534): it counts, and is skipped when the hour's budget is spent.
    takeRetry: () => limiter.take(user.id, Date.now()) === 0,
    user,
    model,
    index: assistantIndex(),
    file,
  });
  // Ids and outcomes only: the question and the answer are in the review log.
  authLog(status === 200 ? "INFO" : "WARN", "assistant question", {
    component: "assistant",
    username: user.username,
    id: out.id ?? null,
    bot,
    seq,
    outcome: out.outcome ?? null,
    status,
  });
  const remaining = limiter.remaining(user.id, Date.now());
  return Response.json({ ...out, remaining }, { status, headers: NO_STORE });
}
