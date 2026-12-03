// Browser security headers on the built server (#980): `npm run test:phone`
// (this file runs beside phone.spec.js, on the same production build). Every
// menu page, the admin pages, sign-in, the reset page, an API answer, a file
// download, a 401 and the redirect to sign-in carry lib/securityHeaders.js's
// list; a failure names the path and the header. Then the golden path still
// works: sign-in (the fixture), the Overview's charts and the assistant panel.
import { request as playwrightRequest } from "@playwright/test";
import { ADMIN_PAGES, menuItems } from "../lib/menu.js";
import { headerProblems } from "../lib/securityHeaders.js";
import { expect, test } from "./fixtures.js";

const pathOf = (href) => href.split("?")[0];

test("Scenario: every response carries the headers", async ({ page, baseURL }) => {
  const problems = [];
  const check = async (req, p, want) => {
    const res = await req.get(p, { maxRedirects: 0 });
    if (want) expect(res.status(), p).toBe(want);
    problems.push(...headerProblems(pathOf(p), res.headers()));
    return res;
  };

  // Signed in: the menu pages, the admin pages, API answers and a download.
  const pages = [...menuItems("/").map((i) => i.href), ...ADMIN_PAGES.map((i) => i.href)];
  for (const p of new Set(pages.map(pathOf))) await check(page.request, p, 200);
  const status = await check(page.request, "/api/bots/btc/status", 200);
  // Exactly the proxy's value: it replaces a route's own Cache-Control.
  expect(status.headers()["cache-control"]).toBe("no-store");
  await check(page.request, "/api/bots", 200);
  const myData = await check(page.request, "/api/auth/my-data", 200);
  expect(myData.headers()["content-disposition"]).toMatch(/^attachment; filename="my-data-/);
  // An in-memory user database has no audit trail: the export answers 409, headers all the same.
  await check(page.request, "/api/admin/audit/export", 409);

  // Signed out: sign-in, the reset page, a 401 and the redirect to sign-in.
  const anon = await playwrightRequest.newContext({ baseURL });
  try {
    await check(anon, "/login", 200);
    const reset = await check(anon, "/reset", 200);
    expect(reset.headers()["referrer-policy"]).toBe("no-referrer");
    await check(anon, "/api/bots", 401);
    const redirect = await check(anon, "/positions");
    expect(redirect.status()).toBeGreaterThanOrEqual(300);
    expect(redirect.status()).toBeLessThan(400);
    expect(redirect.headers()["location"]).toContain("/login?next=");
  } finally {
    await anon.dispose();
  }

  expect(problems, problems.join("\n")).toEqual([]);
});

test("Scenario: nothing breaks — the Overview's charts and the assistant panel", async ({ page }) => {
  const blocked = [];
  page.on("console", (msg) => {
    if (msg.type() === "error" && /Content Security Policy|Refused to/i.test(msg.text())) blocked.push(msg.text());
  });
  await page.goto("/");
  await expect(page.locator("svg.recharts-surface").first()).toBeVisible({ timeout: 30_000 });
  await page.getByRole("button", { name: "Ask", exact: true }).click();
  await expect(page.locator('aside[aria-label="Assistant"]')).toBeVisible();
  expect(blocked, blocked.join("\n")).toEqual([]);
});
