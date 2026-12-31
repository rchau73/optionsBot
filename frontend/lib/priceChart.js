// The Overview's price chart (TradingView's Lightweight Charts): pure helpers
// that turn one bot's answers into what the chart draws. The bot does the
// math; these only place and word it. Missing data is "unknown", never 0.
//
// Sources: /api/status (`sma.candles`: 60 days and today's live candle, the
// levels, the flip), /api/chart (a year of completed daily candles and the
// futures hedge's own perpetual trades, read every few minutes),
// /api/strangles/payoff or /api/positions (the sold strikes) and /api/hedge
// (the breakout hedge's lines and signals, breakoutView).
import { soldStrikes, strikeCorridor } from "./band";
import { BREAKOUT_COLOR } from "./breakout";
import { CHART_FONT_PX, CHART_RANGES, DEFAULT_RANGE, RIGHT_OFFSET_BARS, SIGNAL_SIZE } from "./chartSizes";
import { formatUSD, isNumber } from "./format";
import { regimeLevels, regimeText, smaBefore, strikeLines } from "./regime";

const positive = (v) => isNumber(v) && v > 0;

/** How often the chart reads /api/chart: its candles change once a day, the hedge's trades a few times a week. */
export const CHART_POLL_MS = 5 * 60 * 1000;

/** The chart's colours: the monitor's tokens (the library takes colours, not classes). */
export const CHART_COLORS = {
  up: "#22c55e", // profit
  down: "#64748b", // neutral grey: red always means a loss on the monitor (#404)
  sma9: "#4ade80", // green, lighter than the up candles (the product owner, 2026-12-11)
  sma21: "#facc15", // yellow
  wall: "#cbd5e1",
  flip: "#38bdf8", // testnet
  put: "#c084fc",
  call: "#60a5fa",
  breakout: BREAKOUT_COLOR,
  hedge: "#fb923c",
  // The signals: saturated and larger than the candles' marks (the product owner, 2026-12-11: "I can barely see them").
  long: "#00e676",
  short: "#ff5c5c",
  flat: "#ffd60a",
  stop: "rgba(226, 232, 240, 0.6)", // each signal's starting stop: a light dotted line over its first days
  trade: "#ffffff",
  text: "#94a3b8",
  grid: "rgba(148, 163, 184, 0.08)",
  panel: "#111a2e",
  border: "#1e293b",
};

/** Line styles as the library numbers them (LineStyle). */
export const LINE = { solid: 0, dotted: 1, dashed: 2 };

/**
 * The layers, each a pill under the chart, all on at the start. `when` says
 * when a pill is offered (it has something to draw).
 */
export const CHART_LAYERS = [
  { key: "sma9", label: "SMA9", color: CHART_COLORS.sma9 },
  { key: "sma21", label: "SMA21", color: CHART_COLORS.sma21 },
  { key: "swings", label: "Swing walls (options)", color: CHART_COLORS.wall },
  { key: "flip", label: "Flip ± shed band", color: CHART_COLORS.flip, dashed: true },
  { key: "median", label: "Median flip (bias)", color: CHART_COLORS.flip, dashed: true },
  { key: "strikes", label: "Sold strikes", color: CHART_COLORS.put, dashed: true },
  { key: "breakout", label: "Breakout levels (hedge)", color: CHART_COLORS.breakout, dashed: true },
  { key: "hedge", label: "Hedge position", color: CHART_COLORS.hedge },
  { key: "signals", label: "Signals", color: CHART_COLORS.long, mark: "▲▼" },
];

/** Every layer on: the chart's start. */
export const ALL_CHART_LAYERS = Object.fromEntries(CHART_LAYERS.map((l) => [l.key, true]));

export { CHART_RANGES, DEFAULT_RANGE, RIGHT_OFFSET_BARS };

const dayOf = (iso) => (typeof iso === "string" && iso.length >= 10 && !iso.startsWith("0001-") ? iso.slice(0, 10) : null);
/**
 * The trading day of an instant (Go's marketdata.TradingDay): Deribit's day
 * runs from 08:00 UTC (05:00 BRT), named by the date it starts. null when the
 * time cannot be read.
 */
export const TRADING_DAY_START_HOURS = 8;
export function tradingDayOf(at) {
  const ms = typeof at === "string" && !at.startsWith("0001-") ? Date.parse(at) : NaN;
  return Number.isFinite(ms) ? new Date(ms - TRADING_DAY_START_HOURS * 3600 * 1000).toISOString().slice(0, 10) : null;
}

/** A day's name (YYYY-MM-DD) as the library's time: seconds at 00:00 UTC. */
export const timeOf = (date) => Math.floor(Date.parse(`${date}T00:00:00Z`) / 1000);

/**
 * The candles, oldest first, one per trading day (from 08:00 UTC): /api/chart's year of completed
 * days (the mainnet perpetual on testnet, the breakout signal's market) win a
 * day both have; /api/status adds the days the chart has not read yet, today's
 * live candle first. A day without a positive close is left out; a
 * missing open, high or low is drawn flat at the close.
 */
export function mergeCandles(older, recent) {
  const byDay = new Map();
  for (const c of [...(Array.isArray(recent) ? recent : []), ...(Array.isArray(older) ? older : [])]) {
    const date = dayOf(c?.date);
    if (!date || !positive(c.close)) continue;
    const open = positive(c.open) ? c.open : c.close;
    byDay.set(date, { date, open, high: Math.max(positive(c.high) ? c.high : c.close, open, c.close), low: Math.min(positive(c.low) ? c.low : c.close, open, c.close), close: c.close });
  }
  return [...byDay.values()].sort((a, b) => a.date.localeCompare(b.date)).map((c) => ({ ...c, time: timeOf(c.date) }));
}

/** SMA n of each candle as the bot reads it (the n completed closes before that day), from the n-th day on. */
export function smaSeries(candles, n) {
  const out = [];
  candles.forEach((c, i) => {
    const v = smaBefore(candles, i, n);
    if (v != null) out.push({ time: c.time, value: v });
  });
  return out;
}

/**
 * The bot's perpetual trades, one marker per trading day (tradingDayOf, so
 * a trade at 22:00 BRT sits on that day's candle): the day's buys and
 * sells netted, at their size-weighted price. A day that nets to nothing
 * (a flip) still shows: "Bot flipped".
 */
export function hedgeTradeDays(trades) {
  const byDay = new Map();
  for (const t of Array.isArray(trades) ? trades : []) {
    const date = tradingDayOf(t?.at);
    if (!date || !positive(t.filled_usd) || !positive(t.price) || (t.side !== "buy" && t.side !== "sell")) continue;
    const d = byDay.get(date) ?? { date, net: 0, gross: 0, cost: 0, closed: false };
    d.net += t.side === "buy" ? t.filled_usd : -t.filled_usd;
    d.gross += t.filled_usd;
    d.cost += t.filled_usd * t.price;
    d.closed = d.closed || t.change === "hedge_closed";
    byDay.set(date, d);
  }
  return [...byDay.values()].map((d) => ({ date: d.date, netUSD: d.net, grossUSD: d.gross, price: d.cost / d.gross, closed: d.closed }));
}

/** "11.6k" for 11,640 USD. */
export function shortUSD(v) {
  const a = Math.abs(v);
  return a >= 1000 ? `${(a / 1000).toFixed(a >= 100000 ? 0 : 1)}k` : `${Math.round(a)}`;
}

/** One trade day's marker words: "Bot sold 11.6k", "Bot bought 3.2k", "Bot closed 11.6k", "Bot flipped". */
export function tradeWords(d) {
  if (d.closed) return `Bot closed ${shortUSD(d.grossUSD)}`;
  if (Math.abs(d.netUSD) < 1) return "Bot flipped";
  return `Bot ${d.netUSD < 0 ? "sold" : "bought"} ${shortUSD(d.netUSD)}`;
}

/** A breakout signal's marker: Long ▲ under the candle, Short ▼ over it, Stop / Exit as a dot. */
export function signalMarker(s) {
  const time = timeOf(s.date);
  const stop = isNumber(s.stop) && s.stop > 0 ? ` · stop ${shortUSD(s.stop)}` : "";
  if (s.event === "emergency") {
    const long = s.side === "long";
    return { time, position: long ? "belowBar" : "aboveBar", shape: long ? "arrowUp" : "arrowDown", color: long ? CHART_COLORS.long : CHART_COLORS.short, text: `Stop · ${long ? "Long" : "Short"}${stop}`, size: SIGNAL_SIZE };
  }
  if (s.side === "long") return { time, position: "belowBar", shape: "arrowUp", color: CHART_COLORS.long, text: `Long${stop}`, size: SIGNAL_SIZE };
  if (s.side === "short") return { time, position: "aboveBar", shape: "arrowDown", color: CHART_COLORS.short, text: `Short${stop}`, size: SIGNAL_SIZE };
  return { time, position: "aboveBar", shape: "circle", color: CHART_COLORS.flat, text: s.event === "target" ? "Exit" : "Stop", size: 1 };
}

export { CHART_FONT_PX, SIGNAL_SIZE };

/** How many daily candles a signal's stop line spans (the signal's day included). */
export const STOP_LINE_DAYS = 4;

/**
 * Each signal's starting stop as a short line: from the signal's day over
 * STOP_LINE_DAYS candles, cut before the next signal so two never overlap.
 * [{ key, price, points: [{ time, value }] }]; candles: the chart's (dates).
 */
export function stopSegments(signals, candles) {
  const index = new Map(candles.map((c, i) => [c.date, i]));
  const placed = (signals ?? []).filter((s) => index.has(s.date)).sort((a, b) => index.get(a.date) - index.get(b.date));
  const out = [];
  placed.forEach((s, k) => {
    if (!(isNumber(s.stop) && s.stop > 0)) return;
    const from = index.get(s.date);
    const next = k + 1 < placed.length ? index.get(placed[k + 1].date) : Infinity;
    const to = Math.min(from + STOP_LINE_DAYS - 1, next - 1, candles.length - 1);
    if (to <= from) return; // a one-day line is not drawn: the marker's words say it
    const points = [];
    for (let i = from; i <= to; i++) points.push({ time: timeOf(candles[i].date), value: s.stop });
    out.push({ key: `stop-${s.date}`, price: s.stop, points });
  });
  return out;
}

/**
 * The sold strikes as lines: from the payoff (the desktop's source, with days
 * left) or else the book (positions).
 */
function strikesOf(payoff, positions) {
  const fromPayoff = soldStrikes(payoff);
  if (fromPayoff.length) return fromPayoff.map((s) => ({ side: s.side, price: s.price, label: s.label }));
  return strikeLines(positions).map((s) => ({ side: s.side, price: s.price, label: s.label }));
}

/**
 * The bot's perpetual now, as the hedge layer draws it: its entry (the
 * bot's own average price, so the line matches Futures positions) and the
 * stop that would close or flip it.
 */
export function hedgeLines(hedge, view) {
  const lines = [];
  if (!view || view.unknown) return lines;
  const size = isNumber(hedge?.perp_usd) ? hedge.perp_usd : 0;
  const avg = positive(hedge?.perp_avg_price) ? hedge.perp_avg_price : null;
  if (size !== 0 && avg) lines.push({ key: "hedge-entry", price: avg, title: `hedge ${size < 0 ? "short" : "long"} ${formatUSD(avg)}`, color: CHART_COLORS.hedge, style: LINE.solid });
  for (const l of view.lines ?? []) {
    if (l.key === "joinstop" || l.key === "stop") lines.push({ key: `hedge-${l.key}`, price: l.price, title: "hedge stop", color: CHART_COLORS.hedge, style: LINE.dashed });
    if (l.key === "emergency") lines.push({ key: "hedge-emergency", price: l.price, title: "emergency flip", color: CHART_COLORS.hedge, style: LINE.dashed });
  }
  return lines;
}

/**
 * What the chart draws with the layers in `on`:
 * { candles, sma9, sma21, lines: [{ key, layer, price, title, color, style }],
 *   markers: [library markers, by time], stops: stopSegments (the signals' starting stops), available: [layer keys with something to draw] }.
 * status: /api/status; chart: /api/chart (or null before it answers); payoff,
 * positions: the sold strikes' sources; hedge: /api/hedge's `hedge`; view:
 * breakoutView's answer for it.
 */
export function chartModel({ status, chart = null, payoff = null, positions = null, hedge = null, view = null, on = ALL_CHART_LAYERS }) {
  const candles = mergeCandles(chart?.candles, status?.sma?.candles);
  const l = regimeLevels(status);
  const lines = [];
  const add = (layer, key, price, title, color, style = LINE.solid) => {
    if (positive(price)) lines.push({ layer, key, price, title, color, style });
  };
  if (l.swingHigh) add("swings", "swing-high", l.swingHigh.price, `${l.swingHigh.label} (options)`, CHART_COLORS.wall);
  if (l.swingLow) add("swings", "swing-low", l.swingLow.price, `${l.swingLow.label} (options)`, CHART_COLORS.wall);
  if (l.flip) {
    add("flip", "flip", l.flip.price, "flip", CHART_COLORS.flip);
    add("flip", "flip-low", l.flip.low, "shed band", CHART_COLORS.flip, LINE.dotted);
    add("flip", "flip-high", l.flip.high, "shed band", CHART_COLORS.flip, LINE.dotted);
  }
  add("median", "median", l.medianFlip, "median flip", CHART_COLORS.flip, LINE.dashed);
  for (const s of strikesOf(payoff, positions)) add("strikes", `strike-${s.side}-${s.price}`, s.price, s.label, s.side === "put" ? CHART_COLORS.put : CHART_COLORS.call, LINE.dotted);
  const breakout = view && !view.unknown ? view : null;
  for (const b of breakout?.lines ?? []) {
    if (b.key === "resistance") add("breakout", "resistance", b.price, "breakout high (hedge)", CHART_COLORS.breakout, LINE.dashed);
    if (b.key === "support") add("breakout", "support", b.price, "breakout low (hedge)", CHART_COLORS.breakout, LINE.dashed);
  }
  for (const h of hedgeLines(hedge, breakout)) lines.push({ layer: "hedge", ...h });

  const days = new Set(candles.map((c) => c.date));
  const signals = (breakout?.signals ?? []).filter((s) => days.has(s.date)).map((s) => ({ layer: "signals", ...signalMarker(s) }));
  const trades = breakout
    ? hedgeTradeDays(chart?.hedge_trades)
        .filter((d) => days.has(d.date))
        .map((d) => ({
          layer: "hedge",
          time: timeOf(d.date),
          position: d.netUSD > 0 ? "belowBar" : "aboveBar",
          shape: "square",
          color: CHART_COLORS.trade,
          text: tradeWords(d),
          size: 0.6,
        }))
    : [];
  const allMarkers = [...signals, ...trades].sort((a, b) => a.time - b.time);

  const available = new Set();
  for (const x of lines) available.add(x.layer);
  for (const m of allMarkers) available.add(m.layer);
  if (candles.length > 9) available.add("sma9");
  if (candles.length > 21) available.add("sma21");

  const strip = ({ layer, ...rest }) => rest;
  return {
    candles,
    sma9: on.sma9 ? smaSeries(candles, 9) : [],
    sma21: on.sma21 ? smaSeries(candles, 21) : [],
    lines: lines.filter((x) => on[x.layer]),
    markers: allMarkers.filter((m) => on[m.layer]).map(strip),
    stops: on.signals ? stopSegments(breakout?.signals, candles) : [],
    available: CHART_LAYERS.map((x) => x.key).filter((k) => available.has(k)),
  };
}

/** The logical range showing the last `days` candles and a little room on the right; null = every candle. */
export function visibleRange(count, days) {
  if (!days || count <= days) return null;
  return { from: count - 1 - days, to: count - 1 + RIGHT_OFFSET_BARS };
}

/** The legend's numbers for one candle: "O 45,000 H … ". */
export function ohlcWords(c) {
  if (!c) return "";
  return `O ${formatUSD(c.open)} H ${formatUSD(c.high)} L ${formatUSD(c.low)} C ${formatUSD(c.close)}`;
}


/**
 * The chart in words, its text alternative: the regime and the levels
 * (regimeText), how many days it shows, the sold strikes and the breakout
 * hedge (its own words, or why its lines are not shown).
 */
export function chartText(coin, status, payoff, positions, view, days) {
  const strikes = strikesOf(payoff, positions);
  const c = strikeCorridor(strikes);
  const parts = [regimeText(status, coin), `Daily candles, ${days} days.`];
  if (c) parts.push(`Sold strikes from ${formatUSD(c.low)} to ${formatUSD(c.high)}.`);
  else if (strikes.length) parts.push(`Sold strike ${strikes.map((s) => s.label).join(", ")}.`);
  else parts.push("No strike sold.");
  if (view) parts.push(view.unknown ?? view.text);
  return parts.join(" ");
}
