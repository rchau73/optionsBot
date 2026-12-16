// The account balance in coin (#1082): pure logic of the Overview's balance
// cards, from a bot's /api/balance (internal/api/balance.go). Coin first,
// ≈ USD second; a fall as visible as a rise; old figures say how old they are.

import { STALE_AFTER_SEC, ageWords, asOfTime } from "./dataAge";
import { MISSING, formatDate, formatUSD, isNumber } from "./format";

/** Decimals per unit: enough to see a day's change. */
const DIGITS = { BTC: 4, ETH: 3, USDC: 2 };

export const digitsOf = (unit) => DIGITS[unit] ?? 4;

/** How often the cards read /api/balance (ms): the balance moves slowly. */
export const BALANCE_POLL_MS = 60_000;

/** The chart's drawing box (SVG user units). */
export const CHART = { width: 320, height: 120, top: 8, bottom: 104 };

/** How many months the bars show, newest last. */
export const MONTH_BARS = 6;

const LABELS = { today: "Today", week: "Last 7 days", month: "This month" };

/** A signed amount in its unit: "+0.0084 BTC", "−0.420 ETH", "0.0000 BTC". */
export function signedAmount(v, unit, digits = digitsOf(unit)) {
  if (!isNumber(v)) return MISSING;
  const rounded = Number(v.toFixed(digits));
  const sign = rounded > 0 ? "+" : rounded < 0 ? "−" : "";
  return `${sign}${Math.abs(rounded).toFixed(digits)}${unit ? ` ${unit}` : ""}`;
}

/** The balance itself, unsigned with thousands separators: "0.7412", "5,068.80". */
export function plainAmount(v, unit) {
  if (!isNumber(v)) return MISSING;
  const d = digitsOf(unit);
  return v.toLocaleString("en-US", { minimumFractionDigits: d, maximumFractionDigits: d });
}

/** up | down | flat, by the amount as shown (a change that rounds to 0 is flat). */
export function toneOf(v, unit) {
  if (!isNumber(v)) return "flat";
  const r = Number(v.toFixed(digitsOf(unit)));
  return r > 0 ? "up" : r < 0 ? "down" : "flat";
}

const ARROW = { up: "▲", down: "▼", flat: "" };

function pctText(p) {
  if (!isNumber(p)) return null;
  const sign = p > 0 ? "+" : p < 0 ? "−" : "";
  return `${sign}${Math.abs(p).toFixed(2)} %`;
}

/** One change chip: label, amount, % and why it may cover less than its name says. */
export function changeChip(c, unit) {
  const tone = toneOf(c.change, unit);
  const label = c.key === "start" ? `Since ${formatDate(c.from)}` : LABELS[c.key] ?? c.key;
  const notes = [];
  if (c.partial) notes.push(`since ${formatDate(c.from)}, when the history starts`);
  if (isNumber(c.transfers) && toneOf(c.transfers, unit) !== "flat") {
    notes.push(`${signedAmount(c.transfers, unit)} ${c.transfers > 0 ? "deposited" : "withdrawn"}, not counted`);
  }
  return { key: c.key, label, text: signedAmount(c.change, unit), pct: pctText(c.pct), tone, arrow: ARROW[tone], note: notes.join(" · ") || null };
}

/**
 * The balance line: SVG points of each daily reading, the start line's y and
 * the month starts' x. Null with fewer than two readings.
 */
export function balanceLine(series) {
  const pts = (series ?? []).filter((p) => isNumber(p?.balance) && p.t);
  if (pts.length < 2) return null;
  const times = pts.map((p) => Date.parse(p.t));
  const vals = pts.map((p) => p.balance);
  const t0 = times[0];
  const span = Math.max(1, times[times.length - 1] - t0);
  const min = Math.min(...vals);
  const max = Math.max(...vals);
  const pad = (max - min) * 0.15 || Math.abs(max) * 0.01 || 1;
  const lo = min - pad;
  const hi = max + pad;
  const x = (t) => Number((2 + ((t - t0) / span) * (CHART.width - 8)).toFixed(1));
  const y = (v) => Number((CHART.top + (1 - (v - lo) / (hi - lo)) * (CHART.bottom - CHART.top)).toFixed(1));
  const months = [];
  const first = new Date(t0);
  for (let m = Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 1); m <= times[times.length - 1]; ) {
    const d = new Date(m);
    months.push({ x: x(m), label: d.toLocaleString("en-US", { month: "short", timeZone: "UTC" }) });
    m = Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 1);
  }
  const last = pts.length - 1;
  return {
    points: pts.map((p, i) => `${x(times[i])},${y(p.balance)}`).join(" "),
    startY: y(vals[0]),
    end: { x: x(times[last]), y: y(vals[last]) },
    months,
    firstLabel: first.toLocaleString("en-US", { month: "short", timeZone: "UTC" }),
  };
}

/** The last MONTH_BARS months as bars around a zero line (bar height ≤ 44). */
export function monthBars(months, unit) {
  const list = (months ?? []).slice(-MONTH_BARS);
  const max = Math.max(0, ...list.map((m) => Math.abs(m.change ?? 0)));
  return list.map((m, i) => {
    const tone = toneOf(m.change, unit);
    const h = max > 0 ? Math.max(2, (Math.abs(m.change) / max) * 44) : 2;
    const xPos = 8 + i * 32;
    const d = new Date(`${m.month}-01T00:00:00Z`);
    return {
      month: m.month,
      label: d.toLocaleString("en-US", { month: "short", timeZone: "UTC" }),
      text: signedAmount(m.change, "", digitsOf(unit)),
      tone,
      partial: !!m.partial,
      x: xPos,
      h: Number(h.toFixed(1)),
      y: Number((tone === "down" ? 60 : 60 - h).toFixed(1)),
    };
  });
}

/**
 * The card's model from one bot's /api/balance. coin is the bot's coin (BTC,
 * SOL…); the balance is in data.unit (USDC for SOL and XRP). now in ms.
 * { state: "loading" | "error" | "unknown" | "ok", … }.
 */
export function balanceCard(data, { coin, error = null, now = Date.now() } = {}) {
  if (error && !data) return { state: "error", coin, message: `The balance could not be read: ${error}.` };
  if (!data) return { state: "loading", coin };
  const unit = data.unit || coin;
  if (!data.known) return { state: "unknown", coin, unit, message: data.reason || "No balance read yet." };
  const ageSec = data.now_at ? Math.max(0, Math.round((now - Date.parse(data.now_at)) / 1000)) : null;
  const stale = ageSec !== null && ageSec > STALE_AFTER_SEC;
  const linear = unit !== coin;
  const changes = (data.changes ?? []).map((c) => changeChip(c, unit));
  return {
    state: "ok",
    coin,
    unit,
    linear,
    balance: plainAmount(data.now, unit),
    usd: linear ? null : isNumber(data.now_usd) ? `≈ ${formatUSD(data.now_usd)} at ${formatUSD(data.spot)} · the dollar value moves with the price` : null,
    age: data.now_at ? asOfTime(data.now_at, now) : null,
    stale,
    staleText: stale ? `Balance from ${ageWords(ageSec)} ago (${formatDate(data.now_at)}). It may be out of date.` : null,
    changes,
    line: balanceLine(data.series),
    startText: data.start ? formatDate(data.start) : null,
    months: monthBars(data.months, unit),
    cash: isNumber(data.cash) ? plainAmount(data.cash, unit) + ` ${unit}` : null,
    open: isNumber(data.open) ? signedAmount(data.open, unit) : null,
    toCollect: isNumber(data.to_collect) && data.to_collect > 0 ? `up to ${signedAmount(data.to_collect, unit)} more` : null,
    transfersNote: data.transfers_known
      ? null
      : "Deposits and withdrawals could not be read yet, so these changes may include them.",
    transfers: (data.transfers ?? []).map((t) => `${formatDate(t.at)}: ${signedAmount(t.amount, unit)} ${t.kind}`),
    exchangeLogNote: data.exchange_log_until
      ? `Up to ${formatDate(data.exchange_log_until)}, before the bot's own history, the balance comes from Deribit's transaction log: the cash after each day's last line, without the open positions at market.`
      : null,
    linearNote: linear ? `These options settle in ${unit}, so this account grows in ${unit}, not in ${coin}.` : null,
  };
}

/** The screen-reader sentence of the balance line. */
export function lineLabel(card) {
  const since = card.changes.find((c) => c.key === "start");
  return `${card.unit} balance since ${card.startText ?? "the start"}: now ${card.balance} ${card.unit}${since ? `, ${since.text} since then` : ""}.`;
}
