// Server-side only: the assistant's "Worst case now" passage (#983). A
// question about what could be lost now, with a bot, gets one passage,
// live:<bot>/worst-case, from the bot's GET /api/summary `worst_case`: each
// modelled one-day move of the Worst case page (daily standard deviations,
// the move of spot in %, the signed result as % of equity), the DVOL used,
// what the model is and is not, and with a perpetual open the options alone
// beside it. The figures are the bot's, never recomputed here. Percentages
// only — no coin or USD amount: a bot may run live and the review log is a file.

// A question about the worst case or what could be lost now: only these pay for the summary read.
const WORST_CASE_PATTERNS = [
  /\bworst[- ]?cases?\b/i,
  /\b(could|can|might|would)\b[^?.]*\blos(e|ing)\b/i,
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

/** One scenario row: "a fall of 3 daily standard deviations (spot −8.6 %): −4.2 % of equity". */
function scenarioLine(s) {
  if (!isNum(s.sigmas) || s.sigmas === 0) return `no move (one day of time decay): ${pctOfEquity(s.pct_of_equity)}`;
  const n = Math.abs(s.sigmas);
  const way = s.sigmas < 0 ? "a fall" : "a rise";
  const move = isNum(s.move_pct) ? ` (spot ${signed(s.move_pct)} %)` : "";
  return `${way} of ${num(n)} daily standard deviation${n === 1 ? "" : "s"}${move}: ${pctOfEquity(s.pct_of_equity)}`;
}

/** The worse of the two modelled moves of a {down, up} pair, as a signed result line. */
function worseLine(down, up) {
  const pick = (up?.loss_usd ?? -Infinity) > (down?.loss_usd ?? -Infinity) ? ["rise", up] : ["fall", down];
  const [way, shock] = pick;
  if (!shock) return null;
  return `the ${way}: ${pctOfEquity(isNum(shock.pct_of_equity) ? -shock.pct_of_equity : null)}`;
}

/** With a perpetual open (#665): its side, and the two 3-deviation moves on the options alone. */
function hedgeLine(wc) {
  const h = wc.hedge;
  if (!h) return "";
  const side = isNum(h.size_usd) && h.size_usd < 0 ? "short" : "long";
  const alone = (shock) => pctOfEquity(isNum(shock?.pct_of_equity) ? -shock.pct_of_equity : null);
  return (
    ` A perpetual is open (${side}): the figures above include it, from its average price.` +
    ` The options alone, without the perpetual: the fall ${alone(h.options_down)}, the rise ${alone(h.options_up)}.`
  );
}

/** Nothing held: no option and no perpetual (the Worst case page's rule, lib/worstcase.js). */
const holdsNothing = (summary) => !summary.holding?.legs && !summary.worst_case?.hedge;

/**
 * The worst case now (#983) as the citable passage "live:<bot>/worst-case":
 * the bot's modelled one-day moves from GET /api/summary's worst_case, each
 * with its signed result in % of equity, the DVOL used, that it is a model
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
  if (holdsNothing(summary)) return { ...base, text: `${head} no open position: the bot holds no option and no perpetual, so there is no modelled loss to give.` };
  if (!wc.available) return { ...base, text: `${head} unavailable: ${wc.reason || "the bot did not say why"}. No modelled figure can be given now.` };
  const rows = [...(wc.scenarios ?? [])].sort((a, b) => a.sigmas - b.sigmas);
  const sd = isNum(wc.move_pct) && isNum(wc.sigmas) && wc.sigmas > 0 ? ` One daily standard deviation is ${num(wc.move_pct / wc.sigmas)} % of spot.` : "";
  const dvol = isNum(wc.dvol) ? `DVOL used: ${num(wc.dvol)}.${sd}` : "DVOL used: unknown.";
  const scen = rows.length ? `Modelled one-day results (+ a gain, − a loss): ${rows.map(scenarioLine).join("; ")}.` : "The five scenarios are not reported by this bot.";
  const worse = worseLine(wc.down, wc.up);
  const worst = worse ? ` The worse of the two ${num(wc.sigmas)}-deviation days is ${worse}.` : "";
  return { ...base, text: `${head} ${MODEL_WORDS} ${dvol} ${scen}${worst}${hedgeLine(wc)}` };
}
