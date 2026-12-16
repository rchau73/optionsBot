// The phone check's content states and WebKit pass (#1018): the summariser and
// report (e2e/phoneStates.js), the form-field measure (e2e/measure.js
// measureFields) on a faked layout, the assistant fixture answered in the
// browser, and that the run keeps the monitor on BTC and ETH, refuses every
// write and runs WebKit only when asked. The browser run is `npm run test:phone`.
import fs from "node:fs";
import path from "node:path";
import { fixtureLeaks } from "@/e2e/analyticsFixture";
import { ANSWERED, ASSISTANT_FIXTURES, ASSISTANT_REPLIES, DRAFT, MY_REQUESTS, NEEDS_INFO, NPS_DUE } from "@/e2e/assistantFixture";
import { CHART_SIGNALS, FIXTURE_SPOT, breakoutHedge, dayBefore } from "@/e2e/chartFixture";
import { ACTION_TIMEOUT, LONG_PRESS_MS, STATE_SETUP, measureContentStates, readoutByTouch } from "@/e2e/contentStates";
import { measureChart, measureFields } from "@/e2e/measure";
import {
  CHART_SELECTOR, CONTENT_STATES, FIELD_MIN_PX, STATE_FINDINGS, STATE_WIDTHS, USDC_BOT, chartDrawnText, measuredState, notRenderedState, phoneStatesReport, rangeDaysOf,
  rankPhoneStates, readoutAnswer, signalLabelOverlaps, summariseChart, summarisePhoneState, summariseReadout,
} from "@/e2e/phoneStates";
import { takesFeedback } from "@/components/HelpfulButtons";
import { MIN_TEXT_PX } from "@/lib/a11y";
import { KIND_LABELS, STATUSES } from "@/lib/assistantRequests";
import { breakoutView } from "@/lib/breakout";
import { CHART_FONT_PX, CHART_RANGES, DEFAULT_RANGE, RIGHT_OFFSET_BARS, SIGNAL_SIZE, chartModel, signalMarker } from "@/lib/priceChart";

const ROOT = path.join(__dirname, "..");
const read = (f) => fs.readFileSync(path.join(ROOT, f), "utf8");

// One screen's raw measurement, as measurePage / measureResize / measureFields return it.
const raw = ({ overflow = 0, causes = [], controls = [], fields = [], clipped = [] } = {}) => ({
  page: { overflow: { scrollWidth: 360 + overflow, clientWidth: 360, causes }, controls, texts: [], titleOnly: [], headerHeight: 0 },
  resize: { overflowPx: overflow, clipped, offscreen: [] },
  fields,
});
const clean = () => summarisePhoneState(raw());
const both = (w) => Object.fromEntries(STATE_WIDTHS.map((vp) => [vp.name, w]));

describe("Scenario: content states are measured", () => {
  test("the states cover the issue's screens, in alphabetical order, each with its setup in the spec module", () => {
    const names = CONTENT_STATES.map((s) => s.name);
    expect(names).toEqual([...names].sort());
    expect(names).toEqual(
      expect.arrayContaining(["assistant-answer", "assistant-draft", "assistant-my-requests", "assistant-request-check", "assistant-survey", "how-it-works-bot", "overview-price-chart", "usdc-income", "usdc-overview", "usdc-positions", "usdc-worst-case"]),
    );
    const setup = read("e2e/contentStates.js");
    for (const name of names) expect([name, setup.includes(`"${name}": {`)]).toEqual([name, true]);
    // How it works is measured with a bot chosen, not on its "choose a bot" picker.
    expect(CONTENT_STATES.find((s) => s.name === "how-it-works-bot").path).toMatch(/[?&]bot=/);
    for (const s of CONTENT_STATES.filter((x) => x.name.startsWith("usdc-"))) expect(s.path).toContain(`bot=${USDC_BOT}`);
  });

  test("usdc-positions waits for a SOL strangle card, not the page title an error or an empty book also shows", () => {
    const setup = read("e2e/contentStates.js");
    const block = setup.slice(setup.indexOf('"usdc-positions": {'), setup.indexOf('"usdc-worst-case": {'));
    expect(block).toContain(`shown: (page) => page.locator('main section[data-testid^="payoff-card-"]').getByRole("heading", { level: 2, name: /^SOL · / }).first(),`);
    expect(block).not.toMatch(/level: 1/);
    // The card and its h2 heading on the Positions page are what the selector reads.
    expect(read("components/PayoffCard.jsx")).toContain("data-testid={`payoff-card-${sp.strangle_id}`}");
    expect(read("components/PositionsPage.jsx")).toContain('headingLevel="h2"');
  });

  test("a state whose control never appears is listed as not rendered with its reason, and the run goes on (every action is bounded)", async () => {
    // A fake page in which <main> shows and nothing else ever does. Like
    // Playwright, an action without a timeout waits forever; here it rejects at
    // once naming that, so an unbounded action shows in the reason instead of hanging Jest.
    const calls = [];
    const act = (what) => (...args) => {
      const opts = args.find((a) => a && typeof a === "object") ?? {};
      calls.push({ what, timeout: opts.timeout });
      if (what === "waitFor" && opts._main) return Promise.resolve();
      if (!opts.timeout) return Promise.reject(new Error(`${what}: no timeout given, it would wait forever`));
      return Promise.reject(new Error(`locator.${what}: Timeout ${opts.timeout}ms exceeded.\nCall log: …`));
    };
    const locator = (main = false) => {
      const l = {};
      for (const m of ["first", "filter", "getByRole", "getByLabel", "getByText", "getByTestId", "locator"]) l[m] = () => locator(false);
      for (const m of ["click", "fill", "press"]) l[m] = act(m);
      l.waitFor = (opts) => act("waitFor")({ ...opts, _main: main });
      return l;
    };
    const page = {
      route: async () => {},
      unroute: async () => {},
      setViewportSize: async () => {},
      goto: async () => {},
      waitForTimeout: async () => {},
      locator: (sel) => ({ ...locator(false), first: () => locator(sel === "main") }),
      getByRole: () => locator(),
      getByLabel: () => locator(),
      getByText: () => locator(),
      getByTestId: () => locator(),
    };
    const states = await measureContentStates(page);
    expect(Object.keys(states)).toEqual(CONTENT_STATES.map((s) => s.name));
    for (const [name, s] of Object.entries(states)) {
      expect([name, s.status]).toEqual([name, "not_rendered"]);
      expect([name, s.reason]).toEqual([name, expect.stringMatching(new RegExp(`Timeout ${ACTION_TIMEOUT}ms exceeded`))]);
      expect(s.reason).not.toMatch(/wait forever|Call log/);
    }
    // The assistant states stopped at their first click; the others waited for their content.
    expect(states["assistant-answer"].reason).toMatch(/^locator\.click: Timeout/);
    expect(states["usdc-positions"].reason).toMatch(/^usdc-positions: its content is not on screen \(locator\.waitFor: Timeout/);
    // A price chart whose Signals pill never shows is not rendered, with its reason, not a failure (#1072).
    expect(states["overview-price-chart"].reason).toMatch(/^overview-price-chart: its content is not on screen \(locator\.waitFor: Timeout/);
    expect(states["overview-price-chart"].chart).toBeUndefined();
    expect(calls.every((c) => c.timeout > 0)).toBe(true);
    expect(phoneStatesReport("chromium", states, "").measured).toBe(0);
  });

  test("both passes measure at 360 and 390 px", () => {
    expect(STATE_WIDTHS.map((w) => w.width)).toEqual([360, 390]);
  });

  test("a screen's four findings: overflow, controls under 44 px, fields under 16 px, clipped text", () => {
    const w = summarisePhoneState(
      raw({
        overflow: 40,
        causes: [{ panel: "Panel: Assistant", element: "panel", width: 400 }],
        controls: [
          { panel: "Panel: Assistant", kind: "button", label: "Flag", width: 60, height: 30 },
          { panel: "Panel: Assistant", kind: "button", label: "Send", width: 60, height: 44 },
        ],
        fields: [
          { panel: "Panel: Assistant", kind: "textarea", label: "Your question", fontPx: 14, selector: "textarea#assistant-question" },
          { panel: "Page", kind: "input", label: "Username", fontPx: FIELD_MIN_PX, selector: "input" },
        ],
        clipped: [{ tag: "span", text: "Unread: 3 items", selector: "span" }],
      }),
    );
    expect(w.overflow_px).toBe(40);
    expect(w.overflow_causes).toEqual(["Panel: Assistant › panel"]);
    expect(w.small_controls).toEqual([{ key: 'Panel: Assistant › button "Flag"', width: 60, height: 30, count: 1 }]);
    expect(w.small_fields).toEqual([{ key: 'Panel: Assistant › textarea "Your question"', selector: "textarea#assistant-question", count: 1, font_px: 14 }]);
    expect(w.clipped_text).toEqual([{ key: 'span "Unread: # items"', selector: "span", count: 1 }]);
  });

  test("screen-reader-only text is clipped on purpose: not a finding", () => {
    const w = summarisePhoneState(
      raw({
        clipped: [
          { tag: "label", text: "Your question", selector: "label", srOnly: true },
          { tag: "span", text: "Unread:", selector: "span", srOnly: false },
        ],
      }),
    );
    expect(w.clipped_text.map((c) => c.key)).toEqual(['span "Unread:"']);
  });

  test("a clean screen has no finding, and nothing missing reads as a finding", () => {
    expect(clean()).toEqual({ overflow_px: 0, overflow_causes: [], small_controls: [], small_fields: [], clipped_text: [] });
    expect(summarisePhoneState(null)).toEqual(clean());
  });

  test("a state that did not render is listed with its reason, never counted as measured or passing", () => {
    const states = {
      "assistant-answer": measuredState("an answer", "/", both(clean())),
      "usdc-income": notRenderedState("USDC income", "/income?bot=sol", new Error("usdc-income: its content is not on screen\n\nCall log: …")),
      "usdc-overview": notRenderedState("USDC overview", "/?bot=sol", ""),
    };
    const report = phoneStatesReport("chromium", states, "2026-12-07T00:00:00Z");
    expect(report.report_only).toBe(true);
    expect(report.measured).toBe(1);
    expect(report.not_rendered).toEqual([
      { name: "usdc-income", reason: "usdc-income: its content is not on screen" },
      { name: "usdc-overview", reason: "it did not render (no reason given)" },
    ]);
    expect(report.states["usdc-income"]).toEqual({ what: "USDC income", path: "/income?bot=sol", status: "not_rendered", reason: "usdc-income: its content is not on screen" });
    // Not in any finding list, and not counted clean either: it has no widths at all.
    for (const kind of STATE_FINDINGS) expect(report.screens_with[kind]).toEqual([]);
    expect(report.states["usdc-income"].widths).toBeUndefined();
  });

  test("findings are ranked by the screens they are on, most first; only measured screens count", () => {
    const flag = summarisePhoneState(raw({ controls: [{ panel: "Panel: Assistant", kind: "button", label: "Flag", width: 60, height: 30 }] }));
    const field = summarisePhoneState(raw({ fields: [{ panel: "Panel: Assistant", kind: "textarea", label: "Your question", fontPx: 14 }] }));
    const flagAndField = { ...flag, small_fields: field.small_fields };
    const states = {
      "assistant-answer": measuredState("", "/", both(flagAndField)),
      "assistant-draft": measuredState("", "/", { 360: flag, 390: clean() }),
      "assistant-survey": measuredState("", "/", both(field)),
      "assistant-request-check": measuredState("", "/", both(field)),
      "usdc-income": notRenderedState("", "/income?bot=sol", "timeout"),
    };
    expect(rankPhoneStates(states)).toEqual([
      { kind: "small_field", key: 'Panel: Assistant › textarea "Your question"', screens: ["assistant-answer", "assistant-request-check", "assistant-survey"], screen_count: 3 },
      { kind: "small_control", key: 'Panel: Assistant › button "Flag"', screens: ["assistant-answer", "assistant-draft"], screen_count: 2 },
    ]);
    expect(phoneStatesReport("webkit", states, "").screens_with.small_control).toEqual(["assistant-answer", "assistant-draft"]);
  });
});

describe("the form-field measure (measureFields) on a faked layout", () => {
  afterEach(() => jest.restoreAllMocks());

  test("text fields, selects and textareas with their font size; checkboxes and hidden fields left out", () => {
    document.body.innerHTML = `<main><section><h2>Filters</h2>
      <label for="q">Search</label><input id="q" style="font-size:14px">
      <select aria-label="Bot" style="font-size:16px"><option>btc</option></select>
      <textarea placeholder="Your question" style="font-size:12px"></textarea>
      <input type="checkbox" aria-label="Unread only" style="font-size:12px">
      <input type="hidden" name="token" value="x">
      <input aria-label="Off screen" style="display:none;font-size:10px"></section></main>`;
    jest.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(() => ({ width: 100, height: 30, top: 0, left: 0, right: 100, bottom: 30, x: 0, y: 0 }));
    const fields = measureFields();
    expect(fields.map((f) => [f.panel, f.kind, f.label, f.fontPx])).toEqual([
      ["Filters", "input", "Search", 14],
      ["Filters", "select", "Bot", 16],
      ["Filters", "textarea", "Your question", 12],
    ]);
    // Only those under 16 px are findings.
    expect(summarisePhoneState({ fields }).small_fields.map((f) => f.key)).toEqual(['Filters › input "Search"', 'Filters › textarea "Your question"']);
  });
});

describe("the assistant fixture answered in the browser", () => {
  test("it is in the shapes the panel reads: an answer that takes feedback, a request check, a draft, requests, NPS due", () => {
    expect(takesFeedback(ANSWERED)).toBe(true);
    expect(ANSWERED.citations.length).toBeGreaterThan(1);
    expect(NEEDS_INFO.checklist.filter((c) => !c.ok).map((c) => c.key)).toEqual(["where", "evidence"]);
    expect(NEEDS_INFO.draft).toBeUndefined();
    expect(Object.keys(KIND_LABELS)).toContain(DRAFT.draft.kind);
    for (const e of DRAFT.draft.evidence) expect(DRAFT.citations.map((c) => c.id)).toContain(e.citation);
    for (const r of MY_REQUESTS.requests) expect(STATUSES).toContain(r.status);
    expect(NPS_DUE.due).toBe(true);
    expect(Object.keys(ASSISTANT_REPLIES).sort()).toEqual(["assistant-answer", "assistant-draft", "assistant-request-check"]);
  });

  test("it holds no name, amount, token or personal data", () => {
    expect(fixtureLeaks(ASSISTANT_FIXTURES)).toEqual([]);
  });
});

describe("Scenario: nothing leaves the browser", () => {
  const config = read("e2e/playwright.config.mjs");
  const states = read("e2e/contentStates.js");
  const spec = read("e2e/phone.spec.js");
  const webkit = read("e2e/webkit.spec.js");

  test("the monitor stays wired to BTC and ETH: the USDC bot is answered in the browser only", () => {
    expect(config.match(/BOT_APIS: `([^`]+)`/)[1]).not.toMatch(/sol/);
    expect(config).toMatch(/demo\("sol"\)/);
    expect(config).toMatch(/PHONE_SOL_API \?\?= `http:\/\/127\.0\.0\.1:/);
    expect(states).toMatch(/process\.env\.PHONE_SOL_API/);
  });

  test("every route of the states refuses a write; the bot's reads are GET only", () => {
    expect(states).toMatch(/if \(route\.request\(\)\.method\(\) !== "GET"\) return route\.fulfill\(REFUSED\);/);
    expect(states).toMatch(/const readOnly = \(body\) => \(route\) => \(route\.request\(\)\.method\(\) === "GET" \? json\(body\)\(route\) : route\.fulfill\(REFUSED\)\);/);
  });

  test("both passes guard /api writes and fail on any that no route answered", () => {
    for (const file of [spec, webkit]) {
      expect(file).toMatch(/await guardApiWrites\(page\)/);
      expect(file).toMatch(/\.toEqual\(\[\]\);/);
    }
    // In Chromium the guard is on while the content states are measured.
    const on = spec.indexOf("guard.on = true");
    const measured = spec.indexOf("measureContentStates(page");
    const off = spec.indexOf("guard.on = false");
    expect(on).toBeGreaterThan(-1);
    expect(on < measured && measured < off).toBe(true);
  });
});

describe("Scenario: WebKit pass", () => {
  const config = read("e2e/playwright.config.mjs");

  test("it runs only when asked, apart from the Chromium run, and its report is git-ignored", () => {
    expect(config).toMatch(/\{ name: "chromium", use: \{ browserName: "chromium" \}, testIgnore: "webkit\.spec\.js" \}/);
    expect(config).toMatch(/process\.env\.PHONE_WEBKIT === "1" \? \[\{ name: "webkit", use: \{ browserName: "webkit" \}, testMatch: "webkit\.spec\.js" \}\] : \[\]/);
    expect(JSON.parse(read("package.json")).scripts["test:phone:webkit"]).toBe("PHONE_WEBKIT=1 playwright test --config e2e/playwright.config.mjs --project webkit");
    expect(read(".gitignore").split("\n")).toContain("e2e/webkit-report.json");
  });

  test("it opens each page as the Chromium run does: the same checks of what must be on screen, every action bounded", () => {
    const webkit = read("e2e/webkit.spec.js");
    const targets = read("e2e/pageTargets.js");
    expect(webkit).toMatch(/await openPage\(page, target\)/);
    expect(read("e2e/phone.spec.js")).toMatch(/await openPage\(page, target\)/);
    // Analytics' cards and the TARGET_SETUP elements are waited for in openPage; one copy of their routes.
    expect(targets).toMatch(/missingCards\(target\.name/);
    expect(targets).toMatch(/const shown = TARGET_SETUP\[target\.name\]\?\.shown;/);
    expect(webkit).not.toMatch(/ANALYTICS_ROUTES|NOTIFICATIONS_VIEW|PAGE_ROUTES/);
    expect(targets).toMatch(/\.click\(\{ timeout: ACTION_TIMEOUT \}\)/);
    expect(webkit).not.toMatch(/\.click\(\)/);
  });

  test("its findings are written apart from Chromium's, and no finding fails it", () => {
    const webkit = read("e2e/webkit.spec.js");
    expect(webkit).toMatch(/phoneStatesReport\("webkit"/);
    expect(webkit).toMatch(/REPORT = path\.join\(FRONTEND, "e2e", "webkit-report\.json"\)/);
    expect(read("e2e/phone.spec.js")).toMatch(/phoneStatesReport\("chromium"/);
    // Its one expect is the write guard: never a finding, never the baseline.
    expect(webkit.match(/expect\(guard\.unanswered/g)).toHaveLength(1);
    expect(webkit).not.toMatch(/compareToBaseline\(|readFileSync/);
  });
});

// --- The Overview's price chart (#1072) ---------------------------------------------

const CHART_NOW = Date.parse("2026-12-12T15:00:00Z");
// The demo's daily candles: the last 60 days and today.
const demoCandles = (now, n = 61) =>
  Array.from({ length: n }, (_, i) => ({ date: dayBefore(now, n - 1 - i).slice(0, 10), open: 99_000, high: 101_000, low: 98_000, close: 100_000 }));

// measureChart's reading of a 336 px chart at 360 px: the default range pressed, every control 44 px.
const chartReading = (over = {}) => ({
  viewport: 360,
  candles: 61,
  figure: { left: 12, right: 348, top: 200, width: 336, height: 500 },
  frame: { left: 12, right: 348, top: 260, width: 336, height: 352, overflow_px: 0 },
  pane: { left: 13, right: 293, top: 261, width: 280, height: 330 },
  dpr: 1,
  controls: [
    { group: "BTC chart range", label: "1M", pressed: false, width: 44, height: 44 },
    { group: "BTC chart range", label: "3M", pressed: true, width: 44, height: 44 },
    { group: "", label: "Reset view", pressed: false, width: 98, height: 44 },
    { group: "BTC chart layers", label: "Signals", pressed: true, width: 90, height: 44 },
    { group: "BTC chart layers", label: "Chart by TradingView", pressed: false, width: 130, height: 44 },
  ],
  readout: "BTC · 1D · 2026-12-12 · now $100,000 O $99,000 H $101,000 L $98,000 C $100,000",
  label_widths: CHART_SIGNALS.map(() => 80),
  ...over,
});

describe("Scenario: the chart is a measured state", () => {
  test("the price chart is a content state on the phone overview of the BTC bot, with its setup", () => {
    const state = CONTENT_STATES.find((s) => s.name === "overview-price-chart");
    expect(state.path).toBe("/?bot=btc");
    expect(STATE_SETUP["overview-price-chart"]).toEqual({ routes: expect.any(Array), shown: expect.any(Function), measure: expect.any(Function) });
    expect(CHART_SELECTOR).toBe('[data-testid="phone-overview"] figure[data-testid="price-chart-BTC"]');
  });

  test("the breakout hedge is answered in the browser on reads only, and the chart draws every fixture signal with the label the run measures", async () => {
    const [[url, handler]] = STATE_SETUP["overview-price-chart"].routes;
    expect(url).toBe("**/api/bots/btc/hedge");
    const fulfilled = [];
    const route = (method) => ({ request: () => ({ method: () => method }), fulfill: (r) => fulfilled.push(r) });
    await handler(route("GET"));
    await handler(route("POST"));
    expect(fulfilled[0].json.hedge).toMatchObject({ enabled: true, method: "breakout" });
    expect(fulfilled[1].status).toBe(403);

    const { hedge } = breakoutHedge(CHART_NOW);
    const view = breakoutView(hedge, FIXTURE_SPOT, { now: CHART_NOW });
    expect(view.unknown).toBeUndefined();
    expect(view.signals.map(signalMarker).map((m) => [m.text, m.position])).toEqual(CHART_SIGNALS.map((s) => [s.label, s.position]));
    // On the demo's 60 days and today, every signal is on a candle, so the Signals pill is offered (the state's `shown`).
    const status = { sma: { candles: demoCandles(CHART_NOW) }, market: { spot: FIXTURE_SPOT } };
    const model = chartModel({ status, hedge, view });
    expect(model.markers.map((m) => m.text)).toEqual(CHART_SIGNALS.map((s) => s.label));
    expect(model.available).toContain("signals");
    expect(model.markers.filter((m) => m.shape !== "circle").every((m) => m.size === SIGNAL_SIZE)).toBe(true);
  });

  test("its width, overflow, drawn label size and control heights are in the report", () => {
    const w = summariseChart(chartReading(), CHART_SIGNALS);
    expect(w).toMatchObject({ found: true, viewport_px: 360, chart_width_px: 336, pane_width_px: 280, fits: true, overflow_px: 0, controls_under_44: 0 });
    expect(w.drawn_text).toMatchObject({ axis_css_px: CHART_FONT_PX, signal_label_css_px: CHART_FONT_PX, device_px: CHART_FONT_PX, min_text_px: MIN_TEXT_PX, under_min: true });
    expect(w.controls.map((c) => [c.label, c.height, c.under_44])).toEqual([
      ["1M", 44, false],
      ["3M", 44, false],
      ["Reset view", 44, false],
      ["Signals", 44, false],
      ["Chart by TradingView", 44, false],
    ]);
  });

  test("a chart wider than the viewport, or a frame scrolling inside, overflows; a control under 44 px is counted", () => {
    expect(summariseChart(chartReading({ figure: { left: 12, right: 380, width: 368 } }))).toMatchObject({ fits: false, overflow_px: 20 });
    expect(summariseChart(chartReading({ frame: { overflow_px: 6 } }))).toMatchObject({ fits: false, overflow_px: 6 });
    const small = chartReading({ controls: [{ group: "BTC chart layers", label: "SMA9", pressed: true, width: 60, height: 30 }] });
    expect(summariseChart(small)).toMatchObject({ controls_under_44: 1, controls: [{ label: "SMA9", height: 30, under_44: true }] });
    expect(summariseChart(null)).toEqual({ found: false });
  });

  test("the drawn size is the chart's own constant × the device scale", () => {
    expect(chartDrawnText(2)).toMatchObject({ axis_css_px: 11, device_scale: 2, device_px: 22, under_min: true });
    expect(chartDrawnText(0).device_scale).toBe(1);
    expect(read("components/PriceChart.jsx")).toMatch(/fontSize: CHART_FONT_PX,/);
    expect(read("components/PriceChart.jsx")).toMatch(/rightOffset: RIGHT_OFFSET_BARS,/);
    expect(read("components/PriceChart.jsx")).not.toMatch(/fontSize: \d/);
  });

  test("the signal labels on the same side and nearer than their widths overlap; the report keeps no price", () => {
    const w = summariseChart(chartReading(), CHART_SIGNALS);
    // 61 candles fit the 280 px pane with RIGHT_OFFSET_BARS empty bars: 280 / 66 px a day.
    expect(w.signal_labels).toMatchObject({ bar_spacing_px: 4.2, shown: 5, off_range: 0, overlap: true });
    expect(w.signal_labels.overlapping_pairs).toEqual([
      { a: "Long (48 days ago)", b: "Stop · Long (39 days ago)", gap_px: -42 },
      { a: "Short (41 days ago)", b: "Stop (24 days ago)", gap_px: -8 },
    ]);
    expect(JSON.stringify(w)).not.toMatch(/\$|\d\.\dk|\d{2,3}k/);
  });

  test("labels apart, on opposite sides, or off the range shown do not overlap", () => {
    const at = (key, index, position, width = 40) => ({ key, index, position, width });
    const apart = signalLabelOverlaps([at("a", 0, "belowBar"), at("b", 19, "belowBar"), at("c", 1, "aboveBar")], { paneWidth: 250, candles: 20, rangeDays: 90 });
    expect(apart).toMatchObject({ bar_spacing_px: 10, shown: 3, overlap: false, overlapping_pairs: [] });
    // 1M of 200 candles: the last 31 and the empty bars share the pane; an older signal is off the range.
    const zoomed = signalLabelOverlaps([at("old", 100, "belowBar"), at("new", 199, "belowBar")], { paneWidth: 360, candles: 200, rangeDays: 30 });
    expect(zoomed).toMatchObject({ bar_spacing_px: 10, shown: 1, off_range: 1, overlap: false });
    expect(signalLabelOverlaps([], {})).toMatchObject({ shown: 0, overlap: false, bar_spacing_px: 0 });
  });

  test("the range is the pressed range button, else the chart's default", () => {
    const pressed = (label) => [{ label, pressed: true }];
    expect(rangeDaysOf(pressed("1M"))).toBe(30);
    expect(rangeDaysOf(pressed("All"))).toBe(0);
    expect(rangeDaysOf([{ label: "SMA9", pressed: true }])).toBe(CHART_RANGES.find((r) => r.key === DEFAULT_RANGE).days);
    expect(RIGHT_OFFSET_BARS).toBe(5);
  });

  test("a measured state keeps what it measured beyond the four findings", () => {
    expect(measuredState("chart", "/?bot=btc", both(clean()), { chart: { widths: {} } })).toEqual({ what: "chart", path: "/?bot=btc", status: "measured", widths: both(clean()), chart: { widths: {} } });
  });
});

describe("the chart measure (measureChart) on a faked layout", () => {
  afterEach(() => jest.restoreAllMocks());

  test("the figure, its pane (the widest canvas), its controls, the readout and each label's drawn width", () => {
    document.body.innerHTML = `<div data-testid="phone-overview"><figure data-testid="price-chart-BTC" data-candles="61" data-w="336">
      <div role="group" aria-label="BTC chart range"><button aria-pressed="true" data-w="44">3M</button></div>
      <div data-testid="price-chart-frame" data-w="336"><div role="img" data-w="336"><canvas data-w="280"></canvas><canvas data-w="56"></canvas></div>
        <div aria-hidden="true" data-w="200">BTC · 1D · 2026-12-12 O $1 H $2 L $3 C $4</div></div>
      <a href="https://www.tradingview.com/" data-w="130">Chart by TradingView</a></figure></div>`;
    jest.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function rect() {
      const w = Number(this.dataset?.w ?? 100);
      return { width: w, height: 44, top: 0, left: 0, right: w, bottom: 44, x: 0, y: 0 };
    });
    jest.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(() => ({ font: "", measureText: (t) => ({ width: t.length * 6 }) }));
    const m = measureChart({ selector: CHART_SELECTOR, labels: ["Long", "Stop"], fontPx: CHART_FONT_PX });
    expect(m).toMatchObject({ candles: 61, pane: { width: 280 }, readout: "BTC · 1D · 2026-12-12 O $1 H $2 L $3 C $4", label_widths: [24, 24] });
    expect(m.controls).toEqual([
      { group: "BTC chart range", label: "3M", pressed: true, width: 44, height: 44 },
      { group: "", label: "Chart by TradingView", pressed: false, width: 130, height: 44 },
    ]);
    expect(measureChart({ selector: "figure.none" })).toBeNull();
  });
});

describe("Scenario: the touch readout is answered", () => {
  const before = chartReading().readout;
  const other = "BTC · 1D · 2026-10-30 O $99,500 H $100,900 L $98,800 C $100,100";

  test("a gesture shows a candle's figures only when the readout moved to another day with its open, high, low and close", () => {
    expect(readoutAnswer(before, before)).toBe("no");
    expect(readoutAnswer(before, other)).toBe("yes");
    expect(readoutAnswer(before, "BTC · 1D · 2026-10-30")).toBe("no");
    expect(readoutAnswer(before, undefined)).toBe("not measured");
  });

  test("the report says yes or no for a tap or a drag, with the long press apart, and keeps no price", () => {
    const r = summariseReadout({ width: 360, before, tap: before, drag: before, long_press: other });
    expect(r).toEqual({ width: 360, shows_by: { tap: "no", drag: "no", long_press: "yes" }, ohlc_by_touch: "no" });
    expect(JSON.stringify(r)).not.toMatch(/\$/);
    expect(summariseReadout({ width: 360, before, tap: other, drag: before, long_press: before }).ohlc_by_touch).toBe("yes");
    // WebKit: only the tap, the rest named.
    const webkit = summariseReadout({ width: 360, before, tap: before, not_measured: "drag and long press: only Chromium's driver sends touch moves" });
    expect(webkit).toMatchObject({ shows_by: { tap: "no", drag: "not measured", long_press: "not measured" }, ohlc_by_touch: "no", not_measured: expect.stringMatching(/^drag and long press/) });
    expect(summariseReadout({ width: 360, error: "touch: the chart drew no canvas\nCall log" })).toEqual({ width: 360, ohlc_by_touch: "not measured", reason: "touch: the chart drew no canvas" });
  });

  test("without a browser to open a touch context in, or when it fails, the readout is not measured with the reason", async () => {
    const page = (browser) => ({ context: () => ({ browser: () => browser, storageState: async () => ({}) }), url: () => "http://127.0.0.1:3290/?bot=btc" });
    expect(await readoutByTouch(page(null))).toEqual({ width: 360, ohlc_by_touch: "not measured", reason: "no browser to open a touch context in" });
    const failing = { newContext: async () => Promise.reject(new Error("touch emulation refused")) };
    expect(await readoutByTouch(page(failing))).toEqual({ width: 360, ohlc_by_touch: "not measured", reason: "touch emulation refused" });
    expect(LONG_PRESS_MS).toBeGreaterThan(240); // the library's long-press delay
  });

  test("the touch browser's writes are refused and fail the run as the main page's do", () => {
    const states = read("e2e/contentStates.js");
    expect(states).toMatch(/const own = await guardApiWrites\(p\);\s+own\.on = true;/);
    expect(states).toMatch(/guard\?\.unanswered\.push\(\.\.\.own\.unanswered\)/);
    expect(states).toMatch(/hasTouch: true/);
    expect(read("e2e/phone.spec.js")).toMatch(/measureContentStates\(page, \{ shots: SHOTS, guard \}\)/);
    expect(read("e2e/webkit.spec.js")).toMatch(/measureContentStates\(page, \{ shots: SHOTS, prefix: "webkit-state-", guard \}\)/);
  });
});

describe("Scenario: a new state without its row fails", () => {
  test("every STATE_SETUP entry has its CONTENT_STATES row and every row its entry, naming the one missing", () => {
    const rows = CONTENT_STATES.map((s) => s.name);
    const setups = Object.keys(STATE_SETUP);
    expect(setups.filter((n) => !rows.includes(n)).map((n) => `${n}: STATE_SETUP entry without a CONTENT_STATES row`)).toEqual([]);
    expect(rows.filter((n) => !setups.includes(n)).map((n) => `${n}: CONTENT_STATES row without a STATE_SETUP entry`)).toEqual([]);
  });
});
