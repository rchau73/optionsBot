// Phone parity of the monitor (#996, epic E12): what the desktop overview shows
// and does, and where each thing is on a phone. One inventory (ITEMS), the
// list of width-dependent code (WIDTH_BRANCHES) and the designer's sheet built
// from both (buildSheet). `__tests__/phone-parity.test.jsx` checks every claim
// against the rendered pages. It measures only; fixing a gap is an E12 UI story.
import { formatMoney, summaryUnit } from "@/lib/details";
import { formatCoin, formatUSD } from "@/lib/format";
import { clockHM, stateWords } from "@/lib/overview";
import { formatSignedUSD } from "@/lib/summary";
import { FREEZE_REASON, STATES, TRADE_DETAIL } from "@/test/phoneParityStates";

export const SHEET_PATH = "docs/product/responsive-phone-parity.md";
export const UPDATE_COMMAND = "UPDATE_PARITY_SHEET=1 npm test -- phone-parity";

// --- reading a rendered layout -------------------------------------------------

const FOLDED = "[hidden], .sr-only, details:not([open]) > :not(summary)";

/** The text a person sees: without screen-reader-only, hidden and folded-away parts. */
export function visibleText(root) {
  const copy = root.cloneNode(true);
  for (const n of copy.querySelectorAll(FOLDED)) n.remove();
  return copy.textContent.replace(/\s+/g, " ");
}

const KINDS = {
  region: "section[aria-label], section[aria-labelledby], [role='region']",
  heading: "h1, h2, h3, h4, h5, h6, [role='heading']",
  button: "button, [role='button'], summary",
  link: "a[href]",
  alert: "[role='alert']",
};

function accessibleName(el) {
  const by = el.getAttribute("aria-labelledby");
  const labelled = by ? el.ownerDocument.getElementById(by)?.textContent : null;
  return (el.getAttribute("aria-label") || labelled || el.textContent || "").replace(/\s+/g, " ").trim();
}

/** Every labelled region, heading, button, link and alert under root: { kind, name }. */
export function landmarks(root) {
  return Object.entries(KINDS).flatMap(([kind, selector]) => [...root.querySelectorAll(selector)].map((el) => ({ kind, name: accessibleName(el) })));
}

/** A layout kept readable after its page unmounts (a copy of the DOM, read while mounted). */
export function snapshot(live) {
  const r = read(live);
  r.root = live.cloneNode(true);
  return r;
}

/** A layout as the probes read it. */
export function read(root) {
  const text = visibleText(root);
  const all = landmarks(root);
  const named = (kind) => (re) => all.some((l) => l.kind === kind && re.test(l.name));
  const out = {
    root,
    text,
    has: (x) => (x instanceof RegExp ? x.test(text) : text.includes(x)),
    region: named("region"),
    heading: named("heading"),
    button: named("button"),
    link: named("link"),
    alert: named("alert"),
    one: (selector) => out.root.querySelector(selector),
  };
  return out;
}

/** The elements of the desktop overview no inventory entry covers, as `region "name"`. */
export function unmapped(root, items = ITEMS) {
  const covers = items.flatMap((i) => i.covers ?? []);
  return landmarks(root)
    .filter((l) => !covers.some(([kind, re]) => kind === l.kind && re.test(l.name)))
    .map((l) => `${l.kind} "${l.name}"`);
}

// --- the inventory ---------------------------------------------------------------

/** note: how it is on the phone when that differs from the desktop (a gesture, a size), else null. */
const onScreen = (shows, note = null) => ({ status: "on_screen", shows, note });
/** page: a key of the test's PAGES; taps: from the phone overview, the in-page ones included. */
const elsewhere = (page, taps, shows, note = null) => ({ status: "elsewhere", page, taps, shows, note });
/** shows: finds the item if the phone overview ever gains it. */
const missing = (shows, recommend, why) => ({ status: "missing", shows, recommend, why });

export const OPTIONS = { show: "show it on the phone overview", link: "link to a page that shows it", accept: "accept the omission, with the reason" };

const inc = (c) => c.bot.summary?.income;
const closedThisMonth = (c) => inc(c)?.this_month?.closes > 0;
const action = (c) => c.bot.summary?.last_action;
const lastActionCard = (d) => d.region(/^Last action/);
/** Every state but a new bot's first day, whose chart gap is its own item. */
const traded = Object.keys(STATES).filter((s) => s !== "first day");

/**
 * One entry per fact or action of the desktop overview:
 * { id, name, risk, where (on desktop), desktop(layout, ctx) → shown there,
 *   covers: the landmarks it accounts for, states: only these fixture states, phone }.
 * ctx: { state, bot (the one the phone shows), bots }.
 */
/** The candles the bot band's price chart holds (its data-candles), 0 without a chart. */
const chartCandles = (d) => Number(d.one("[data-testid^='price-chart-']")?.getAttribute("data-candles") ?? 0);
/** The price chart's corner readout shows a candle's day, open, high, low and close (#1072). */
const chartReadout = (d) => /\d{4}-\d{2}-\d{2}.*O \$[\d,]+ H \$[\d,]+ L \$[\d,]+ C \$[\d,]+/.test(d.one("[data-testid='price-chart-frame']")?.textContent ?? "");

export const ITEMS = [
  // --- the header ---
  { id: "title", name: "The monitor's name", where: "Header, top left", covers: [["heading", /^optionsBot · Live monitor$/]], states: ["profit"], desktop: (d) => d.has("optionsBot · Live monitor"), phone: onScreen((d) => d.has("optionsBot")) },
  { id: "deployment", name: "Which local environment and version run (STABLE or MVP)", where: "Header chip", desktop: (d) => d.one("[data-testid='deployment']") != null, phone: elsewhere("Account", 2, (d) => d.one("[data-testid='deployment']") != null) },
  { id: "environment", name: "Testnet or live money", where: "Header, each bot's chip", risk: true, desktop: (d) => d.has(/TESTNET|LIVE(?! monitor)/), phone: onScreen((d) => d.has(/TESTNET|LIVE/)) },
  {
    id: "monitor-error",
    name: "The monitor server does not answer",
    where: "Header, red badge",
    risk: true,
    desktop: (d) => d.has("monitor server:"),
    phone: elsewhere("Account", 2, (d) => d.has("monitor server:"), "The phone overview itself is blank in this state: only the menu bar shows."),
  },
  { id: "data-age", name: "How fresh each bot's figures are (age and time of the last update)", where: "Header chip (● 5s ago) and the status line (updated 14:02)", risk: true, desktop: (d) => d.has(/● \d+\s?[smhd]/), phone: elsewhere("Account", 2, (d) => d.has(/● \d+\s?[smhd]/)) },
  { id: "stale-offline", name: "The bot shown is stale or offline", where: "Header chip", risk: true, states: ["stale", "bot down"], desktop: (d) => d.has(/STALE|OFFLINE/), phone: onScreen((d) => d.has(/STALE|OFFLINE/)) },
  { id: "loop-stalled", name: "The bot stopped checking exits and stop-losses (LOOP STALLED)", where: "Header chip", risk: true, desktop: (d) => d.has("LOOP STALLED"), phone: onScreen((d) => d.has("LOOP STALLED")) },
  { id: "im-over", name: "Initial margin over its limit", where: "Header chip", risk: true, desktop: (d) => d.has("IM over limit"), phone: onScreen((d) => d.has("IM over limit")) },
  { id: "dvol", name: "DVOL, the market's expected swing", where: "Header chip and each bot band", desktop: (d) => d.has(/DVOL \d/), phone: elsewhere("Account", 2, (d) => d.has(/DVOL \d/)) },
  { id: "iv-percentile", name: "IV percentile (how high DVOL is against its own past)", where: "Header chip", desktop: (d) => d.has(/IV pct \d/), phone: elsewhere("Account", 2, (d) => d.has(/IV pct \d/)) },
  { id: "spot", name: "The coin's price now", where: "Header chip and each bot band", states: traded, desktop: (d, c) => Boolean(c.bot.status?.market?.spot) && d.has(formatUSD(c.bot.status.market.spot)), phone: onScreen((d, c) => d.has(formatUSD(c.bot.status.market.spot))) },

  // --- halted, held back, state ---
  { id: "halted", name: "Kill switch fired on the bot shown", where: "Red banner and HALTED chip", risk: true, states: ["halted"], covers: [["alert", /^Kill switch fired/]], desktop: (d) => d.alert(/^Kill switch fired/), phone: onScreen((d) => d.has("HALTED")) },
  {
    id: "halted-other",
    name: "Kill switch fired on a bot other than the one shown",
    where: "Red banner, status line, that bot's chip",
    risk: true,
    states: ["other bot halted"],
    desktop: (d) => d.alert(/^Kill switch fired/),
    phone: elsewhere("Details (pro)", 1, (d) => d.alert(/^Kill switch fired/), "The overview itself shows nothing, and Details says a bot halted without naming which one; the Account header's chip names it, 2 taps."),
  },
  {
    id: "stale-other",
    name: "A bot other than the one shown is stale or offline",
    where: "Status line and that bot's chip",
    risk: true,
    states: ["other bot offline"],
    desktop: (d) => d.has("OFFLINE"),
    phone: elsewhere("Account", 2, (d) => d.has("OFFLINE"), "The overview itself shows nothing about the other bot; the Account header carries its chip."),
  },
  { id: "bot-state",name: "Whether the bot trades normally", where: "Status line", risk: true, desktop: (d) => d.one("[data-testid='overview-status']") != null, states: ["profit", "loss", "nothing held", "halted", "frozen", "warnings", "stale", "bot down"], phone: onScreen((d, c) => d.has(stateWords(c.bot)) || d.one("[data-testid='phone-warnings']") != null) },
  { id: "held-back", name: "What the bot holds back and why (a side it does not sell)", where: "Amber line under the status line", risk: true, states: ["held back", "put side shed"], desktop: (d) => d.one("[data-testid^='held-back-']") != null, phone: elsewhere("Details (pro)", 1, (d) => d.has("Missing legs: why repair holds them") && !d.has("Every strangle has both legs")) },
  { id: "frozen", name: "New trades are paused", where: "Amber line under the status line", risk: true, states: ["frozen"], desktop: (d) => d.has(/opens nothing new/), phone: onScreen((d) => d.has(/new trades paused|Not opening new positions/)) },
  { id: "freeze-reason", name: "Why new trades are paused", where: "Amber line under the status line", risk: true, states: ["frozen"], desktop: (d) => d.has(/opens nothing new: .*mood/), phone: elsewhere("Account", 2, (d) => d.has(FREEZE_REASON), "When the journal has a line, the phone's idle note says it in general words only.") },
  {
    id: "idle",
    name: "Why it is not trading, with its Why? button",
    where: "Under the strangle rows",
    risk: true,
    covers: [["region", /^Why it is not trading$/], ["button", /^Why\?$/]],
    desktop: (d) => d.region(/^Why it is not trading$/),
    phone: onScreen((d) => d.region(/^Why it is not trading$/)), // its Why? button is there when the journal has a line behind it
  },

  // --- the tiles ---
  {
    id: "balance-coin",
    name: "What the account is worth now in coin, and whether it is growing (today, 7 days, month, since the start)",
    where: "Your balance, in coin: one card per bot, above the tiles",
    covers: [["region", /^Your balance, in coin$/], ["heading", /^Your balance, in coin$/]],
    desktop: (d) => d.region(/^Your balance, in coin$/),
    phone: onScreen((d) => d.one("[data-testid^='balance-card-']") != null),
  },
  { id: "month-coin", name: "Coins earned this month, net of fees", where: "Tile: Coins earned this month", covers: [["region", /^Coins earned this month$/]], desktop: (d, c) => d.region(/^Coins earned this month$/) && closedThisMonth(c), phone: onScreen((d, c) => d.has(formatMoney(inc(c).this_month.realised_coin, summaryUnit(c.bot.summary)))) },
  { id: "month-usd", name: "This month's result in dollars", where: "Footer of Coins earned this month", desktop: (d, c) => d.region(/^Coins earned this month$/) && closedThisMonth(c), states: ["profit", "loss"], phone: onScreen((d, c) => d.has(`About ${formatSignedUSD(inc(c).this_month.realised_usd)}`)) },
  { id: "month-closes", name: "How many positions closed this month", where: "Note under the month's figure", states: ["profit", "loss"], desktop: (d) => d.has("2 closes"), phone: missing((d) => /Making or losing.{0,200}\d+ closes?\b/.test(d.text), "accept", "A count beside a result the phone shows; Details lists every close but does not total the month's.") },
  { id: "open-coin", name: "Open positions' result now (not realised)", where: "Tile: Open now", covers: [["region", /^Open now$/]], desktop: (d) => d.region(/^Open now$/), states: ["profit", "loss", "nothing held"], phone: onScreen((d, c) => d.region(/^Making or losing$/) && d.has("Open now") && d.has(c.state === "nothing held" ? "nothing open" : formatMoney(inc(c).unrealised_coin, summaryUnit(c.bot.summary)))) },
  { id: "open-usd", name: "Open positions' result in dollars", where: "Footer of Open now", states: ["profit", "loss"], desktop: (d) => d.has(/Open now.*≈ [+−]\$/), phone: elsewhere("Details (pro)", 1, (d) => /≈ [+−]\$\d/.test(d.one("#positions")?.textContent ?? "")) },
  { id: "totals-usd", name: "All bots together in dollars (month, open, worst case, net delta)", where: "Footer of each money tile", states: ["two bots"], desktop: (d) => d.has("≈ +$820"), phone: missing((d) => d.has("+$820"), "accept", "A sum across coins is a reading aid; the phone shows one bot at a time, each with its own dollars.") },
  { id: "worst", name: "Worst case: one very bad day, in coin, dollars and % of the account", where: "Tile: Worst case", risk: true, covers: [["region", /^Worst case$/]], states: ["profit", "loss", "halted", "frozen"], desktop: (d) => d.region(/^Worst case$/), phone: onScreen((d) => d.region(/^Worst case right now$/) && d.has("$4,935") && d.has("4.2 % of the account")) },
  { id: "margin", name: "Margin used against its limit, and the room left", where: "Tile: Margin used, and the bar on each bot band", risk: true, covers: [["region", /^Margin used$/]], desktop: (d) => d.has(/\d% of limit/), phone: elsewhere("Account", 2, (d) => d.has("Margin policy per bot") && d.has(/IM used \/ limit.*\d+(\.\d)? ?% \/ \d+ ?%/), "Account shows used and limit; the room left is the difference.") },
  { id: "net-delta", name: "The book's direction (net delta of the options)", where: "Tile: Net delta", risk: true, covers: [["region", /^Net delta$/]], states: ["profit", "loss", "held back"], desktop: (d) => d.has(/Net delta.*options only/), phone: elsewhere("Details (pro)", 1, (d) => d.has("All options") && /\d\.\d{3,}/.test(d.one("[data-testid^='book-options-']")?.textContent ?? "")) },
  { id: "net-delta-hedged", name: "Net delta with the futures hedge", where: "Tile: Net delta", risk: true, states: ["demo hedged"], desktop: (d) => d.has(/hedge [+−]?\d/), phone: onScreen((d, c) => d.has(`net delta ${formatCoin(c.bot.hedge.net_delta_coin, "BTC", 4)}`)) },
  { id: "net-delta-tip", name: "What net delta means (the i button)", where: "Tile: Net delta", covers: [["button", /^About Net delta$/]], desktop: (d) => d.button(/^About Net delta$/), phone: missing((d) => d.button(/Net delta/), "accept", "The phone has no Net delta tile; the term is in the glossary and the assistant explains it.") },
  { id: "hedge-line", name: "The futures hedge's state, size and P&L, linking to its row", where: "Line under the tiles", risk: true, covers: [["link", /Futures hedge/]], desktop: (d) => d.one("[data-testid^='hedge-line-']") != null, phone: onScreen((d) => d.one("[data-testid^='hedge-line-']") != null) },

  // --- the P&L chart ---
  {
    id: "pnl-coin",
    name: "P&L chart over time, one per bot in its own coin",
    where: "P&L, net of fees (Coin)",
    covers: [["region", /^P&L$/], ["heading", /^P&L, net of fees$/], ["button", /^(Coin|USD|1d|1w|1m)$/]],
    desktop: (d) => d.region(/^P&L$/) && d.button(/^Coin$/),
    phone: missing((d) => d.region(/^P&L/) || d.has("net of fees: Solid") || d.one("[aria-label^='P&L']") != null, "show", "The trend of the result is how a person sees a slow loss; no page draws it in coin."),
  },
  { id: "pnl-usd", name: "P&L chart in dollars, all bots, over 1d, 1w or 1m", where: "P&L, net of fees (USD)", desktop: (d) => d.button(/^USD$/), phone: elsewhere("Details (pro): P&L panel opened", 2, (d) => d.has("P&L in USD (every range)") && d.one("[aria-label^='P&L, range']") != null) },

  // --- each bot band ---
  { id: "band", name: "Which coin each block is about", where: "Bot band heading", covers: [["region", /^(BTC|ETH) dashboard$/], ["heading", /^(BTC|ETH)$/]], desktop: (d) => d.region(/^BTC dashboard$/), phone: onScreen((d) => d.button(/^BTC$/)) },
  { id: "other-bots", name: "The other bots' figures", where: "Every bot is on the same screen", states: ["two bots"], desktop: (d) => d.region(/^ETH dashboard$/), phone: elsewhere("Phone overview: other coin", 1, (d) => d.has("ETH market regime")) },
  { id: "regime", name: "The gamma regime now (POSITIVE or NEGATIVE, confirmed or live)", where: "Bot band badge", risk: false, desktop: (d) => d.has(/(POSITIVE|NEGATIVE) · (confirmed|live)/), phone: missing((d) => d.has(/POSITIVE|NEGATIVE/), "show", "It is why the bot pauses or holds a side back; the phone's chart draws the flip but never says the regime.") },
  { id: "trend", name: "The trend (bull, bear, neutral) and why", where: "Bot band badge and its i button", covers: [["button", /^Why the \w+ trend is \w+$/]], desktop: (d) => d.has(/trend (bull|bear|neutral|unknown)/), phone: missing((d) => d.has(/trend (bull|bear|neutral|unknown)/), "show", "With the regime it decides which side the bot sells; it fits on the market regime card.") },
  { id: "shed", name: "A side shed past the gamma flip", where: "Bot band badge (puts shed)", risk: true, states: ["put side shed"], desktop: (d) => d.has("puts shed"), phone: elsewhere("Details (pro)", 1, (d) => d.has(/GEX (anchor|shedding)/)) },
  { id: "gex-age", name: "How old the market's gamma reading (GEX) is", where: "Bot band badge", risk: true, desktop: (d) => d.has(/GEX (\d|unknown)/), phone: missing((d) => d.has(/GEX (\d|unknown)|GEX .* ago/), "show", "Without a fresh GEX the bot opens nothing; no phone page says how old the reading is.") },
  { id: "chart", name: "Price chart: daily candles, a year to scroll back through", where: "Bot band chart", states: traded, desktop: (d) => chartCandles(d) >= 2, phone: onScreen((d) => chartCandles(d) >= 2 && !d.has("Candles unknown")) },
  { id: "chart-levels", name: "Show or hide the chart's layers (SMA9, SMA21, swing walls, flip band, sold strikes, breakout levels, hedge position, signals)", where: "Pills under the chart", covers: [["button", /^(SMA9|SMA21|Swing walls \(options\)|Flip ± shed band|Median flip \(bias\)|Sold strikes|Breakout levels \(hedge\)|Hedge position|(▲▼)?Signals)$/]], states: traded, desktop: (d) => d.button(/^Swing walls \(options\)$/), phone: onScreen((d) => [/^SMA9$/, /^SMA21$/, /^Swing walls \(options\)$/, /^Flip ± shed band$/].every((re) => d.button(re))) },
  { id: "chart-view", name: "Pick the chart's range (1M to All), reset the view or expand it to the whole window", where: "Buttons above the chart", covers: [["button", /^(1M|3M|6M|1Y|All|Reset view|Expand)$/], ["link", /^Chart by TradingView$/]], states: traded, desktop: (d) => d.button(/^Expand$/) && d.button(/^3M$/), phone: onScreen((d) => d.button(/^Expand$/) && d.button(/^3M$/)) },
  {
    id: "chart-readout",
    name: "The figures of the candle under the pointer: its day, open, high, low and close",
    where: "Top-left corner of the price chart, following the mouse",
    states: traded,
    desktop: chartReadout,
    phone: onScreen(
      chartReadout,
      "The last candle's figures always show. Another candle's appear only after a long press, which nothing on screen tells; a tap does not, and a drag pans the chart (phone run at 360 px, content state overview-price-chart).",
    ),
  },
  {
    id: "chart-signals",
    name: "The breakout hedge's signals on the price chart: Long ▲ and Short ▼ arrows, Stop and Exit dots, each with its label",
    where: "Price chart, on the signal's candle (the Signals layer)",
    states: ["breakout hedge"],
    // The pill is offered only when a signal is drawn on a candle; its ▲▼ mark is hidden from a screen reader, not from textContent.
    desktop: (d) => d.button(/^(▲▼)?Signals$/),
    phone: onScreen(
      (d) => d.button(/^(▲▼)?Signals$/),
      "Drawn on the canvas at 11 px, under the 12 px bar. At 360 px the 3M view gives about 3.6 px a day, so labels on the same side of signals up to about a month apart overlap (2 pairs of the run's 5 signals at 360 px, 1 at 390 px; estimated from the bar spacing).",
    ),
  },
  { id: "bot-down", name: "The bot is down: nothing is shown until it answers", where: "Bot band alert and the tiles", risk: true, covers: [["alert", /bot is down/]], states: ["bot down"], desktop: (d) => d.alert(/bot is down/), phone: onScreen((d) => d.alert(/^Summary unavailable: connect ECONNREFUSED/)) },

  // --- the strangles ---
  { id: "strangles", name: "Each strangle: slot, expiry and P&L", where: "Strangle rows", risk: true, covers: [["region", /· strangles$/], ["heading", /^Strangles$/]], states: ["profit", "loss"], desktop: (d) => d.one("[data-testid^='strangle-row-']") != null, phone: elsewhere("Positions", 2, (d) => d.has("BTC · 25 d slot") && d.has("of the premium earned")) },
  { id: "days-left", name: "Days left on each strangle", where: "Strangle row", states: ["profit", "loss"], desktop: (d) => d.has("29 d left"), phone: elsewhere("Details (pro)", 1, (d) => d.has(/29 days/)) },
  { id: "premium-kept", name: "Premium kept on each strangle", where: "Strangle row", states: ["profit", "loss"], desktop: (d) => d.has("of the premium kept"), phone: elsewhere("Positions", 2, (d) => d.has("62 % of the premium earned")) },
  { id: "break-even-distance", name: "How far the price is from each strangle's nearest break-even", where: "Strangle row", risk: true, states: ["profit", "loss"], desktop: (d) => d.has(/from a break-even/), phone: missing((d) => d.has(/from a break-even|past a break-even/), "show", "It is the one number that says how close a strangle is to losing; Positions draws it but never states it.") },
  { id: "missing-side", name: "A strangle with a side not held", where: "Amber note on the row", risk: true, states: ["held back"], desktop: (d) => d.one("[data-testid='held-note']") != null, phone: elsewhere("Positions", 2, (d) => d.has("no put held")) },
  { id: "payoff-open", name: "Open a strangle's payoff chart", where: "Click a strangle row", covers: [["button", /open the payoff chart$/]], states: ["profit", "loss"], desktop: (d) => d.button(/open the payoff chart$/), phone: elsewhere("Positions", 2, (d) => d.one("[data-testid^='payoff-card-']") != null, "Positions draws every strangle's chart, with no further tap.") },
  { id: "strangles-unknown", name: "The strangle list could not be read", where: "Alert in place of the rows", risk: true, covers: [["alert", /^Strangles unknown/]], states: ["strangle list unknown"], desktop: (d) => d.alert(/^Strangles unknown/), phone: elsewhere("Positions", 2, (d) => d.has(/Unknown: payoff timed out/), "The phone's cards come from the summary and stay true; Positions shows the failure.") },

  // --- the last trade ---
  { id: "last-trade", name: "The last trade: when and why", where: "Last trade line and its Why?", covers: [["region", /· last trade$/], ["button", /^Why\?$/]], states: ["profit", "loss"], desktop: (d) => d.region(/· last trade$/), phone: onScreen((d, c) => lastActionCard(d) && d.has(clockHM(action(c).at)) && d.has(action(c).reason)) },
  { id: "last-trade-what", name: "The last trade: sold or bought back, how much, which option", where: "Last trade line", states: ["profit", "loss"], desktop: (d, c) => d.has(action(c).instrument), phone: elsewhere("Activity", 1, (d, c) => d.has(action(c).instrument)) },
  { id: "last-trade-result", name: "The last trade's result, net of fees", where: "Inside Why?", states: ["profit", "loss"], desktop: (d) => d.region(/· last trade$/), phone: onScreen((d, c) => d.has(`result ${formatMoney(action(c).pnl_coin, summaryUnit(c.bot.summary))}`)) },
  { id: "last-trade-detail", name: "The numbers behind the last trade's rule", where: "Inside Why?", states: ["profit", "loss"], desktop: (d) => d.region(/· last trade$/), phone: missing((d) => d.has(TRADE_DETAIL), "link", "A trader's detail: the Activity link beside the card is the place for it.") },
  { id: "all-actions", name: "Go to every action, explained", where: "Link under the band", covers: [["link", /^All actions, explained/]], desktop: (d) => d.link(/^All actions, explained/), phone: onScreen((d) => d.link(/^All actions, explained/)) },

  // --- since you last looked, first day, the rest ---
  {
    id: "since",
    name: "Since you last looked: closes, result, worst case then and now, hide it",
    where: "Card under the bot bands",
    covers: [["region", /since you last looked$/i], ["heading", /since you last looked$|^\w+ · since /i], ["button", /^Hide until my next visit$/], ["link", /^All in Activity/]],
    states: ["profit", "loss"],
    desktop: (d) => d.region(/^Since you last looked$/),
    phone: onScreen((d) => d.region(/^Since you last looked$/) && d.button(/^Hide until my next visit$/)),
  },
  {
    id: "first-day",
    name: "A new bot's first day: what is done, what comes next, how it earns",
    where: "Bot band",
    states: ["first day"],
    covers: [
      ["region", /· first day$/],
      ["heading", /^(Your \w+ bot started|Connected to your account|Reading the market|First positions|Worst case, in money|While you wait)/],
      ["link", /^How it works: a strangle in four pictures/],
    ],
    desktop: (d) => d.region(/· first day$/),
    phone: onScreen((d) => d.region(/· first day$/) && d.link(/^How it works/)),
  },
  { id: "first-day-chart", name: "On a new bot's first day: the price, its chart and the chart's levels", where: "Bot band, beside the first-day steps", states: ["first day"], desktop: (d) => chartCandles(d) >= 2, phone: missing((d) => d.one("[data-testid^='price-chart-']") != null, "show", "A new person sees the steps but not the market the bot is reading; the chart card fits under them.") },
  { id: "details-link", name: "Go to Details (pro)", where: "Link at the foot, and the menu bar", covers: [["link", /^Details \(pro\)/]], desktop: (d) => d.link(/^Details \(pro\)/), phone: elsewhere("Details (pro)", 1, (d) => d.heading(/^Details \(pro\)$/)) },
  { id: "footer", name: "How often the page refreshes, the time zone, and where history comes from", where: "Foot of the page", desktop: (d) => d.has("refreshes every"), phone: elsewhere("Details (pro)", 1, (d) => d.has("refreshes every") && d.has("times in"), "The phone overview's times carry no time zone; Details states it.") },
];

// --- code that depends on the width ----------------------------------------------

/** What makes a screen differ by width: a class that shows or hides at a breakpoint, or a media query in code. */
const SHOWN = "hidden|block|inline-block|inline-flex|inline|flex|grid|table-cell|table-row|table|list-item|flow-root|contents|visible|invisible|sr-only|not-sr-only";
const BREAKPOINT = "(?:sm|md|lg|xl|2xl|min-\\[[^\\]]+\\]|max-\\[[^\\]]+\\])";
export const WIDTH_PATTERN = new RegExp(
  `(?<![\\w-])(?:max-)?${BREAKPOINT}:(?:${SHOWN})(?![\\w-])` + // a class shown or hidden at a breakpoint
    `|(?<![\\w-])max-(?:sm|md|lg|xl|2xl):[\\w[\\]-]+` + // anything under a max- breakpoint
    `|(?<![\\w-])max-\\[[^\\]]+\\]:[\\w[\\]-]+` +
    `|@media[^{]*(?:min|max)-width` + // a CSS width query
    `|\\bPHONE_QUERY\\b|\\bmatchMedia\\b`,
  "g",
);

/** The tokens of one source file and how often each appears. */
export function widthTokens(source) {
  const counts = {};
  for (const [token] of source.matchAll(WIDTH_PATTERN)) counts[token] = (counts[token] ?? 0) + 1;
  return counts;
}

/** Every width-dependent branch under app/ and components/, with its parity status. */
export const WIDTH_BRANCHES = [
  { file: "components/AskButton.jsx", tokens: { "sm:inline": 1 }, differs: "The Ask button shows its icon only under 640 px; its name stays for a screen reader.", status: "on_screen" },
  { file: "components/AssistantPanel.jsx", tokens: { PHONE_QUERY: 3, matchMedia: 4 }, differs: "The assistant is a full-screen sheet with a focus trap on a phone, a side panel on desktop. Same content.", status: "on_screen" },
  { file: "components/Monitor.jsx", tokens: { "sm:hidden": 1, "sm:block": 1 }, differs: "The overview is two layouts: PhoneOverview under 640 px, the desktop one above. The items above are its parity.", status: "see the items above" },
  { file: "components/NotificationBell.jsx", tokens: { PHONE_QUERY: 2, matchMedia: 1 }, differs: "The bell opens the /notifications page on a phone, a dropdown on desktop. Same list.", status: "elsewhere: Notifications, 1 tap" },
];

/** The differences between the files' tokens and the list, one line per file; files: { path: source }. */
export function widthProblems(files, listed = WIDTH_BRANCHES) {
  const problems = [];
  const known = new Map(listed.map((b) => [b.file, b.tokens]));
  const show = (t) => Object.entries(t).sort().map(([k, n]) => `${k} ×${n}`).join(", ") || "none";
  for (const [file, source] of Object.entries(files)) {
    const found = widthTokens(source);
    const want = known.get(file) ?? {};
    if (show(found) !== show(want)) problems.push(`${file}: width-dependent code ${show(found)}, listed ${show(want)} — list it with its parity status in frontend/test/phoneParity.js WIDTH_BRANCHES`);
  }
  for (const file of known.keys()) if (!(file in files)) problems.push(`${file}: listed in WIDTH_BRANCHES but the file is gone`);
  return problems;
}

// --- the designer's sheet ----------------------------------------------------------

const byRisk = (a, b) => Number(Boolean(b.risk)) - Number(Boolean(a.risk));
const cell = (s) => String(s).replace(/\|/g, "\\|");
const row = (cells) => `| ${cells.map(cell).join(" | ")} |`;
const table = (head, rows) => [row(head), row(head.map(() => "---")), ...rows.map(row)];
const risk = (i) => (i.risk ? "yes" : "no");

/** { total, missing, riskMissing, elsewhere, onScreen }. */
export function counts(items = ITEMS) {
  const of = (status) => items.filter((i) => i.phone.status === status);
  return { total: items.length, missing: of("missing").length, riskMissing: of("missing").filter((i) => i.risk).length, elsewhere: of("elsewhere").length, onScreen: of("on_screen").length };
}

/** docs/product/responsive-phone-parity.md, from the inventory. */
export function buildSheet(items = ITEMS, branches = WIDTH_BRANCHES) {
  const n = counts(items);
  const of = (status) => items.filter((i) => i.phone.status === status).sort(byRisk);
  return [
    "# Phone parity of the monitor (E12, #996)",
    "",
    "What the desktop overview shows and does, and where each thing is on a phone (under 640 px).",
    `Generated from \`frontend/test/phoneParity.js\`: do not edit by hand, regenerate with \`${UPDATE_COMMAND}\` (from \`frontend/\`).`,
    "`frontend/__tests__/phone-parity.test.jsx` checks every claim against the rendered pages.",
    "This sheet decides nothing: it is for the designer, and each fix waits for the approved prototype (#163).",
    "",
    "## The metric",
    "",
    `- Desktop items: ${n.total} (${n.onScreen} on the phone overview, ${n.elsewhere} elsewhere, ${n.missing} missing).`,
    `- **Missing on a phone: ${n.missing}**, of which **risk items: ${n.riskMissing}** (target after the prototype's stories: 0).`,
    "- A risk item is one about a halt, something held back, margin, the worst case, direction, or stale or unread data.",
    "- Source: the inventory; owner: PM.",
    "",
    "## Missing on a phone",
    "",
    "Risk items first. The options for each: " + Object.entries(OPTIONS).map(([key, text]) => `**${key}** (${text})`).join(", ") + ".",
    "",
    ...table(
      ["Item", "Risk", "On desktop", "Options", "Recommendation", "Why"],
      of("missing").map((i) => [`${i.name} (\`${i.id}\`)`, risk(i), i.where, Object.keys(OPTIONS).join(" · "), `**${i.phone.recommend}**`, i.phone.why]),
    ),
    "",
    "## Elsewhere",
    "",
    "On another page; taps are counted from the phone overview, through its links or the menu bar.",
    "",
    ...table(
      ["Item", "Risk", "On desktop", "Page", "Taps", "Note"],
      of("elsewhere").map((i) => [`${i.name} (\`${i.id}\`)`, risk(i), i.where, i.phone.page, i.phone.taps, i.phone.note ?? ""]),
    ),
    "",
    "## On the phone overview",
    "",
    ...table(["Item", "Risk", "On desktop", "Note"], of("on_screen").map((i) => [`${i.name} (\`${i.id}\`)`, risk(i), i.where, i.phone.note ?? ""])),
    "",
    "## Other screens that differ by width",
    "",
    "Every place under `app/` and `components/` that shows, hides or behaves differently by width. Layout-only classes (columns, spacing) are not listed.",
    "",
    ...table(["File", "What differs", "Parity"], branches.map((b) => [`\`${b.file}\``, b.differs, b.status])),
    "",
  ].join("\n");
}
