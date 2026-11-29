// The viewport check (#309, #425): the pages it measures (every menu page and
// the assistant), the in-browser measurement (e2e/measure.js) on a page with a
// faked layout, the comparison with the per-page baseline (e2e/phone.js), and
// that the check reads demo data only and commits nothing. The browser run itself is `npm run test:phone` (Playwright).
import fs from "node:fs";
import path from "node:path";
import { render } from "@testing-library/react";
import Panel from "@/components/Panel";
import PendingOrders from "@/components/PendingOrders";
import { DeliveryView } from "@/components/DeliveryAnalytics";
import { AnalyticsView } from "@/components/UsageAnalytics";
import { ANALYTICS_ROUTES, DELIVERY_ANSWER, USAGE_ANSWER, fixtureLeaks } from "@/e2e/analyticsFixture";
import { measureDialog, measurePage } from "@/e2e/measure";
import { A11Y_WIDTH, ANALYTICS_CARDS, a11yOfPage, a11yReport, baselineNotes, baselineOf, baselineSlack, compareToBaseline, missingCards, normaliseLabel, pagePathname, recordRefusal, summariseDialog, summariseWidth, viewportPages, WIDTHS } from "@/e2e/phone";
import { menuItems } from "@/lib/menu";
import { bot } from "@/test/fixtures";

const ROOT = path.join(__dirname, "..");
const read = (f) => fs.readFileSync(path.join(ROOT, f), "utf8");

// jsdom has no layout: fake one where the Working orders table is 540 px
// wide in a 360 px page, buttons are 50 × 20 px and everything else 100 × 30.
const shown = (el) => {
  for (let e = el; e; e = e.parentElement) if (e.style?.display === "none") return false;
  return true;
};
function fakeLayout() {
  const wideTable = () => [...document.querySelectorAll("section")].find((s) => s.textContent.includes("Working orders"))?.querySelector("table");
  const de = document.documentElement;
  Object.defineProperty(de, "clientWidth", { configurable: true, get: () => 360 });
  Object.defineProperty(de, "scrollWidth", { configurable: true, get: () => (wideTable() && shown(wideTable()) ? 360 + 230 : 360) });
  jest.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function rect() {
    const [w, h] = this.tagName === "BUTTON" ? [50, 20] : this.tagName === "TABLE" ? [540, 60] : [100, 30];
    return { width: w, height: h, top: 0, left: 0, right: w, bottom: h, x: 0, y: 0 };
  });
}

function MonitorLike() {
  return (
    <>
      <header>
        <button type="button">Account ▾</button>
      </header>
      <main>
        <Panel title="Open positions">
          <span title="Gamma: how fast delta moves">Γ</span>
        </Panel>
        <Panel title="Working orders (placed, not filled yet)">
          <PendingOrders bots={[bot()]} />
        </Panel>
      </main>
    </>
  );
}

afterEach(() => jest.restoreAllMocks());

describe("Scenario: the known overflow is measured", () => {
  test("at 360 px the report names the Working orders table as causing page overflow", () => {
    render(<MonitorLike />);
    fakeLayout();
    const w = summariseWidth(WIDTHS[0], measurePage());
    expect(w.overflow.overflow_px).toBe(230);
    expect(w.overflow.causes).toEqual([{ panel: "Working orders (placed, not filled yet)", element: "table", width_px: 540 }]);
    // Hiding to measure is undone: the table is shown again.
    expect(shown(document.querySelector("table"))).toBe(true);
  });

  test("no overflow, no cause; small controls and hover-only titles are counted", () => {
    render(<MonitorLike />);
    fakeLayout();
    Object.defineProperty(document.documentElement, "scrollWidth", { configurable: true, get: () => 360 });
    const w = summariseWidth(WIDTHS[0], measurePage());
    expect(w.overflow).toMatchObject({ overflow_px: 0, causes: [] });
    expect(w.controls.under_24_kinds).toEqual([{ key: 'Header › button "Account ▾"', width: 50, height: 20, count: 1 }]);
    expect(w.controls.under_44).toBe(1);
    // The Timeout header explains itself only by title; so does Γ.
    expect(w.title_only.kinds).toEqual(["Open positions › Γ", "Working orders (placed, not filled yet) › Timeout"]);
  });

  test("the assistant panel's controls are named by the panel, and its header is not the page's", () => {
    render(
      <>
        <header>
          <button type="button">Account ▾</button>
        </header>
        <aside aria-label="Assistant">
          <header>
            <h2>Assistant</h2>
            <button type="button" aria-label="Close the assistant">
              ×
            </button>
          </header>
        </aside>
      </>,
    );
    fakeLayout();
    const w = summariseWidth(WIDTHS[0], measurePage());
    expect(w.controls.under_24_kinds.map((k) => k.key)).toEqual(['Header › button "Account ▾"', 'Panel: Assistant › button "Close the assistant"']);
  });

  test("an overflow outside any panel is named by its block of <main>", () => {
    render(
      <main>
        <div className="wide">wide</div>
      </main>,
    );
    const de = document.documentElement;
    Object.defineProperty(de, "clientWidth", { configurable: true, get: () => 360 });
    Object.defineProperty(de, "scrollWidth", { configurable: true, get: () => (shown(document.querySelector(".wide")) ? 500 : 360) });
    const w = summariseWidth(WIDTHS[0], measurePage());
    expect(w.overflow.causes).toEqual([{ panel: "Page", element: "div", width_px: 0 }]);
  });

  test("a dialog taller than the screen does not fit", () => {
    render(
      <div role="dialog">
        <div>box</div>
      </div>,
    );
    jest.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue({ width: 328, height: 450, top: -45, bottom: 405, left: 16, right: 344 });
    expect(summariseDialog({ width: 640, height: 360 }, measureDialog())).toMatchObject({ opened: true, fits: false, height_px: 450 });
    expect(summariseDialog({ width: 360, height: 640 }, { width: 328, height: 450, top: 95, bottom: 545, left: 16, right: 344 }).fits).toBe(true);
    expect(summariseDialog({ width: 360, height: 640 }, null)).toEqual({ opened: false, fits: false });
  });
});

// One width's measurement as summariseWidth builds it, for the comparison tests.
const WORKING_ORDERS = { panel: "Working orders (placed, not filled yet)", element: "table", width_px: 540 };
function width({ under24 = [], causes = [WORKING_ORDERS], overflow = 230, header = 420, titles = [] } = {}) {
  return {
    overflow: { overflow_px: overflow, causes },
    controls: {
      under_24_kinds: [{ key: 'Activity › button[tab] "All"', width: 30, height: 20, count: 4 }, ...under24],
      under_44_kinds: [{ key: 'Activity › button[tab] "All"', width: 30, height: 20, count: 4 }, ...under24],
    },
    title_only: { kinds: titles },
    header_height_px: header,
  };
}
const CLEAN = { causes: [], overflow: 0 };

// A report: the overview with today's overflow, the income page clean, at every width.
function report({ fits = true, ...overview } = {}) {
  const widths = (opts) => ({ 360: width(opts), 768: width(opts), 1280: width(opts) });
  return {
    pages: { overview: { widths: widths(overview) }, income: { widths: widths(CLEAN) } },
    dialogs: { close: { portrait: { fits }, landscape: { fits: false } } },
  };
}

describe("Scenario: a page listed in menu.js is checked at 360 px", () => {
  const baseline = baselineOf(report());

  test("a page whose document width equals the viewport passes", () => {
    expect(baseline.pages.income.widths[360]).toMatchObject({ overflow_px: 0, overflow_causes: [] });
    expect(compareToBaseline(baseline, report())).toEqual([]);
  });

  test("an overflow in the baseline passes; the same overflow on a page where it is not fails naming page, viewport and element", () => {
    const now = report();
    now.pages.income.widths[360] = width();
    expect(compareToBaseline(baseline, now)).toEqual([
      "income 360 px: page overflow now caused by Working orders (placed, not filled yet) › table (540 px wide)",
      "income 360 px: page overflows by 230 px, baseline 0 px",
    ]);
  });

  test("the widths measured are 360, 768 and 1280 px", () => {
    expect(WIDTHS.map((w) => w.width)).toEqual([360, 768, 1280]);
  });
});

describe("Scenario: a new page added to menu.js is checked without editing the test", () => {
  test("the pages measured are the menu's, then the assistant panel opened, then the pages off the menu bar", () => {
    const menu = menuItems("/").map((m) => ({ name: m.key, path: m.href, assistant: false, signedOut: false }));
    expect(viewportPages().slice(0, menu.length + 1)).toEqual([...menu, { name: "assistant", path: "/", assistant: true, signedOut: false }]);
    expect(viewportPages().map((p) => p.path)).toEqual(expect.arrayContaining(["/", "/income", "/details"]));
  });

  test("a page added to the menu is in the list", () => {
    jest.isolateModules(() => {
      jest.doMock("@/lib/menu", () => ({ menuItems: () => [{ key: "overview", href: "/" }, { key: "news", href: "/news" }] }));
      const { viewportPages: pages } = require("@/e2e/phone");
      expect(pages().map((p) => p.name)).toEqual(["overview", "news", "assistant", "analytics-delivery", "sign-in"]);
    });
    jest.dontMock("@/lib/menu");
  });

  test("the spec measures viewportPages(), not a typed list", () => {
    const spec = read("e2e/phone.spec.js");
    expect(spec).toMatch(/for \(const target of viewportPages\(\)\.filter\(\(t\) => !t\.signedOut\)\)/);
    expect(spec).toMatch(/for \(const target of viewportPages\(\)\.filter\(\(t\) => t\.signedOut\)\)/);
    expect(spec).not.toMatch(/"\/income"|"\/details"|"\/positions"|"\/admin\/|"\/login"/);
  });
});

describe("Scenario: the check reaches the admin pages and sign-in (#883)", () => {
  const NAMED = {
    users: "/admin/users",
    audit: "/admin/audit",
    analytics: "/admin/analytics",
    "analytics-delivery": "/admin/analytics?topic=delivery",
    "sign-in": "/login",
  };

  test("each named page is in the list once, at its address", () => {
    const pages = viewportPages();
    for (const [name, path] of Object.entries(NAMED)) {
      expect(pages.filter((p) => p.name === name)).toEqual([{ name, path, assistant: false, signedOut: name === "sign-in" }]);
    }
  });

  test("no page name or address is measured twice (a name is a baseline key)", () => {
    const pages = viewportPages();
    expect(new Set(pages.map((p) => p.name)).size).toBe(pages.length);
    const addresses = pages.filter((p) => !p.assistant).map((p) => p.path);
    expect(new Set(addresses).size).toBe(addresses.length);
  });

  test("sign-in alone is measured signed out; the admin pages are measured signed in as the throwaway admin", () => {
    expect(viewportPages().filter((p) => p.signedOut).map((p) => p.name)).toEqual(["sign-in"]);
    const spec = read("e2e/phone.spec.js");
    expect(spec).toMatch(/browser\.newContext\(/);
    expect(read("e2e/fixtures.js")).toMatch(/PHONE_ADMIN_USERNAME/);
  });

  test("an admin page added to the person's menu is measured without editing the check", () => {
    jest.isolateModules(() => {
      jest.doMock("@/lib/menu", () => ({ menuItems: () => [{ key: "overview", href: "/" }], ADMIN_PAGES: [{ key: "billing", href: "/admin/billing" }] }));
      const { viewportPages: pages } = require("@/e2e/phone");
      expect(pages().map((p) => p.name)).toEqual(["overview", "assistant", "billing", "analytics-delivery", "sign-in"]);
    });
    jest.dontMock("@/lib/menu");
  });

  test("a page with a query is checked by its path: the URL must stay on /admin/analytics", () => {
    expect(pagePathname({ path: "/admin/analytics?topic=delivery" })).toBe("/admin/analytics");
    expect(pagePathname({ path: "/login" })).toBe("/login");
    expect(read("e2e/phone.spec.js")).toMatch(/url\.pathname === pagePathname\(target\)/);
  });

  test("a new admin page missing from the baseline is held to the shared baseline: clean passes, a new small control fails", () => {
    const baseline = baselineOf(report());
    const now = report();
    now.pages.audit = { widths: { 360: width(CLEAN), 768: width(CLEAN), 1280: width(CLEAN) } };
    expect(compareToBaseline(baseline, now)).toEqual([]);
    now.pages.audit.widths[360] = width({ ...CLEAN, under24: [{ key: 'Audit › button "Older"', width: 50, height: 20, count: 1 }] });
    expect(compareToBaseline(baseline, now)).toEqual([
      'audit 360 px: new control under 24 px: Audit › button "Older" (50×20 px)',
      'audit 360 px: new control under 44 px: Audit › button "Older" (50×20 px)',
    ]);
  });

  test("once recorded, a new control under 24 px on Audit fails naming the page, the width and the control", () => {
    const recorded = report();
    recorded.pages.audit = { widths: { 360: width(CLEAN), 768: width(CLEAN), 1280: width(CLEAN) } };
    const baseline = baselineOf(recorded);
    const now = JSON.parse(JSON.stringify(recorded));
    now.pages.audit.widths[768].controls.under_24_kinds.push({ key: 'Audit › button "Check again"', width: 60, height: 18, count: 1 });
    expect(compareToBaseline(baseline, now)).toEqual(['audit 768 px: new control under 24 px: Audit › button "Check again" (60×18 px)']);
  });

  test("a new page not in the baseline: clean passes, held to what the recorded pages accept", () => {
    const baseline = baselineOf(report());
    const now = report();
    now.pages.news = { widths: { 360: width(CLEAN), 768: width(CLEAN), 1280: width(CLEAN) } };
    // Its shared controls (the overview's known small tab) are not new.
    expect(compareToBaseline(baseline, now)).toEqual([]);
    now.pages.news.widths[360] = width({ causes: [{ panel: "Headlines", element: "table", width_px: 700 }], overflow: 340, under24: [{ key: 'Headlines › a "More"', width: 30, height: 16, count: 1 }] });
    expect(compareToBaseline(baseline, now)).toEqual([
      "news 360 px: page overflow now caused by Headlines › table (700 px wide)",
      "news 360 px: page overflows by 340 px, baseline 230 px",
      'news 360 px: new control under 24 px: Headlines › a "More" (30×16 px)',
      'news 360 px: new control under 44 px: Headlines › a "More" (30×16 px)',
    ]);
  });
});

describe("Scenario: a new overflow not in the baseline fails naming page, viewport and element", () => {
  const baseline = baselineOf(report());

  test("today's failures pass", () => {
    expect(compareToBaseline(baseline, report())).toEqual([]);
  });

  test("a control added under 24 px at 768 px fails naming the page and the control", () => {
    const now = report();
    now.pages.overview.widths[768].controls.under_24_kinds.push({ key: 'Open positions › button "Hide"', width: 40, height: 18, count: 1 });
    expect(compareToBaseline(baseline, now)).toEqual(['overview 768 px: new control under 24 px: Open positions › button "Hide" (40×18 px)']);
  });

  test("more rows of a known control are not a regression (demo data varies)", () => {
    const now = report();
    now.pages.overview.widths[768].controls.under_24_kinds[0].count = 40;
    expect(compareToBaseline(baseline, now)).toEqual([]);
  });

  test("a new overflow cause, more overflow, a taller header, a new title, a dialog that stops fitting all fail", () => {
    const now = report({
      causes: [WORKING_ORDERS, { panel: "Activity", element: "panel", width_px: 500 }],
      overflow: 230 + 17,
      header: 420 + 25,
      titles: ["Header › LOOP STALLED"],
      fits: false,
    });
    const problems = compareToBaseline(baseline, now);
    expect(problems).toContain("overview 360 px: page overflow now caused by Activity › panel (500 px wide)");
    expect(problems).toContain("overview 360 px: page overflows by 247 px, baseline 230 px");
    expect(problems).toContain("overview 768 px: header 445 px tall, baseline 420 px");
    expect(problems).toContain("overview 1280 px: new hover-only explanation (title): Header › LOOP STALLED");
    expect(problems).toContain("close dialog no longer fits portrait");
  });

  test("within the tolerances, and better than the baseline, passes", () => {
    expect(compareToBaseline(baseline, report({ overflow: 230 + 16, header: 420 + 24, causes: [], fits: true }))).toEqual([]);
  });

  test("a width missing from a recorded page fails", () => {
    const partial = { pages: { overview: { widths: { 360: baseline.pages.overview.widths[360] } }, income: baseline.pages.income }, dialogs: {} };
    expect(compareToBaseline(partial, report())).toEqual([
      "overview 768 px: not in the baseline (record it with UPDATE_PHONE_BASELINE=1)",
      "overview 1280 px: not in the baseline (record it with UPDATE_PHONE_BASELINE=1)",
    ]);
  });

  test("the baseline's entries become follow-up notes: page, viewport, element", () => {
    const notes = baselineNotes(baselineOf(report()));
    expect(notes).toContain("overview 360 px: page overflows by 230 px, caused by Working orders (placed, not filled yet) › table");
    expect(notes).toContain('income 1280 px: control under 24 px: Activity › button[tab] "All"');
    expect(notes).toHaveLength(9); // overview: 3 × (overflow + control); income: 3 × control
  });

  test("labels are stable across demo runs: numbers become #", () => {
    expect(normaliseLabel("  Show 50\n more ")).toBe("Show # more");
    expect(normaliseLabel("IM 12.4 % at 10:42")).toBe("IM # % at #");
    expect(normaliseLabel("x".repeat(60))).toHaveLength(40);
    // #896: a demo P&L flips sign between runs; the label must not.
    expect(normaliseLabel("net +0.01 BTC · +$12 per +3 %")).toBe(normaliseLabel("net \u22120.02 BTC · $9 per +1 %"));
    expect(normaliseLabel("net +0.01 BTC · +$12")).toBe("net # BTC · $#");
  });
});

describe("Scenario: the phone report lists small text and small tap targets", () => {
  test("at 360 px each page's text under 12 px and controls under 44 × 44 px are listed, with a selector", () => {
    // jsdom's own sheet gives headings an em size; a browser reports px.
    render(
      <>
        <style>{"* { font-size: 16px; }"}</style>
        <MonitorLike />
        <p style={{ fontSize: "10px" }}>as of 10:42</p>
        <p style={{ fontSize: "12px" }}>exactly the bar</p>
      </>,
    );
    fakeLayout();
    const found = a11yOfPage(measurePage());
    expect(found.small_text).toEqual([{ key: 'Page › p "as of #"', selector: "div > p:nth-of-type(1)", font_px: 10, count: 1 }]);
    // Every button is 50 × 20 in the fake layout: under 44 px tall.
    expect(found.small_targets.map((t) => t.key)).toEqual(['Header › button "Account ▾"']);
    expect(found.small_targets[0]).toMatchObject({ selector: "div > header > button", width: 50, height: 20, count: 1 });
  });

  test("the report states the bar and ranks findings by the number of pages they are on", () => {
    const menu = { key: 'Header › button "Menu"', selector: "header > button", width: 30, height: 30, count: 1 };
    const tiny = { key: 'Income › span "as of #"', selector: "span", font_px: 10, count: 2 };
    const pages = { income: { small_text: [tiny], small_targets: [menu] }, overview: { small_text: [], small_targets: [menu] } };
    const report = a11yReport(pages, "2026-11-12T00:00:00Z");
    expect(report).toMatchObject({ viewport_px: 360, bar: { min_text_px: 12, min_tap_px: 44 }, report_only: true, pages });
    expect(report.ranked).toEqual([
      { kind: "small_target", key: 'Header › button "Menu"', pages: ["income", "overview"], page_count: 2 },
      { kind: "small_text", key: 'Income › span "as of #"', pages: ["income"], page_count: 1 },
    ]);
  });

  test("the spec writes e2e/a11y-report.json at 360 px and fails nothing on it", () => {
    const spec = read("e2e/phone.spec.js");
    expect(spec).toMatch(/A11Y_REPORT = path\.join\(FRONTEND, "e2e", "a11y-report\.json"\)/);
    expect(spec).toMatch(/if \(vp\.name === A11Y_WIDTH\) a11yPages\[target\.name\] = a11yOfPage\(raw\)/);
    expect(spec).not.toMatch(/expect\([^)]*a11y/i);
    expect(A11Y_WIDTH).toBe("360");
  });
});

describe("Scenario: a pull request adds a page overflow (CI, #739)", () => {
  test("a 540 px table without a scroll box on Income fails, the message naming income 360 px and the new cause", () => {
    const baseline = baselineOf(report());
    const now = report();
    now.pages.income.widths[360] = width({ causes: [{ panel: "Income", element: "table", width_px: 540 }] });
    const problems = compareToBaseline(baseline, now);
    expect(problems).toContain("income 360 px: page overflow now caused by Income › table (540 px wide)");
  });
});

describe("Scenario: today's known problems stay green (CI, #739)", () => {
  const baseline = baselineOf(report());

  test("the baseline's entries pass and nothing is reported to tighten", () => {
    expect(compareToBaseline(baseline, report())).toEqual([]);
    expect(baselineSlack(baseline, report())).toEqual([]);
  });

  test("better than the baseline passes, and the output says the baseline can be tightened", () => {
    const now = report(CLEAN);
    now.pages.overview.widths[768].controls.under_24_kinds = [];
    delete now.pages.income;
    expect(compareToBaseline(baseline, now)).toEqual([]);
    const slack = baselineSlack(baseline, now);
    expect(slack).toContain("overview 360 px: page overflow caused by Working orders (placed, not filled yet) › table gone: the baseline can be tightened");
    expect(slack).toContain('overview 768 px: control under 24 px Activity › button[tab] "All" gone: the baseline can be tightened');
    expect(slack).toContain("income: in the baseline but no longer measured: the baseline can be tightened");
    expect(slack).toHaveLength(5); // overview: 3 overflows + 1 control; income once
  });
});

describe("Scenario: the baseline is never rewritten by CI (#739)", () => {
  test("in CI, a missing baseline or UPDATE_PHONE_BASELINE=1 is refused, naming why", () => {
    expect(recordRefusal({ CI: "true" }, false)).toMatch(/^e2e\/phone-baseline\.json is missing in CI: the baseline is recorded only locally/);
    expect(recordRefusal({ CI: "true", UPDATE_PHONE_BASELINE: "1" }, true)).toMatch(/^UPDATE_PHONE_BASELINE=1 is set in CI/);
  });

  test("CI comparing, and any local run, may go on", () => {
    expect(recordRefusal({ CI: "true" }, true)).toBe("");
    expect(recordRefusal({ CI: "true", UPDATE_PHONE_BASELINE: "" }, true)).toBe("");
    expect(recordRefusal({ UPDATE_PHONE_BASELINE: "1" }, true)).toBe("");
    expect(recordRefusal({}, false)).toBe("");
  });

  test("the spec asks recordRefusal before it writes the baseline", () => {
    const spec = read("e2e/phone.spec.js");
    expect(spec.indexOf("recordRefusal(process.env")).toBeGreaterThan(-1);
    expect(spec.indexOf("recordRefusal(process.env")).toBeLessThan(spec.indexOf("fs.writeFileSync(BASELINE"));
    expect(spec).toMatch(/baselineSlack\(baseline, report\)/);
  });
});

// #925: the Analytics pages are measured on a fixed analytics fixture, with their cards on screen.
const headingsOf = (container) => [...container.querySelectorAll("h1, h2, h3, h4")].map((h) => h.textContent);

describe("Scenario: the cards render in the phone run", () => {
  test("on the phone run's analytics fixture, Analytics shows its usage cards and Delivery its tiles and release train", () => {
    const usage = render(<AnalyticsView env="stable" data={USAGE_ANSWER} />);
    expect(missingCards("analytics", headingsOf(usage.container))).toEqual([]);
    usage.unmount();
    const delivery = render(<DeliveryView env="stable" data={DELIVERY_ANSWER} />);
    expect(missingCards("analytics-delivery", headingsOf(delivery.container))).toEqual([]);
  });

  test("the three cards are waited for on both Analytics pages", () => {
    const cards = (name) => [...new Set(ANALYTICS_CARDS[name].map((c) => c.card))];
    expect(cards("analytics")).toEqual(["UsageCards"]);
    expect(cards("analytics-delivery")).toEqual(["DeliveryTiles", "ReleaseTrain"]);
    const names = viewportPages().map((p) => p.name);
    for (const page of Object.keys(ANALYTICS_CARDS)) expect(names).toContain(page);
  });

  test("a missing card is named: the empty state, or a card dropped from the page", () => {
    const empty = render(<DeliveryView env="stable" data={{ report: null, file: null, written_at: null }} />);
    expect(missingCards("analytics-delivery", headingsOf(empty.container))).toEqual(['DeliveryTiles (heading "Deployment frequency")', 'ReleaseTrain (heading "Release train")']);
    expect(missingCards("analytics", ["Needs your attention", "Data behind this page"])).toEqual(['UsageCards (heading "Q1 · Who is active")']);
    expect(missingCards("analytics", null)).toHaveLength(3);
    expect(missingCards("users", [])).toEqual([]); // a page without cards waits for none
  });

  test("the spec answers the two routes and waits for the cards before measuring", () => {
    expect(Object.keys(ANALYTICS_ROUTES).sort()).toEqual(["/api/admin/analytics", "/api/admin/analytics/delivery"]);
    const spec = read("e2e/phone.spec.js");
    const wait = spec.indexOf("missingCards(target.name");
    expect(wait).toBeGreaterThan(-1);
    expect(wait).toBeLessThan(spec.indexOf("page.evaluate(measurePage)"));
  });
});

describe("Scenario: no data leaks", () => {
  test("the analytics fixture holds no name, amount, token or personal data", () => {
    expect(fixtureLeaks(ANALYTICS_ROUTES)).toEqual([]);
  });

  test("the check finds each kind of leak, naming where", () => {
    expect(
      fixtureLeaks({
        report: { source: { file: "/home/someone/events.jsonl" }, note: "ask a@b.io or @someone", fee: "$12", size: "0.4 BTC", id: "x".repeat(40), user_name: "x" },
      }),
    ).toEqual([
      "report.source.file: a home folder",
      "report.note: an email",
      "report.note: an @mention",
      "report.fee: a money amount",
      "report.size: a money amount",
      "report.id: a token-like string",
      "report.user_name: a key named like personal or money data",
    ]);
  });
});

describe("Scenario: nothing private", () => {
  const config = read("e2e/playwright.config.mjs");

  test("the monitor reads the two demo bots only, with a throwaway in-memory sign-in", () => {
    const bots = config.match(/BOT_APIS: `([^`]+)`/)[1];
    expect(bots).toBe("btc=http://127.0.0.1:${DEMO_PORTS.btc},eth=http://127.0.0.1:${DEMO_PORTS.eth}");
    expect(config).toMatch(/go run \.\/cmd\/monitor-demo -steady -underlying/);
    expect(config).toMatch(/AUTH_DB_PATH: ":memory:"/);
    expect(config).toMatch(/PHONE_ADMIN_PASSWORD \?\?= crypto\.randomBytes/);
    expect(config).toMatch(/PHONE_AUTH_SECRET \?\?= crypto\.randomBytes/);
    for (const off of ["AUDIT_PATH", "ANALYTICS_SALT", "EVENTS_PATH", "MONITOR_API_TOKEN"]) expect(config).toMatch(new RegExp(`${off}: ""`));
  });

  // #896: a random roll in the demo widened the Details trade log 30–60 s
  // into a run, so a baseline recorded on one run failed on the next.
  test("both demo bots run -steady, so the trade log keeps its seeded rows", () => {
    const starts = config.match(/go run \.\/cmd\/monitor-demo[^`]*/g);
    expect(starts).toHaveLength(1); // one demo() helper starts BTC and ETH
    expect(starts[0]).toMatch(/ -steady /);
  });

  test("screenshots and the report are git-ignored and kept out of the image", () => {
    const ignore = read(".gitignore").split("\n");
    expect(ignore).toEqual(expect.arrayContaining(["test-results/", "docs/responsive-measured.json"]));
    expect(read(".dockerignore").split("\n")).toEqual(expect.arrayContaining(["e2e", "test-results"]));
    const spec = read("e2e/phone.spec.js");
    expect(spec).toMatch(/SHOTS = path\.join\(FRONTEND, "test-results", "phone"\)/);
    expect(spec).toMatch(/REPORT = path\.join\(FRONTEND, "docs", "responsive-measured\.json"\)/);
    expect(spec).not.toMatch(/fullPage[^\n]*path:(?![^\n]*SHOTS)/);
  });

  test("the analytics fixture is served in the browser only: the monitor keeps analytics off", () => {
    const spec = read("e2e/phone.spec.js");
    expect(spec).toMatch(/await serveAnalytics\(page\);/);
    expect(spec).toMatch(/route\.fulfill\(\{ json: ANALYTICS_ROUTES\[/);
    expect(config).not.toMatch(/USAGE_REPORTS_DIR|DORA_DIR/);
  });

  test("npm test stays Jest only", () => {
    const pkg = JSON.parse(read("package.json"));
    expect(pkg.scripts.test).toBe("jest");
    expect(pkg.scripts["test:phone"]).toBe("playwright test --config e2e/playwright.config.mjs");
    expect(read("jest.config.mjs")).toMatch(/testMatch: \["<rootDir>\/__tests__\/\*\*\/\*\.test\.\{js,jsx\}"\]/);
  });
});
