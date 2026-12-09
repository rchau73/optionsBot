// Script-policy violations seen by the browser (#1006), for e2e/headers.spec.js.
// watchPolicy (Playwright) records every `securitypolicyviolation` event of a
// page, across navigations; the pure helpers below word them and read a page's
// scripts, and are tested by Jest (__tests__/security-headers.test.js).

/**
 * One violation in words: "<page path>: <directive> blocked <source>", the
 * source being the blocked URL, or "an inline script"/"eval" as the browser
 * names them.
 */
export function violationText(v) {
  let where = v.documentURI ?? "";
  try {
    const u = new URL(where);
    if (u.protocol === "http:" || u.protocol === "https:") where = u.pathname + u.search;
  } catch {
    // not a URL: keep it as the browser gave it
  }
  const blocked = { inline: "an inline script", eval: "eval", "": "an unnamed source" }[v.blockedURI ?? ""] ?? v.blockedURI;
  const sample = v.sample ? ` ("${String(v.sample).slice(0, 40)}")` : "";
  return `${where}: ${v.effectiveDirective || v.violatedDirective} blocked ${blocked}${sample}`;
}

/**
 * The <script> tags of an HTML page that lack `nonce` (the nonce the policy
 * gave): each as its first 80 characters. Empty when every script carries it.
 */
export function scriptsWithoutNonce(html, nonce) {
  const tags = html.match(/<script\b[^>]*>/gi) ?? [];
  return tags.filter((tag) => !tag.includes(`nonce="${nonce}"`)).map((tag) => tag.slice(0, 80));
}

/** How long a violation report may take to cross from the page once its scripts ran. */
export const REPORT_SETTLE_MS = 250;

/**
 * Waits until the page now shown made its own first /api request (every
 * signed-in page polls a bot or the bell), which only its scripts can send:
 * the resource entries are the current document's, so a poll of the page
 * before does not count. Then a short settle for a violation report.
 */
export async function scriptsRan(page, what) {
  // page.evaluate, not waitForFunction: it runs outside the page's script policy.
  const apiRequested = () => page.evaluate(() => performance.getEntriesByType("resource").some((e) => new URL(e.name).pathname.startsWith("/api/")));
  const deadline = Date.now() + 30_000;
  while (!(await apiRequested())) {
    if (Date.now() > deadline) throw new Error(`${what}: the page's scripts sent no /api request in 30 s`);
    await page.waitForTimeout(100);
  }
  await page.waitForTimeout(REPORT_SETTLE_MS);
}

/**
 * Records every policy violation on `page` (and on the pages it navigates
 * to) into the returned array, in words. The listener is added by Playwright
 * before any page script, outside the page's policy.
 */
export async function watchPolicy(page) {
  const seen = [];
  await page.exposeFunction("__reportPolicyViolation", (v) => {
    seen.push(violationText(v));
  });
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (e) => {
      window.__reportPolicyViolation({
        documentURI: e.documentURI,
        blockedURI: e.blockedURI,
        effectiveDirective: e.effectiveDirective,
        violatedDirective: e.violatedDirective,
        sample: e.sample,
      });
    });
  });
  return seen;
}
