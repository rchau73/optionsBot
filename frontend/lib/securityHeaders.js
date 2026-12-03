// Browser security headers on every monitor response (#980): pages, API
// routes, the 401 and the redirect to sign-in. One list, applied by proxy.js
// to every response it returns or lets through; next.config.mjs drops
// X-Powered-By. Docs: docs/sign-in.md "Security headers".

/** Headers every response carries. */
export const SECURITY_HEADERS = Object.freeze({
  // No other site may frame the monitor (clickjacking a Close or a Delete),
  // load plugins, rebase relative links or send a form elsewhere.
  "Content-Security-Policy": "frame-ancestors 'none'; object-src 'none'; base-uri 'self'; form-action 'self'",
  // The same for browsers that ignore frame-ancestors.
  "X-Frame-Options": "DENY",
  "X-Content-Type-Options": "nosniff",
  // The monitor's addresses (a bot, a page) never leave in a Referer header.
  "Referrer-Policy": "same-origin",
  "Permissions-Policy": "camera=(), microphone=(), geolocation=()",
});

/** The reset page's token is in its URL: no Referer at all, even same-origin (#307). */
const NO_REFERRER_PAGES = new Set(["/reset"]);

/** What a response to `pathname` must carry: the list, plus no-store on /api. */
export function securityHeadersFor(pathname) {
  const headers = { ...SECURITY_HEADERS };
  if (NO_REFERRER_PAGES.has(pathname)) headers["Referrer-Policy"] = "no-referrer";
  if (isApi(pathname)) headers["Cache-Control"] = "no-store";
  return headers;
}

function isApi(pathname) {
  return pathname === "/api" || pathname.startsWith("/api/");
}

/**
 * Sets the headers on `response` and returns it. A Cache-Control the
 * response already has keeps its directives: no-store is added, never
 * replacing a stricter one (e.g. "no-store, private").
 */
export function withSecurityHeaders(response, pathname) {
  for (const [name, value] of Object.entries(securityHeadersFor(pathname))) {
    if (name === "Cache-Control") {
      response.headers.set(name, mergeNoStore(response.headers.get(name)));
    } else {
      response.headers.set(name, value);
    }
  }
  return response;
}

/** `current` with no-store in it ("no-store" when there is none). */
export function mergeNoStore(current) {
  const directives = (current ?? "").split(",").map((d) => d.trim()).filter(Boolean);
  if (directives.some((d) => d.toLowerCase() === "no-store")) return directives.join(", ");
  // no-store makes caching directives moot; keep the rest (private, …).
  const kept = directives.filter((d) => !/^(public|max-age|s-maxage|immutable|stale-)/i.test(d));
  return ["no-store", ...kept].join(", ");
}

/**
 * The problems of one response's headers: "<path>: <header> missing" or
 * "<path>: <header> is '<got>', want '<want>'", plus X-Powered-By when set.
 * Empty when all is well. `headers` is a Headers object or a plain object
 * with lower-case names (Playwright's response.headers()).
 */
export function headerProblems(pathname, headers) {
  const get = (name) => (typeof headers.get === "function" ? headers.get(name) : headers[name.toLowerCase()]) ?? null;
  const problems = [];
  for (const [name, want] of Object.entries(securityHeadersFor(pathname))) {
    const got = get(name);
    if (got == null) problems.push(`${pathname}: ${name} missing`);
    else if (name === "Cache-Control" ? !/(^|,)\s*no-store\s*(,|$)/i.test(got) : got !== want) {
      problems.push(`${pathname}: ${name} is '${got}', want '${want}'`);
    }
  }
  if (get("X-Powered-By") != null) problems.push(`${pathname}: X-Powered-By present`);
  return problems;
}
