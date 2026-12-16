// The WebKit pass (#1018): iPhone Safari draws with WebKit, the phone check
// with Chromium. This pass opens every page the check measures and every
// content state (e2e/contentStates.js) in WebKit at 360 × 800 and 390 × 844
// and writes e2e/webkit-report.json (git-ignored): page overflow, controls
// under 44 px, form fields under 16 px (iOS zooms on focus) and clipped text,
// its findings apart from Chromium's. Report-only: no finding fails it, and
// nothing is compared with e2e/phone-baseline.json. A screen that does not
// render is listed with the reason. It runs only with PHONE_WEBKIT=1
// (`npm run test:phone:webkit`, a local run: frontend/docs/testing.md "WebKit pass").
// Any write to /api no route answers still fails it, as in the Chromium run.
import fs from "node:fs";
import path from "node:path";
import { guardApiWrites, measureAtStateWidths, measureContentStates, withRoutes } from "./contentStates.js";
import { expect, test } from "./fixtures.js";
import { ANALYTICS_ROUTE, TARGET_SETUP, openPage } from "./pageTargets.js";
import { ANALYTICS_CARDS, viewportPages } from "./phone.js";
import { STATE_WIDTHS, measuredState, notRenderedState, phoneStatesReport } from "./phoneStates.js";

const FRONTEND = process.env.PHONE_FRONTEND_DIR;
const REPORT = path.join(FRONTEND, "e2e", "webkit-report.json");
const SHOTS = path.join(FRONTEND, "test-results", "phone");

// As in the Chromium run (e2e/pageTargets.js): Analytics on its fixed fixture,
// the routes and the element each TARGET_SETUP page waits for.
const routesOf = (target) => [...(ANALYTICS_CARDS[target.name] ? [ANALYTICS_ROUTE] : []), ...(TARGET_SETUP[target.name]?.routes ?? [])];

// One page of viewportPages() at both widths, or why it did not render: openPage
// fails naming a missing <main>, Analytics card, assistant panel or TARGET_SETUP element.
async function measurePageTarget(page, target) {
  try {
    return await withRoutes(page, routesOf(target), async () => {
      await page.setViewportSize({ width: STATE_WIDTHS[0].width, height: STATE_WIDTHS[0].height });
      await openPage(page, target);
      return measuredState(`page ${target.path}`, target.path, await measureAtStateWidths(page, `webkit-${target.name}`, SHOTS));
    });
  } catch (err) {
    return notRenderedState(`page ${target.path}`, target.path, err);
  }
}

test("WebKit pass: every page and content state at 360 and 390 px, report-only", async ({ page, browser }) => {
  test.setTimeout(1_200_000);
  fs.mkdirSync(SHOTS, { recursive: true });
  const guard = await guardApiWrites(page);
  guard.on = true; // nothing here sends a write the spec does not answer
  const screens = {};
  for (const target of viewportPages().filter((t) => !t.signedOut)) screens[target.name] = await measurePageTarget(page, target);
  Object.assign(screens, await measureContentStates(page, { shots: SHOTS, prefix: "webkit-state-", guard }));
  // Sign in and Set a new password: what a signed-out person sees, in a fresh context.
  const { baseURL, colorScheme } = test.info().project.use;
  const signedOut = await browser.newContext({ baseURL, colorScheme });
  try {
    const fresh = await signedOut.newPage();
    for (const target of viewportPages().filter((t) => t.signedOut)) screens[target.name] = await measurePageTarget(fresh, target);
  } finally {
    await signedOut.close();
  }
  guard.on = false;

  const report = phoneStatesReport("webkit", screens, new Date().toISOString());
  fs.writeFileSync(REPORT, `${JSON.stringify(report, null, 2)}\n`);
  console.log(`WebKit pass: ${report.measured} screens measured, ${report.not_rendered.length} did not render; findings in ${path.relative(FRONTEND, REPORT)}`);
  for (const s of report.not_rendered) console.log(`  not rendered: ${s.name}: ${s.reason}`);
  expect(guard.unanswered, `the WebKit pass sent writes no route answers (refused, nothing reached a bot):\n${guard.unanswered.join("\n")}`).toEqual([]);
});
