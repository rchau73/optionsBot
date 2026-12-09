// Phone data use (#1029), report-only: each menu page at 360 px, its
// requests and response bytes over DATA_USE_WINDOWS_MS: a minute visible, then
// 15 s hidden (the page told it is hidden by a visibilitychange: headless
// Chromium keeps every tab visible). The pages are opened side by side, one
// tab each in the signed-in context, and counted over the same windows, so the
// run takes about two minutes whatever the number of pages.
// Writes e2e/data-use-report.json (git-ignored) and prints the ranking for
// docs/product/responsive-a11y-baseline.md. It fails only when a page sends a
// bot data request while hidden (the monitor's pollers pause then: lib/poll.js)
// or a page does not open.
import fs from "node:fs";
import path from "node:path";
import { test, expect } from "./fixtures.js";
import { openPage } from "./pageTargets.js";
import { DATA_USE_STATES, DATA_USE_VIEWPORT, dataUsePages, dataUseReport, dataUseSample, dataUseTable, dataUseWindowsMs, summariseDataUse } from "./dataUse.js";

const FRONTEND = process.env.PHONE_FRONTEND_DIR;
const REPORT = path.join(FRONTEND, "e2e", "data-use-report.json");
const WINDOWS_MS = dataUseWindowsMs(Boolean(process.env.CI)); // CI: a 10 s visible window

// Tells the page it is hidden, as a phone does when the browser goes to the background.
async function hidePage(page) {
  await page.evaluate(() => {
    Object.defineProperty(document, "visibilityState", { configurable: true, get: () => "hidden" });
    Object.defineProperty(document, "hidden", { configurable: true, get: () => true });
    document.dispatchEvent(new Event("visibilitychange"));
  });
}

// A tab whose finished responses are counted while `counting` holds an array.
function countedTab(page) {
  const tab = { page, counting: null };
  page.on("requestfinished", (request) => {
    tab.counting?.push(request.sizes().then((sizes) => dataUseSample(request.url(), sizes), () => dataUseSample(request.url(), null)));
  });
  page.on("requestfailed", (request) => {
    tab.counting?.push(Promise.resolve(dataUseSample(request.url(), null)));
  });
  return tab;
}

test("data use: every menu page's requests and bytes at 360 px, visible and hidden", async ({ page }) => {
  const pages = dataUsePages();
  test.setTimeout(180_000 + pages.length * 45_000);
  const tabs = {};
  for (const target of pages) {
    const tabPage = await page.context().newPage();
    await tabPage.setViewportSize(DATA_USE_VIEWPORT);
    await openPage(tabPage, { ...target, assistant: false, signedOut: false });
    tabs[target.name] = countedTab(tabPage);
  }
  await page.close(); // the sign-in tab would poll the overview the whole time

  const measured = Object.fromEntries(pages.map((t) => [t.name, {}]));
  for (const state of DATA_USE_STATES) {
    if (state === "hidden") {
      for (const tab of Object.values(tabs)) await hidePage(tab.page);
      await tabs[pages[0].name].page.waitForTimeout(2000); // reads already on the wire end; they are not counted
    }
    for (const tab of Object.values(tabs)) tab.counting = [];
    await tabs[pages[0].name].page.waitForTimeout(WINDOWS_MS[state]);
    for (const [name, tab] of Object.entries(tabs)) {
      const counted = tab.counting;
      tab.counting = null;
      measured[name][state] = summariseDataUse(await Promise.all(counted), WINDOWS_MS[state]);
    }
  }
  for (const tab of Object.values(tabs)) await tab.page.close();

  const report = dataUseReport(measured, new Date().toISOString(), WINDOWS_MS);
  fs.writeFileSync(REPORT, `${JSON.stringify(report, null, 2)}\n`);
  console.log(`Data use per menu page (visible ${report.window_sec.visible} s, hidden ${report.window_sec.hidden} s, ${report.viewport}), heaviest first:\n${dataUseTable(report).join("\n")}`);
  const leaks = Object.entries(measured).filter(([, p]) => p.hidden.bot_requests > 0).map(([name, p]) => `${name}: ${p.hidden.bot_requests} bot data request(s) while hidden`);
  expect(leaks, "a hidden page kept reading the bots (lib/poll.js pollWhileVisible)").toEqual([]);
});
