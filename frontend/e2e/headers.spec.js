// Browser security headers on the built server (#980): `npm run test:phone`
// (this file runs beside phone.spec.js, on the same production build). Every
// menu page, the admin pages, sign-in, the reset page, an API answer, a file
// download, a 401 and the redirect to sign-in carry lib/securityHeaders.js's
// list; a failure names the path and the header.
// The script policy (#1006): every page's nonce differs per request and is on
// each of its scripts; every page signed in and out and every dialog opens with
// no policy violation (a failure names the page, the directive and the blocked
// source); an inline script without the nonce does not run.
import { request as playwrightRequest } from "@playwright/test";
import { ADMIN_PAGES, menuItems } from "../lib/menu.js";
import { headerProblems, nonceOf } from "../lib/securityHeaders.js";
import { scriptsWithoutNonce, watchPolicy } from "./csp.js";
import { DIALOGS, enableOrderDialogs, pathOf as dialogPagePath, REFUSED, serveAnalytics, withRoutes } from "./dialogs.js";
import { expect, test } from "./fixtures.js";
import { DIALOG_NAMES, DIALOG_VIEWPORTS, isApiWrite, viewportPages } from "./phone.js";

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

test("Scenario: every page carries the policy — a nonce that differs between two requests, on every script", async ({ page, baseURL }) => {
  const problems = [];
  const anon = await playwrightRequest.newContext({ baseURL });
  try {
    const signedIn = viewportPages().filter((t) => !t.signedOut && !t.assistant);
    const signedOut = viewportPages().filter((t) => t.signedOut);
    const fetches = [...signedIn.map((t) => [page.request, t.path]), ...signedOut.map((t) => [anon, t.path])];
    for (const [req, p] of fetches) {
      const [a, b] = [await req.get(p), await req.get(p)];
      const [na, nb] = [nonceOf(a.headers()["content-security-policy"]), nonceOf(b.headers()["content-security-policy"])];
      if (!na) {
        problems.push(`${p}: no script-src nonce`);
        continue;
      }
      if (na === nb) problems.push(`${p}: the same nonce on two requests`);
      if (/'unsafe-(inline|eval)'/.test(a.headers()["content-security-policy"])) problems.push(`${p}: an unsafe source in the production build`);
      // Next put the nonce on each of the page's scripts: none would run otherwise.
      for (const tag of scriptsWithoutNonce(await a.text(), na)) problems.push(`${p}: a script without the nonce: ${tag}`);
    }
  } finally {
    await anon.dispose();
  }
  expect(problems, problems.join("\n")).toEqual([]);
});

test("Scenario: the monitor still works — every page and dialog, no policy violation", async ({ page, browser, baseURL }) => {
  test.setTimeout(600_000);
  const violations = await watchPolicy(page);
  // While the dialogs are open any write to /api not answered by their routes (e2e/dialogs.js) is refused and fails the run.
  const unanswered = [];
  await page.route(
    (url) => url.pathname.startsWith("/api/"),
    (route) => {
      const req = route.request();
      if (!isApiWrite(req.method(), req.url())) return route.fallback();
      unanswered.push(`${req.method()} ${new URL(req.url()).pathname}`);
      return route.fulfill(REFUSED);
    },
  );
  await enableOrderDialogs(page);
  await serveAnalytics(page);

  // Every page signed in (the menu, the assistant opened, the admin pages, Notifications): rendered, its controls respond.
  for (const target of viewportPages().filter((t) => !t.signedOut)) {
    await page.goto(target.path);
    await expect(page.locator("main").first(), `${target.name}: no <main> rendered`).toBeVisible({ timeout: 30_000 });
    await page.waitForTimeout(1500); // hydration and the first poll of both demo bots
    if (target.assistant) {
      // A control responds only once the page's scripts ran: the assistant opens.
      await page.getByRole("button", { name: "Ask", exact: true }).click();
      await expect(page.getByLabel("Assistant", { exact: true }).first(), `${target.name}: the assistant did not open`).toBeVisible();
    }
  }
  await page.goto("/");
  await expect(page.locator("svg.recharts-surface").first(), "the Overview's charts did not draw").toBeVisible({ timeout: 30_000 });

  // Every dialog (phone.js DIALOG_NAMES, opened as the viewport check opens them) at 640 × 360, left with Escape.
  const vp = DIALOG_VIEWPORTS.find((v) => v.name === "landscape");
  for (const name of DIALOG_NAMES) {
    const { page: pageKey, ready, open, routes = [] } = DIALOGS[name];
    await withRoutes(page, routes, async () => {
      await page.setViewportSize({ width: vp.width, height: vp.height });
      await page.goto(dialogPagePath(pageKey));
      await expect(ready(page), `${name} dialog: its opener never showed on ${pageKey}`).toBeAttached({ timeout: 30_000 });
      await open(page);
      await expect(page.getByRole("dialog"), `${name} dialog did not open`).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(page.getByRole("dialog")).toHaveCount(0);
    });
  }

  // Signed out: sign-in (and signing in from it) and the reset page.
  const fresh = await browser.newContext({ baseURL });
  try {
    const anon = await fresh.newPage();
    violations.push(...(await watchSignedOut(anon)));
  } finally {
    await fresh.close();
  }

  await page.waitForTimeout(500); // a last report crossing from the page
  expect(unanswered, `writes no route answers (refused):\n${unanswered.join("\n")}`).toEqual([]);
  expect(violations, `policy violations (page: directive blocked source):\n${violations.join("\n")}`).toEqual([]);
});

/** Sign-in and the reset page signed out: rendered, the form responds, no violation. */
async function watchSignedOut(anon) {
  const seen = await watchPolicy(anon);
  for (const target of viewportPages().filter((t) => t.signedOut)) {
    await anon.goto(target.path);
    await expect(anon.locator("main").first(), `${target.name}: no <main> rendered`).toBeVisible({ timeout: 30_000 });
    await anon.waitForTimeout(1000);
  }
  // The sign-in form is React's: a wrong password is answered in the page, so its script ran.
  await anon.goto("/login");
  await anon.getByLabel("Username").fill("nobody-headers-check");
  await anon.getByLabel("Password", { exact: true }).fill("not-a-password-0");
  await anon.getByRole("button", { name: "Sign in" }).click();
  await expect(anon.getByRole("alert").first(), "sign-in did not answer a wrong password").toBeVisible({ timeout: 10_000 });
  await anon.waitForTimeout(500);
  return seen;
}

test("Scenario: an injected script — an inline script without the nonce does not run", async ({ page }) => {
  const violations = await watchPolicy(page);
  // The Overview's HTML as the server sent it (headers, policy and nonce kept), plus one inline script without the nonce.
  await page.route(
    (url) => url.pathname === "/",
    async (route) => {
      if (route.request().resourceType() !== "document") return route.fallback();
      const res = await route.fetch();
      const body = (await res.text()).replace("</body>", "<script>window.__injected = true;</script></body>");
      // The body is sent decoded: drop the encoding and length it was fetched with; the policy stays.
      const headers = { ...res.headers() };
      delete headers["content-encoding"];
      delete headers["content-length"];
      expect(nonceOf(headers["content-security-policy"]), "the page fetched without its policy").not.toBeNull();
      return route.fulfill({ status: res.status(), headers, body });
    },
  );
  await page.goto("/");
  // The monitor's own scripts ran: the assistant opens.
  await page.getByRole("button", { name: "Ask", exact: true }).click();
  await expect(page.locator('aside[aria-label="Assistant"]')).toBeVisible();
  expect(await page.evaluate(() => window.__injected ?? null)).toBeNull();
  await expect.poll(() => violations.join("\n")).toMatch(/^\/: script-src(-elem)? blocked an inline script/m);
});
