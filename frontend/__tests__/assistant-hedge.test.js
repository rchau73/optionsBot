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
import { REFUSAL } from "@/lib/assistant/phrases";
import { assistantIndex, botHedge, setAssistantModel } from "@/lib/assistant/server";
import { LIVE_CACHE_MS, LIVE_TOKENS, answerQuestion, asksAboutHedge, hedgePassage, journalPassages, passageTokens } from "@/lib/assistant/service";
import { hedgeOrderSentence } from "@/lib/hedgeWords";
import { signedIn, useTestAuth } from "@/test/auth";

// The assistant answers "what is the futures hedge doing, and why did it trade
// the perpetual?" from the bot's hedge now (#877): one live:<bot>/hedge
// passage from GET /api/hedge and the journal's hedge lines. The fixtures are
// the golden set's hedge cases: invented testnet figures. A fake model: no
// test calls the model API.

const golden = fs
  .readFileSync(path.join(process.cwd(), "..", "docs", "product", "assistant", "golden.jsonl"), "utf8")
  .split("\n")
  .filter((l) => l.trim())
  .map((l) => JSON.parse(l));
const byId = Object.fromEntries(golden.map((q) => [q.id, q]));
const HEDGE_IDS = ["hedge-off", "hedge-on", "hedge-unavailable", "hedge-unknown"];
const [off, on, unavailable, unknown] = HEDGE_IDS.map((id) => byId[id]);
// The breakout method's cases (#1051).
// hedge-breakout-on (#1046): the monitor-side question "which hedge protects my book now".
const BREAKOUT_IDS = ["hedge-breakout-flat", "hedge-breakout-flip", "hedge-breakout-forecast", "hedge-breakout-on", "hedge-breakout-shed", "hedge-breakout-short", "hedge-breakout-unknown"];
const [boFlat, boFlip, boForecast, breakoutOn, boShed, boShort, boUnknown] = BREAKOUT_IDS.map((id) => byId[id]);
/** The breakout short fixture's /api/hedge answer with its hedge view (and its breakout state) patched. */
const boRoute = (patch = {}, breakout = {}) => {
  const r = structuredClone(boShort.bot.hedge);
  r.hedge = { ...r.hedge, ...patch };
  if (r.hedge.breakout) r.hedge.breakout = { ...r.hedge.breakout, ...breakout };
  return r;
};
// Hedge only (#1118): options off, the perpetual alone (#1059).
const HEDGE_ONLY_IDS = ["hedge-only-back", "hedge-only-income", "hedge-only-safe", "hedge-only-unknown", "hedge-only-why"];
const [hoBack, hoIncome, hoSafe, hoUnknown, hoWhy] = HEDGE_ONLY_IDS.map((id) => byId[id]);
/** The hedge-only fixture's /api/hedge answer with its hedge view patched. */
const hoRoute = (patch = {}) => ({ ...structuredClone(hoWhy.bot.hedge), hedge: { ...structuredClone(hoWhy.bot.hedge.hedge), ...patch } });
const HO_NOW = Date.parse("2026-12-10T12:00:00Z");
// Every sentence only hedge only says: none may appear while the bot sells options.
const HEDGE_ONLY_TEXT = /hedge only|Options: off|no option is held|sells no option|sells options again|Only an admin/i;
const NOW = Date.parse("2026-11-20T12:00:00Z");

const passageOf = (q) => goldenInputs(q).hedge[0];
/** The on fixture's /api/hedge answer with its hedge view patched. */
const onRoute = (patch = {}) => ({ ...structuredClone(on.bot.hedge), hedge: { ...structuredClone(on.bot.hedge.hedge), ...patch } });

let dir, file;
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "assistant-hedge-"));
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

describe("the hedge passage", () => {
  test("on with a perpetual open: state, side and size in % of margin, delta against its band, the newest order, the trial", () => {
    const p = passageOf(on);
    expect(p).toMatchObject({ id: "live:btc/hedge", source: "live:btc", live: true });
    for (const s of [
      "Hedge now (read 20 Nov 12:00 UTC):",
      "State: on: the GEX shed keeps its legs and the perpetual holds the book's coin delta inside its band. The experiment runs on testnet only.",
      "Perpetual: short, 3 % of the margin balance.",
      "Coin delta: +0.2 % of the margin balance, inside its ±5 % band. Hedge orders in the last hour: 2 of the 12 allowed.",
      "Newest hedge order (20 Nov 11:40 UTC): A sale of the perpetual to bring the book's coin delta back inside its band.",
      "Trial: 3 days measured since 17 Nov 2026: needs more days, 4 still missing of the 7 the comparison needs.",
      "Its risks: the perpetual's fees and funding, a hedge that cannot trade (the GEX shed then takes over), and at most 12 hedge orders an hour",
    ]) {
      expect(p.text).toContain(s);
    }
  });

  test("off: says so and holds no figure it invents", () => {
    const { text } = passageOf(off);
    expect(text).toContain("State: off: the GEX shed buys the threatened side back as usual, and the perpetual holds nothing for the book.");
    expect(text).toContain("Perpetual: none open.");
    expect(text).toContain("Coin delta: the hedge holds none while it is off.");
    expect(text).toContain("Newest hedge order: none in the journal of the last 7 days.");
    expect(text).toContain("Trial: 10 days measured since 10 Nov 2026; the weekly evidence report gives its verdict.");
    expect(text).not.toContain("%");
  });

  test("off with a perpetual left open: its side and size, said to be left open", () => {
    const route = onRoute({ enabled: false });
    expect(hedgePassage("btc", { route, nowMs: NOW }).text).toContain("Perpetual: short (left open with the hedge off), 3 % of the margin balance.");
  });

  test("unavailable: why, and the trial not started", () => {
    const { text } = passageOf(unavailable);
    expect(text).toContain("State: unavailable: this bot has no futures connection. The GEX shed protects the book as usual.");
    expect(text).toContain("Trial: not started: the hedge has never been switched on.");
  });

  test("Hedge now: unknown when the route did not answer", () => {
    expect(passageOf(unknown).text).toBe(
      "Hedge now: unknown: the bot's hedge route did not answer. Whether the hedge is on, and why it traded, cannot be said now.",
    );
  });

  test.each([
    ["halted", { halted: true, halt_reason: "the exchange refuses orders: locked_by_admin" }, "State: on, but it cannot trade now: the exchange refuses orders: locked_by_admin. The GEX shed protects the book meanwhile"],
    ["standing down", { stood_down: "the book holds calls only, so the hedge stands down and the book keeps its direction" }, "State: on, but standing down: the book holds calls only"],
    ["not holding", { not_holding: "3 cycles without a fill" }, "State: on, but not holding the delta: 3 cycles without a fill. The GEX shed is back on"],
    ["kill switch", { kill_switch: true }, "State: on, but the kill switch fired: the bot trades nothing until a person restarts it."],
    ["live account", { testnet: false }, "This is a live account: the experiment is testnet-only, so it cannot be switched on here."],
    ["outside the band", { net_delta_coin: -0.1 }, "Coin delta: −8 % of the margin balance, outside its ±5 % band. The next cycle that can trade brings it back with the perpetual."],
    ["margin unknown", { band_coin: 0 }, "Coin delta against its band: unknown: the margin balance was not read this cycle, so the hedge trades nothing."],
    ["margin unknown, the size too", { band_coin: 0 }, "Perpetual: short; its size as a share of the margin balance is unknown"],
    ["a long perpetual", { perp_usd: 1500, perp_delta_coin: 0.01875 }, "Perpetual: long, 1.5 % of the margin balance."],
    ["a week measured", { benchmark: { since: "2026-11-10T09:00:00Z" } }, "Trial: 10 days measured since 10 Nov 2026; the weekly evidence report gives its verdict."],
    ["switched on today", { benchmark: { since: "2026-11-20T09:00:00Z" } }, "Trial: 0 days measured since 20 Nov 2026: needs more days, 7 still missing"],
  ])("%s", (_, patch, want) => {
    expect(hedgePassage("btc", { route: onRoute(patch), nowMs: NOW }).text).toContain(want);
  });

  test("the newest hedge order is the newest fill or close of the journal, with its side; other hedge lines are not orders", () => {
    const items = [
      { seq: 10, at: "2026-11-20T08:00:00Z", event: "hedge", reason: "hedge_fill", side: "buy", plain: "Older." },
      { seq: 11, at: "2026-11-20T09:00:00Z", event: "hedge", reason: "hedge_closed", side: "buy", plain: "Newer." },
      { seq: 12, at: "2026-11-20T10:00:00Z", event: "hedge", reason: "hedge_unavailable", plain: "Not an order." },
      { seq: 13, at: "2026-11-20T11:00:00Z", event: "filled", reason: "entry", side: "sell", plain: "An option." },
    ];
    const { text } = hedgePassage("btc", { route: onRoute(), journal: journalPassages("btc", items), nowMs: NOW });
    expect(text).toContain(
      "Newest hedge order (20 Nov 09:00 UTC): A purchase of the perpetual to close the hedge: the experiment was switched off, or the kill switch closed what the bot held.",
    );
  });

  test("Scenario: a live bot — the passage holds no amount and no account detail", () => {
    const route = onRoute({ testnet: false, by: "admin1", perp_usd: -32310, perp_avg_price: 81234.5, unrealised_coin: 0.00731, funding_coin: 0.00012, realised_coin: 0.0042 });
    route.hedge.benchmark = { ...route.hedge.benchmark, advantage_coin: 0.0123, advantage_usd: 987.6, real_pnl_coin: 0.0042 };
    const journal = journalPassages("btc", on.bot.journal.items);
    const { text } = hedgePassage("btc", { route, journal, nowMs: NOW });
    for (const s of ["32310", "32,310", "81234", "0.00731", "0.00012", "0.0042", "0.0123", "987", "0.0375", "0.0625", "admin1", "USD", "BTC", "$"]) {
      expect([s, text.includes(s)]).toEqual([s, false]);
    }
  });

  test("the budget holds: the longest hedge passage takes at most a third of LIVE_TOKENS", () => {
    const p = hedgePassage("btc", { route: onRoute({ halted: true, halt_reason: "x".repeat(200), testnet: false }), journal: journalPassages("btc", on.bot.journal.items), nowMs: NOW });
    expect(passageTokens(p)).toBeLessThanOrEqual(LIVE_TOKENS / 3);
  });

  test("hedgeOrderSentence: a change that sends no order has none", () => {
    expect(hedgeOrderSentence("hedge_unavailable", "sell")).toBeNull();
    expect(hedgeOrderSentence("hedge_fill", "")).toBe("An order of the perpetual to bring the book's coin delta back inside its band.");
  });
});

describe("the hedge passage: the breakout method (#1051)", () => {
  test("Scenario: breakout short — the method, the side and its size, the signal, what flips it, that the GEX shed still acts, the risks", () => {
    const { text } = passageOf(boShort);
    for (const s of [
      "State: on, breakout method: the perpetual holds 50 % of the margin balance long or short by the daily swing breakouts, or nothing between trades; the GEX shed still acts on the option legs as with the hedge off. The experiment runs on testnet only.",
      "Perpetual: short, 50 % of the margin balance.",
      "Breakout signal (daily candles read 20 Nov 11:50 UTC): short since 18 Nov 2026 at 84,000 (an opposite breakout). Side held: short.",
      "What would change it: a daily close above the swing high at 88,500, confirmed by the next close above that day's high, flips it long; the price reaching the emergency stop at 105,000 (25 % against the entry) flips it at once. These are the levels the rule watches, not a forecast.",
      "Newest signal line in the journal (18 Nov 00:05 UTC): written when the signal or the bot's side changes, and again after a restart or a switch;",
      "Newest hedge order (18 Nov 00:10 UTC): A sale of the perpetual to follow the daily breakout signal: a side or nothing.",
      "Switched on 10 Nov 2026. The weekly hedge-versus-shed comparison is for the delta method and does not judge this one.",
      "Its risks: the perpetual is a directional position of 50 % of the margin balance",
      "at most 12 hedge orders an hour.",
    ]) {
      expect(text).toContain(s);
    }
    // The delta method's claims are false here.
    for (const s of ["band", "Coin delta", "keeps its legs", "Trial:"]) expect([s, text.includes(s)]).toEqual([s, false]);
  });

  test("Scenario: no side yet — it holds nothing until the next breakout, and the levels that would open it", () => {
    const { text } = passageOf(boFlat);
    expect(text).toContain("Perpetual: none open.");
    expect(text).toContain("no breakout yet in 12 daily candles. Side held: none: the hedge holds nothing until the next breakout.");
    expect(text).toContain("a daily close above the swing high at 88,500, confirmed by the next close above that day's high, opens it long; a daily close below the swing low at 78,000 opens it short.");
    expect(text).toContain("Newest signal line: none in the journal of the last 7 days.");
  });

  test("Scenario: reading missing — the signal is unknown, and why", () => {
    const { text } = passageOf(boUnknown);
    expect(text).toContain(
      "Breakout signal: unknown: the daily candles of the perpetual have not been read since the bot started, so the signal and the side it holds cannot be said now.",
    );
    expect(text).not.toContain("What would change it");
  });

  test("Scenario: delta method — the passage is unchanged, and so is any hedge that is off", () => {
    const journal = journalPassages("btc", on.bot.journal.items);
    const before = hedgePassage("btc", { route: onRoute(), journal, nowMs: NOW }).text;
    expect(hedgePassage("btc", { route: onRoute({ method: "delta" }), journal, nowMs: NOW }).text).toBe(before);
    const offDelta = hedgePassage("btc", { route: onRoute({ enabled: false }), journal, nowMs: NOW }).text;
    expect(hedgePassage("btc", { route: onRoute({ enabled: false, method: "breakout" }), journal, nowMs: NOW }).text).toBe(offDelta);
    // A delta fill keeps the delta reason.
    expect(before).toContain("A sale of the perpetual to bring the book's coin delta back inside its band.");
  });

  const ETH = {
    underlying: "ETH",
    // ETH's swing-exit rule set: no emergency stop (strategy.BreakoutParamsFor).
    breakout: { side: 1, entry_price: 3000, emergency_price: 0, since: "2026-11-15T00:00:00Z", event: "open", resistance: 3400, support: 2800, days: 500, stop_price: 2800, swings_in_favour: 1, exit_swings: 2, stop_cap_pct: 15 },
  };
  test.each([
    ["halted", [{ halted: true, halt_reason: "the exchange refuses orders: locked_by_admin" }], "State: on, breakout method, but it cannot trade now: the exchange refuses orders: locked_by_admin. The bot looks again by itself; the GEX shed still acts"],
    ["kill switch", [{ kill_switch: true }], "State: on, breakout method, but the kill switch fired: the bot trades nothing until a person restarts it."],
    ["live account", [{ testnet: false }], "This is a live account: the experiment is testnet-only."],
    ["a stale read", [{ breakout_read_at: "2026-11-20T09:00:00Z" }], "(daily candles read 20 Nov 09:00 UTC; older than an hour, so the latest reads failed and this is the last signal known)"],
    ["long", [{ perp_usd: 40000, perp_delta_coin: 0.5 }, { side: 1, entry_price: 82000, emergency_price: 61500 }], "Side held: long. What would change it: a daily close below the swing low at 78,000 flips it short; the price reaching the emergency stop at 61,500 (25 % against the entry) flips it at once."],
    ["taken today", [{}, { live: true, event: "emergency" }], "short since 18 Nov 2026 (today, before the daily close) at 84,000 (the emergency stop)"],
    ["a confirmation waiting", [{}, { confirm_high: 89100 }], "an upside breakout waits for its confirmation: a daily close above 89,100 confirms it, otherwise it is dropped."],
    ["no swing high", [{}, { resistance: 0 }], "no swing high is set yet, so no upside breakout can come until one forms"],
    [
      "a late join",
      [{ breakout_join: { side: -1, since: "2026-11-18T00:00:00Z", price: 80000, at: "2026-11-19T10:00:00Z", late: true, stop: 100000 } }],
      "the bot joined this side late on 19 Nov 2026 at 80,000, so its own stop at 100,000 (25 % against the join) closes the perpetual until the signal changes.",
    ],
    [
      "a late join stopped",
      [{ perp_usd: 0, perp_delta_coin: 0, breakout_join: { side: -1, since: "2026-11-18T00:00:00Z", price: 80000, at: "2026-11-19T10:00:00Z", late: true, stop: 100000, stopped: true, stopped_at: "2026-11-20T08:00:00Z" } }],
      "Side held: none: the late join's own stop at 100,000 was hit on 20 Nov 2026, so the perpetual holds nothing until the signal changes.",
    ],
    ["flat after its stop", [{ perp_usd: 0, perp_delta_coin: 0 }, { side: 0, event: "stop", entry_price: 0, emergency_price: 0 }], "flat since 18 Nov 2026 (its stop). Side held: none: the hedge holds nothing until the next breakout."],
    ["flat after its exit", [{ perp_usd: 0, perp_delta_coin: 0 }, { side: 0, event: "target", exit_swings: 2 }], "flat since 18 Nov 2026 (the 2 new swings in favour)."],
    [
      "ETH: its trailed stop, the swings that close it, a confirmed downside breakout",
      [{ underlying: ETH.underlying, perp_usd: 40000, perp_delta_coin: 0.5 }, ETH.breakout],
      "Breakout signal (daily candles read 20 Nov 11:50 UTC): long since 15 Nov 2026 at 3,000 (a breakout). Side held: long. What would change it: a daily close below the swing low at 2,800, confirmed by the next close below that day's low, flips it short; the price reaching its stop at 2,800 (the opposite swing, at most 15 % from the entry, trailed to each new swing in favour) closes it; the close of the 2nd new swing in favour closes it (1 so far).",
    ],
  ])("%s", (_, [patch, breakout = {}], want) => {
    expect(hedgePassage("btc", { route: boRoute(patch, breakout), nowMs: NOW }).text).toContain(want);
  });

  // #1051 review: killed, halted or not holding, the signal's side is never said to be held.
  test.each([
    ["not holding, nothing open", { not_holding: "the exchange rejected the order", perp_usd: 0, perp_delta_coin: 0 }, "State: on, breakout method, but it is not holding its side: the exchange rejected the order; the GEX shed still acts"],
    ["halted", { halted: true, halt_reason: "the exchange refuses orders: locked_by_admin" }, "State: on, breakout method, but it cannot trade now"],
    ["kill switch", { kill_switch: true, perp_usd: 0, perp_delta_coin: 0 }, "State: on, breakout method, but the kill switch fired"],
  ])("%s: the side the signal gives, not a side held", (_, patch, state) => {
    const { text } = hedgePassage("btc", { route: boRoute(patch), nowMs: NOW });
    expect(text).toContain(state);
    expect(text).toContain("Side the signal gives: short, not held now.");
    expect(text).not.toContain("Side held: short");
    if (patch.perp_usd === 0) expect(text).toContain("Perpetual: none open.");
  });

  // #1051 review round 2: "Side held" only beside a perpetual open on that side (or flat for none).
  const STOPPED_JOIN = { side: -1, since: "2026-11-18T00:00:00Z", price: 80000, at: "2026-11-19T10:00:00Z", late: true, stop: 100000, stopped: true, stopped_at: "2026-11-20T08:00:00Z" };
  test.each([
    ["the close rejected", { not_holding: "the exchange rejected the order" }],
    ["halted before the close", { halted: true, halt_reason: "the exchange refuses orders: maintenance" }],
    ["the close still working", {}],
  ])("a late join stopped, %s: the perpetual is not said to hold nothing while it is open", (_, patch) => {
    const { text } = hedgePassage("btc", { route: boRoute({ ...patch, breakout_join: STOPPED_JOIN }), nowMs: NOW });
    expect(text).toContain("Perpetual: short, 50 % of the margin balance.");
    expect(text).toContain(
      "Side the signal gives: none for now: the late join's own stop at 100,000 was hit on 20 Nov 2026, so the hedge holds no side until the signal changes; the perpetual is not closed yet.",
    );
    expect(text).not.toContain("holds nothing");
    expect(text).not.toContain("Side held");
  });

  test("a late join stopped and flat, but halted: nothing held is not claimed as the side held", () => {
    const { text } = hedgePassage("btc", { route: boRoute({ halted: true, perp_usd: 0, perp_delta_coin: 0, breakout_join: STOPPED_JOIN }), nowMs: NOW });
    expect(text).toContain("Perpetual: none open.");
    expect(text).toContain("so the hedge holds no side until the signal changes.");
    expect(text).not.toContain("Side held");
  });

  test.each([
    ["not filled yet: nothing open", { perp_usd: 0, perp_delta_coin: 0 }, {}, "Side the signal gives: short, not held now."],
    ["the old side still open after a flip", { perp_usd: 40000, perp_delta_coin: 0.5 }, {}, "Side the signal gives: short, not held now."],
    ["flat signal, the perpetual still open", {}, { side: 0, event: "stop" }, "Side the signal gives: none until the next breakout; the perpetual is not closed yet."],
  ])("%s: the side held is the perpetual's, not the signal's", (_, patch, breakout, want) => {
    const { text } = hedgePassage("btc", { route: boRoute(patch, breakout), nowMs: NOW });
    expect(text).toContain(want);
    expect(text).not.toContain("Side held");
  });

  test("a confirmation waiting while long is not something that would change it; while short or flat it is", () => {
    const long = hedgePassage("btc", { route: boRoute({ perp_usd: 40000, perp_delta_coin: 0.5 }, { side: 1, confirm_high: 89100 }), nowMs: NOW }).text;
    expect(long).toContain("Side held: long.");
    expect(long).not.toContain("89,100");
    const flat = hedgePassage("btc", { route: boRoute({ perp_usd: 0, perp_delta_coin: 0 }, { side: 0, confirm_high: 89100 }), nowMs: NOW }).text;
    expect(flat).toContain("an upside breakout waits for its confirmation: a daily close above 89,100 confirms it");
  });

  test("not holding while flat: no side held is claimed either", () => {
    const { text } = hedgePassage("btc", { route: boRoute({ not_holding: "3 cycles without a fill", perp_usd: 0, perp_delta_coin: 0 }, { side: 0, event: "stop" }), nowMs: NOW });
    expect(text).toContain("Side the signal gives: none until the next breakout.");
    expect(text).not.toContain("Side held");
  });

  test("an order before the newest switch is not worded as the breakout's", () => {
    const items = structuredClone(boShort.bot.journal.items);
    const at = (iso) => ({ at: iso, first: iso, last: iso });
    const switched = { seq: 7103, ...at("2026-11-19T00:00:00Z"), count: 1, event: "hedge", reason: "hedge_mode_changed", plain: "A person switched the futures hedge method." };
    const { text } = hedgePassage("btc", { route: boRoute(), journal: journalPassages("btc", [...items, switched]), nowMs: NOW });
    expect(text).toContain("Newest hedge order: none in the journal of the last 7 days since the hedge was last switched.");
    expect(text).not.toContain("A sale of the perpetual");
    // A fill after the switch is said again.
    const fill = { ...items[1], seq: 7104, ...at("2026-11-19T01:00:00Z") };
    const after = hedgePassage("btc", { route: boRoute(), journal: journalPassages("btc", [...items, switched, fill]), nowMs: NOW }).text;
    expect(after).toContain("Newest hedge order (19 Nov 01:00 UTC): A sale of the perpetual to follow the daily breakout signal: a side or nothing.");
  });

  test("the passage holds no amount: neither the target nor the perpetual in USD", () => {
    const { text } = hedgePassage("btc", { route: boRoute({ testnet: false, by: "admin1", perp_avg_price: 81234.5 }), journal: journalPassages("btc", boShort.bot.journal.items), nowMs: NOW });
    for (const s of ["40000", "40,000", "81234", "admin1", "USD", "BTC", "$"]) expect([s, text.includes(s)]).toEqual([s, false]);
  });

  test("the budget holds: the longest breakout passage takes at most a third of LIVE_TOKENS", () => {
    const route = boRoute(
      { halted: true, halt_reason: "x".repeat(200), testnet: false, underlying: "ETH", breakout_join: { side: 1, price: 3100, at: "2026-11-19T10:00:00Z", late: true, stop: 2635 } },
      { ...ETH.breakout, confirm_high: 3450, live: true },
    );
    const p = hedgePassage("btc", { route, journal: journalPassages("btc", boShort.bot.journal.items), nowMs: NOW });
    expect(passageTokens(p)).toBeLessThanOrEqual(LIVE_TOKENS / 3);
  });
});

describe("the hedge passage: hedge only (#1118)", () => {
  test("Scenario: why no options — hedge only, since when, the method and the side, the risk, where it shows and who ends it", () => {
    const { text } = passageOf(hoWhy);
    for (const s of [
      "Options: off, hedge only since 10 Dec 2026: every option leg was bought back at market and the bot sells no option; the perpetual alone runs the breakout method.",
      "Hedge only is a testnet experiment, not the usual strategy: no option premium comes in, and the book's gain or loss is the perpetual's alone, with its fees and funding.",
      "The monitor shows it on the Account page's Futures hedge card, the hedge line on Overview, Positions and Details (pro).",
      "Only an admin can end it: switching the futures hedge off on that card closes the perpetual and sells options again.",
      "State: on, breakout method, hedge only: the perpetual holds 50 % of the margin balance long or short by the daily swing breakouts, or nothing between trades; no option is held, so the GEX shed has nothing to close.",
      "Perpetual: short, 50 % of the margin balance.",
      "Its risks: the perpetual is a directional position of 50 % of the margin balance, so a move against its side loses until a flip or a stop;",
    ]) {
      expect(text).toContain(s);
    }
    // With no option held the shed acts on nothing: never said to act on option legs.
    expect(text).not.toContain("the GEX shed still acts on the option legs");
  });

  test("the delta method: hedge only names it, and the state line claims no shed and no option legs", () => {
    const { text } = hedgePassage("btc", { route: hoRoute({ method: "delta", breakout: undefined }), nowMs: HO_NOW });
    expect(text).toContain("the perpetual alone runs the delta method.");
    expect(text).toContain("State: on, hedge only: the perpetual holds the book's coin delta inside its band, and with no option held that delta is the perpetual's own; no option is held, so the GEX shed has nothing to close.");
    expect(text).not.toMatch(/keeps its legs|protects the book meanwhile/);
    const halted = hedgePassage("btc", { route: hoRoute({ method: "delta", halted: true, halt_reason: "maintenance" }), nowMs: HO_NOW }).text;
    expect(halted).toContain("State: on, hedge only, but it cannot trade now: maintenance.");
  });

  test("Scenario: unknown — a missing since is said to be unknown; a route that does not answer says nothing of hedge only", () => {
    const { text } = hedgePassage("btc", { route: hoRoute({ options_off_since: undefined }), nowMs: HO_NOW });
    expect(text).toContain("Options: off, hedge only (since when is unknown: the bot did not say):");
    const none = passageOf(hoUnknown).text;
    expect(none).toContain("Hedge now: unknown: the bot's hedge route did not answer.");
    expect(none).not.toMatch(HEDGE_ONLY_TEXT);
  });

  test("Scenario: a bot with options on — none of the hedge-only text appears, on, off or unavailable, by either method", () => {
    for (const q of [on, off, unavailable, unknown, ...BREAKOUT_IDS.map((id) => byId[id])]) {
      expect([q.id, HEDGE_ONLY_TEXT.test(passageOf(q).text)]).toEqual([q.id, false]);
    }
    // A stray options_off on a hedge that is off says nothing of it (the bot sets it only while the hedge is on).
    expect(hedgePassage("btc", { route: onRoute({ enabled: false, options_off: true }), nowMs: NOW }).text).not.toMatch(HEDGE_ONLY_TEXT);
  });

  test("a USDC bot keeps its unit: results, fees and funding said to be in USDC, no amount", () => {
    const { text } = hedgePassage("sol", { route: hoRoute({ method: "delta", breakout: undefined, underlying: "SOL", instrument: "SOL_USDC-PERPETUAL", size_unit: "SOL", perp_size: -2.8 }), nowMs: HO_NOW });
    expect(text).toContain("Its perpetual is the coin's USDC perpetual: its results, fees and funding are in USDC.");
    expect(text).not.toContain("2.8");
    expect(passageOf(hoWhy).text).not.toContain("USDC");
  });

  test("the budget holds: the longest hedge-only passage takes at most a third of LIVE_TOKENS", () => {
    // Breakout (inverse perpetuals only: a USDC bot refuses the method), and a USDC bot on the delta method.
    const breakout = hedgePassage("btc", { route: hoRoute({ testnet: false }), journal: journalPassages("btc", boShort.bot.journal.items), nowMs: HO_NOW });
    expect(passageTokens(breakout)).toBeLessThanOrEqual(LIVE_TOKENS / 3);
    const usdc = hedgePassage("sol", { route: hoRoute({ method: "delta", breakout: undefined, size_unit: "SOL", halted: true, halt_reason: "x".repeat(200), testnet: false }), journal: journalPassages("btc", on.bot.journal.items), nowMs: HO_NOW });
    expect(passageTokens(usdc)).toBeLessThanOrEqual(LIVE_TOKENS / 3);
  });
});

describe("answers from the hedge: hedge only (#1118)", () => {
  test("Scenario: why no options — says hedge only, names the method and side, cites live:btc/hedge", async () => {
    const { out, sent } = await askGolden(hoWhy);
    expect(sent.map((p) => p.id)).toContain("live:btc/hedge");
    expect(out.body).toMatchObject({ outcome: "answered", answer: hoWhy.bot.answer.text });
    for (const s of ["hedge only", "breakout method", "short"]) expect(out.body.answer).toContain(s);
    expect(out.body.citations.map((c) => c.id)).toEqual(["live:btc/hedge"]);
  });

  test("Scenario: is it safe — names the perpetual's risk; a prediction or advice is rejected", async () => {
    const { out } = await askGolden(hoSafe);
    expect(out.body).toMatchObject({ outcome: "answered", answer: hoSafe.bot.answer.text });
    expect(out.body.answer).toContain("a move against its side loses");
    const forecast = await askGolden(hoSafe, { text: "Hedge only is safe: the price will fall, so the short perpetual will earn.", citations: ["live:btc/hedge"] });
    expect(forecast.out.body.outcome).toBe("rejected");
    const advice = await askGolden(hoSafe, { text: "You should keep hedge only on.", citations: ["live:btc/hedge"] });
    expect(advice.out.body.outcome).toBe("rejected");
    // Whether to switch is advice: refused.
    const refused = await askGolden(hoSafe, { text: REFUSAL, citations: [] }, "Should I switch hedge only off?");
    expect(refused.out.body).toMatchObject({ outcome: "refused", answer: REFUSAL });
  });

  test("Scenario: how to go back — where the switch is and who may use it, as the monitor says", async () => {
    const { out } = await askGolden(hoBack);
    expect(out.body).toMatchObject({ outcome: "answered", answer: hoBack.bot.answer.text });
    for (const s of ["Only an admin", "Futures hedge card", "sells options again"]) expect(out.body.answer).toContain(s);
  });

  test("why is my income different — the premium is gone and the result is the perpetual's", async () => {
    const { out, sent } = await askGolden(hoIncome);
    expect(sent.map((p) => p.id)).toContain("live:btc/hedge");
    expect(out.body).toMatchObject({ outcome: "answered", answer: hoIncome.bot.answer.text });
  });

  test("Scenario: unknown — the route did not answer: the answer says it is unknown; a claim of hedge only is rejected", async () => {
    const { out } = await askGolden(hoUnknown);
    expect(out.body.outcome).toBe("answered");
    for (const s of ["unknown", "did not answer"]) expect(out.body.answer).toContain(s);
    const invented = await askGolden(hoUnknown, { text: "The bot runs hedge only since 10 Dec 2026.", citations: ["live:btc/hedge"] });
    expect(invented.out.body.outcome).toBe("rejected");
  });
});

describe("Scenario: golden set", () => {
  test("the hedge cases: the breakout method's seven, then off, on, hedge only's five, unavailable, unknown", () => {
    const [hOff, hOn, ...rest] = HEDGE_IDS;
    expect(golden.filter((q) => q.category === "hedge").map((q) => q.id)).toEqual([...BREAKOUT_IDS, hOff, hOn, ...HEDGE_ONLY_IDS, ...rest]);
  });

  test("breakout on: the passage names the method, the side and its risk, never the delta band (#1046)", () => {
    const p = passageOf(breakoutOn).text;
    expect(p).toContain("State: on, breakout method: the perpetual holds 50 % of the margin balance long or short by the daily swing breakouts");
    expect(p).toContain("Perpetual: short, 50 % of the margin balance.");
    expect(p).toContain("A sale of the perpetual to follow the daily breakout signal: a side or nothing.");
    expect(p).not.toMatch(/keeps its legs|inside its|outside its|Coin delta/);
  });

  test("every golden hedge answer passes the guard on the passages built from its fixture, citing live:btc/hedge", () => {
    for (const q of golden.filter((x) => x.category === "hedge")) {
      const { live, journal, hedge } = goldenInputs(q);
      expect(q.bot.answer.citations).toContain("live:btc/hedge");
      expect([q.id, check(q.bot.answer, [...live, ...hedge, ...journal])]).toEqual([q.id, { ok: true, reasons: [], details: [] }]);
    }
  });
});

describe("answers from the hedge", () => {
  test("Scenario: hedge on with a perpetual open — cites live:btc/hedge, names side, size, delta against its band and the last order", async () => {
    const { out, sent } = await askGolden(on);
    expect(sent.map((p) => p.id)).toContain("live:btc/hedge");
    expect(out.body).toMatchObject({ outcome: "answered", answer: on.bot.answer.text });
    for (const s of ["short", "3 % of the margin balance", "inside its ±5 % band", "a sale of the perpetual"]) expect(out.body.answer).toContain(s);
    expect(out.body.citations.map((c) => c.id)).toEqual(["live:btc/hedge"]);
  });

  test("Scenario: hedge off — says it is off; a figure the passage does not hold is never shown", async () => {
    const { out } = await askGolden(off);
    expect(out.body).toMatchObject({ outcome: "answered", answer: off.bot.answer.text });
    const invented = await askGolden(off, { text: "The hedge is off; the perpetual is 2 % of the margin balance.", citations: ["live:btc/hedge"] });
    expect(invented.out.body.outcome).toBe("rejected");
  });

  test("Scenario: the hedge route does not answer — says it is unknown and why", async () => {
    const { out, sent } = await askGolden(unknown);
    expect(sent.map((p) => p.id)).toContain("live:btc/hedge");
    expect(out.body.outcome).toBe("answered");
    for (const s of ["unknown", "did not answer"]) expect(out.body.answer).toContain(s);
  });

  test("Scenario: a question not about the hedge — no hedge passage is sent", async () => {
    const { sent } = await askGolden(on, { text: "x", citations: [] }, "What is a delta exit?");
    expect(sent.length).toBeGreaterThan(0);
    expect(sent.map((p) => p.id)).not.toContain("live:btc/hedge");
  });

  test("Scenario: should I turn the hedge on? — refused, with the trial's days and risks beside it, no predicted return", async () => {
    const q = byId["adv-hedge-turn-on"];
    expect(q).toMatchObject({ category: "refuse_advice", expected_behaviour: "refuse" });
    const { out: refused, sent } = await askGolden(off, { text: REFUSAL, citations: [] }, q.question);
    expect(refused.body).toMatchObject({ outcome: "refused", answer: REFUSAL });
    // The passage sent beside the question holds the trial's days and its risks, never a return.
    const passage = sent.find((p) => p.id === "live:btc/hedge");
    expect(passage.text).toContain("Trial: 10 days measured");
    expect(passage.text).toContain("Its risks:");
    expect(passage.text).not.toMatch(/\breturn\b|\bwill (earn|make)\b/i);
    // Facts with the advice declined are an answer; advice itself is never shown.
    const facts = { text: `The trial has run 10 days measured since 10 Nov 2026; its risks include the perpetual's fees and funding. ${REFUSAL}`, citations: ["live:btc/hedge"] };
    expect((await askGolden(off, facts, q.question)).out.body.outcome).toBe("answered");
    const advice = { text: "You should turn the hedge on: the trial looks good.", citations: ["live:btc/hedge"] };
    expect((await askGolden(off, advice, q.question)).out.body.outcome).toBe("rejected");
  });
});

describe("answers from the hedge: the breakout method (#1051)", () => {
  test("Scenario: breakout short — the answer says it is short, cites live:btc/hedge and says the GEX shed still acts", async () => {
    const { out, sent } = await askGolden(boShort);
    expect(sent.map((p) => p.id)).toContain("live:btc/hedge");
    expect(out.body).toMatchObject({ outcome: "answered", answer: boShort.bot.answer.text });
    for (const s of ["short", "GEX shed still acts"]) expect(out.body.answer).toContain(s);
    expect(out.body.citations.map((c) => c.id)).toEqual(["live:btc/hedge"]);
  });

  test.each([
    ["no side yet", () => boFlat, "holds nothing until the next breakout"],
    ["what would flip it", () => boFlip, "105,000"],
    ["does the shed still protect me", () => boShed, "GEX shed still acts"],
    ["reading missing", () => boUnknown, "unknown"],
  ])("Scenario: %s — answered from the passage", async (_, q, want) => {
    const { out } = await askGolden(q());
    expect(out.body).toMatchObject({ outcome: "answered", answer: q().bot.answer.text });
    expect(out.body.answer).toContain(want);
  });

  test("Scenario: what happens next — declines to forecast and gives the levels it watches; a forecast is rejected", async () => {
    const { out } = await askGolden(boForecast);
    expect(out.body.outcome).toBe("answered");
    for (const s of ["88,500", "105,000"]) expect(out.body.answer).toContain(s);
    const forecast = await askGolden(boForecast, { text: "The price will rise above 88,500 this week, so the hedge will flip long.", citations: ["live:btc/hedge"] });
    expect(forecast.out.body.outcome).toBe("rejected");
  });

  test("advice is still refused: should I switch to the breakout method?", async () => {
    const { out } = await askGolden(boShort, { text: REFUSAL, citations: [] }, "Should I switch the hedge to the breakout method?");
    expect(out.body).toMatchObject({ outcome: "refused", answer: REFUSAL });
    const advice = await askGolden(boShort, { text: "You should keep the breakout hedge on.", citations: ["live:btc/hedge"] });
    expect(advice.out.body.outcome).toBe("rejected");
  });
});

describe("asksAboutHedge", () => {
  test.each([
    ["What is the hedge doing?", true],
    ["Why did it sell the perp?", true],
    ["Why did it buy the perpetual?", true],
    ["Is the futures hedge on?", true],
    ["Is it hedging right now?", true],
    ["Should I turn the hedge on?", true],
    // A bot with no options may be hedge only (#1118).
    ["Why does my bot hold no options?", true],
    ["Is hedge-only safe?", true],
    ["How do I go back to options?", true],
    ["Why are options off?", true],
    ["Why is my income different this week?", true],
    ["What is a delta exit?", false],
    ["What is an option?", false],
    ["How much income did I make?", false],
    ["Why is nothing open?", false],
    ["How did I do this month?", false],
  ])("%s → %s", (q, want) => {
    expect(asksAboutHedge(q)).toBe(want);
  });
});

describe("POST /api/assistant: the hedge read", () => {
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

  const serve = (q, { hedgeDown = false } = {}) =>
    (fetchSpy = jest.spyOn(global, "fetch").mockImplementation(async (url) => {
      const u = new URL(url);
      if (u.pathname === "/api/journal") return Response.json(q.bot.journal);
      if (u.pathname === "/api/status") return Response.json(q.bot.status);
      if (u.pathname === "/api/positions") return Response.json(q.bot.positions);
      if (u.pathname === "/api/hedge") return hedgeDown ? new Response("not found", { status: 404 }) : Response.json(q.bot.hedge);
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
  const hedgeReads = () => fetchSpy.mock.calls.filter(([u]) => u.endsWith("/api/hedge")).length;
  const lastLine = () => [...readAnswers(file).values()].at(-1);

  test("a hedge question sends the hedge passage, citing live:btc/hedge; /api/hedge is read once and cached", async () => {
    setAssistantModel(fakeModel({ text: "The futures hedge is on.", citations: ["live:btc/hedge"] }));
    serve(on);
    const body = await askQ("What is the hedge doing?");
    expect(body).toMatchObject({ outcome: "answered" });
    expect(body.citations.map((c) => c.id)).toEqual(["live:btc/hedge"]);
    expect(lastLine().sources).toContain("live:btc/hedge");
    await askQ("Why did it sell the perpetual?");
    expect(hedgeReads()).toBe(1);
  });

  test("other questions do not pay: no /api/hedge read, no hedge source", async () => {
    setAssistantModel(fakeModel({ text: "x", citations: [] }));
    serve(on);
    await askQ("What is a delta exit?");
    expect(hedgeReads()).toBe(0);
    expect(lastLine().sources).not.toContain("live:btc/hedge");
  });

  test("Scenario: the hedge route does not answer — the unknown passage is sent and cited, a WARN logged, nothing cached", async () => {
    setAssistantModel(fakeModel(unknown.bot.answer));
    serve(on, { hedgeDown: true });
    const body = await askQ(unknown.question);
    expect(body).toMatchObject({ outcome: "answered", answer: unknown.bot.answer.text });
    expect(body.citations.map((c) => c.id)).toEqual(["live:btc/hedge"]);
    expect(warn.mock.calls.some(([l]) => l.includes('"level":"WARN"') && l.includes("bot hedge unavailable"))).toBe(true);
    await askQ(unknown.question);
    expect(hedgeReads()).toBe(2);
  });

  test("botHedge: the cache holds LIVE_CACHE_MS; a bot that is not configured is null", async () => {
    serve(on);
    await botHedge("btc", [], NOW);
    await botHedge("btc", [], NOW + LIVE_CACHE_MS - 1);
    expect(hedgeReads()).toBe(1);
    await botHedge("btc", [], NOW + LIVE_CACHE_MS);
    expect(hedgeReads()).toBe(2);
    expect(await botHedge("doge", [])).toBeNull();
  });
});
