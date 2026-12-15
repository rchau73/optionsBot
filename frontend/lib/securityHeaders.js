// Browser security headers on every monitor response (#980): pages, API
// routes, the 401 and the redirect to sign-in. One list, applied by proxy.js
// to every response it returns or lets through; next.config.mjs drops
// X-Powered-By. Docs: docs/sign-in.md "Security headers".
//
// The script policy (#1006): proxy.js makes a fresh nonce per request and
// puts the policy on the request too, where Next reads the nonce and adds it
// to its own scripts. A script the monitor did not send has no nonce: the
// browser refuses to run it.

/** Headers every response carries, besides Content-Security-Policy (contentSecurityPolicy). */
export const SECURITY_HEADERS = Object.freeze({
  // The same as frame-ancestors, for browsers that ignore it.
  "X-Frame-Options": "DENY",
  "X-Content-Type-Options": "nosniff",
  // The monitor's addresses (a bot, a page) never leave in a Referer header.
  "Referrer-Policy": "same-origin",
  "Permissions-Policy": "camera=(), microphone=(), geolocation=()",
});

/**
 * The policy's directives without a nonce (#980): no other site may frame the
 * monitor (clickjacking a Close or a Delete), load plugins, rebase relative
 * links or send a form elsewhere.
 */
export const BASE_POLICY = "frame-ancestors 'none'; object-src 'none'; base-uri 'self'; form-action 'self'";

/** A nonce as Next reads it from the policy (get-script-nonce-from-header.js). */
const NONCE_SOURCE = /'nonce-([A-Za-z0-9+/_-]+={0,2})'/;
/** 128 bits, base64: 24 characters with padding. */
const NONCE_BYTES = 16;
const NONCE_MIN_LENGTH = 22;

/** `next dev` only: React's development build evaluates code (call stacks); `next build` inlines NODE_ENV=production. */
export function isDevelopment(env = process.env) {
  return env.NODE_ENV === "development";
}

/** A fresh, unguessable nonce for one request (128 random bits, base64). */
export function newNonce() {
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(NONCE_BYTES));
  return Buffer.from(bytes).toString("base64");
}

/**
 * The Content-Security-Policy for one request: today's directives, then
 * scripts only from the monitor with this request's nonce (and the scripts
 * those load: strict-dynamic), and connections (fetch, the dev server's
 * socket) to the monitor only. Never 'unsafe-inline'; 'unsafe-eval' only
 * under `next dev`.
 */
export function contentSecurityPolicy(nonce, { development = isDevelopment() } = {}) {
  const script = ["'self'", `'nonce-${nonce}'`, "'strict-dynamic'"];
  if (development) script.push("'unsafe-eval'");
  return `${BASE_POLICY}; script-src ${script.join(" ")}; connect-src 'self'`;
}

/** The reset page's token is in its URL: no Referer at all, even same-origin (#307). */
const NO_REFERRER_PAGES = new Set(["/reset"]);

/** What a response to `pathname` must carry: the list, the policy with `nonce`, plus no-store on /api. */
export function securityHeadersFor(pathname, nonce) {
  const headers = { "Content-Security-Policy": contentSecurityPolicy(nonce), ...SECURITY_HEADERS };
  if (NO_REFERRER_PAGES.has(pathname)) headers["Referrer-Policy"] = "no-referrer";
  if (isApi(pathname)) headers["Cache-Control"] = "no-store";
  return headers;
}

function isApi(pathname) {
  return pathname === "/api" || pathname.startsWith("/api/");
}

/**
 * Sets the headers on `response` and returns it.
 * On a pass-through response (NextResponse.next()) Next puts these on the
 * outgoing response before the route runs, and a route's header of the same
 * name is then not added: the proxy's value wins. So an /api route's own
 * Cache-Control is replaced by plain no-store (every route sets no-store
 * today); a route that needs more directives is handled here, not in the route.
 */
export function withSecurityHeaders(response, pathname, nonce) {
  for (const [name, value] of Object.entries(securityHeadersFor(pathname, nonce))) {
    response.headers.set(name, value);
  }
  return response;
}

/** The nonce in a policy's script-src, or null. */
export function nonceOf(policy) {
  const scriptSrc = (policy ?? "").split(";").map((d) => d.trim()).find((d) => d.startsWith("script-src"));
  return scriptSrc?.match(NONCE_SOURCE)?.[1] ?? null;
}

/**
 * The problems of one response's headers: "<path>: <header> missing" or
 * "<path>: <header> is '<got>', want '<want>'", plus X-Powered-By when set.
 * The policy is compared with the one its own nonce gives (a nonce changes per
 * request), after checking the nonce is there and long enough.
 * Empty when all is well. `headers` is a Headers object or a plain object
 * with lower-case names (Playwright's response.headers()).
 */
export function headerProblems(pathname, headers) {
  const get = (name) => (typeof headers.get === "function" ? headers.get(name) : headers[name.toLowerCase()]) ?? null;
  const problems = [];
  const nonce = nonceOf(get("Content-Security-Policy"));
  if (get("Content-Security-Policy") != null && nonce == null) {
    problems.push(`${pathname}: Content-Security-Policy has no script-src nonce`);
  } else if (nonce != null && nonce.length < NONCE_MIN_LENGTH) {
    problems.push(`${pathname}: Content-Security-Policy nonce is ${nonce.length} characters, want ${NONCE_MIN_LENGTH} or more`);
  }
  for (const [name, want] of Object.entries(securityHeadersFor(pathname, nonce ?? ""))) {
    const got = get(name);
    if (got == null) problems.push(`${pathname}: ${name} missing`);
    else if (got !== want && !(name === "Content-Security-Policy" && nonce == null)) {
      problems.push(`${pathname}: ${name} is '${got}', want '${want}'`);
    }
  }
  if (get("X-Powered-By") != null) problems.push(`${pathname}: X-Powered-By present`);
  return problems;
}
