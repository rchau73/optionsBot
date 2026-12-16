// The content states (#1018), driven in the browser for both passes
// (e2e/phone.spec.js in Chromium, e2e/webkit.spec.js in WebKit): each opens
// its page, gets its content answered in the browser (e2e/assistantFixture.js,
// the demo's USDC bot, e2e/chartFixture.js), waits for the element that shows it and measures it at
// STATE_WIDTHS. A state whose content never shows is listed as not rendered
// with the reason. Nothing reaches a bot or the user database: every write
// these routes see is refused, and guardApiWrites records any other.
import path from "node:path";
import { CHART_FONT_PX } from "../lib/chartSizes.js";
import { ANSWERS_NOT_DUE, ASSISTANT_REPLIES, ASSISTANT_STATE, MY_REQUESTS, NPS_DUE } from "./assistantFixture.js";
import { CHART_SIGNALS, breakoutHedge } from "./chartFixture.js";
import { measureChart, measureFields, measurePage, measureResize } from "./measure.js";
import { isApiWrite } from "./phone.js";
import { CHART_SELECTOR, CONTENT_STATES, STATE_WIDTHS, USDC_BOT, measuredState, notRenderedState, summariseChart, summarisePhoneState, summariseReadout } from "./phoneStates.js";

/**
 * The longest any click, fill, press or wait of a content state waits (#1018):
 * Playwright's actions wait without limit when no timeout is given, so a
 * renamed or hidden control would hang the run until the test timeout instead
 * of landing in not_rendered with its reason.
 */
export const ACTION_TIMEOUT = 20_000;
const bounded = { timeout: ACTION_TIMEOUT };

/** What every write answered in the browser gets: refused, nothing is sent. */
export const REFUSED = { status: 403, json: { error: "phone check: nothing is sent" } };

/**
 * Routes answered in the browser for a while (#990): installed, then removed
 * once `fn` is done, so the screens measured before and after see the demo's own answers.
 */
export async function withRoutes(page, routes, fn) {
  for (const [url, handler] of routes) await page.route(url, handler);
  try {
    return await fn();
  } finally {
    for (const [url, handler] of routes) await page.unroute(url, handler);
  }
}

/**
 * Registered before any other route, so it runs last (#990): while `on`, a
 * write to /api that no route answered is refused and recorded in
 * `unanswered`; the spec fails the run on any.
 */
export async function guardApiWrites(page) {
  const guard = { on: false, unanswered: [] };
  await page.route(
    (url) => url.pathname.startsWith("/api/"),
    (route) => {
      const req = route.request();
      if (!guard.on || !isApiWrite(req.method(), req.url())) return route.fallback();
      guard.unanswered.push(`${req.method()} ${new URL(req.url()).pathname}`);
      return route.fulfill(REFUSED);
    },
  );
  return guard;
}

const json = (body) => (route) => route.fulfill({ json: body, headers: { "Cache-Control": "no-store" } });
// A GET answered with `body`; any other method refused.
const readOnly = (body) => (route) => (route.request().method() === "GET" ? json(body)(route) : route.fulfill(REFUSED));
const refuse = (route) => route.fulfill(REFUSED);

// The assistant on, with `reply` to every question (none: refused); its flag,
// feedback and request writes refused; My requests the fixed list.
const assistantRoutes = (reply) => [
  ["**/api/assistant", (route) => (route.request().method() === "GET" ? json(ASSISTANT_STATE)(route) : reply ? json(reply)(route) : route.fulfill(REFUSED))],
  ["**/api/assistant/requests", readOnly(MY_REQUESTS)],
  ["**/api/assistant/flag", refuse],
  ["**/api/assistant/feedback", refuse],
];

// The NPS card due (or not) whatever the user database holds; the four answers
// card not due. Due also needs a week that is not losing (lib/analytics/nps.js
// losingWeek), so each bot's 7-day result is answered as a gain while it is measured.
const isPerformance = (url) => /^\/api\/bots\/[^/]+\/performance$/.test(url.pathname);
const surveyRoutes = (due) => [
  ["**/api/survey/nps", readOnly(due ? NPS_DUE : { ...NPS_DUE, due: false })],
  ["**/api/survey/answers", readOnly(ANSWERS_NOT_DUE)],
  ...(due ? [[isPerformance, readOnly({ range: "7d", net_pnl_known: true, net_pnl: 1 })]] : []),
];

// The demo's USDC bot (cmd/monitor-demo -underlying SOL, PHONE_SOL_API): the
// monitor is wired to BTC and ETH only, so the browser is told the one bot is
// sol and its reads go to the SOL demo directly, as the monitor's read-only
// proxy would send them (/api/bots/<bot>/<path> → <bot>/api/<path>).
const isUsdcBot = (url) => url.pathname.startsWith(`/api/bots/${USDC_BOT}/`);
const usdcRoutes = () => [
  ["**/api/bots", readOnly({ bots: [{ name: USDC_BOT }], pollMs: 1000 })],
  [
    isUsdcBot,
    async (route) => {
      if (route.request().method() !== "GET") return route.fulfill(REFUSED);
      const url = new URL(route.request().url());
      const rest = url.pathname.slice(`/api/bots/${USDC_BOT}`.length);
      return route.fulfill({ response: await route.fetch({ url: `${process.env.PHONE_SOL_API}/api${rest}${url.search}` }) });
    },
  ],
];

// The breakout hedge of the demo's BTC bot (#1072, e2e/chartFixture.js): its
// GET answered fresh on every read (the chart hides lines read over an hour
// ago), its switch refused. The chart's year of candles (/api/chart) is the
// demo's own answer: the demo serves none, so the status's 60 days are drawn.
const chartRoutes = () => [["**/api/bots/btc/hedge", (route) => readOnly(breakoutHedge())(route)]];

// The chart's Signals pill is offered only when a signal falls on a drawn candle.
const chartShown = (page) => page.locator(CHART_SELECTOR).getByRole("button", { name: "Signals", exact: true });

const readChart = (page, labels = []) => page.evaluate(measureChart, { selector: CHART_SELECTOR, labels, fontPx: CHART_FONT_PX });

/** The longest a touch gesture is held: past the library's long-press delay (240 ms). */
export const LONG_PRESS_MS = 800;

/**
 * Whether a thumb reaches the chart's corner readout (#1072), at 360 px in a
 * touch browser of its own (signed in with the run's session; its /api writes
 * refused and added to `guard`): the readout's text before, then after a tap,
 * during a drag and during a long press on the candles, each on a fresh load.
 * Drag and long press need touch moves, which only Chromium's driver sends.
 */
export async function readoutByTouch(page, guard = null) {
  const vp = STATE_WIDTHS[0];
  const out = { width: vp.width };
  const browser = page.context().browser();
  if (!browser) return summariseReadout({ ...out, error: "no browser to open a touch context in" });
  let touch = null;
  try {
    touch = await browser.newContext({
      baseURL: new URL(page.url()).origin,
      colorScheme: "dark",
      hasTouch: true,
      viewport: { width: vp.width, height: vp.height },
      storageState: await page.context().storageState(),
    });
    const p = await touch.newPage();
    const own = await guardApiWrites(p);
    own.on = true;
    try {
      await withRoutes(p, chartRoutes(), async () => {
        const open = async () => {
          await p.goto(CONTENT_STATES.find((s) => s.name === "overview-price-chart").path);
          await waitShown(chartShown(p), "touch: the price chart is not on screen");
          // Below the fold on a phone: scrolled into view, so the touches land on the candles.
          await p.locator(CHART_SELECTOR).locator('[data-testid="price-chart-frame"]').scrollIntoViewIfNeeded({ timeout: ACTION_TIMEOUT });
          await p.waitForTimeout(1500); // the chart draws its canvas after the pill shows
          const m = await readChart(p);
          if (!m?.pane) throw new Error("touch: the chart drew no canvas");
          const y = m.pane.top + m.pane.height * 0.5;
          if (y < 0 || y > vp.height) throw new Error("touch: the chart's candles are not in the viewport");
          return { readout: m.readout, x: m.pane.left + m.pane.width * 0.3, y: m.pane.top + m.pane.height * 0.5 };
        };
        const readout = async () => (await readChart(p))?.readout ?? "";
        let at = await open();
        out.before = at.readout;
        await p.touchscreen.tap(at.x, at.y);
        await p.waitForTimeout(400);
        out.tap = await readout();
        if (browser.browserType().name() !== "chromium") {
          out.not_measured = "drag and long press: only Chromium's driver sends touch moves";
          return;
        }
        const cdp = await touch.newCDPSession(p);
        const send = (type, x, y) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x, y }] });
        at = await open();
        await send("touchStart", at.x, at.y);
        for (let i = 1; i <= 8; i++) {
          await send("touchMove", at.x + i * 10, at.y);
          await p.waitForTimeout(30);
        }
        out.drag = await readout(); // finger still down
        await send("touchEnd");
        at = await open();
        await send("touchStart", at.x, at.y);
        await p.waitForTimeout(LONG_PRESS_MS);
        out.long_press = await readout();
        await send("touchEnd");
      });
    } finally {
      own.on = false;
      guard?.unanswered.push(...own.unanswered);
    }
    return summariseReadout(out);
  } catch (err) {
    return summariseReadout({ ...out, error: err?.message ?? err });
  } finally {
    await touch?.close();
  }
}

/**
 * The price chart's own figures (#1072), after its four findings: per width
 * summariseChart (width, overflow, drawn text size, controls, signal labels),
 * and at 360 px whether touch reaches the readout. A failure is recorded, the
 * widths already measured are kept.
 */
async function measureChartState(page, { guard = null } = {}) {
  const widths = {};
  try {
    for (const vp of STATE_WIDTHS) {
      await page.setViewportSize({ width: vp.width, height: vp.height });
      await page.waitForTimeout(500);
      widths[vp.name] = summariseChart(await readChart(page, CHART_SIGNALS.map((s) => s.label)), CHART_SIGNALS);
    }
  } catch (err) {
    return { chart: { widths, error: String(err?.message ?? err).split("\n")[0] } };
  }
  return { chart: { widths, readout: await readoutByTouch(page, guard) } };
}

// A USDC amount on screen (a page may also hold hidden text, a chart's title, naming USDC).
const usdcShown = (page) => page.getByText(/USDC/).filter({ visible: true }).first();

const askButton = (page) => page.getByRole("button", { name: /^Ask\b/ }).first();
const panel = (page) => page.getByLabel("Assistant", { exact: true }).first();

// Opens the panel and asks the state's question, as a person types it.
const askQuestion = (name) => async (page) => {
  await askButton(page).click(bounded);
  const box = panel(page).getByLabel("Your question");
  await box.fill(ASSISTANT_REPLIES[name].question, bounded);
  await box.press("Enter", bounded);
};

/**
 * How each content state (phoneStates.js CONTENT_STATES) is reached: the
 * routes it needs, what is clicked after the page loads, the element that
 * shows its content is on screen, and what it measures beyond the four
 * findings (`measure(page, { guard })` → fields added to the measured state).
 */
export const STATE_SETUP = {
  "assistant-answer": {
    routes: [...assistantRoutes(ASSISTANT_REPLIES["assistant-answer"].reply), ...surveyRoutes(false)],
    open: askQuestion("assistant-answer"),
    shown: (page) => page.getByTestId("assistant-answer").getByRole("list", { name: "Sources" }),
  },
  "assistant-draft": {
    routes: [...assistantRoutes(ASSISTANT_REPLIES["assistant-draft"].reply), ...surveyRoutes(false)],
    open: askQuestion("assistant-draft"),
    shown: (page) => page.getByTestId("request-draft"),
  },
  "assistant-my-requests": {
    routes: [...assistantRoutes(null), ...surveyRoutes(false)],
    open: async (page) => {
      await askButton(page).click(bounded);
      await panel(page).getByRole("tab", { name: "My requests" }).click(bounded);
    },
    shown: (page) => page.getByRole("list", { name: "My requests" }),
  },
  "assistant-request-check": {
    routes: [...assistantRoutes(ASSISTANT_REPLIES["assistant-request-check"].reply), ...surveyRoutes(false)],
    open: askQuestion("assistant-request-check"),
    shown: (page) => page.getByRole("list", { name: "Request check" }),
  },
  "assistant-survey": {
    routes: [...assistantRoutes(null), ...surveyRoutes(true)],
    open: (page) => askButton(page).click(bounded),
    shown: (page) => page.getByLabel("Optional question from the team"),
  },
  "how-it-works-bot": {
    shown: (page) => page.locator('article[aria-label="How it works"] svg[role=img]').first(),
  },
  "overview-price-chart": { routes: chartRoutes(), shown: chartShown, measure: measureChartState },
  "usdc-income": { routes: usdcRoutes(), shown: usdcShown },
  "usdc-overview": { routes: usdcRoutes(), shown: usdcShown },
  // Positions names the coin in its titles, not the unit. Its page title comes
  // from the bot name alone (also shown on an error or an empty book), so wait
  // for a SOL strangle card's heading, which only the bot's payoff data draws.
  "usdc-positions": {
    routes: usdcRoutes(),
    shown: (page) => page.locator('main section[data-testid^="payoff-card-"]').getByRole("heading", { level: 2, name: /^SOL · / }).first(),
  },
  "usdc-worst-case": { routes: usdcRoutes(), shown: usdcShown },
};

/** Waits for `locator` to be visible, at most ACTION_TIMEOUT; the error starts with `what`. */
export async function waitShown(locator, what) {
  try {
    await locator.waitFor({ state: "visible", timeout: ACTION_TIMEOUT });
  } catch (err) {
    throw new Error(`${what} (${String(err?.message ?? err).split("\n")[0]})`);
  }
}

/** One screen as it is now: what measurePage, measureResize and measureFields read. */
export async function measurePhoneScreen(page) {
  return { page: await page.evaluate(measurePage), resize: await page.evaluate(measureResize), fields: await page.evaluate(measureFields) };
}

/** The screen at each of STATE_WIDTHS → { width name: summarisePhoneState }; screenshots under `shots` when given. */
export async function measureAtStateWidths(page, name, shots = null) {
  const widths = {};
  for (const vp of STATE_WIDTHS) {
    await page.setViewportSize({ width: vp.width, height: vp.height });
    await page.waitForTimeout(500);
    widths[vp.name] = summarisePhoneState(await measurePhoneScreen(page));
    if (shots) await page.screenshot({ path: path.join(shots, `${name}-${vp.name}.png`), fullPage: true });
  }
  return widths;
}

/**
 * Every content state, each measured or listed as not rendered with its
 * reason (a timeout, a missing element): { name: measuredState | notRenderedState }.
 * `prefix` names the screenshots (state-, webkit-state-); `guard` (guardApiWrites)
 * also records the writes of a state's own browser context.
 */
export async function measureContentStates(page, { shots = null, prefix = "state-", guard = null } = {}) {
  const states = {};
  for (const s of CONTENT_STATES) {
    const setup = STATE_SETUP[s.name];
    const at = s.path;
    try {
      states[s.name] = await withRoutes(page, setup.routes ?? [], async () => {
        await page.setViewportSize({ width: STATE_WIDTHS[0].width, height: STATE_WIDTHS[0].height });
        await page.goto(at);
        await page.locator("main").first().waitFor({ state: "visible", timeout: 30_000 });
        await page.waitForTimeout(2000); // the first poll of the bot arrives, the page hydrates
        if (setup.open) await setup.open(page);
        await waitShown(setup.shown(page), `${s.name}: its content is not on screen`);
        const widths = await measureAtStateWidths(page, `${prefix}${s.name}`, shots);
        return measuredState(s.what, at, widths, setup.measure ? await setup.measure(page, { guard }) : {});
      });
    } catch (err) {
      states[s.name] = notRenderedState(s.what, at, err);
    }
  }
  return states;
}
