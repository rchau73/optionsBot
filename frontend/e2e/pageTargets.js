// How a page of viewportPages() is opened and known to be on screen, shared by
// the Chromium run (e2e/phone.spec.js) and the WebKit pass (e2e/webkit.spec.js,
// #1018), so a page whose content never shows fails the same check in both.
import { ANALYTICS_ROUTES } from "./analyticsFixture.js";
import { ACTION_TIMEOUT, REFUSED } from "./contentStates.js";
import { expect } from "./fixtures.js";
import { NOTIFICATION_ITEMS, NOTIFICATIONS_VIEW } from "./notificationsFixture.js";
import { ANALYTICS_CARDS, missingCards, pagePathname } from "./phone.js";

// The admin Analytics routes answer the fixed analytics fixture (#925), so the
// usage cards, the DORA tiles and the release train render and are measured.
// Only in this browser: the monitor itself keeps analytics off.
export const ANALYTICS_ROUTE = [
  (url) => Object.hasOwn(ANALYTICS_ROUTES, url.pathname),
  (route) => route.fulfill({ json: ANALYTICS_ROUTES[new URL(route.request().url()).pathname], headers: { "Cache-Control": "no-store" } }),
];

// The bell's list (e2e/notificationsFixture.js): every GET and POST gets the fixed view.
export const NOTIFICATION_ROUTES =[["**/api/notifications**", (route) => route.fulfill({ json: NOTIFICATIONS_VIEW, headers: { "Cache-Control": "no-store" } })]];

// The consent notice shows while the answer is "never asked" (the throwaway admin's own answer too, #990);
// told so here, whatever the user database holds, while the overview is measured; an answer is refused, nothing is saved.
const CONSENT_ROUTES = [
  ["**/api/consent", (route) => (route.request().method() === "GET" ? route.fulfill({ json: { consent: null }, headers: { "Cache-Control": "no-store" } }) : route.fulfill(REFUSED))],
];

// A page measured with routes of its own (#990), and the element that shows its state is on screen.
export const TARGET_SETUP = {
  notifications: { routes: NOTIFICATION_ROUTES, shown: (page) => page.getByText(NOTIFICATION_ITEMS[0].title).first() },
  overview: { routes: CONSENT_ROUTES, shown: (page) => page.locator("#consent-notice-title") },
};

// A page is rendered: the URL stayed on it (not sent to sign-in, nor an admin
// page sent away), its <main> is shown, the Analytics pages' cards are on
// screen, the assistant is open on its page, and the TARGET_SETUP element shows.
// A query (?topic=delivery) is kept.
export async function openPage(page, target) {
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
    await page.getByRole("button", { name: "Ask", exact: true }).click({ timeout: ACTION_TIMEOUT });
    await expect(page.getByLabel("Assistant", { exact: true }).first()).toBeVisible({ timeout: ACTION_TIMEOUT });
  }
  const shown = TARGET_SETUP[target.name]?.shown;
  if (shown) await expect(shown(page), `${target.name}: its state is not on screen`).toBeVisible({ timeout: 30_000 });
}
