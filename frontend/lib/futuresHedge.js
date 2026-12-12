// The futures hedge on Overview, Details and Positions (#666): which state it
// is in and its figures, coin first. No React, no fetching. `h` is the `hedge`
// object of GET /api/bots/<bot>/hedge.
import { ageSeconds, formatAge, formatCoin, formatUSD, isNumber } from "./format";
import { formatSignedUSD } from "./summary";

/** Two bot cycles: the perpetual is read once a cycle (about 40 s) while the mode is on. */
export const HEDGE_STALE_SEC = 80;

/** The size under which the perpetual counts as closed: the bot's own test. */
export const PERP_FLAT_USD = 0.5;

/** "on", "paused", "off_open" (a position left with the mode off), "off"; null without a reading. */
export function hedgeState(h) {
  if (!h) return null;
  if (h.enabled) return h.halted || h.stood_down ? "paused" : "on";
  return isNumber(h.perp_usd) && Math.abs(h.perp_usd) >= PERP_FLAT_USD ? "off_open" : "off";
}

/** Off and flat shows nothing on any page. */
export const hedgeShown = (h) => ["on", "paused", "off_open"].includes(hedgeState(h));

export const HEDGE_HEADLINE = {
  on: "Futures hedge ON",
  paused: "Futures hedge paused",
  off_open: "Futures hedge OFF · position still open",
};

export const HEDGE_BADGE = {
  on: { tone: "good", text: "ON" },
  paused: { tone: "warn", text: "Paused" },
  off_open: { tone: "warn", text: "OFF · position still open" },
};

/**
 * What a pause means, with its reason; null with none. Only a halt with a
 * reason gives the shed back: without one (the kill switch) the bot is idle.
 * A hedge standing down on a one-sided book (#813) says so.
 */
export function pausedWords(h) {
  // Under breakout the shed never stopped: it is not "meanwhile" (#1046).
  const shed = isBreakout(h) ? "The GEX shed acts as always; the perpetual waits." : "The GEX shed protects the book meanwhile.";
  if (h.halt_reason) return `${h.halt_reason}. ${shed}`;
  if (h.stood_down) return `Standing down: ${h.stood_down}. ${shed}`;
  return null;
}

/** The breakout method (#1046): the perpetual holds a share of the balance long or short; the GEX shed keeps working. */
export const isBreakout = (h) => h?.method === "breakout";

/** "long", "short" or null: the breakout signal's side. */
function signalSide(b) {
  const s = b?.side;
  return isNumber(s) ? (s > 0 ? "long" : s < 0 ? "short" : null) : null;
}

/** "long", "short" or null: what the perpetual actually holds. */
function perpSide(h) {
  return isNumber(h.perp_usd) && Math.abs(h.perp_usd) >= PERP_FLAT_USD ? (h.perp_usd < 0 ? "short" : "long") : null;
}

/**
 * The bot's late join of the signal's side (#1036 follow-up), when it is the
 * same side and day as the signal: it has its own stop, and once that is hit
 * the perpetual holds nothing until the signal changes. Null otherwise.
 */
function lateJoin(h) {
  const b = h.breakout;
  const j = h.breakout_join;
  if (!b || !j || !j.late || j.side !== b.side) return null;
  return String(j.since ?? "").slice(0, 10) === String(b.since ?? "").slice(0, 10) ? j : null;
}

/**
 * Why the signal took its side, from its event (#1046 review): a daily close
 * past a swing, or the emergency stop (a move against the previous side's
 * entry, possibly intraday). Empty when the event does not say.
 */
function sideReason(b, side) {
  if (b.event === "emergency") {
    // The new side's emergency price sits the same % from its entry as the old one's did.
    const pct = b.emergency_price > 0 && b.entry_price > 0 ? Math.round((Math.abs(b.emergency_price - b.entry_price) / b.entry_price) * 100) : null;
    return `the price moved ${pct ? `${pct} % ` : ""}against the previous side's entry and the emergency stop flipped it`;
  }
  if (b.event === "open" || b.event === "flip") return `the price closed past a daily swing ${side === "short" ? "low" : "high"}`;
  return "";
}

/** Why the perpetual's position is unknown (never read; read long ago when now is given), or "" when it is known. */
function perpUnknownWhy(h, now) {
  if (hedgeUnread(h)) return "the perpetual was not read yet";
  const age = now == null ? null : hedgeStaleAge(h, now);
  return age == null ? "" : `last read ${formatAge(age)}`;
}

/** "$48,000 short": the perpetual's size and side as it is now. */
const perpHeld = (h) => `a ${perpSide(h)} of ${formatUSD(Math.abs(h.perp_usd))}`;

/**
 * What the breakout perpetual holds, in one sentence that never claims a side
 * the bot does not hold (#1046 review): "holds" only while the hedge is on and
 * the perpetual is open on the signal's side; otherwise the signal and what
 * the perpetual really holds, each said apart.
 */
function breakoutHolds(h, target, unknownWhy) {
  const instrument = h.instrument ?? "the perpetual";
  const b = h.breakout;
  // A position never read (or read long ago) is unknown, never "nothing" (#1046 review 2).
  if (unknownWhy) return `What ${instrument} holds is unknown: ${unknownWhy}`;
  if (!b) return `${instrument}'s side is unknown: no daily candles read yet`;
  const signal = signalSide(b);
  const held = perpSide(h);
  const actual = held ? `${instrument} holds ${perpHeld(h)}` : `${instrument} holds nothing`;
  if (!signal) return held ? `The breakout signal has no side; ${actual}` : `${instrument} holds nothing until the next daily breakout`;
  const reason = sideReason(b, signal);
  const why = `${sinceDay(b.since)}${reason ? `: ${reason}` : ""}`;
  if (!h.enabled) return `The hedge is off. The breakout signal is ${signal}${why}; ${actual}`;
  const join = lateJoin(h);
  if (join?.stopped) {
    const at = join.stop > 0 ? ` at ${formatUSD(join.stop)}` : "";
    return `${instrument} holds nothing: its own stop${at} closed the late ${signal}; it waits for the signal to change (the signal is ${signal}${sinceDay(b.since)})`;
  }
  if (held !== signal) return `The breakout signal is ${signal}${why}; ${actual} until its next trade`;
  return `${instrument} holds a ${signal}${target ? ` of ${target}` : ""}${why}`;
}

/** "since 2026-12-01"; empty without a day (Go's zero time included). */
function sinceDay(iso) {
  return typeof iso === "string" && iso.length >= 10 && !iso.startsWith("0001-") ? ` since ${iso.slice(0, 10)}` : "";
}

/**
 * What flips or closes the breakout hedge, per coin, from the data: ETH's rule
 * set carries a stop and an exit after N swings in favour (#1040), BTC's an
 * emergency flip at a % against the entry. Empty without the signal.
 */
function breakoutRules(b) {
  if (!b) return "";
  if (b.exit_swings > 0 || b.stop_cap_pct > 0) {
    const cap = b.stop_cap_pct > 0 ? ` (at most ${b.stop_cap_pct} % from the entry)` : "";
    const exit = b.exit_swings > 0 ? `, or the close of its ${ordinal(b.exit_swings)} new swing in its favour,` : "";
    return `Its stop at the last opposite swing${cap}${exit} closes it until the next breakout; an opposite breakout flips it.`;
  }
  const flip = "An opposite daily breakout flips it at the close";
  if (b.emergency_price > 0 && b.entry_price > 0) {
    const pct = Math.round((Math.abs(b.emergency_price - b.entry_price) / b.entry_price) * 100);
    return `${flip}; a price ${pct} % against its entry (${formatUSD(b.emergency_price)}) flips it at once.`;
  }
  return `${flip}.`;
}

const ordinal = (n) => ({ 1: "1st", 2: "2nd", 3: "3rd" })[n] ?? `${n}th`;

/** "$48,000 (50 % of the margin balance)"; empty without a target. */
function targetWords(h) {
  if (!(h.breakout_target_usd > 0)) return "";
  return `${formatUSD(h.breakout_target_usd)}${h.breakout_share_pct > 0 ? ` (${h.breakout_share_pct} % of the margin balance)` : ""}`;
}

/** The breakout method's main risk, the same sentence everywhere. */
export const BREAKOUT_RISK = "The risk: a large one-way position that loses if the price turns before the signal flips or closes it.";

/** The GEX shed under breakout, the same sentence everywhere. */
export const BREAKOUT_SHED = "The GEX shed still buys back the threatened side, as usual.";

/**
 * The hedge's words per method (#1046), from GET /api/hedge (`method`,
 * `breakout`, `breakout_target_usd`): every hedge surface reads these, so
 * no surface describes the delta method while breakout runs. The delta
 * method's sentences are those the surfaces said before (unchanged).
 * Returns { method, name, holds, short, rules, risk, switchTip, switchOn: [..], notHolding, row }.
 * unit: the coin, for the band. now (ms, optional): with it an old reading
 * of the perpetual also makes its side unknown; a never-read one always does.
 */
export function methodWords(h, unit, now) {
  const band = formatCoin(h?.band_coin, unit, 4);
  if (!isBreakout(h)) {
    return {
      method: "delta",
      name: "delta hedge",
      holds: `${h?.instrument ?? "the perpetual"} holds the book's direction within ±${band}`,
      short: `the GEX shed keeps its legs and ${h?.instrument ?? "the perpetual"} holds the book's direction within ±${band}.`,
      rules: "",
      risk: "The hedge removes direction only: a big move still costs through gamma, and each re-hedge pays a fee and the spread.",
      switchTip: "Switch on: the GEX shed keeps its legs, a future offsets their direction",
      switchOn: [
        "From the next cycle the GEX shed no longer buys a side back: those legs stay open. If the hedge cannot trade, the shed works as usual until it can.",
        `The bot trades ${h?.instrument ?? "the perpetual"} whenever the book's direction (delta) is beyond ±${band}, to bring it back to zero: at most ${h?.max_orders_per_hour ?? 12} orders an hour, each at the best price on the book.`,
        "The hedge removes direction only: a big move still costs through gamma, and each re-hedge pays a fee and the spread.",
        "Stop-loss, delta exit, the margin cut and the kill switch (which also closes the bot's own perpetual) work as before.",
      ],
      notHolding: `is not holding the book's direction, so the GEX shed buys the threatened side back as usual.`,
      row: `holds the book's delta at zero within ±${Math.abs(h?.band_coin ?? 0).toFixed(4)} ${unit}`,
    };
  }
  const instrument = h.instrument ?? "the perpetual";
  const b = h.breakout;
  // The side said everywhere is what the perpetual really holds (#1046 review), never the signal alone.
  const unknownWhy = perpUnknownWhy(h, now);
  const side = unknownWhy ? "unknown" : perpSide(h);
  const target = targetWords(h);
  const holds = breakoutHolds(h, target, unknownWhy);
  const join = lateJoin(h);
  const ownStop = join && !join.stopped && join.stop > 0 ? ` Joined late, its own stop at ${formatUSD(join.stop)} closes it until the signal changes.` : "";
  const rules = `${breakoutRules(b)}${ownStop}`.trim();
  return {
    method: "breakout",
    name: "breakout hedge",
    side,
    holds,
    short: `${holds}. ${BREAKOUT_SHED}`,
    rules,
    risk: BREAKOUT_RISK,
    switchTip: "Switch on: the perpetual holds half the balance long or short by the daily breakouts; the GEX shed keeps working",
    switchOn: [
      "Method: breakout. The bot holds the perpetual long or short by the daily swing breakouts, not against the options' delta.",
      `It trades ${instrument} to ${target || "a fixed share of the margin balance"}, the side set by the latest daily breakout: at most ${h.max_orders_per_hour ?? 12} orders an hour.`,
      `${BREAKOUT_SHED} ${rules}`.trim(),
      BREAKOUT_RISK,
      "Stop-loss, delta exit, the margin cut and the kill switch (which also closes the bot's own perpetual) work as before.",
    ],
    notHolding: `is not holding its breakout side now. ${BREAKOUT_SHED}`,
    row: `breakout ${side === "unknown" ? "side unknown" : (side ?? "flat")}${target ? ` · target ${target}` : ""} · the GEX shed still acts`,
  };
}

/** How it works' opening line about the perpetual (#1046 review): what it does under each method. */
export const hedgeIntroWords = (h) =>
  isBreakout(h)
    ? " On this account it also holds a perpetual, a future held long or short by the daily price breakouts, not against the options (picture 4)."
    : " On this account it also uses a perpetual, a future that offsets the options' direction (picture 4).";

/** Under a strangle's hedged moves: what the drawn hedge assumes, per method (`method` from the payoff report's hedge). */
export const payoffHedgeNote = (method) =>
  method === "breakout"
    ? "The hedge is drawn as held now. The breakout hedge keeps its size until its signal flips or closes it, so a real move lands near the solid blue curve, minus fees."
    : "The hedge is drawn as held now. The bot re-hedges each time the book's delta leaves its band, so a real move lands near the solid blue curve, minus fees.";

/** The whole book panel's one line on what the hedge removes, per method. */
export const bookHedgeWords = (h) =>
  isBreakout(h)
    ? "The breakout hedge does not offset the options: it is a one-way position that adds to the book's gain or loss on a move in either direction."
    : "The hedge takes out the slope (delta), not the curve (gamma): the book still loses on a big move either way.";

/** How it works' glossary cards: the delta method's band, or the breakout method's own term. */
export const hedgeGlossaryTerms = (h) => (isBreakout(h) ? ["perpetual", "breakout hedge"] : ["perpetual", "hedge band", "coin delta"]);

/**
 * The open perpetual's unrealised result for the Open now tile and card
 * (#1046), in the bot's unit (USDC for SOL/XRP: the coin at the mark):
 * null when no perpetual is open, { unknown } when the hedge cannot be read
 * or its reading is old (never 0), else { value, usd }.
 */
export function hedgeOpenResult(h, hedgeError, unit, now) {
  if (!h) return hedgeError ? { unknown: `hedge unknown: ${hedgeError}` } : null;
  // An unread or old reading says nothing about the position, a 0 included: check it before the flat test.
  if (hedgeUnread(h)) return { unknown: "hedge unknown: the perpetual was not read yet" };
  const age = hedgeStaleAge(h, now);
  if (age != null) return { unknown: `hedge unknown: last read ${formatAge(age)}` };
  if (!isNumber(h.perp_usd) || Math.abs(h.perp_usd) < PERP_FLAT_USD) return null;
  if (!isNumber(h.unrealised_coin)) return { unknown: "hedge unknown: no result read yet" };
  const usd = isNumber(h.perp_mark_price) ? h.unrealised_coin * h.perp_mark_price : null;
  if (unit === "USDC") return usd == null ? { unknown: "hedge unknown: no mark yet" } : { value: usd, usd };
  return { value: h.unrealised_coin, usd };
}

/** The benchmark's pricing flag; a bot without it is priced at the index on testnet. */
export const pricedAtIndex = (h) => (h.benchmark?.pricing ?? (h.testnet ? "index" : "exchange")) === "index";

/** What a figure of a perpetual not read yet shows (#1046 review 3): unknown, never "$0". */
export const PERP_UNREAD = "unknown: not read yet";

/** "−$32,310 · −0.4250 BTC": the perpetual, USD then coin delta; unknown when it was not read yet. */
export const perpLine = (h, unit) => (hedgeUnread(h) ? `perpetual ${PERP_UNREAD}` : `${formatSignedUSD(h.perp_usd)} · ${formatCoin(h.perp_delta_coin, unit, 4)}`);

/** The perpetual's whole P&L net of fees, { coin, usd }; usd at its mark. */
export function hedgePnl(h) {
  const coin = h.benchmark?.real_pnl_coin;
  return { coin, usd: isNumber(coin) && isNumber(h.perp_mark_price) ? coin * h.perp_mark_price : null };
}

/**
 * A hedge money figure (a `_coin` field: P&L, fees, funding) in the bot's
 * unit (#837). GET /api/hedge gives a SOL/XRP bot's in the coin at the mark,
 * so in USDC it is × the mark; a BTC/ETH figure stays in its coin. Deltas and
 * the band are quantities of the coin, never this.
 */
export function hedgeAmount(h, v, coin, unit) {
  if (unit !== "USDC") return formatCoin(v, coin, 4);
  return formatCoin(isNumber(v) && isNumber(h?.perp_mark_price) ? v * h.perp_mark_price : null, "USDC", 2);
}

/** The hedge's money unit read from the hedge itself: USDC for a linear `<COIN>_USDC-PERPETUAL` (#836), else the coin. */
export const hedgeMoneyUnit = (h, coin) => (h?.benchmark?.unit === "USDC" || String(h?.instrument ?? "").includes("_USDC-") ? "USDC" : coin);

/** "short · 3,231 contracts"; without the contract size only the side. */
export function positionWords(h) {
  const side = h.perp_usd < 0 ? "short" : "long";
  if (!(h.contract_usd > 0)) return side;
  const n = Math.abs(h.perp_usd) / h.contract_usd;
  return `${side} · ${n.toLocaleString("en-US", { maximumFractionDigits: 0 })} contract${n === 1 ? "" : "s"}`;
}

/** The band as "0.0578 BTC", unsigned (it reads ±). */
export const bandWords = (h, unit) => `${Math.abs(h.band_coin ?? 0).toFixed(4)} ${unit}`;

/**
 * True while the hedge is on and the perpetual has never been read (no
 * perp_as_of, or Go's zero time): its size of 0 then means unknown, not flat.
 */
export const hedgeUnread = (h) => Boolean(h?.enabled) && ageSeconds(h.perp_as_of, Date.now()) == null;

/** Seconds since the perpetual was read when that is over two cycles, else null. */
export function hedgeStaleAge(h, now) {
  if (!h.enabled) return null;
  const age = ageSeconds(h.perp_as_of, now);
  return age != null && age > HEDGE_STALE_SEC ? age : null;
}

const moveWords = (pct) => `${pct > 0 ? "+" : "−"}${Math.abs(pct)} %`;
export { moveWords as formatBookMove };

/** The chart's points: the four moves and the zero between them. */
export function bookChartPoints(scenarios) {
  const points = (scenarios ?? []).map((s) => ({ move: s.move_pct, book: s.book_usd, options: s.options_usd }));
  return [...points, { move: 0, book: 0, options: 0 }].sort((a, b) => a.move - b.move);
}

/** The chart's text alternative: every move with and without the hedge. */
export function bookChartLabel(scenarios) {
  const rows = (scenarios ?? []).map((s) => `${moveWords(s.move_pct)}: ${formatSignedUSD(s.book_usd)} with the hedge, ${formatSignedUSD(s.options_usd)} options only`);
  return `The book's result for a one-day move. ${rows.join("; ")}.`;
}
