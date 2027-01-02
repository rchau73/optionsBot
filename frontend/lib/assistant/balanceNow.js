// Server-side only: the assistant's "Balance now" passage (#1097). A question
// about the account balance (is it growing, how much this month, since the
// start, did my deposit count), with a bot, gets one passage,
// live:<bot>/balance, from the bot's GET /api/balance — the Overview balance
// card's own figures (#1082): the balance now in its unit, the change today,
// over 7 days, this month and since the first recorded balance in % and in the
// unit, each net of deposits and withdrawals, and the months. The figures are
// the bot's, never recomputed here; the amounts are those the card already
// shows the signed-in person. The unit is the route's: a USDC bot says USDC.
import { settlementUnit } from "@/lib/details";
import { plainAmount, signedAmount } from "@/lib/balance";

// A question about the account balance: only these pay for the balance read.
const BALANCE_PATTERNS = [
  /\bbalances?\b/i,
  /\bgr[eo]w(s|n|ing|th)?\b/i,
  /\bdeposit(s|ed|ing)?\b/i,
  /\bwithdr[ae]w(s|n|al|als|ing)?\b/i,
  /\bsince\s+i\s+(started|began|joined)\b/i,
  /\baccount\b[^?.]*\bworth\b/i,
];
// The margin balance is a margin figure (Account page), not the account's growth.
const NOT_BALANCE = /\bmargin\s+balance\b/i;

/** Whether a question asks about the account balance or its growth (#1097). */
export function asksAboutBalance(question) {
  const q = String(question ?? "").replace(NOT_BALANCE, "");
  return BALANCE_PATTERNS.some((re) => re.test(q));
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
// The months said in the passage, newest last (the card's bars show 6).
export const BALANCE_MONTHS = 6;
// The transfers named with their dates, newest last.
export const BALANCE_TRANSFERS = 5;
const KINDS = { deposit: "deposit", withdrawal: "withdrawal", transfer: "transfer", spot: "spot trade" };
const pad = (n) => String(n).padStart(2, "0");
const isNum = (v) => typeof v === "number" && Number.isFinite(v);

/** A time as ms, or null for none and for Go's zero time (year 1). */
function timeMs(iso) {
  const t = Date.parse(iso ?? "");
  return Number.isNaN(t) || new Date(t).getUTCFullYear() < 2000 ? null : t;
}

/** "20 Nov 12:00" (UTC). */
function shortTime(ms) {
  const d = new Date(ms);
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;
}

/** "1 Nov 2026" (UTC). */
function day(ms) {
  const d = new Date(ms);
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
}

/** "2026-11" → "Nov 2026". */
function monthName(m) {
  const [y, mo] = String(m).split("-").map(Number);
  return MONTHS[mo - 1] ? `${MONTHS[mo - 1]} ${y}` : String(m);
}

/** "+0.16 %", "−1.20 %" (the card's two decimals and minus). */
function signedPct(p) {
  const sign = p > 0 ? "+" : p < 0 ? "−" : "";
  return `${sign}${Math.abs(p).toFixed(2)} %`;
}

const NAMES = { today: "today", week: "over the last 7 days", month: "this month", start: "since the first balance" };

/** The transfers counted in a change: after its reading, up to now. */
function transfersOf(b, c) {
  const from = timeMs(c.from) ?? -Infinity;
  return (b.transfers ?? []).filter((t) => (timeMs(t.at) ?? -Infinity) > from);
}

/** "1 deposit", "2 withdrawals", "1 deposit and 1 withdrawal", "1 transfer", "1 spot trade". */
function transferCount(list) {
  const n = { deposit: 0, withdrawal: 0, transfer: 0, "spot trade": 0 };
  for (const t of list) n[KINDS[t.kind] ?? (t.amount >= 0 ? "deposit" : "withdrawal")]++;
  return Object.entries(n)
    .filter(([, k]) => k > 0)
    .map(([kind, k]) => `${k} ${kind}${k === 1 ? "" : "s"}`)
    .join(" and ");
}

/** One change: "this month +0.0080 BTC (+1.09 %), 1 deposit (+0.1000 BTC) taken out". */
function changeLine(b, c, unit) {
  const name = c.key === "start" && timeMs(c.from) ? `since the first balance on ${day(timeMs(c.from))}` : NAMES[c.key] ?? c.key;
  const partial = c.partial && timeMs(c.from) ? ` (only since ${day(timeMs(c.from))}, when the history starts)` : "";
  const pct = isNum(c.pct) ? ` (${signedPct(c.pct)})` : " (no % given: too little money was in the account over the time)";
  const list = transfersOf(b, c);
  let moved = "";
  if (list.length || (isNum(c.transfers) && signedAmount(c.transfers, unit) !== signedAmount(0, unit))) {
    const count = list.length ? transferCount(list) : "money moved";
    moved = `, ${count} (${signedAmount(c.transfers, unit)}) taken out`;
  }
  return `${name}${partial} ${signedAmount(c.change, unit)}${pct}${moved}`;
}

/** The deposits and withdrawals sentence: not income, or not known. */
function transfersLine(b, unit) {
  if (!b.transfers_known) {
    const why = b.transfers_error ? ` (${b.transfers_error})` : "";
    return `Deposits and withdrawals are not known${why}, so the growth may include them.`;
  }
  const list = b.transfers ?? [];
  if (!list.length) return "No deposit or withdrawal since the first balance.";
  const shown = list.slice(-BALANCE_TRANSFERS).map((t) => `a ${KINDS[t.kind] ?? (t.amount >= 0 ? "deposit" : "withdrawal")} of ${signedAmount(t.amount, unit)}${timeMs(t.at) ? ` on ${day(timeMs(t.at))}` : ""}`);
  const more = list.length > shown.length ? ` (the newest ${shown.length} of ${list.length})` : "";
  return `Deposits, withdrawals and transfers are taken out of each change: money moved in is not income, money moved out is not a loss. Since the first balance${more}: ${shown.join("; ")}.`;
}

/** The months, newest last: "Nov 2026 +0.0050 BTC; Dec 2026 +0.0020 BTC (so far)". */
function monthsLine(b, unit) {
  const months = (b.months ?? []).slice(-BALANCE_MONTHS);
  if (!months.length) return "";
  const rows = months.map((m) => `${monthName(m.month)} ${signedAmount(m.change, unit)}${m.partial ? " (part of the month)" : ""}`);
  return ` By month, net of transfers: ${rows.join("; ")}.`;
}

/**
 * The account balance now (#1097) as the citable passage "live:<bot>/balance":
 * GET /api/balance's balance in its unit, its changes today, over 7 days, this
 * month and since the first balance (in the unit and in %, each net of the
 * transfers in it, with their count), whether the transfers are known, the
 * months, and that the balance is the whole account (with a perpetual open, it
 * includes it; the options-only results are on the Income page). No balance
 * yet or a route that did not answer says "unknown" with the reason and gives
 * no figure. balance: /api/balance's JSON; error: why it could not be read.
 */
export function balancePassage(bot, { balance = null, error = "", nowMs = Date.now() } = {}) {
  const base = { id: `live:${bot}/balance`, source: `live:${bot}`, title: `${bot} balance now`, live: true };
  if (!balance || !balance.known || !isNum(balance.now)) {
    const why = (balance && balance.reason) || error || "the bot's balance route did not answer";
    return { ...base, text: `Balance now: unknown: ${why}. No balance figure can be given now.` };
  }
  const unit = balance.unit || settlementUnit(String(bot ?? "").split(/[-_]/)[0].toUpperCase());
  const at = timeMs(balance.now_at);
  const read = balance.source === "history" && at ? ` (the last recorded balance, at ${shortTime(at)} UTC)` : "";
  const head = `Balance now (read ${shortTime(nowMs)} UTC): ${plainAmount(balance.now, unit)} ${unit}${read}.`;
  const whole = `It is the whole account in ${unit}, as Deribit counts it: the cash plus the open options and any perpetual at market, so with a perpetual open the balance includes it. The results of the options alone are on the Income page.`;
  const changes = (balance.changes ?? []).map((c) => changeLine(balance, c, unit));
  const past = "These are past changes in the account, not a forecast and not advice.";
  const changeText = changes.length ? `Change of the balance, net of deposits and withdrawals: ${changes.join("; ")}. ${past}` : `No change can be given yet. ${past}`;
  return { ...base, text: `${head} ${whole} ${changeText} ${transfersLine(balance, unit)}${monthsLine(balance, unit)}` };
}
