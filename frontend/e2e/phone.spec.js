// The viewport check (#309, every page since #425): measures every page of the
// menu (lib/menu.js), the assistant panel opened, the admin pages, Analytics'
// Delivery topic (on the fixed analytics fixture, #925) and, signed out, sign-in (#883) on demo data at 360, 768
// and 1280 px, and the overview's dialogs at 360 × 640 / 640 × 360, writes
// docs/responsive-measured.json and screenshots under test-results/phone/
// (both git-ignored) and, report-only, e2e/a11y-report.json (small text and
// tap targets at 360 px, #763; resize and reflow, #887; the keyboard and focus
// pass, #963: every page's Tab stops and the Close, Rebalance and assistant
// dialogs by keyboard, under `keyboard`), and fails only when something is worse than
// e2e/phone-baseline.json, naming page, viewport and element.
// UPDATE_PHONE_BASELINE=1 (re)records the baseline, locally only: CI refuses
// to (recordRefusal, #739) and prints what the baseline could drop.
import fs from "node:fs";
import path from "node:path";
import { ANALYTICS_ROUTES } from "./analyticsFixture.js";
import { demoLoaded, expect, test } from "./fixtures.js";
import { dialogFocus, focusStep, measureDialog, measurePage, measureResize, unfocusedStops } from "./measure.js";
import { A11Y_WIDTH, ANALYTICS_CARDS, ASSISTANT_PAGE, DIALOG_VIEWPORTS, KEYBOARD_REASONS, KEYBOARD_VIEWPORT, MAX_TAB_STOPS, RESIZE_PASSES, WIDTHS, a11yOfPage, a11yReport, baselineNotes, baselineOf, baselineSlack, compareToBaseline, keyboardReport, missingCards, pagePathname, recordRefusal, summariseDialog, summariseDialogFocus, summariseKeyboard, summariseResize, summariseWidth, viewportPages } from "./phone.js";

const FRONTEND = process.env.PHONE_FRONTEND_DIR;
const REPORT = path.join(FRONTEND, "docs", "responsive-measured.json");
// Small text and small tap targets per page at 360 px (#763): report-only, fails nothing.
const A11Y_REPORT = path.join(FRONTEND, "e2e", "a11y-report.json");
const BASELINE = path.join(FRONTEND, "e2e", "phone-baseline.json");
const SHOTS = path.join(FRONTEND, "test-results", "phone");

// What the Rebalance dialog's preview shows: a canned dry run, so the
// dialog has its usual length (the demo serves no rebalance).
const DRY_RUN = {
  dry_run: true,
  done: true,
  limit_im_pct: 20,
  im_pct: 12.4,
  share_per_slot: 0.0124,
  margin_balance: 1.27,
  unit: "BTC",
  actions: [
    { strangle_id: "st-1", slot: "25d/0.16Δ", action: "top_up", call: "BTC-DEMO-110000-C", put: "BTC-DEMO-90000-P", qty: 0.1, target_qty: 0.4, detail: "slot short of its share by 0.1 (demo)" },
    { strangle_id: "st-2", slot: "45d/0.16Δ", action: "top_up", call: "BTC-DEMO-114000-C", put: "BTC-DEMO-87000-P", qty: 0.1, target_qty: 0.4, detail: "slot short of its share by 0.1 (demo)" },
    { strangle_id: "st-3", slot: "60d/0.18Δ", action: "kept", qty: 0, target_qty: 0.3, detail: "within its share (demo)" },
  ],
};

// The demo never enables Close (no regime-side block) nor Rebalance (its
// margin policy is frozen). To measure their dialogs, the browser's copy of
// the demo's answers is changed to enable them, and the dialogs' own POSTs are
// answered here: nothing reaches a bot. Every dialog is left with Escape.
async function enableOrderDialogs(page) {
  await page.route("**/api/bots/btc/positions", async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const leg = body.strangles?.[0]?.legs?.[0];
    if (leg) leg.manual_close = { allowed: true, reason: "phone check: enabled to measure the dialog", after: "The slot keeps its other leg (demo).", rebuilt: false };
    await route.fulfill({ response: res, json: body });
  });
  await page.route("**/api/bots/btc/status", async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    if (body.risk?.status) Object.assign(body.risk.status, { frozen: false, freeze_reason: "" });
    await route.fulfill({ response: res, json: body });
  });
  await page.route("**/api/bots/*/rebalance", (route) => route.fulfill({ json: DRY_RUN }));
  await page.route("**/api/bots/*/close", (route) => route.fulfill({ status: 403, json: { error: "phone check: nothing is sent" } }));
}

// The admin Analytics routes answer the fixed analytics fixture (#925), so the
// usage cards, the DORA tiles and the release train render and are measured.
// Only in this browser: the monitor itself keeps analytics off.
async function serveAnalytics(page) {
  await page.route(
    (url) => Object.hasOwn(ANALYTICS_ROUTES, url.pathname),
    (route) => route.fulfill({ json: ANALYTICS_ROUTES[new URL(route.request().url()).pathname], headers: { "Cache-Control": "no-store" } }),
  );
}

const enabled = (page, name) => page.getByRole("button", { name, exact: true }).and(page.locator(":enabled")).first();

// A menu page's path by its key (lib/menu.js), never typed here.
const pathOf = (key) => viewportPages().find((p) => p.name === key && !p.assistant).path;

// Each dialog with the menu page it opens from: Close… on Details (pro) (#405), Rebalance on Account.
const DIALOGS = {
  close: {
    page: "details",
    ready: "Close…",
    open: async (page) => {
      await enabled(page, "Close…").click();
    },
  },
  rebalance: {
    page: "account",
    ready: "Rebalance",
    open: async (page) => {
      await enabled(page, "Rebalance").click();
      await expect(page.getByRole("dialog").getByText(/Would send|Nothing to send/)).toBeVisible();
    },
  },
  change_password: {
    page: "details",
    ready: "Close…",
    open: async (page) => {
      // The account menu is the signed-in name ▾ (UserMenu).
      await page.getByRole("button", { name: `${process.env.PHONE_ADMIN_USERNAME} ▾`, exact: true }).click();
      await page.getByRole("menuitem", { name: "Change password" }).click();
    },
  },
};

// --- Keyboard and focus (#963): report-only, nothing here fails the run ---

// Transitions off while walking, so each stop is read in its final focused
// style, not halfway through a fade; removed after the walk.
const NO_MOTION = "*, *::before, *::after { transition: none !important; animation: none !important; }";

// Tab through the page from its top, one stop at a time (focusStep), until
// focus leaves the page, wraps round or MAX_TAB_STOPS; then read each stop
// unfocused (unfocusedStops) and summarise.
async function walkKeyboard(page) {
  const still = await page.addStyleTag({ content: NO_MOTION });
  await page.evaluate(() => {
    window.scrollTo(0, 0);
    // Focus the body itself, so the first Tab goes to the page's first control.
    document.body.setAttribute("tabindex", "-1");
    document.body.focus();
    document.body.removeAttribute("tabindex");
  });
  const stops = [];
  while (stops.length < MAX_TAB_STOPS) {
    await page.keyboard.press("Tab");
    const stop = await page.evaluate(focusStep, stops.length);
    if (stop.end) break;
    // Wrapped round onto a re-rendered first control (its mark lost): the walk is over too.
    if (stops.length && stop.selector === stops[0].selector && stop.label === stops[0].label) break;
    stops.push(stop);
  }
  const unfocused = await page.evaluate(unfocusedStops);
  await still.evaluate((el) => el.remove());
  return summariseKeyboard(
    stops.map((s, i) => ({ ...s, unfocused: unfocused[i] ?? null })),
    stops.length >= MAX_TAB_STOPS,
  );
}

const hidden = (page, dialog) =>
  page.locator(dialog).first().waitFor({ state: "hidden", timeout: 2000 }).then(
    () => true,
    () => false,
  );

// One dialog by keyboard: focus its opener and press Enter; is focus inside?
// Tab once per control it holds, plus one: does focus stay inside? Escape (or
// Cancel, by keyboard): does it close, and is focus back on the opener?
async function dialogKeyboard(page, { opener, dialog, afterOpen }) {
  const raw = { opened: false, movedInside: false, tabs: [], closedBy: "", returned: false };
  try {
    await opener(page).focus({ timeout: 30_000 });
    await page.evaluate(() => document.activeElement?.setAttribute("data-kb-opener", ""));
    await page.keyboard.press("Enter");
    await page.locator(dialog).first().waitFor({ state: "visible", timeout: 10_000 });
    raw.opened = true;
    if (afterOpen) await afterOpen(page);
    await page.waitForTimeout(300); // the dialog's own focus effect runs after it renders
    const at = await page.evaluate(dialogFocus, dialog);
    raw.movedInside = at.inside;
    raw.focusAfterOpen = at.focusOn;
    for (let i = 0; i < Math.min(at.focusables + 1, 30); i += 1) {
      await page.keyboard.press("Tab");
      raw.tabs.push((await page.evaluate(dialogFocus, dialog)).inside);
    }
    await page.keyboard.press("Escape");
    if (await hidden(page, dialog)) raw.closedBy = "escape";
    else {
      const cancel = page.locator(dialog).first().getByRole("button", { name: "Cancel", exact: true });
      if (await cancel.count()) {
        await cancel.first().focus();
        await page.keyboard.press("Enter");
        if (await hidden(page, dialog)) raw.closedBy = "cancel";
      }
    }
    if (raw.closedBy) {
      await page.waitForTimeout(250); // a dialog may hand focus back just after it unmounts (AssistantProvider: setTimeout 0)
      const after = await page.evaluate(dialogFocus, dialog);
      raw.returned = after.onOpener;
      raw.focusAfterClose = after.focusOn;
    }
  } catch (err) {
    // Report-only: a dialog that cannot be opened by keyboard is a finding, not a failed run.
    console.log(`keyboard check of ${dialog}: ${err.message.split("\n")[0]}`);
  }
  await page.evaluate(() => document.querySelector("[data-kb-opener]")?.removeAttribute("data-kb-opener"));
  return summariseDialogFocus(raw);
}

// The dialogs walked by keyboard (#963): Close and Rebalance (enabled as for
// their fit check) and the assistant, a full-screen sheet at 360 px.
const KEYBOARD_DIALOGS = {
  close: { path: () => pathOf("details"), opener: (page) => enabled(page, "Close…"), dialog: "[role=dialog]" },
  rebalance: {
    path: () => pathOf("account"),
    opener: (page) => enabled(page, "Rebalance"),
    dialog: "[role=dialog]",
    afterOpen: (page) => page.getByRole("dialog").getByText(/Would send|Nothing to send/).waitFor({ timeout: 10_000 }),
  },
  assistant: { path: () => ASSISTANT_PAGE.path, opener: (page) => page.getByRole("button", { name: "Ask", exact: true }), dialog: 'aside[aria-label="Assistant"]' },
};

// A page is rendered: the URL stayed on it (not sent to sign-in, nor an admin
// page sent away) and its <main> is shown. A query (?topic=delivery) is kept.
async function openPage(page, target) {
  await page.goto(target.path);
  await expect(page, `${target.name}: did not stay on ${target.path}`).toHaveURL((url) => url.pathname === pagePathname(target));
  await expect(page.locator("main").first(), `${target.name}: no <main> rendered`).toBeVisible({ timeout: 30_000 });
  await page.waitForTimeout(2000); // the first poll of both demo bots arrives
  // The Analytics pages are measured with their cards on screen (#925): fail naming any that is missing.
  if (ANALYTICS_CARDS[target.name]) {
    await expect
      .poll(async () => missingCards(target.name, await page.locator("h1, h2, h3, h4").allTextContents()), {
        message: `${target.name}: cards missing before measuring (the analytics fixture, e2e/analyticsFixture.js)`,
        timeout: 30_000,
      })
      .toEqual([]);
  }
  if (target.assistant) {
    await page.getByRole("button", { name: "Ask", exact: true }).click();
    await expect(page.getByLabel("Assistant", { exact: true }).first()).toBeVisible();
  }
}

// One page at every width: its part of the report, at 360 px its accessibility
// findings, then the text resize and reflow passes (#887, report-only) and the
// keyboard pass at 360 px (#963, report-only; the assistant is walked as a dialog).
async function measureTarget(page, target, report, a11yPages, resizePages, keyboardPages) {
  await page.setViewportSize({ width: WIDTHS[0].width, height: WIDTHS[0].height });
  await openPage(page, target);
  report.pages[target.name] = { path: target.path, signed_out: target.signedOut, widths: {} };
  for (const vp of WIDTHS) {
    await page.setViewportSize({ width: vp.width, height: vp.height });
    await page.waitForTimeout(800);
    const raw = await page.evaluate(measurePage);
    report.pages[target.name].widths[vp.name] = summariseWidth(vp, raw);
    if (vp.name === A11Y_WIDTH) a11yPages[target.name] = a11yOfPage(raw);
    await page.screenshot({ path: path.join(SHOTS, `${target.name}-${vp.name}.png`), fullPage: true });
  }
  // Text resize and reflow (#887), report-only: 200 % text size, then 320 px.
  resizePages[target.name] = {};
  for (const pass of RESIZE_PASSES) {
    await page.setViewportSize({ width: pass.width, height: pass.height });
    await page.evaluate((scale) => { document.documentElement.style.fontSize = `${scale * 100}%`; }, pass.fontScale);
    await page.waitForTimeout(500);
    resizePages[target.name][pass.name] = summariseResize(await page.evaluate(measureResize));
    await page.evaluate(() => { document.documentElement.style.fontSize = ""; });
  }
  if (!target.assistant) {
    await page.setViewportSize(KEYBOARD_VIEWPORT);
    keyboardPages[target.name] = await walkKeyboard(page);
  }
}

// The keyboard measure itself (#963), on fixture pages.
test("keyboard measure: a button whose outline is removed is listed as no visible focus", async ({ page }) => {
  await page.setViewportSize(KEYBOARD_VIEWPORT);
  await page.setContent(`<html><body style="margin:0;background:#0f172a;color:#e2e8f0">
    <style>.ring:focus-visible { outline: 2px solid #ffffff; } .bare { outline: none; }</style>
    <main><button class="ring">Shows focus</button> <button class="bare">Hides focus</button></main></body></html>`);
  const kb = await walkKeyboard(page);
  // Only the bare button is listed; the stop count is not asserted (a fresh browser sometimes adds its own stops).
  expect(kb.stops).toBeGreaterThanOrEqual(2);
  expect(kb.findings).toEqual([{ reason: KEYBOARD_REASONS.noFocus, key: 'Page › button "Hides focus"', selector: "main > button:nth-of-type(2)", count: 1 }]);
});

test("keyboard measure: a DOM order unlike the visual order flags the first out-of-order control", async ({ page }) => {
  await page.setViewportSize(KEYBOARD_VIEWPORT);
  await page.setContent(`<html><body style="margin:0;background:#0f172a">
    <style>button:focus-visible { outline: 2px solid #ffffff; }</style>
    <main style="display:flex;flex-direction:column-reverse;gap:8px"><button>First in the DOM</button><button>Second in the DOM</button></main></body></html>`);
  const kb = await walkKeyboard(page);
  expect(kb.tab_order).toEqual({
    in_order: false,
    out_of_order: 1,
    first_out_of_order: { key: 'Page › button "Second in the DOM"', selector: "main > button:nth-of-type(2)", after: 'Page › button "First in the DOM"' },
  });
});

test("keyboard measure: a row in a box that scrolls sideways is in order, though the box scrolls as focus moves", async ({ page }) => {
  await page.setViewportSize(KEYBOARD_VIEWPORT);
  await page.setContent(`<html><body style="margin:0;background:#0f172a">
    <style>button:focus-visible { outline: 2px solid #ffffff; } button { width: 150px; flex: none; }</style>
    <main><div style="overflow-x:auto;width:200px;display:flex"><button>One</button><button>Two</button><button>Three</button><button>Four</button></div></main></body></html>`);
  const kb = await walkKeyboard(page);
  expect(kb.tab_order).toEqual({ in_order: true, out_of_order: 0, first_out_of_order: null });
});

test("keyboard measure: a dialog opened by keyboard keeps focus inside and returns it to its opener", async ({ page }) => {
  await page.setViewportSize(KEYBOARD_VIEWPORT);
  // A minimal dialog in the monitor's manner: focus moves to its first button, Tab wraps, Escape closes and refocuses the opener.
  await page.setContent(`<html><body><button id="open">Close…</button><script>
    const opener = document.getElementById("open");
    opener.addEventListener("click", () => {
      const d = document.createElement("div");
      d.setAttribute("role", "dialog");
      d.innerHTML = '<h2>Close the leg?</h2><button>Cancel</button><button>Close now</button>';
      document.body.append(d);
      const [first, last] = d.querySelectorAll("button");
      first.focus();
      d.addEventListener("keydown", (e) => {
        if (e.key === "Escape") { d.remove(); opener.focus(); }
        if (e.key === "Tab" && !e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
      });
    });
  </script></body></html>`);
  const result = await dialogKeyboard(page, { opener: (p) => p.locator("#open"), dialog: "[role=dialog]" });
  expect(result.steps).toEqual({ focus_moved_inside: "pass", tab_stays_inside: "pass", closes: "pass", focus_returned: "pass" });
  expect(result.closed_by).toBe("escape");
});

// The measure itself (#887): a fixed-height box whose text outgrows it at 200 % is one clipped text.
test("resize measure: a clipped label is counted once", async ({ page }) => {
  await page.setContent(`<html style="font-size:200%"><body style="margin:0">
    <div id="box" style="height:20px;overflow:hidden;width:200px">A long label that wraps onto several lines at double size</div>
    <p>Fits.</p></body></html>`);
  const raw = await page.evaluate(measureResize);
  expect(summariseResize(raw).clipped_text).toBe(1);
  expect(summariseResize(raw).offscreen_controls).toBe(0);
});

test("every page a person reaches and the assistant: measured on demo data, no worse than the baseline", async ({ page, browser }) => {
  fs.mkdirSync(SHOTS, { recursive: true });
  await enableOrderDialogs(page);
  await serveAnalytics(page);
  await demoLoaded(page);

  const report = { generated_at: new Date().toISOString(), source: "cmd/monitor-demo (BTC, ETH), simulated data", pages: {}, dialogs: {} };
  const a11yPages = {};
  const resizePages = {};
  const keyboardPages = {};
  test.setTimeout(480_000); // the keyboard pass (#963) walks every page's Tab stops too
  for (const target of viewportPages().filter((t) => !t.signedOut)) {
    await measureTarget(page, target, report, a11yPages, resizePages, keyboardPages);
  }
  // Sign-in is what a signed-out person sees (#883): a fresh context, no session cookie.
  const { baseURL, colorScheme } = test.info().project.use;
  const signedOut = await browser.newContext({ baseURL, colorScheme });
  try {
    const fresh = await signedOut.newPage();
    for (const target of viewportPages().filter((t) => t.signedOut)) {
      await measureTarget(fresh, target, report, a11yPages, resizePages, keyboardPages);
    }
  } finally {
    await signedOut.close();
  }

  for (const [name, { page: pageKey, ready, open }] of Object.entries(DIALOGS)) {
    await page.setViewportSize({ width: WIDTHS[0].width, height: WIDTHS[0].height });
    await page.goto(pathOf(pageKey));
    await expect(page.getByRole("button", { name: ready, exact: true }).first()).toBeAttached({ timeout: 30_000 });
    report.dialogs[name] = {};
    for (const vp of DIALOG_VIEWPORTS) {
      await page.setViewportSize({ width: vp.width, height: vp.height });
      await page.waitForTimeout(300);
      await open(page);
      await expect(page.getByRole("dialog")).toBeVisible();
      report.dialogs[name][vp.name] = summariseDialog(vp, await page.evaluate(measureDialog));
      await page.screenshot({ path: path.join(SHOTS, `dialog-${name}-${vp.name}.png`) });
      await page.keyboard.press("Escape");
      await expect(page.getByRole("dialog")).toHaveCount(0);
    }
  }

  // Each dialog by keyboard at 360 px (#963), report-only.
  const keyboardDialogs = {};
  for (const [name, check] of Object.entries(KEYBOARD_DIALOGS)) {
    await page.setViewportSize(KEYBOARD_VIEWPORT);
    await page.goto(check.path());
    // As openPage: a rendered page, and time to hydrate, so Enter reaches React's handler.
    await page.locator("main").first().waitFor({ timeout: 30_000 });
    await page.waitForTimeout(2000);
    keyboardDialogs[name] = await dialogKeyboard(page, check);
  }
  report.keyboard = keyboardReport(keyboardPages, keyboardDialogs);

  fs.writeFileSync(REPORT, `${JSON.stringify(report, null, 2)}\n`);
  fs.writeFileSync(A11Y_REPORT, `${JSON.stringify(a11yReport(a11yPages, report.generated_at, resizePages, report.keyboard), null, 2)}\n`);

  // Every overflow is explained: the report names what causes it.
  for (const [pageName, p] of Object.entries(report.pages)) {
    for (const [name, w] of Object.entries(p.widths)) {
      if (w.overflow.overflow_px > 0) expect(w.overflow.causes, `${pageName} ${name} px overflows by ${w.overflow.overflow_px} px with no cause named`).not.toHaveLength(0);
    }
  }

  const refusal = recordRefusal(process.env, fs.existsSync(BASELINE));
  expect(refusal, refusal).toBe("");
  if (process.env.UPDATE_PHONE_BASELINE === "1" || !fs.existsSync(BASELINE)) {
    const baseline = baselineOf(report);
    fs.writeFileSync(BASELINE, `${JSON.stringify(baseline, null, 2)}\n`);
    test.info().annotations.push({ type: "baseline", description: `recorded ${path.relative(FRONTEND, BASELINE)}: review and commit it` });
    // The known problems, one per line: the follow-up notes of the PR that commits the baseline.
    console.log(`Baseline entries (follow-ups):\n${baselineNotes(baseline).join("\n")}`);
    return;
  }
  const baseline = JSON.parse(fs.readFileSync(BASELINE, "utf8"));
  const slack = baselineSlack(baseline, report);
  if (slack.length) console.log(`Better than e2e/phone-baseline.json (${slack.length}): the baseline can be tightened with UPDATE_PHONE_BASELINE=1, locally:\n${slack.join("\n")}`);
  const problems = compareToBaseline(baseline, report);
  expect(problems, `worse than e2e/phone-baseline.json:\n${problems.join("\n")}`).toEqual([]);
});
