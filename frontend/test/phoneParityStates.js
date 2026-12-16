// The fixture states of the phone parity test (#996): the shared result and demo
// fixtures, enriched so every item of the desktop overview appears in at least
// one state, plus halted, frozen, held, stale and bot-down ones. Every time is
// fixed (NOW), so the test sets the clock to it.
import { visitKey, visitRecord } from "@/lib/sincevisit";
import DEMO from "@/test/demoScenarios.json";
import { botFor, payoffFor, tradesFor } from "@/test/resultFixtures";

export const NOW = Date.parse("2026-10-28T15:00:30Z");
const ago = (sec) => new Date(NOW - sec * 1000).toISOString();

export const FREEZE_REASON = "gamma regime turned negative: needs 2 daily closes";
export const TRADE_DETAIL = "ROI 52 % of the premium, target 50 %";

const leg = (type, strike, delta) => ({
  position_id: type,
  instrument: `BTC-27NOV26-${strike}-${type === "put" ? "P" : "C"}`,
  option_type: type,
  side: "sell",
  strike,
  expiry: "2026-11-27T08:00:00Z",
  dte: 29,
  qty: 1,
  entry_price: 0.005,
  mark: 0.0019,
  mark_source: "live",
  mark_as_of: ago(2),
  unrealised_pnl: 0.0031,
  roi_pct: 62,
  greeks: { delta, gamma: 0.00002, theta: -15, vega: 40 },
});

const positions = () => ({
  strangles: [{ id: "btc-a", slot: { dte: 25, delta: 0.16 }, legs: [leg("put", 85000, -0.1), leg("call", 110000, 0.14)] }],
});

const risk = (over = {}, status = {}) => ({
  status: { limit_im_pct: 20, max_mm_pct: 50, frozen: false, regime_known: true, regime_negative: false, reason: "DVOL band (IM 20%)", ...status },
  im_pct: 10,
  mm_pct: 5,
  as_of: ago(10),
  ...over,
});

/** The month's profitable bot, with everything the desktop overview draws: candles, strikes, margin, delta, an environment. */
export function fullBot(kind = "profit", name = "btc") {
  const b = botFor(kind);
  const coin = name.toUpperCase();
  const held = kind !== "none";
  const status = {
    ...b.status,
    underlying: coin,
    as_of: ago(5),
    gex_as_of: ago(40),
    loop_at: ago(5),
    deployment: "mvp",
    version: "v0.9.1",
    sma: DEMO.default["/api/status"].sma,
    flip_buffer_pct: 2.7,
    market: { ...b.status.market, iv_percentile: 55 },
    risk: risk(),
  };
  const summary = {
    ...b.summary,
    underlying: coin,
    as_of: ago(5),
    last_action: { ...b.summary.last_action, detail: TRADE_DETAIL },
  };
  const payoff = { ...payoffFor(kind), underlying: coin, as_of: ago(5), bot_net_delta: held ? -0.04 : 0 };
  return { name, stale: false, updatedAt: NOW - 5000, status, summary, payoff, positions: held ? positions() : { strangles: [] } };
}

const withStatus = (bot, over) => ({ ...bot, status: { ...bot.status, ...over } });
const withSummary = (bot, over) => ({ ...bot, summary: { ...bot.summary, ...over } });

const HELD = [
  { strangle_id: "btc-a", missing: "put", rule: "regime_side", trend: "bear", reason: "no new puts in a bear trend", slot: { dte: 25, delta: 0.16 }, open_leg: "BTC-27NOV26-110000-C" },
];

/** A one-legged strangle: the put is held back. */
function oneLegged(bot) {
  const [st] = bot.payoff.strangles;
  const payoff = {
    ...bot.payoff,
    strangles: [{ ...st, legs: st.legs.filter((l) => l.option_type === "call"), missing: [{ option_type: "put", rule: "regime_side", reason: "no new puts in a bear trend" }] }],
  };
  return withStatus({ ...bot, payoff, positions: { strangles: [{ ...positions().strangles[0], legs: [leg("call", 110000, 0.14)] }] } }, { held_legs: HELD });
}

const frozen = () =>
  withSummary(withStatus(fullBot(), { risk: risk({}, { frozen: true, freeze_reason: FREEZE_REASON }) }), {
    idle: { reason: "risk_frozen", blocked: true, seq: 3, at: ago(600), plain: "No new strangle.", detail: "regime NEGATIVE (1/2 closes)" },
  });

const halted = (name = "btc") => withStatus(fullBot("profit", name), { halted: true });

const HEDGE = {
  available: true,
  enabled: true,
  halted: false,
  testnet: true,
  underlying: "BTC",
  instrument: "BTC-PERPETUAL",
  perp_usd: -3840,
  perp_delta_coin: -0.04,
  perp_mark_price: 95900,
  perp_as_of: ago(10),
  options_delta_coin: 0.04,
  net_delta_coin: 0,
  band_coin: 0.05,
  benchmark: { real_pnl_coin: -0.0012 },
};

/**
 * The breakout hedge (#1072): long since its last signal, its candles read a
 * minute ago, signals on the shared demo candles (2026-09-11 to 2026-11-10) so
 * the price chart draws its arrows and labels (and offers the Signals pill).
 */
const BREAKOUT_HEDGE = {
  ...HEDGE,
  method: "breakout",
  perp_usd: 5000,
  perp_avg_price: 98500,
  breakout_read_at: ago(60),
  breakout: {
    days: 60,
    side: 1,
    since: "2026-10-30T00:00:00Z",
    entry_price: 98500,
    emergency_price: 92000,
    resistance: 104500,
    support: 96200,
    signals: [
      { date: "2026-10-05T00:00:00Z", side: -1, event: "open", price: 99100, stop: 104000 },
      { date: "2026-10-30T00:00:00Z", side: 1, event: "flip", price: 98500, stop: 96000 },
    ],
  },
};

/** One bot of the demo's data (cmd/monitor-demo; "default" is the usability kit's baseline), with a payoff and times of now. */
function demoBot(scenario) {
  const served = DEMO[scenario];
  const status = { ...served["/api/status"], underlying: "BTC", as_of: ago(5), loop_at: ago(5), gex_as_of: ago(40) };
  const bot = {
    name: "btc",
    stale: false,
    updatedAt: NOW - 5000,
    status,
    summary: served["/api/summary"],
    positions: served["/api/positions"],
    payoff: { ...payoffFor("profit"), as_of: ago(5), bot_net_delta: status.greeks?.net_delta ?? 0 },
  };
  return scenario === "hedged" ? { ...bot, hedge: HEDGE } : bot;
}

const state = (bots, over = {}) => ({ names: bots.map((b) => b.name), bots, error: null, ...over });

/** name → useMonitor's data for that state (btc is the bot the phone shows). */
export const STATES = {
  profit: () => state([fullBot("profit")]),
  loss: () => state([fullBot("loss")]),
  "nothing held": () => state([fullBot("none")]),
  "first day": () => state([withSummary(fullBot("none"), { last_action: null, income: { coin: "BTC", months: [], this_month: { closes: 0 } } })]),
  "demo default": () => state([demoBot("default")]),
  "demo mixed": () => state([demoBot("mixed")]),
  "demo drawdown": () => state([demoBot("drawdown")]),
  "demo hedged": () => state([demoBot("hedged")]),
  "breakout hedge": () => state([{ ...fullBot(), hedge: BREAKOUT_HEDGE }]),
  halted: () => state([halted()]),
  frozen: () => state([frozen()]),
  "held back": () => state([oneLegged(fullBot())]),
  "put side shed": () => state([withStatus(oneLegged(fullBot()), { held_legs: [{ ...HELD[0], rule: "gex_shed" }] })]),
  warnings: () => state([withStatus(fullBot(), { loop_at: ago(900), risk: risk({ im_over_limit: true, im_pct: 24 }) })]),
  stale: () => state([{ ...withStatus(fullBot(), { as_of: ago(3600), gex_as_of: ago(3600) }), stale: true, updatedAt: NOW - 3_600_000 }]),
  "bot down": () => state([{ name: "btc", stale: true, error: "connect ECONNREFUSED" }]),
  "strangle list unknown": () => state([{ ...fullBot(), payoff: null, payoffError: "payoff timed out" }]),
  "monitor server down": () => ({ names: null, bots: [], error: "monitor server: Failed to fetch" }),
  "two bots": () => state([fullBot("profit"), fullBot("profit", "eth")]),
  "other bot halted": () => state([fullBot("profit"), halted("eth")]),
  "other bot offline": () => state([fullBot("profit"), { ...fullBot("profit", "eth"), stale: true, error: "connect ECONNREFUSED" }]),
};

/** What useMonitor serves for one state. */
export function monitorData(name) {
  const s = STATES[name]();
  // One close an hour ago, so "Since you last looked" has a close to list.
  const recent = { ...tradesFor("profit")[0], seq: 9, at: ago(3600) };
  const trades = Object.fromEntries(s.bots.map((b) => [b.name, [...tradesFor("profit"), recent].map((t) => ({ ...t, bot: b.name }))]));
  return { feed: [], history: [], trades, tradesComplete: Object.fromEntries(s.bots.map((b) => [b.name, true])), hedgeEvents: {}, pollMs: 1000, polledAt: NOW, ...s };
}

/** A visit two days ago in this browser, so "Since you last looked" has something to compare. */
export function rememberVisit(bots) {
  window.localStorage.clear();
  for (const b of bots) {
    const record = visitRecord(b, NOW - 2 * 86_400_000);
    if (record) window.localStorage.setItem(visitKey(b.name), JSON.stringify(record));
  }
}
