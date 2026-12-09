// The breakout hedge on the Overview's price charts (#1036): pure helpers over
// one bot's GET /api/hedge (`enabled`, `method`, `breakout`,
// `breakout_read_at`). The bot replays the daily candles; these only place
// and word it. Nothing is drawn under the delta method or with the hedge off;
// missing or old data says "unknown", never an old line shown as current.
import { ageSeconds, formatAge, formatPct, formatUSD, isNumber } from "./format";

/** The candles are read every 15 min: older than this, the lines are not shown as current. */
export const BREAKOUT_STALE_SEC = 60 * 60;

/** Breakout lines stay within this distance of spot to stretch the chart's price axis (%). */
export const BREAKOUT_AXIS_PCT = 15;

/** The lines' colour (Tailwind teal-300): apart from the swing walls (slate) and every other layer. */
export const BREAKOUT_COLOR = "#5eead4";

const positive = (v) => isNumber(v) && v > 0;
const day = (iso) => (typeof iso === "string" && !iso.startsWith("0001-") ? iso.slice(0, 10) : null);
const sideWord = (side) => (side > 0 ? "long" : side < 0 ? "short" : null);
const EVENT = { open: "opened", flip: "flipped", emergency: "emergency flip", flat: "closed" };

/** Whole percent between a price and its reference. */
const pctOf = (price, ref) => Math.round((Math.abs(price - ref) / ref) * 100);

/** "4.2 % away" from spot; null without a spot. */
function away(spot, price) {
  if (!positive(spot) || !positive(price)) return null;
  return `${formatPct((Math.abs(price - spot) / spot) * 100, 1).replace("%", " %")} away`;
}

/**
 * The breakout hedge as the charts draw it, or null when nothing is drawn
 * (no hedge answer, the hedge off, the delta method). With the method on but
 * the data missing or old: { unknown: "<why>" } and no line.
 * Otherwise: { side: "long" | "short" | null, entry, emergency, resistance,
 * support, confirmHigh, lines: [{ key, price, label }] (key: resistance, support,
 * entry, joinstop, emergency), stopped, signals: [{ date,
 * side, event, price, label }], sentences: [..], text }.
 * hedge: /api/hedge's `hedge`; spot: the coin's price; stale: the bot's own
 * answer is old (bot.stale).
 */
export function breakoutView(hedge, spot, { now = Date.now(), stale = false } = {}) {
  if (!hedge || !hedge.enabled || hedge.method !== "breakout") return null;
  const b = hedge.breakout;
  if (!b || !(b.days > 0)) return { unknown: "Breakout hedge lines unknown: no daily candles read yet." };
  if (stale) return { unknown: "Breakout hedge lines hidden: the bot's data is old." };
  const age = ageSeconds(hedge.breakout_read_at ?? undefined, now);
  if (age == null) return { unknown: "Breakout hedge lines unknown: no time for the candles read." };
  if (age > BREAKOUT_STALE_SEC) return { unknown: `Breakout hedge lines hidden: the daily candles were last read ${formatAge(age)}.` };

  const side = sideWord(b.side);
  const entry = side && positive(b.entry_price) ? b.entry_price : null;
  const emergency = side && positive(b.emergency_price) ? b.emergency_price : null;
  const resistance = positive(b.resistance) ? b.resistance : null;
  const support = positive(b.support) ? b.support : null;
  const confirmHigh = side !== "long" && positive(b.confirm_high) ? b.confirm_high : null;

  // The bot's own trade (#1036 follow-up): a side joined days after its
  // breakout has its own stop 25 % against the join; once hit, it holds nothing
  // until the signal changes.
  const j = hedge.breakout_join;
  const join = side && j && j.side === b.side && day(j.since) === day(b.since) && j.late ? j : null;
  const joinStop = join && !join.stopped && positive(join.stop) ? join.stop : null;
  const stopped = !!(join && join.stopped);

  const lines = [];
  if (resistance) lines.push({ key: "resistance", price: resistance, label: `breakout resistance ${formatUSD(resistance)}` });
  if (support) lines.push({ key: "support", price: support, label: `breakout support ${formatUSD(support)}` });
  if (entry && !stopped) lines.push({ key: "entry", price: entry, label: `hedge ${side} entry ${formatUSD(entry)}` });
  if (joinStop) lines.push({ key: "joinstop", price: joinStop, label: `hedge own stop ${formatUSD(joinStop)}` });
  if (emergency && !stopped) lines.push({ key: "emergency", price: emergency, label: `emergency flip ${formatUSD(emergency)}` });

  const sentences = [];
  sentences.push(
    side
      ? `Hedge ${side} since ${day(b.since) ?? "an unknown day"}${b.live ? " (today, before the close)" : ""} at ${formatUSD(entry)}.`
      : `Hedge holds no side yet: no breakout in ${b.days} daily candles.`,
  );
  if (stopped) {
    sentences.push(
      `The hedge closed${day(join.stopped_at) ? ` on ${day(join.stopped_at)}` : ""}: it joined this side late at ${formatUSD(join.price)} and the price reached its own stop of ${formatUSD(join.stop)}. It holds nothing until the signal changes.`,
    );
  } else if (joinStop) {
    const worse = side === "short" ? "at or above" : "at or under";
    sentences.push(
      `It joined this side late, at ${formatUSD(join.price)}: a price ${worse} ${formatUSD(joinStop)} (${pctOf(joinStop, join.price)} % against that) closes it until the signal changes${away(spot, joinStop) ? ` — ${away(spot, joinStop)}` : ""}.`,
    );
  }
  const upNote = "if the next day also closes above that day's high";
  if (confirmHigh) {
    const past = positive(spot) && spot > confirmHigh;
    sentences.push(
      `An upside breakout is waiting: a daily close above ${formatUSD(confirmHigh)} (the breakout day's high) ${side ? "flips it long" : "opens it long"}${past ? ": spot is above it now, today's close decides" : away(spot, confirmHigh) ? ` — ${away(spot, confirmHigh)}` : ""}.`,
    );
  }
  if (side === "long") {
    if (support) {
      const past = positive(spot) && spot <= support;
      sentences.push(`A daily close under ${formatUSD(support)} flips it short${past ? ": spot is under it now, today's close decides" : away(spot, support) ? ` — ${away(spot, support)}` : ""}.`);
    } else sentences.push("No swing low to break yet: only the emergency stop flips it.");
  } else if (side === "short" && !confirmHigh) {
    if (resistance) {
      const past = positive(spot) && spot >= resistance;
      sentences.push(
        `A daily close above ${formatUSD(resistance)} flips it long, ${upNote}${past ? ": spot is above it now, today's close decides" : away(spot, resistance) ? ` — ${away(spot, resistance)}` : ""}.`,
      );
    } else sentences.push("No swing high to break yet: only the emergency stop flips it.");
  } else if (!side) {
    if (resistance && !confirmHigh) sentences.push(`A daily close above ${formatUSD(resistance)} opens it long, ${upNote}.`);
    if (support) sentences.push(`A daily close under ${formatUSD(support)} opens it short.`);
  }
  if (emergency && !stopped) {
    const pct = entry ? pctOf(emergency, entry) : null;
    const worse = side === "short" ? "at or above" : "at or under";
    const dir = side === "short" ? "over" : "under";
    sentences.push(`A price ${worse} ${formatUSD(emergency)}${pct ? ` (${pct} % ${dir} the signal's entry)` : ""} flips it at once${away(spot, emergency) ? ` — ${away(spot, emergency)}` : ""}.`);
  }

  const signals = (Array.isArray(b.signals) ? b.signals : [])
    .filter((s) => day(s?.date))
    .map((s) => {
      const word = sideWord(s.side);
      return { date: day(s.date), side: word, event: s.event, price: s.price, label: `${word ? `${word} ` : ""}${EVENT[s.event] ?? s.event} ${formatUSD(s.price)}` };
    });

  return { side, entry, emergency, resistance, support, confirmHigh, stopped, lines, signals, sentences, text: sentences.join(" ") };
}

/** The lines' prices that may stretch the price axis: those within BREAKOUT_AXIS_PCT of spot. */
export function breakoutAxisPrices(view, spot) {
  if (!view?.lines || !positive(spot)) return [];
  return view.lines.map((l) => l.price).filter((p) => Math.abs(p - spot) / spot <= BREAKOUT_AXIS_PCT / 100);
}
