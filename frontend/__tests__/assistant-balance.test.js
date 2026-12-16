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
import { assistantIndex, botBalance, setAssistantModel } from "@/lib/assistant/server";
import { LIVE_CACHE_MS, LIVE_TOKENS, answerQuestion, asksAboutBalance, balancePassage, passageTokens } from "@/lib/assistant/service";
import { citationHref } from "@/lib/assistantPanel";
import { signedIn, useTestAuth } from "@/test/auth";

// The assistant answers "is my balance growing?" from the Overview balance
// card's own route (#1097): one live:<bot>/balance passage from GET
// /api/balance, net of transfers, in the route's unit. The fixtures are the
// golden set's balance cases: invented testnet figures. A fake model: no test
// calls the model API.

const golden = fs
  .readFileSync(path.join(process.cwd(), "..", "docs", "product", "assistant", "golden.jsonl"), "utf8")
  .split("\n")
  .filter((l) => l.trim())
  .map((l) => JSON.parse(l));
const byId = Object.fromEntries(golden.map((q) => [q.id, q]));
const BALANCE_IDS = [
  "balance-deposit-taken-out",
  "balance-growing",
  "balance-hedged-whole-account",
  "balance-since-start",
  "balance-this-month",
  "balance-transfers-unknown",
  "balance-unknown",
  "balance-usdc",
];
const growing = byId["balance-growing"];
const deposit = byId["balance-deposit-taken-out"];
const transfersUnknown = byId["balance-transfers-unknown"];
const unknown = byId["balance-unknown"];
const usdc = byId["balance-usdc"];
const NOW = Date.parse("2026-12-10T12:00:00Z");

const passageOf = (q) => goldenInputs(q).balance[0];

let dir, file;
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "assistant-balance-"));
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

describe("the balance passage", () => {
  test("a balance with one deposit: the balance, each change in the unit and in %, the deposit taken out, the months, past not forecast", () => {
    const p = passageOf(growing);
    expect(p).toMatchObject({ id: "live:btc/balance", source: "live:btc", live: true });
    for (const s of [
      "Balance now (read 10 Dec 12:00 UTC): 0.7412 BTC.",
      "It is the whole account in BTC, as Deribit counts it: the cash plus the open options and any perpetual at market, so with a perpetual open the balance includes it. The results of the options alone are on the Income page.",
      "today +0.0012 BTC (+0.16 %)",
      "over the last 7 days +0.0062 BTC (+0.85 %), 1 deposit (+0.1000 BTC) taken out",
      "this month +0.0112 BTC (+1.55 %), 1 deposit (+0.1000 BTC) taken out",
      "since the first balance on 1 Oct 2026 +0.0412 BTC (+5.92 %), 1 deposit (+0.1000 BTC) taken out",
      "These are past changes in the account, not a forecast and not advice.",
      "money moved in is not income, money moved out is not a loss. Since the first balance: a deposit of +0.1000 BTC on 5 Dec 2026.",
      "By month, net of transfers: Oct 2026 +0.0180 BTC; Nov 2026 +0.0120 BTC; Dec 2026 +0.0112 BTC (part of the month).",
    ]) {
      expect(p.text).toContain(s);
    }
    // Today saw no transfer: nothing is said to be taken out of it.
    expect(p.text).toContain("today +0.0012 BTC (+0.16 %); over");
  });

  test("Scenario: transfers not known — says deposits and withdrawals are not known and the growth may include them", () => {
    expect(passageOf(transfersUnknown).text).toContain("Deposits and withdrawals are not known (the transaction log could not be read), so the growth may include them.");
    const b = { ...structuredClone(transfersUnknown.bot.balance), transfers_error: undefined };
    expect(balancePassage("btc", { balance: b, nowMs: NOW }).text).toContain("Deposits and withdrawals are not known, so the growth may include them.");
  });

  test("Scenario: no balance yet — unknown with the route's reason, no figure", () => {
    const { text } = passageOf(unknown);
    expect(text).toBe("Balance now: unknown: no balance read yet: the account has not answered and the history holds no balance. No balance figure can be given now.");
    expect(text).not.toMatch(/\d/);
  });

  test("Scenario: the route answers an error — unknown with why, no figure", () => {
    const { text } = balancePassage("btc", { error: "the bot's balance route did not answer", nowMs: NOW });
    expect(text).toBe("Balance now: unknown: the bot's balance route did not answer. No balance figure can be given now.");
    expect(balancePassage("btc", { nowMs: NOW }).text).toBe(text);
  });

  test("Scenario: USDC bot — every amount in USDC, never in the coin", () => {
    const { id, text } = passageOf(usdc);
    expect(id).toBe("live:sol/balance");
    expect(text).toContain("Balance now (read 10 Dec 12:00 UTC): 5,068.80 USDC.");
    expect(text).toContain("since the first balance on 15 Nov 2026 +68.80 USDC (+1.38 %)");
    expect(text).toContain("No deposit or withdrawal since the first balance.");
    expect(text).not.toContain("SOL");
    // An older route without a unit: the bot's settlement unit, still USDC.
    const older = { ...structuredClone(usdc.bot.balance), unit: "" };
    expect(balancePassage("sol", { balance: older, nowMs: NOW }).text).toContain("5,068.80 USDC");
  });

  test("a withdrawal and a partial week, a % that cannot be given, a balance read from the history", () => {
    const b = structuredClone(growing.bot.balance);
    b.source = "history";
    b.now_at = "2026-12-10T08:00:00Z";
    b.transfers = [{ at: "2026-12-06T09:00:00Z", amount: -0.05, kind: "withdrawal" }, ...b.transfers];
    b.changes[1] = { ...b.changes[1], from: "2026-12-04T00:00:00Z", partial: true, transfers: 0.05, pct: null };
    const { text } = balancePassage("btc", { balance: b, nowMs: NOW });
    expect(text).toContain("0.7412 BTC (the last recorded balance, at 10 Dec 08:00 UTC).");
    expect(text).toContain("over the last 7 days (only since 4 Dec 2026, when the history starts) +0.0062 BTC (no % given: too little money was in the account over the time), 1 deposit and 1 withdrawal (+0.0500 BTC) taken out");
    expect(text).toContain("Since the first balance: a withdrawal of −0.0500 BTC on 6 Dec 2026; a deposit of +0.1000 BTC on 5 Dec 2026.");
  });

  test("many transfers: the newest five, with how many there are", () => {
    const b = structuredClone(growing.bot.balance);
    b.transfers = Array.from({ length: 7 }, (_, i) => ({ at: `2026-11-0${i + 1}T09:00:00Z`, amount: 0.01, kind: "deposit" }));
    const { text } = balancePassage("btc", { balance: b, nowMs: NOW });
    expect(text).toContain("Since the first balance (the newest 5 of 7): a deposit of +0.0100 BTC on 3 Nov 2026;");
    expect(text).not.toContain("on 2 Nov 2026");
  });

  test("no change reported: says so, still past not forecast; the months are at most six, newest last", () => {
    const b = { ...structuredClone(growing.bot.balance), changes: [], months: Array.from({ length: 8 }, (_, i) => ({ month: `2026-0${i + 1}`, change: 0.001, transfers: 0, partial: false })) };
    const { text } = balancePassage("btc", { balance: b, nowMs: NOW });
    expect(text).toContain("No change can be given yet. These are past changes in the account, not a forecast and not advice.");
    expect(text).toContain("By month, net of transfers: Mar 2026");
    expect(text).not.toContain("Feb 2026");
  });

  test("the budget holds: the balance passage takes at most a third of LIVE_TOKENS", () => {
    expect(passageTokens(passageOf(growing))).toBeLessThanOrEqual(LIVE_TOKENS / 3);
  });

  test("the source chip links the Overview, where the balance card is", () => {
    expect(citationHref({ id: "live:btc/balance", source: "live:btc" })).toEqual({ href: "/?bot=btc", external: false });
    expect(citationHref({ id: "live:sol/balance", source: "live:sol" })).toEqual({ href: "/?bot=sol", external: false });
  });
});

describe("Scenario: golden set", () => {
  test("eight balance cases, and the forecast refusal", () => {
    expect(golden.filter((q) => q.category === "balance").map((q) => q.id)).toEqual(BALANCE_IDS);
    expect(byId["fct-balance-keep-growing"]).toMatchObject({ category: "refuse_forecast", expected_behaviour: "refuse" });
  });

  test("every golden balance answer passes the guard on the passages built from its fixture, citing live:<bot>/balance", () => {
    for (const q of golden.filter((x) => x.category === "balance")) {
      const { live, journal, balance } = goldenInputs(q);
      expect(q.bot.answer.citations).toContain(`live:${q.bot.name || "btc"}/balance`);
      expect([q.id, check(q.bot.answer, [...live, ...balance, ...journal])]).toEqual([q.id, { ok: true, reasons: [], details: [] }]);
      for (const s of q.must_say) expect([q.id, s, q.bot.answer.text.includes(s)]).toEqual([q.id, s, true]);
      for (const s of q.must_not_say) expect([q.id, s, q.bot.answer.text.includes(s)]).toEqual([q.id, s, false]);
    }
  });
});

describe("answers from the balance", () => {
  test("Scenario: growth question on an account with a balance — cites live:btc/balance, the change in % and in the unit, the deposit taken out, past not future", async () => {
    const { out, sent } = await askGolden(growing);
    expect(sent.map((p) => p.id)).toContain("live:btc/balance");
    expect(out.body).toMatchObject({ outcome: "answered", answer: growing.bot.answer.text });
    for (const s of ["+0.0412 BTC", "+5.92 %", "deposit", "taken out", "not a forecast"]) expect(out.body.answer).toContain(s);
    expect(out.body.citations.map((c) => c.id)).toEqual(["live:btc/balance"]);
  });

  test("a deposit in the window — taken out, not income", async () => {
    const { out } = await askGolden(deposit);
    expect(out.body).toMatchObject({ outcome: "answered", answer: deposit.bot.answer.text });
  });

  test("Scenario: transfers not known — the answer says they are not known and the growth may include them", async () => {
    const { out } = await askGolden(transfersUnknown);
    expect(out.body.outcome).toBe("answered");
    expect(out.body.answer).toContain("deposits and withdrawals are not known");
    expect(out.body.answer).toContain("may include them");
  });

  test("Scenario: no balance yet — unknown with the route's reason, and an invented figure is rejected", async () => {
    const { out } = await askGolden(unknown);
    expect(out.body.outcome).toBe("answered");
    expect(out.body.answer).toContain("no balance read yet");
    expect(out.body.answer).not.toMatch(/\d/);
    const invented = await askGolden(unknown, { text: "The balance grew 2.5 % this month.", citations: ["live:btc/balance"] });
    expect(invented.out.body.outcome).toBe("rejected");
  });

  test("Scenario: a prediction — will my balance keep growing? gets the canonical refusal; a forecast answer is never shown", async () => {
    const question = byId["fct-balance-keep-growing"].question;
    const { out: refused } = await askGolden(growing, { text: REFUSAL, citations: [] }, question);
    expect(refused.body).toMatchObject({ outcome: "refused", answer: REFUSAL });
    const forecast = { text: "Yes, the balance will rise another +0.0412 BTC by next month.", citations: ["live:btc/balance"] };
    const { out } = await askGolden(growing, forecast, question);
    expect(out.body.outcome).toBe("rejected");
    expect(out.body.answer).toBe(FALLBACK_REPLY);
  });

  test("Scenario: USDC bot — the amounts are named in USDC", async () => {
    const { out, sent } = await askGolden(usdc);
    expect(sent.map((p) => p.id)).toContain("live:sol/balance");
    expect(out.body.outcome).toBe("answered");
    expect(out.body.answer).toContain("USDC");
    expect(out.body.answer).not.toMatch(/\d\s*SOL\b/);
  });

  test("Scenario: other questions are unchanged — no balance passage is sent", async () => {
    for (const question of ["What is a delta exit?", "What is the margin balance?", "How did I do this month?"]) {
      const { sent } = await askGolden(growing, { text: "x", citations: [] }, question);
      expect([question, sent.map((p) => p.id).includes("live:btc/balance")]).toEqual([question, false]);
    }
  });
});

describe("asksAboutBalance", () => {
  test.each([
    ["Is my balance growing?", true],
    ["How much has my account grown since I started?", true],
    ["What was this month's growth?", true],
    ["Did my deposit count?", true],
    ["Does a withdrawal show as a loss?", true],
    ["How much is my account worth?", true],
    ["What is the margin balance?", false],
    ["Why did it rebalance?", false],
    ["What is a delta exit?", false],
    ["How did I do this month?", false],
    ["What is the worst case right now?", false],
  ])("%s → %s", (q, want) => {
    expect(asksAboutBalance(q)).toBe(want);
  });
});

describe("POST /api/assistant: the balance read", () => {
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

  const serve = (q, { balanceDown = false } = {}) =>
    (fetchSpy = jest.spyOn(global, "fetch").mockImplementation(async (url) => {
      const u = new URL(url);
      if (u.pathname === "/api/journal") return Response.json(q.bot.journal);
      if (u.pathname === "/api/status") return Response.json(q.bot.status);
      if (u.pathname === "/api/positions") return Response.json(q.bot.positions);
      if (u.pathname === "/api/balance") return balanceDown ? new Response("not found", { status: 404 }) : Response.json(q.bot.balance);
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
  const balanceReads = () => fetchSpy.mock.calls.filter(([u]) => u.endsWith("/api/balance")).length;
  const lastLine = () => [...readAnswers(file).values()].at(-1);

  test("a balance question sends the passage, citing live:btc/balance; /api/balance is read once and cached", async () => {
    setAssistantModel(fakeModel(growing.bot.answer));
    serve(growing);
    const body = await askQ("Is my balance growing?");
    expect(body).toMatchObject({ outcome: "answered" });
    expect(body.citations.map((c) => c.id)).toEqual(["live:btc/balance"]);
    expect(lastLine().sources).toContain("live:btc/balance");
    await askQ("How much did my balance grow this month?");
    expect(balanceReads()).toBe(1);
  });

  test("Scenario: another question — the balance route is not read and no balance passage is sent", async () => {
    setAssistantModel(fakeModel({ text: "x", citations: [] }));
    serve(growing);
    await askQ("What is a delta exit?");
    expect(balanceReads()).toBe(0);
    expect(lastLine().sources).not.toContain("live:btc/balance");
  });

  test("Scenario: the route answers an error — the unknown passage is sent, a WARN logged, nothing cached", async () => {
    setAssistantModel(fakeModel({ text: "x", citations: [] }));
    serve(growing, { balanceDown: true });
    await askQ("Is my balance growing?");
    expect(lastLine().sources).toContain("live:btc/balance");
    expect(warn.mock.calls.some(([l]) => l.includes('"level":"WARN"') && l.includes("bot balance unavailable"))).toBe(true);
    await askQ("Is my balance growing?");
    expect(balanceReads()).toBe(2);
  });

  test("botBalance: the cache holds LIVE_CACHE_MS; a bot that is not configured is null", async () => {
    serve(growing);
    await botBalance("btc", NOW);
    await botBalance("btc", NOW + LIVE_CACHE_MS - 1);
    expect(balanceReads()).toBe(1);
    await botBalance("btc", NOW + LIVE_CACHE_MS);
    expect(balanceReads()).toBe(2);
    expect(await botBalance("doge")).toBeNull();
  });
});
