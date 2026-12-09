// The phone check's content states and WebKit pass (#1018): the summariser and
// report (e2e/phoneStates.js), the form-field measure (e2e/measure.js
// measureFields) on a faked layout, the assistant fixture answered in the
// browser, and that the run keeps the monitor on BTC and ETH, refuses every
// write and runs WebKit only when asked. The browser run is `npm run test:phone`.
import fs from "node:fs";
import path from "node:path";
import { fixtureLeaks } from "@/e2e/analyticsFixture";
import { ANSWERED, ASSISTANT_FIXTURES, ASSISTANT_REPLIES, DRAFT, MY_REQUESTS, NEEDS_INFO, NPS_DUE } from "@/e2e/assistantFixture";
import { ACTION_TIMEOUT, measureContentStates } from "@/e2e/contentStates";
import { measureFields } from "@/e2e/measure";
import { CONTENT_STATES, FIELD_MIN_PX, STATE_FINDINGS, STATE_WIDTHS, USDC_BOT, measuredState, notRenderedState, phoneStatesReport, rankPhoneStates, summarisePhoneState } from "@/e2e/phoneStates";
import { takesFeedback } from "@/components/HelpfulButtons";
import { KIND_LABELS, STATUSES } from "@/lib/assistantRequests";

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
      expect.arrayContaining(["assistant-answer", "assistant-draft", "assistant-my-requests", "assistant-request-check", "assistant-survey", "how-it-works-bot", "usdc-income", "usdc-overview", "usdc-positions", "usdc-worst-case"]),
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
