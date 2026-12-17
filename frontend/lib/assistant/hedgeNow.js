// Server-side only: the assistant's "Hedge now" passage (#877). A question
// about the futures hedge, with a bot, gets one passage, live:<bot>/hedge,
// from the bot's GET /api/hedge and the hedge lines of the journal already
// read for the question: whether the hedge is on, off or cannot trade, the
// perpetual's side and size, the coin delta against its band, the newest hedge
// order and the trial's days. Percentages and counts only — no amount, no
// account detail: a bot may run live and the review log is a file.
// Switched on with the breakout method (#1051) it says that method's facts
// instead: the signal and the side held, what would flip, close or open it
// (market price levels), that the GEX shed still acts, and its risks.
// With options off, hedge only (#1059, #1118), it says so first: no option
// held or sold, the method the perpetual alone runs, that the risk is the
// perpetual's, where the monitor shows it and who can end it. Never said for
// a bot that sells options.
import { hedgeOrderSentence, HEDGE_ORDER_CHANGES } from "@/lib/hedgeWords";
import { PERP_FLAT_USD } from "@/lib/futuresHedge";

// A question about the futures hedge or the perpetual: only these pay for the hedge passage.
// A bot with no options (#1118) may be hedge only: "why does it hold no options?", "how do I go back to options?",
// "why is my income different?" read the hedge too, so the passage can say whether options are off.
const HEDGE_PATTERNS = [
  /\bhedg(e|es|ed|ing)\b/i,
  /\bperp(etual)?s?\b/i,
  /\bfutures?\b/i,
  /\b(no|zero|without)\s+options?\b/i,
  /\boptions?\s+(are\s+|is\s+)?(switched\s+|turned\s+)?off\b/i,
  /\bback\s+to\s+(selling\s+)?options\b/i,
  /\bincome\b.*\b(different|changed|lower|smaller|dropped|less)\b/i,
];

/** Whether a question asks about the futures hedge or the perpetual (#877). */
export function asksAboutHedge(question) {
  const q = String(question ?? "");
  return HEDGE_PATTERNS.some((re) => re.test(q));
}

// docs/hedge-trial.md "Minimum span": no figure, and the verdict "needs more days", under it.
export const HEDGE_TRIAL_MIN_DAYS = 7;
// The journal read for a question (service.js JOURNAL_DAYS): repeated here to avoid a cycle.
const JOURNAL_WINDOW_DAYS = 7;
const DAY_MS = 86_400_000;
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const pad = (n) => String(n).padStart(2, "0");
const isNum = (v) => typeof v === "number" && Number.isFinite(v);
const pct = (v) => v.toLocaleString("en-US", { maximumFractionDigits: 1 });
const signed = (v) => `${v > 0 ? "+" : v < 0 ? "−" : ""}${pct(Math.abs(v))}`;

/** A time as ms, or null for none and for Go's zero time (year 1). */
function timeMs(iso) {
  const t = Date.parse(iso ?? "");
  return Number.isNaN(t) || new Date(t).getUTCFullYear() < 2000 ? null : t;
}

/** "22 Nov 10:00" (UTC). */
function shortTime(ms) {
  const d = new Date(ms);
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;
}

/** "27 Nov 2026" (UTC). */
function day(ms) {
  const d = new Date(ms);
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
}

/** The margin balance in coin the band stands for (band = band_pct % of it); null when unknown. */
const balanceCoin = (h) => (h.band_coin > 0 && h.band_pct > 0 ? h.band_coin / (h.band_pct / 100) : null);

/** On, off or unable to trade, and why, in the monitor's words. */
function stateLine(h, route) {
  if (h.available && h.enabled && h.options_off) return hedgeOnlyStateLine(h, route);
  const live = h.testnet === false ? ` This is a live account: ${route?.switch_off_reason || "the experiment is testnet-only"}, so it cannot be switched on here.` : " The experiment runs on testnet only.";
  if (!h.available) return `State: unavailable: ${h.unavailable || "this bot cannot run the futures hedge"}. The GEX shed protects the book as usual.${live}`;
  if (!h.enabled) return `State: off: the GEX shed buys the threatened side back as usual, and the perpetual holds nothing for the book.${live}`;
  if (h.kill_switch) return `State: on, but the kill switch fired: the bot trades nothing until a person restarts it.${live}`;
  if (h.halted) return `State: on, but it cannot trade now: ${h.halt_reason || "the exchange refuses its orders"}. The GEX shed protects the book meanwhile; the bot looks again by itself.${live}`;
  if (h.stood_down) return `State: on, but standing down: ${h.stood_down}. The GEX shed protects the book meanwhile.${live}`;
  if (h.not_holding) return `State: on, but not holding the delta: ${h.not_holding}. The GEX shed is back on until the hedge can trade again.${live}`;
  return `State: on: the GEX shed keeps its legs and the perpetual holds the book's coin delta inside its band.${live}`;
}

/** Hedge only under the delta method (#1118): no option is held, so no shed and no option delta to offset. */
function hedgeOnlyStateLine(h, route) {
  const live = h.testnet === false ? ` This is a live account: ${route?.switch_off_reason || "the experiment is testnet-only"}.` : " The experiment runs on testnet only.";
  const noShed = "no option is held, so the GEX shed has nothing to close";
  if (h.kill_switch) return `State: on, hedge only, but the kill switch fired: the bot trades nothing until a person restarts it.${live}`;
  if (h.halted) return `State: on, hedge only, but it cannot trade now: ${h.halt_reason || "the exchange refuses its orders"}. The bot looks again by itself; ${noShed}.${live}`;
  if (h.not_holding) return `State: on, hedge only, but not holding the delta: ${h.not_holding}; ${noShed}.${live}`;
  return `State: on, hedge only: the perpetual holds the book's coin delta inside its band, and with no option held that delta is the perpetual's own; ${noShed}.${live}`;
}

/**
 * Hedge only (#1059, #1118): options off, as the monitor says it. Said only while options_off is set;
 * no prediction, no advice, no amount: the method, since when, the risk, where the figures are and who ends it.
 */
function hedgeOnlyLine(h) {
  if (!h.options_off) return "";
  const since = timeMs(h.options_off_since);
  const when = since == null ? " (since when is unknown: the bot did not say)" : ` since ${day(since)}`;
  const method = h.method === BREAKOUT ? "breakout" : "delta";
  const usdc = h.size_unit ? " Its perpetual is the coin's USDC perpetual: its results, fees and funding are in USDC." : "";
  return (
    `Options: off, hedge only${when}: every option leg was bought back at market and the bot sells no option; the perpetual alone runs the ${method} method.` +
    " Hedge only is a testnet experiment, not the usual strategy: no option premium comes in, and the book's gain or loss is the perpetual's alone, with its fees and funding." +
    " The monitor shows it on the Account page's Futures hedge card, the hedge line on Overview, Positions and Details (pro)." +
    " Only an admin can end it: switching the futures hedge off on that card closes the perpetual and sells options again." +
    usdc
  );
}

/** The perpetual's side and size as % of the margin balance. */
function perpLine(h) {
  if (!isNum(h.perp_usd) || Math.abs(h.perp_usd) < PERP_FLAT_USD) return "Perpetual: none open.";
  const side = h.perp_usd < 0 ? "short" : "long";
  const left = h.enabled ? "" : " (left open with the hedge off)";
  const bal = balanceCoin(h);
  if (bal == null || !isNum(h.perp_delta_coin)) return `Perpetual: ${side}${left}; its size as a share of the margin balance is unknown: the margin balance was not read this cycle.`;
  return `Perpetual: ${side}${left}, ${pct((Math.abs(h.perp_delta_coin) / bal) * 100)} % of the margin balance.`;
}

/** The book's coin delta against the band, and the hour's orders, while the hedge is on. */
function deltaLine(h) {
  if (!h.available || !h.enabled) return "Coin delta: the hedge holds none while it is off.";
  const bal = balanceCoin(h);
  if (bal == null || !isNum(h.net_delta_coin)) return "Coin delta against its band: unknown: the margin balance was not read this cycle, so the hedge trades nothing.";
  const net = (h.net_delta_coin / bal) * 100;
  const inside = Math.abs(net) < h.band_pct;
  const next = inside ? "" : " The next cycle that can trade brings it back with the perpetual.";
  const orders = isNum(h.orders_last_hour) && isNum(h.max_orders_per_hour) ? ` Hedge orders in the last hour: ${h.orders_last_hour} of the ${h.max_orders_per_hour} allowed.` : "";
  return `Coin delta: ${signed(net)} % of the margin balance, ${inside ? "inside" : "outside"} its ±${pct(h.band_pct)} % band.${next}${orders}`;
}

/** The newest hedge journal line whose change is one of reasons, or null. */
function newestHedgeLine(journal, reasons) {
  let newest = null;
  for (const p of journal ?? []) {
    if (p.event !== "hedge" || !reasons.includes(p.reason)) continue;
    if (!newest || newest.seq < p.seq) newest = p;
  }
  return newest;
}

/** "20 Nov 11:40 UTC", or "time unknown". */
function lineTime(p) {
  const at = timeMs(p.lastAt);
  return at == null ? "time unknown" : `${shortTime(at)} UTC`;
}

/**
 * The newest hedge order of the journal read, in plain words with its reason;
 * after: a journal seq, orders at or before it are left out (an order of the method before the last switch).
 */
function orderLine(journal, method = "delta", after = -Infinity) {
  const newest = newestHedgeLine(
    (journal ?? []).filter((p) => !(p.seq <= after)),
    HEDGE_ORDER_CHANGES,
  );
  if (!newest) return `Newest hedge order: none in the journal of the last ${JOURNAL_WINDOW_DAYS} days${after > -Infinity ? " since the hedge was last switched" : ""}.`;
  // A line that recorded its method (#1046) is worded by it; an older line by the method given.
  return `Newest hedge order (${lineTime(newest)}): ${hedgeOrderSentence(newest.reason, newest.side, newest.method || method)}`;
}

// ---- The breakout method (#1051) ----------------------------------------
// The perpetual holds a fixed share of the margin balance long or short by
// the daily swing breakouts (internal/strategy/breakout.go), and the GEX shed
// keeps working. Market price levels, percentages and counts only: the
// target in USD and the perpetual's amount are never said.

const BREAKOUT = "breakout";
const HEDGE_SIGNAL = "hedge_signal"; // orders.HedgeSignal
const HEDGE_MODE_CHANGED = "hedge_mode_changed"; // orders.HedgeModeChanged: switched on, off or of method
// The candles are read every 15 min (config.FixedBreakoutRefreshMinutes): a read older than this means the reads fail.
const BREAKOUT_READ_STALE_MS = 60 * 60_000;
const SIDE = { 1: "long", [-1]: "short" };
// Why the signal took its side or went flat (BreakoutState.Event).
const SIGNAL_WHY = {
  open: "the first breakout",
  flip: "an opposite breakout",
  emergency: "the emergency stop",
  stop: "its stop",
  flat: "an opposite breakout with no side to open",
};

/** A market price level: "88,500" (the guard reads it as 88500). */
const px = (v) => v.toLocaleString("en-US", { maximumFractionDigits: 2 });
const isLevel = (v) => isNum(v) && v > 0;
/** "2nd", "11th". */
const ordinal = (n) => `${n}${n % 100 >= 11 && n % 100 <= 13 ? "th" : { 1: "st", 2: "nd", 3: "rd" }[n % 10] || "th"}`;

/** The breakout method's state line: on, halted or killed, and that the GEX shed still acts. */
function breakoutStateLine(h, route) {
  const live = h.testnet === false ? ` This is a live account: ${route?.switch_off_reason || "the experiment is testnet-only"}.` : " The experiment runs on testnet only.";
  // Hedge only (#1118): no option leg is left for the shed to act on.
  const shed = h.options_off ? "no option is held, so the GEX shed has nothing to close" : "the GEX shed still acts on the option legs as with the hedge off";
  if (h.kill_switch) return `State: on, breakout method, but the kill switch fired: the bot trades nothing until a person restarts it.${live}`;
  if (h.halted) return `State: on, breakout method, but it cannot trade now: ${h.halt_reason || "the exchange refuses its orders"}. The bot looks again by itself; ${shed}.${live}`;
  if (h.not_holding) return `State: on, breakout method, but it is not holding its side: ${h.not_holding}; ${shed}.${live}`;
  const share = isNum(h.breakout_share_pct) ? `${pct(h.breakout_share_pct)} %` : "a fixed share";
  const mode = h.options_off ? "breakout method, hedge only" : "breakout method";
  return `State: on, ${mode}: the perpetual holds ${share} of the margin balance long or short by the daily swing breakouts, or nothing between trades; ${shed}.${live}`;
}

/** Killed, halted or not holding: the hedge does not hold the signal's side, whatever the signal says. */
const cannotHold = (h) => Boolean(h.kill_switch || h.halted || h.not_holding);

/** The side the perpetual is open on: 1 long, -1 short, 0 none (under PERP_FLAT_USD, or not read). */
const perpSide = (h) => (!isNum(h.perp_usd) || Math.abs(h.perp_usd) < PERP_FLAT_USD ? 0 : Math.sign(h.perp_usd));

/**
 * The signal, its day and why, and the side the bot holds; unknown with the reason when the candles were not read.
 * "Side held" is said only when the perpetual is open on that side (or flat for none) and the hedge can hold it (#1051 review):
 * otherwise it is the side the signal gives, and the Perpetual line says what is open.
 */
function signalLine(h, nowMs) {
  const b = h.breakout;
  if (!b) return "Breakout signal: unknown: the daily candles of the perpetual have not been read since the bot started, so the signal and the side it holds cannot be said now.";
  const readAt = timeMs(h.breakout_read_at);
  const stale = readAt != null && nowMs - readAt > BREAKOUT_READ_STALE_MS ? "; older than an hour, so the latest reads failed and this is the last signal known" : "";
  const read = readAt == null ? "" : ` (daily candles read ${shortTime(readAt)} UTC${stale})`;
  const since = timeMs(b.since);
  const when = since == null ? "" : ` since ${day(since)}${b.live ? " (today, before the daily close)" : ""}`;
  const j = h.breakout_join;
  const open = perpSide(h);
  const canHold = !cannotHold(h);
  const notClosed = open !== 0 ? "; the perpetual is not closed yet" : "";
  if (SIDE[b.side]) {
    const entry = isLevel(b.entry_price) ? ` at ${px(b.entry_price)}` : "";
    const why = b.event === "open" && isLevel(b.stop_price) ? "a breakout" : SIGNAL_WHY[b.event] || "a breakout";
    const signal = `Breakout signal${read}: ${SIDE[b.side]}${when}${entry} (${why}).`;
    if (j?.stopped && j.side === b.side) {
      const at = timeMs(j.stopped_at);
      const hit = `the late join's own stop at ${px(j.stop)} was hit${at == null ? "" : ` on ${day(at)}`}`;
      if (canHold && open === 0) return `${signal} Side held: none: ${hit}, so the perpetual holds nothing until the signal changes.`;
      // The close failed, is still working or cannot be sent (#1051 review round 2): never said to be flat.
      return `${signal} Side the signal gives: none for now: ${hit}, so the hedge holds no side until the signal changes${notClosed}.`;
    }
    if (canHold && open === b.side) return `${signal} Side held: ${SIDE[b.side]}.`;
    // Killed, halted, not holding, or not filled yet: the signal's side is not the side held; the Perpetual line above says what is open.
    return `${signal} Side the signal gives: ${SIDE[b.side]}, not held now.`;
  }
  // Flat after a trade (BreakoutState.Detail's rule): its stop, its exit or an opposite breakout with no side to open.
  const flatWhy = { stop: SIGNAL_WHY.stop, target: `the ${b.exit_swings} new swings in favour`, flat: SIGNAL_WHY.flat }[b.event];
  const signal = flatWhy && since != null ? `flat${when} (${flatWhy})` : `no breakout yet in ${b.days} daily candles`;
  if (canHold && open === 0) return `Breakout signal${read}: ${signal}. Side held: none: the hedge holds nothing until the next breakout.`;
  return `Breakout signal${read}: ${signal}. Side the signal gives: none until the next breakout${notClosed}.`;
}

/** What would flip, close or open it: the levels the signal watches, a waiting confirmation and a late join's own stop. */
function changeLine(h) {
  const b = h.breakout;
  if (!b) return "";
  // ETH also confirms a downside breakout (strategy.BreakoutParamsFor); every coin confirms an upside one.
  const up = (what) =>
    isLevel(b.resistance) ? `a daily close above the swing high at ${px(b.resistance)}, confirmed by the next close above that day's high, ${what}` : "no swing high is set yet, so no upside breakout can come until one forms";
  const down = (what) =>
    isLevel(b.support)
      ? `a daily close below the swing low at ${px(b.support)}${h.underlying === "ETH" ? ", confirmed by the next close below that day's low," : ""} ${what}`
      : "no swing low is set yet, so no downside breakout can come until one forms";
  const parts = [];
  if (b.side === 1) parts.push(down("flips it short"));
  else if (b.side === -1) parts.push(up("flips it long"));
  else parts.push(up("opens it long"), down("opens it short"));
  if (SIDE[b.side] && isLevel(b.emergency_price)) {
    const away = isLevel(b.entry_price) ? ` (${pct(Math.round(Math.abs(b.emergency_price / b.entry_price - 1) * 100))} % against the entry)` : "";
    parts.push(`the price reaching the emergency stop at ${px(b.emergency_price)}${away} flips it at once`);
  }
  if (SIDE[b.side] && isLevel(b.stop_price)) {
    const cap = isNum(b.stop_cap_pct) ? `, at most ${pct(b.stop_cap_pct)} % from the entry` : "";
    parts.push(`the price reaching its stop at ${px(b.stop_price)} (the opposite swing${cap}, trailed to each new swing in favour) closes it`);
  }
  if (SIDE[b.side] && b.exit_swings > 0) {
    parts.push(`the close of the ${ordinal(b.exit_swings)} new swing in favour closes it (${b.swings_in_favour ?? 0} so far)`);
  }
  // Already long, confirming a new upside breakout changes neither the side nor the position (#1051 review).
  if (b.side !== 1 && isLevel(b.confirm_high)) parts.push(`an upside breakout waits for its confirmation: a daily close above ${px(b.confirm_high)} confirms it, otherwise it is dropped`);
  const j = h.breakout_join;
  if (j?.late && !j.stopped && j.side === b.side && isLevel(j.stop) && isLevel(j.price)) {
    const at = timeMs(j.at);
    const away = pct(Math.round(Math.abs(j.stop / j.price - 1) * 100));
    parts.push(`the bot joined this side late${at == null ? "" : ` on ${day(at)}`} at ${px(j.price)}, so its own stop at ${px(j.stop)} (${away} % against the join) closes the perpetual until the signal changes`);
  }
  return `What would change it: ${parts.join("; ")}. These are the levels the rule watches, not a forecast.`;
}

/** The newest hedge_signal line of the journal read. */
function signalJournalLine(journal) {
  const newest = newestHedgeLine(journal, [HEDGE_SIGNAL]);
  if (!newest) return `Newest signal line: none in the journal of the last ${JOURNAL_WINDOW_DAYS} days.`;
  // Written when the signal or the bot's side changes, and again at a restart or a switch of method (noteBreakoutSignal): not always a change.
  return `Newest signal line in the journal (${lineTime(newest)}): written when the signal or the bot's side changes, and again after a restart or a switch; the signal and side above are as they are now.`;
}

/** Since when it runs, and the method's risks; the hedge-versus-shed verdict does not apply to it. */
function breakoutRiskLine(h) {
  const since = timeMs(h.since);
  const on = since == null ? "" : `Switched on ${day(since)}. `;
  const share = isNum(h.breakout_share_pct) ? `${pct(h.breakout_share_pct)} %` : "a fixed share";
  const max = isNum(h.max_orders_per_hour) ? h.max_orders_per_hour : "a fixed number of";
  return (
    `${on}The weekly hedge-versus-shed comparison is for the delta method and does not judge this one.` +
    ` Its risks: the perpetual is a directional position of ${share} of the margin balance, so a move against its side loses until a flip or a stop;` +
    ` a breakout that turns back flips it at a loss; the perpetual's fees and funding; at most ${max} hedge orders an hour.`
  );
}

/** The breakout method's passage lines. */
function breakoutLines(h, route, journal, nowMs) {
  // An order before the newest switch (on, off or of method) may be the delta method's: not worded as the breakout's (#1051 review).
  const switched = newestHedgeLine(journal, [HEDGE_MODE_CHANGED])?.seq ?? -Infinity;
  return [hedgeOnlyLine(h), breakoutStateLine(h, route), perpLine(h), signalLine(h, nowMs), changeLine(h), signalJournalLine(journal), orderLine(journal, BREAKOUT, switched), breakoutRiskLine(h)].filter(Boolean);
}

/** The trial's days since the ledger began, not started or needing more days (docs/hedge-trial.md), and its risks. */
function trialLine(h, nowMs) {
  const max = isNum(h.max_orders_per_hour) ? h.max_orders_per_hour : "a fixed number of";
  const risks =
    ` Its risks: the perpetual's fees and funding, a hedge that cannot trade (the GEX shed then takes over), and at most ${max} hedge orders an hour;` +
    " the comparison is shadow-based on testnet prices, not a result.";
  const since = timeMs(h.benchmark?.since);
  if (timeMs(h.since) == null || since == null) return `Trial: not started: the hedge has never been switched on.${risks}`;
  const days = Math.max(0, Math.floor((nowMs - since) / DAY_MS));
  const measured = `Trial: ${days} day${days === 1 ? "" : "s"} measured since ${day(since)}`;
  if (days < HEDGE_TRIAL_MIN_DAYS) {
    const missing = HEDGE_TRIAL_MIN_DAYS - days;
    return `${measured}: needs more days, ${missing} still missing of the ${HEDGE_TRIAL_MIN_DAYS} the comparison needs.${risks}`;
  }
  return `${measured}; the weekly evidence report gives its verdict.${risks}`;
}

/**
 * The futures hedge now (#877) as the citable passage "live:<bot>/hedge":
 * whether it is on, off or cannot trade (and why), the perpetual's side and
 * size as % of the margin balance, the coin delta against its band, the
 * newest hedge order of the journal read and the trial's days with its
 * risks. Percentages and counts only. route: GET /api/hedge's JSON
 * ({ hedge, switchable, switch_off_reason }); journal: journalPassages;
 * error: why the route could not be read, which makes the passage "unknown".
 */
export function hedgePassage(bot, { route = null, journal = [], error = "", nowMs = Date.now() } = {}) {
  const base = { id: `live:${bot}/hedge`, source: `live:${bot}`, title: `${bot} futures hedge now`, live: true };
  const h = route?.hedge;
  if (!h) return { ...base, text: `Hedge now: unknown: ${error || "the bot's hedge route did not answer"}. Whether the hedge is on, and why it traded, cannot be said now.` };
  const head = `Hedge now (read ${shortTime(nowMs)} UTC):`;
  // #1051: switched on with the breakout method, the passage says what that method does; otherwise it is the delta method's.
  if (h.available && h.enabled && h.method === BREAKOUT) return { ...base, text: [head, ...breakoutLines(h, route, journal, nowMs)].join(" ") };
  const on = h.available && h.enabled;
  const lines = [head, ...(on && h.options_off ? [hedgeOnlyLine(h)] : []), stateLine(h, route), perpLine(h), deltaLine(h), orderLine(journal), trialLine(h, nowMs)];
  return { ...base, text: lines.join(" ") };
}
