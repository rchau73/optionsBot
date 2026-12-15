// Server-side only: the assistant's "Worst case now" passage (#983). A
// question about what could be lost now, with a bot, gets one passage,
// live:<bot>/worst-case, from the bot's GET /api/summary `worst_case`: each
// modelled one-day move of the Worst case page (daily standard deviations,
// the move of spot in %, the signed result as % of equity), the DVOL used,
// what the model is and is not, and with a perpetual open the options alone
// beside it. The figures are the bot's, never recomputed here. Percentages
// only — no coin or USD amount: a bot may run live and the review log is a file.
// A SOL/XRP (USDC) bot gets the moves without a share of the account, as its page.
import { settlementUnit, summaryUnit, volSourceOf } from "@/lib/details";

// A question about the worst case or what could be lost now: only these pay for the summary read.
const WORST_CASE_PATTERNS = [
  /\bworst[- ]?cases?\b/i,
  /\b(could|can|might|would)\b[^?.]*\blos(e|ing|t)\b/i,
  /\bmax(imum)?\s+loss\b/i,
  /\bbad\s+day\b/i,
  /\bcrash(es|ed)?\b/i,
];

/** Whether a question asks about the worst case or what could be lost now (#983). */
export function asksAboutWorstCase(question) {
  const q = String(question ?? "");
  return WORST_CASE_PATTERNS.some((re) => re.test(q));
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const pad = (n) => String(n).padStart(2, "0");
const isNum = (v) => typeof v === "number" && Number.isFinite(v);
const num = (v) => v.toLocaleString("en-US", { maximumFractionDigits: 1 });
/** "+1.2", "−3.4", "0" (a typographic minus, as the monitor writes a loss). */
const signed = (v) => {
  const r = Math.round(v * 10) / 10;
  return `${r > 0 ? "+" : r < 0 ? "−" : ""}${num(Math.abs(r))}`;
};

/** "20 Nov 12:00" (UTC). */
function shortTime(ms) {
  const d = new Date(ms);
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;
}

// What the model is and is not: said in every passage with figures.
const MODEL_WORDS =
  "This is a model of a one-day move (Black–Scholes on each leg's implied volatility), not a limit and not a forecast: a larger move can lose more, and it says nothing about how often such a day happens.";

/** A signed % of equity, or "unknown" when the bot could not read the equity. */
const pctOfEquity = (v) => (isNum(v) ? `${signed(v)} % of equity` : "unknown as a share of equity (the equity was not read)");

// A SOL/XRP bot (#837): its equity is in USDC but /api/summary's pct_of_equity
// divides a quantity of the coin by it, so the figure is wrong by the coin's
// price. The Worst case page withholds it ("not yet for a USDC account"), and
// so does the assistant: no share of the account at all, said once.
const USDC_WORDS =
  "The result as a share of the account is not yet available for a USDC account (SOL or XRP); the Worst case page shows the modelled results.";

/** ": −4.2 % of equity" for a coin bot; nothing for a USDC bot, whose share is not reported. */
const resultOf = (v, usdc) => (usdc ? "" : `: ${pctOfEquity(v)}`);

/** A {down, up} shock's signed result (its pct_of_equity is a loss, positive = lost). */
const lossPct = (shock) => (isNum(shock?.pct_of_equity) ? -shock.pct_of_equity : null);

/** One scenario row: "a fall of 3 daily standard deviations (spot −8.6 %): −4.2 % of equity". */
function scenarioLine(s, usdc) {
  if (!isNum(s.sigmas) || s.sigmas === 0) return `no move (one day of time decay)${resultOf(s.pct_of_equity, usdc)}`;
  const n = Math.abs(s.sigmas);
  const way = s.sigmas < 0 ? "a fall" : "a rise";
  const move = isNum(s.move_pct) ? ` (spot ${signed(s.move_pct)} %)` : "";
  return `${way} of ${num(n)} daily standard deviation${n === 1 ? "" : "s"}${move}${resultOf(s.pct_of_equity, usdc)}`;
}

/** The worse of the two modelled moves of a {down, up} pair, as a signed result line. */
function worseLine(down, up, usdc) {
  const pick = (up?.loss_usd ?? -Infinity) > (down?.loss_usd ?? -Infinity) ? ["rise", up] : ["fall", down];
  const [way, shock] = pick;
  if (!shock) return null;
  return `the ${way}${resultOf(lossPct(shock), usdc)}`;
}

/** With a perpetual open (#665): its side, and the two 3-deviation moves on the options alone. */
function hedgeLine(wc, usdc) {
  const h = wc.hedge;
  if (!h) return "";
  const side = isNum(h.size_usd) && h.size_usd < 0 ? "short" : "long";
  const open = ` A perpetual is open (${side}): the figures above include it, from its average price.`;
  if (usdc) return `${open} The options alone, without the perpetual, are on the Worst case page.`;
  const alone = (shock) => pctOfEquity(lossPct(shock));
  return `${open} The options alone, without the perpetual: the fall ${alone(h.options_down)}, the rise ${alone(h.options_up)}.`;
}

/** Nothing held: no option and no perpetual (the Worst case page's rule, lib/worstcase.js). */
const holdsNothing = (summary) => !summary.holding?.legs && !summary.worst_case?.hedge;

/** Whether the bot's amounts are in USDC (SOL, XRP): from the summary, else the bot's name. */
const isUsdcBot = (bot, summary) => summaryUnit(summary) === "USDC" || settlementUnit(String(bot ?? "").toUpperCase()) === "USDC";

/**
 * The worst case now (#983) as the citable passage "live:<bot>/worst-case":
 * the bot's modelled one-day moves from GET /api/summary's worst_case, each
 * with its signed result in % of equity, the volatility used (DVOL, or the
 * chain ATM IV 30d for SOL and XRP), that it is a model
 * and not the most that can be lost, and with a perpetual open the options
 * alone beside it. Nothing held, the model unavailable (with the bot's
 * reason) or the route not answering say so and give no figure.
 * summary: /api/summary's JSON; error: why it could not be read.
 */
export function worstCasePassage(bot, { summary = null, error = "", nowMs = Date.now() } = {}) {
  const base = { id: `live:${bot}/worst-case`, source: `live:${bot}`, title: `${bot} worst case now`, live: true };
  const wc = summary?.worst_case;
  if (!wc) return { ...base, text: `Worst case now: unknown: ${error || "the bot's summary route did not answer"}. No modelled loss can be given now.` };
  const head = `Worst case now (read ${shortTime(nowMs)} UTC):`;
  // An unavailable model carries no hedge block even with a perpetual open, so
  // with no option held it says only that: nothing about the perpetual.
  if (!wc.available) {
    const legs = summary.holding?.legs ? "" : " The bot holds no option.";
    return { ...base, text: `${head} unavailable: ${wc.reason || "the bot did not say why"}. No modelled figure can be given now.${legs}` };
  }
  if (holdsNothing(summary)) return { ...base, text: `${head} no open position: the bot holds no option and no perpetual, so there is no modelled loss to give.` };
  const usdc = isUsdcBot(bot, summary);
  const rows = [...(wc.scenarios ?? [])].sort((a, b) => a.sigmas - b.sigmas);
  const sd = isNum(wc.move_pct) && isNum(wc.sigmas) && wc.sigmas > 0 ? ` One daily standard deviation is ${num(wc.move_pct / wc.sigmas)} % of spot.` : "";
  // SOL and XRP have no DVOL: the model reads their chain ATM IV 30d (#1027).
  const vol = volSourceOf(summary.underlying || String(bot ?? "").split(/[-_]/)[0]);
  const dvol = isNum(wc.dvol) ? `${vol} used: ${num(wc.dvol)}.${sd}` : `${vol} used: unknown.`;
  const what = usdc ? "Modelled one-day moves" : "Modelled one-day results (+ a gain, − a loss)";
  const scen = rows.length ? `${what}: ${rows.map((s) => scenarioLine(s, usdc)).join("; ")}.` : "The five scenarios are not reported by this bot.";
  const worse = worseLine(wc.down, wc.up, usdc);
  const worst = worse ? ` The worse of the two ${num(wc.sigmas)}-deviation days is ${worse}.` : "";
  const share = usdc ? ` ${USDC_WORDS}` : "";
  return { ...base, text: `${head} ${MODEL_WORDS} ${dvol} ${scen}${worst}${share}${hedgeLine(wc, usdc)}` };
}
