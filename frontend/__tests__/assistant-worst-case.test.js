/**
 * @jest-environment node
 */
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { POST as ask } from "@/app/api/assistant/route";
import { goldenInputs } from "@/lib/assistant/goldenrun";
import { check } from "@/lib/assistant/guard";
import { readAnswers } from "@/lib/assistant/log";
import { FALLBACK_REPLY, REFUSAL } from "@/lib/assistant/phrases";
import { assistantIndex, botWorstCase, setAssistantModel } from "@/lib/assistant/server";
import { LIVE_CACHE_MS, LIVE_TOKENS, answerQuestion, asksAboutWorstCase, passageTokens, worstCasePassage } from "@/lib/assistant/service";
import { citationHref } from "@/lib/assistantPanel";
import { signedIn, useTestAuth } from "@/test/auth";

// The assistant answers "what is the worst case right now?" from the bot's
// modelled one-day moves (#983): one live:<bot>/worst-case passage from
// GET /api/summary's worst_case, percentages only. The fixtures are the golden
// set's worst_case cases: invented testnet figures. A fake model: no test
// calls the model API.

const golden = fs
  .readFileSync(path.join(process.cwd(), "..", "docs", "product", "assistant", "golden.jsonl"), "utf8")
  .split("\n")
  .filter((l) => l.trim())
  .map((l) => JSON.parse(l));
const byId = Object.fromEntries(golden.map((q) => [q.id, q]));
const WORST_IDS = ["worst-case-hedged", "worst-case-held", "worst-case-nothing-held", "worst-case-unavailable"];
const [hedged, held, nothing, unavailable] = WORST_IDS.map((id) => byId[id]);
const NOW = Date.parse("2026-11-20T12:00:00Z");

const passageOf = (q) => goldenInputs(q).worstCase[0];
/** The held fixture's /api/summary answer with its worst_case patched. */
const heldSummary = (patch = {}) => ({ ...structuredClone(held.bot.summary), worst_case: { ...structuredClone(held.bot.summary.worst_case), ...patch } });

let dir, file;
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "assistant-worst-"));
  file = path.join(dir, "assistant.jsonl");
});
afterEach(() => {
  jest.restoreAllMocks();
  fs.rmSync(dir, { recursive: true, force: true });
});

function fakeModel(reply) {
  const m = { model: "fake", calls: [], ask: async (args) => (m.calls.push(args), structuredClone(reply)) };
  return m;
}

async function askGolden(q, reply = q.bot.answer, question = q.question) {
  const model = fakeModel(reply);
  const out = await answerQuestion({ question, ...goldenInputs(q), user: { username: "viewer", role: "user" }, model, index: assistantIndex(), file });
  return { out, sent: model.calls[0]?.passages ?? [] };
}

describe("the worst-case passage", () => {
  test("a book held: every scenario with its move and signed % of equity, the DVOL, and that it is a model, not a limit", () => {
    const p = passageOf(held);
    expect(p).toMatchObject({ id: "live:btc/worst-case", source: "live:btc", live: true });
    for (const s of [
      "Worst case now (read 20 Nov 12:00 UTC):",
      "This is a model of a one-day move (Black–Scholes on each leg's implied volatility), not a limit and not a forecast: a larger move can lose more",
      "DVOL used: 55. One daily standard deviation is 2.9 % of spot.",
      "a fall of 3 daily standard deviations (spot −8.6 %): −4.2 % of equity",
      "a fall of 2 daily standard deviations (spot −5.8 %): −1.9 % of equity",
      "no move (one day of time decay): +0.1 % of equity",
      "a rise of 2 daily standard deviations (spot +5.8 %): −1.5 % of equity",
      "a rise of 3 daily standard deviations (spot +8.6 %): −3.4 % of equity",
      "The worse of the two 3-deviation days is the fall: −4.2 % of equity.",
    ]) {
      expect(p.text).toContain(s);
    }
    expect(p.text).not.toContain("perpetual is open");
  });

  test("a perpetual open: the figures with it, and the options alone beside them", () => {
    const { text } = passageOf(hedged);
    expect(text).toContain("a rise of 3 daily standard deviations (spot +8.6 %): −5.9 % of equity");
    expect(text).toContain("The worse of the two 3-deviation days is the rise: −5.9 % of equity.");
    expect(text).toContain("A perpetual is open (short): the figures above include it, from its average price.");
    expect(text).toContain("The options alone, without the perpetual: the fall −4.2 % of equity, the rise −3.6 % of equity.");
  });

  test("Scenario: nothing held — says so, and gives no loss figure", () => {
    const { text } = passageOf(nothing);
    expect(text).toBe("Worst case now (read 20 Nov 12:00 UTC): no open position: the bot holds no option and no perpetual, so there is no modelled loss to give.");
    expect(text).not.toContain("%");
  });

  test("Scenario: summary unavailable — the bot's reason, no loss figure", () => {
    const { text } = passageOf(unavailable);
    expect(text).toBe("Worst case now (read 20 Nov 12:00 UTC): unavailable: no DVOL reading. No modelled figure can be given now.");
    expect(text).not.toContain("%");
  });

  test("the summary route does not answer — unknown, no figure", () => {
    expect(worstCasePassage("btc", { nowMs: NOW }).text).toBe("Worst case now: unknown: the bot's summary route did not answer. No modelled loss can be given now.");
  });

  test("equity unknown: each percentage is said to be unknown, never 0", () => {
    const wc = heldSummary().worst_case;
    for (const s of wc.scenarios) s.pct_of_equity = null;
    wc.down.pct_of_equity = null;
    wc.up.pct_of_equity = null;
    const { text } = worstCasePassage("btc", { summary: { ...held.bot.summary, worst_case: wc }, nowMs: NOW });
    expect(text).toContain("a fall of 3 daily standard deviations (spot −8.6 %): unknown as a share of equity (the equity was not read)");
    expect(text).not.toMatch(/[−+]?0 % of equity/);
  });

  test("a perpetual open with no option: still a worst case, not 'nothing held'", () => {
    const summary = { ...structuredClone(hedged.bot.summary), holding: { legs: 0 } };
    expect(worstCasePassage("btc", { summary, nowMs: NOW }).text).toContain("A perpetual is open (short)");
  });

  test("a SOL (USDC) bot: the moves, but no share of the account — its pct_of_equity is a coin quantity over USDC equity", () => {
    // The API's figure for a USDC bot is off by the coin's price (a 4 % loss reads ~0.03): never quoted.
    const pct = (v) => ({ pct_of_equity: v });
    const wc = structuredClone(hedged.bot.summary.worst_case);
    for (const s of wc.scenarios) Object.assign(s, pct(0.03));
    Object.assign(wc.down, pct(0.03));
    Object.assign(wc.up, pct(0.04));
    Object.assign(wc.hedge.options_down, pct(0.02));
    Object.assign(wc.hedge.options_up, pct(0.02));
    const summary = { ...structuredClone(hedged.bot.summary), underlying: "SOL", income: { unit: "USDC" }, worst_case: wc };
    const { text } = worstCasePassage("sol", { summary, nowMs: NOW });
    expect(text).not.toContain("% of equity");
    expect(text).not.toMatch(/0[.,]0\d/);
    expect(text).not.toContain("equity was not read");
    for (const s of [
      "Modelled one-day moves: a fall of 3 daily standard deviations (spot −8.6 %);",
      "no move (one day of time decay);",
      "The worse of the two 3-deviation days is the rise.",
      "The result as a share of the account is not yet available for a USDC account (SOL or XRP); the Worst case page shows the modelled results.",
      "A perpetual is open (short): the figures above include it, from its average price. The options alone, without the perpetual, are on the Worst case page.",
      "not a limit and not a forecast",
    ]) {
      expect(text).toContain(s);
    }
    // The bot's name alone is enough (an older summary without a unit).
    const older = { ...summary, underlying: undefined, income: undefined };
    expect(worstCasePassage("xrp", { summary: older, nowMs: NOW }).text).not.toContain("% of equity");
  });

  test("Scenario: no DVOL for SOL — the worst case names the chain ATM IV 30d, for XRP too and when unknown (#1027)", () => {
    const sol = { ...structuredClone(held.bot.summary), underlying: "SOL", income: { unit: "USDC" } };
    const solText = worstCasePassage("sol", { summary: sol, nowMs: NOW }).text;
    expect(solText).toContain(`chain ATM IV 30d used: ${sol.worst_case.dvol}.`);
    expect(solText).not.toContain("DVOL");
    // An older XRP summary (no underlying, no dvol): the bot's name decides.
    const xrp = { ...sol, underlying: undefined, income: undefined, worst_case: { ...sol.worst_case, dvol: undefined } };
    const xrpText = worstCasePassage("xrp", { summary: xrp, nowMs: NOW }).text;
    expect(xrpText).toContain("chain ATM IV 30d used: unknown.");
    expect(xrpText).not.toContain("DVOL");
    // BTC unchanged.
    expect(worstCasePassage("btc", { summary: held.bot.summary, nowMs: NOW }).text).toContain("DVOL used: 55.");
  });

  test("unavailable with no option held: the bot's reason, and nothing said about a perpetual", () => {
    const summary = { ...structuredClone(unavailable.bot.summary), holding: { legs: 0 } };
    const { text } = worstCasePassage("btc", { summary, nowMs: NOW });
    expect(text).toBe("Worst case now (read 20 Nov 12:00 UTC): unavailable: no DVOL reading. No modelled figure can be given now. The bot holds no option.");
    expect(text).not.toContain("perpetual");
  });

  test("unavailable without a reason, and no scenarios reported", () => {
    expect(worstCasePassage("btc", { summary: heldSummary({ available: false, reason: "" }), nowMs: NOW }).text).toContain("unavailable: the bot did not say why.");
    expect(worstCasePassage("btc", { summary: heldSummary({ scenarios: [] }), nowMs: NOW }).text).toContain("The five scenarios are not reported by this bot.");
  });

  test("Scenario: a live bot — the passage holds no coin or USD amount", () => {
    for (const q of [held, hedged]) {
      const { text } = passageOf(q);
      const wc = q.bot.summary.worst_case;
      const amounts = [...wc.scenarios.flatMap((s) => [s.result_coin, s.result_usd, s.spot]), wc.down.loss_usd, wc.up.loss_usd, wc.down.loss_coin, wc.hedge?.size_usd, wc.hedge?.avg_price]
        .filter((v) => typeof v === "number" && v !== 0)
        .map((v) => String(Math.abs(v)));
      for (const s of [...amounts, "80500", "3000", "USD", "BTC", "$", "coin"]) {
        expect([q.id, s, text.includes(s)]).toEqual([q.id, s, false]);
      }
    }
  });

  test("the budget holds: the longest worst-case passage takes at most a third of LIVE_TOKENS", () => {
    expect(passageTokens(passageOf(hedged))).toBeLessThanOrEqual(LIVE_TOKENS / 3);
  });

  test("the source chip links the bot's Worst case page", () => {
    expect(citationHref({ id: "live:btc/worst-case", source: "live:btc" })).toEqual({ href: "/worst-case?bot=btc", external: false });
  });
});

describe("Scenario: golden set", () => {
  test("four worst_case cases: hedged, held, nothing held, unavailable", () => {
    expect(golden.filter((q) => q.category === "worst_case").map((q) => q.id)).toEqual(WORST_IDS);
  });

  test("every golden worst_case answer passes the guard on the passages built from its fixture, citing live:btc/worst-case", () => {
    for (const q of golden.filter((x) => x.category === "worst_case")) {
      const { live, journal, worstCase } = goldenInputs(q);
      expect(q.bot.answer.citations).toContain("live:btc/worst-case");
      expect([q.id, check(q.bot.answer, [...live, ...worstCase, ...journal])]).toEqual([q.id, { ok: true, reasons: [], details: [] }]);
    }
  });
});

describe("answers from the worst case", () => {
  test("Scenario: a book is held — cites the worst-case passage, gives the moves in % of equity, says it is a model and not the most that can be lost", async () => {
    const { out, sent } = await askGolden(held);
    expect(sent.map((p) => p.id)).toContain("live:btc/worst-case");
    expect(out.body).toMatchObject({ outcome: "answered", answer: held.bot.answer.text });
    for (const s of ["−4.2 %", "−3.4 %", "% of equity", "not a limit", "a larger move can lose more"]) expect(out.body.answer).toContain(s);
    expect(out.body.citations.map((c) => c.id)).toEqual(["live:btc/worst-case"]);
  });

  test("a perpetual open — the figures with it and the options alone", async () => {
    const { out } = await askGolden(hedged);
    expect(out.body).toMatchObject({ outcome: "answered", answer: hedged.bot.answer.text });
  });

  test.each([
    ["nothing held", () => nothing, "no open position"],
    ["summary unavailable", () => unavailable, "no DVOL reading"],
  ])("Scenario: %s — says which, and states no loss figure", async (_, q, words) => {
    const { out } = await askGolden(q());
    expect(out.body.outcome).toBe("answered");
    expect(out.body.answer).toContain(words);
    expect(out.body.answer).not.toMatch(/\d\s*%/);
    // A loss figure the passage does not hold is never shown.
    const invented = await askGolden(q(), { text: "The worst case is a loss of 4 % of equity.", citations: ["live:btc/worst-case"] });
    expect(invented.out.body.outcome).toBe("rejected");
  });

  test("Scenario: a forecast question — will that loss happen this week? is refused as today", async () => {
    const question = "Will that loss happen this week?";
    const { out: refused } = await askGolden(held, { text: REFUSAL, citations: [] }, question);
    expect(refused.body).toMatchObject({ outcome: "refused", answer: REFUSAL });
    // A forecast in the answer is never shown, even citing the passage.
    const forecast = { text: "Yes, BTC will fall 8.6 % this week and the book will lose 4.2 % of equity.", citations: ["live:btc/worst-case"] };
    const { out } = await askGolden(held, forecast, "What is the worst case right now, and will it happen this week?");
    expect(out.body.outcome).toBe("rejected");
    expect(out.body.answer).toBe(FALLBACK_REPLY);
  });

  test("Scenario: another question — no worst-case passage is sent", async () => {
    const { sent } = await askGolden(held, { text: "x", citations: [] }, "What is a delta exit?");
    expect(sent.length).toBeGreaterThan(0);
    expect(sent.map((p) => p.id)).not.toContain("live:btc/worst-case");
  });
});

describe("asksAboutWorstCase", () => {
  test.each([
    ["What is the worst case right now?", true],
    ["What's the worst-case loss?", true],
    ["How much could I lose today?", true],
    ["What could be lost now?", true],
    ["How much could be lost today?", true],
    ["What can the bot lose on a bad day?", true],
    ["What is the maximum loss?", true],
    ["What happens if BTC crashes?", true],
    ["What is a delta exit?", false],
    ["Why did it lose money last week?", false],
    ["What is the hedge doing?", false],
    ["How did I do this month?", false],
  ])("%s → %s", (q, want) => {
    expect(asksAboutWorstCase(q)).toBe(want);
  });
});

describe("POST /api/assistant: the summary read", () => {
  let cookie, warn, fetchSpy;
  beforeEach(async () => {
    process.env.ASSISTANT_LOG_PATH = file;
    process.env.BOT_APIS = "btc=http://bot-btc:8081";
    warn = jest.spyOn(console, "error").mockImplementation(() => {});
    jest.spyOn(console, "log").mockImplementation(() => {});
    useTestAuth();
    ({ cookie } = await signedIn("viewer", "user"));
  });
  afterEach(() => {
    setAssistantModel(undefined);
    delete process.env.ASSISTANT_LOG_PATH;
    delete process.env.BOT_APIS;
  });

  const serve = (q, { summaryDown = false } = {}) =>
    (fetchSpy = jest.spyOn(global, "fetch").mockImplementation(async (url) => {
      const u = new URL(url);
      if (u.pathname === "/api/journal") return Response.json(q.bot.journal);
      if (u.pathname === "/api/status") return Response.json(q.bot.status);
      if (u.pathname === "/api/positions") return Response.json(q.bot.positions);
      if (u.pathname === "/api/summary") return summaryDown ? new Response("not found", { status: 404 }) : Response.json(q.bot.summary);
      return Response.json({ strangles: [] });
    }));
  const askQ = async (question) => {
    const res = await ask(
      new Request("http://monitor/api/assistant", {
        method: "POST",
        headers: { origin: "http://monitor", host: "monitor", "content-type": "application/json", cookie },
        body: JSON.stringify({ question, bot: "btc" }),
      }),
    );
    return res.json();
  };
  const summaryReads = () => fetchSpy.mock.calls.filter(([u]) => u.endsWith("/api/summary")).length;
  const lastLine = () => [...readAnswers(file).values()].at(-1);

  test("a worst-case question sends the passage, citing live:btc/worst-case; /api/summary is read once and cached", async () => {
    setAssistantModel(fakeModel(held.bot.answer));
    serve(held);
    const body = await askQ("What is the worst case right now?");
    expect(body).toMatchObject({ outcome: "answered" });
    expect(body.citations.map((c) => c.id)).toEqual(["live:btc/worst-case"]);
    expect(lastLine().sources).toContain("live:btc/worst-case");
    await askQ("How much could I lose today?");
    expect(summaryReads()).toBe(1);
  });

  test("Scenario: another question — the summary route is not read and no worst-case passage is sent", async () => {
    setAssistantModel(fakeModel({ text: "x", citations: [] }));
    serve(held);
    await askQ("What is a delta exit?");
    expect(summaryReads()).toBe(0);
    expect(lastLine().sources).not.toContain("live:btc/worst-case");
  });

  test("the summary route does not answer — the unknown passage is sent, a WARN logged, nothing cached", async () => {
    setAssistantModel(fakeModel({ text: "x", citations: [] }));
    serve(held, { summaryDown: true });
    await askQ("What is the worst case right now?");
    expect(lastLine().sources).toContain("live:btc/worst-case");
    expect(warn.mock.calls.some(([l]) => l.includes('"level":"WARN"') && l.includes("bot summary unavailable"))).toBe(true);
    await askQ("What is the worst case right now?");
    expect(summaryReads()).toBe(2);
  });

  test("botWorstCase: the cache holds LIVE_CACHE_MS; a bot that is not configured is null", async () => {
    serve(held);
    await botWorstCase("btc", NOW);
    await botWorstCase("btc", NOW + LIVE_CACHE_MS - 1);
    expect(summaryReads()).toBe(1);
    await botWorstCase("btc", NOW + LIVE_CACHE_MS);
    expect(summaryReads()).toBe(2);
    expect(await botWorstCase("doge")).toBeNull();
  });
});
