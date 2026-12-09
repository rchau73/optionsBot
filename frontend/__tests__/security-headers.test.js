/**
 * @jest-environment node
 */
// Browser security headers on every monitor response (#980): proxy.js sets
// lib/securityHeaders.js's list on every response it returns or lets through.
// The built server is checked by e2e/headers.spec.js (npm run test:phone).
import fs from "node:fs";
import path from "node:path";
import { NextRequest } from "next/server";
import { proxy } from "@/proxy";
import { ADMIN_PAGES, menuItems } from "@/lib/menu";
import {
  BASE_POLICY,
  contentSecurityPolicy,
  headerProblems,
  isDevelopment,
  newNonce,
  nonceOf,
  SECURITY_HEADERS,
  securityHeadersFor,
  withSecurityHeaders,
} from "@/lib/securityHeaders";
import { sessionCookie, useTestAuth } from "@/test/auth";
import { scriptsWithoutNonce, violationText } from "../e2e/csp.js";

const ORIGIN = "http://localhost:3100";

beforeEach(() => {
  useTestAuth();
});

async function through(p, { cookie, method = "GET" } = {}) {
  const request = new NextRequest(`${ORIGIN}${p}`, { method, headers: cookie ? { cookie } : {} });
  return proxy(request);
}

/** Every page of the menu, the admin pages included. */
function menuPaths() {
  const paths = [...menuItems("/").map((i) => i.href), ...ADMIN_PAGES.map((p) => p.href ?? p.path)];
  return [...new Set(paths.filter(Boolean).map((h) => h.split("?")[0]))];
}

describe("Scenario: every response carries the headers", () => {
  test("every menu page, signed in", async () => {
    const cookie = await sessionCookie();
    const paths = menuPaths();
    expect(paths.length).toBeGreaterThan(3);
    for (const p of paths) {
      const res = await through(p, { cookie });
      expect(res.headers.get("x-middleware-next")).toBe("1");
      expect(headerProblems(p, res.headers)).toEqual([]);
    }
  });

  test("the sign-in page, signed out", async () => {
    const res = await through("/login");
    expect(headerProblems("/login", res.headers)).toEqual([]);
  });

  test("the reset page keeps no-referrer", async () => {
    const res = await through("/reset");
    expect(res.headers.get("Referrer-Policy")).toBe("no-referrer");
    expect(headerProblems("/reset", res.headers)).toEqual([]);
  });

  test("an API answer let through with a session, with no-store", async () => {
    const res = await through("/api/bots", { cookie: await sessionCookie() });
    expect(res.headers.get("x-middleware-next")).toBe("1");
    expect(res.headers.get("Cache-Control")).toBe("no-store");
    expect(headerProblems("/api/bots", res.headers)).toEqual([]);
  });

  test("a public API route (sign-in)", async () => {
    const res = await through("/api/auth/login", { method: "POST" });
    expect(headerProblems("/api/auth/login", res.headers)).toEqual([]);
  });

  test("a 401 without a session keeps its own headers", async () => {
    const res = await through("/api/bots");
    expect(res.status).toBe(401);
    expect(res.headers.get("x-monitor-session")).toBe("required");
    expect(headerProblems("/api/bots", res.headers)).toEqual([]);
  });

  test("the redirect to sign-in", async () => {
    const res = await through("/positions");
    expect(res.status).toBeGreaterThanOrEqual(300);
    expect(res.status).toBeLessThan(400);
    expect(res.headers.get("location")).toContain("/login?next=");
    expect(headerProblems("/positions", res.headers)).toEqual([]);
  });

  test("the redirect away from sign-in when signed in", async () => {
    const res = await through("/login", { cookie: await sessionCookie() });
    expect(res.headers.get("location")).toBe(`${ORIGIN}/`);
    expect(headerProblems("/login", res.headers)).toEqual([]);
  });

  test("the 500 of a monitor without AUTH_SECRET", async () => {
    delete process.env.AUTH_SECRET;
    const res = await through("/api/bots");
    expect(res.status).toBe(500);
    expect(headerProblems("/api/bots", res.headers)).toEqual([]);
  });
});

describe("Scenario: every page carries the script policy (#1006)", () => {
  test("script-src with a nonce that differs between two requests, on the response and the request", async () => {
    const cookie = await sessionCookie();
    const a = await through("/positions", { cookie });
    const b = await through("/positions", { cookie });
    const na = nonceOf(a.headers.get("Content-Security-Policy"));
    const nb = nonceOf(b.headers.get("Content-Security-Policy"));
    expect(na).toMatch(/^[A-Za-z0-9+/]{22}==$/);
    expect(nb).not.toBe(na);
    // Next reads the nonce from the request's own policy: the same one, on the request let through.
    expect(a.headers.get("x-middleware-request-content-security-policy")).toBe(a.headers.get("Content-Security-Policy"));
    // No x-nonce: nothing reads it (Next takes the nonce from the policy, review of #1013).
    expect(a.headers.get("x-middleware-request-x-nonce")).toBeNull();
  });

  test("the signed-out pages get a nonce on the request too", async () => {
    for (const p of ["/login", "/reset"]) {
      const res = await through(p);
      const nonce = nonceOf(res.headers.get("Content-Security-Policy"));
      expect(nonce).not.toBeNull();
      expect(res.headers.get("x-middleware-request-content-security-policy")).toBe(res.headers.get("Content-Security-Policy"));
    }
  });

  test("a redirect and a 401 carry a policy, though nothing renders", async () => {
    for (const p of ["/positions", "/api/bots"]) {
      expect(nonceOf((await through(p)).headers.get("Content-Security-Policy"))).not.toBeNull();
    }
  });

  test("the policy, word for word", () => {
    expect(contentSecurityPolicy("abc", { development: false })).toBe(
      "frame-ancestors 'none'; object-src 'none'; base-uri 'self'; form-action 'self'; script-src 'self' 'nonce-abc' 'strict-dynamic'; connect-src 'self'",
    );
  });

  test("newNonce is 128 random bits, never twice the same", () => {
    const seen = new Set(Array.from({ length: 50 }, () => newNonce()));
    expect(seen.size).toBe(50);
    for (const n of seen) expect(Buffer.from(n, "base64")).toHaveLength(16);
  });
});

describe("Scenario: no unsafe sources in production", () => {
  const unsafe = /'unsafe-inline'|'unsafe-eval'/;
  const saved = process.env.NODE_ENV;
  afterEach(() => {
    process.env.NODE_ENV = saved;
  });

  test.each(["production", "test", undefined])("NODE_ENV=%s: script-src has neither unsafe-inline nor unsafe-eval", (env) => {
    if (env === undefined) delete process.env.NODE_ENV;
    else process.env.NODE_ENV = env;
    expect(contentSecurityPolicy(newNonce())).not.toMatch(unsafe);
    expect(securityHeadersFor("/", "n")["Content-Security-Policy"]).not.toMatch(unsafe);
  });

  test("the development exception is unsafe-eval under next dev only, never unsafe-inline", () => {
    expect(isDevelopment({ NODE_ENV: "development" })).toBe(true);
    expect(isDevelopment({ NODE_ENV: "production" })).toBe(false);
    expect(isDevelopment({})).toBe(false);
    const dev = contentSecurityPolicy("abc", { development: true });
    expect(dev).toContain("script-src 'self' 'nonce-abc' 'strict-dynamic' 'unsafe-eval';");
    expect(dev).not.toContain("'unsafe-inline'");
  });

  test("the proxy under NODE_ENV=production sends no unsafe source", async () => {
    process.env.NODE_ENV = "production";
    const res = await through("/login");
    expect(res.headers.get("Content-Security-Policy")).not.toMatch(unsafe);
  });

  test("headerProblems flags a policy with unsafe-eval (a dev build served as production)", () => {
    const h = new Headers(securityHeadersFor("/", "A".repeat(22) + "=="));
    h.set("Content-Security-Policy", contentSecurityPolicy("A".repeat(22) + "==", { development: true }));
    expect(headerProblems("/", h)).toHaveLength(1);
    expect(headerProblems("/", h)[0]).toMatch(/^\/: Content-Security-Policy is '.*'unsafe-eval'/);
  });
});

describe("the browser check's words for a violation (e2e/csp.js)", () => {
  test("names the page, the directive and the blocked source", () => {
    expect(violationText({ documentURI: "http://127.0.0.1:3290/positions?bot=btc", blockedURI: "inline", effectiveDirective: "script-src-elem", sample: "window.__injected = true;" })).toBe(
      '/positions?bot=btc: script-src-elem blocked an inline script ("window.__injected = true;")',
    );
    expect(violationText({ documentURI: "http://h/", blockedURI: "https://cdn.example/x.js", effectiveDirective: "script-src-elem" })).toBe("/: script-src-elem blocked https://cdn.example/x.js");
    expect(violationText({ documentURI: "http://h/login", blockedURI: "eval", violatedDirective: "script-src" })).toBe("/login: script-src blocked eval");
    expect(violationText({ documentURI: "about:blank", blockedURI: "", effectiveDirective: "connect-src" })).toBe("about:blank: connect-src blocked an unnamed source");
  });

  test("scriptsWithoutNonce lists each script tag lacking the page's nonce", () => {
    const html = '<script src="/_next/a.js" nonce="N1" async=""></script><script nonce="N1">self.x=1</script><script>evil()</script><script nonce="N2"></script>';
    expect(scriptsWithoutNonce(html, "N1")).toEqual(["<script>", '<script nonce="N2">']);
    expect(scriptsWithoutNonce("<p>no scripts</p>", "N1")).toEqual([]);
  });
});

describe("headerProblems names the path and the header", () => {
  const NONCE = "B".repeat(22) + "==";

  test("a missing header", () => {
    const h = new Headers(securityHeadersFor("/", NONCE));
    h.delete("X-Frame-Options");
    expect(headerProblems("/", h)).toEqual(["/: X-Frame-Options missing"]);
  });

  test("a missing policy", () => {
    const h = new Headers(securityHeadersFor("/", NONCE));
    h.delete("Content-Security-Policy");
    expect(headerProblems("/", h)).toEqual(["/: Content-Security-Policy missing"]);
  });

  test("a policy without a nonce (#980's) and one with a short nonce", () => {
    const h = new Headers(securityHeadersFor("/", NONCE));
    h.set("Content-Security-Policy", BASE_POLICY);
    expect(headerProblems("/", h)).toEqual(["/: Content-Security-Policy has no script-src nonce"]);
    h.set("Content-Security-Policy", contentSecurityPolicy("abc"));
    expect(headerProblems("/", h)).toEqual(["/: Content-Security-Policy nonce is 3 characters, want 22 or more"]);
  });

  test("a wrong value, a missing no-store and X-Powered-By", () => {
    const h = { ...Object.fromEntries(Object.entries(securityHeadersFor("/api/x", NONCE)).map(([k, v]) => [k.toLowerCase(), v])) };
    h["referrer-policy"] = "unsafe-url";
    h["cache-control"] = "max-age=60";
    h["x-powered-by"] = "Next.js";
    expect(headerProblems("/api/x", h)).toEqual([
      "/api/x: Referrer-Policy is 'unsafe-url', want 'same-origin'",
      "/api/x: Cache-Control is 'max-age=60', want 'no-store'",
      "/api/x: X-Powered-By present",
    ]);
  });

  test("pages are not asked for no-store", () => {
    expect(securityHeadersFor("/", NONCE)).not.toHaveProperty("Cache-Control");
    expect(securityHeadersFor("/apiary", NONCE)).not.toHaveProperty("Cache-Control");
    expect(securityHeadersFor("/api", NONCE)).toHaveProperty("Cache-Control", "no-store");
  });
});

/** Every route file under app/api, relative to app/api. */
function apiRouteFiles(dir = path.join(__dirname, "..", "app", "api"), rel = "") {
  const out = [];
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const r = rel ? `${rel}/${e.name}` : e.name;
    if (e.isDirectory()) out.push(...apiRouteFiles(path.join(dir, e.name), r));
    else if (/^route\.(js|jsx|ts|tsx)$/.test(e.name)) out.push(r);
  }
  return out;
}

describe("the proxy's no-store replaces a route's Cache-Control", () => {
  // On a pass-through response Next sends the proxy's header and drops the
  // route's of the same name: a route's other directives would be lost.
  test("withSecurityHeaders sets plain no-store on /api, whatever was there", () => {
    const res = withSecurityHeaders(new Response(null, { headers: { "Cache-Control": "private, max-age=60" } }), "/api/a", "n");
    expect(res.headers.get("Cache-Control")).toBe("no-store");
  });

  test("no API route sets a Cache-Control the proxy would silently replace", () => {
    const files = apiRouteFiles();
    expect(files.length).toBeGreaterThan(10);
    const other = [];
    for (const f of files) {
      const src = fs.readFileSync(path.join(__dirname, "..", "app", "api", f), "utf8");
      for (const m of src.matchAll(/["']Cache-Control["']\s*[:,]\s*["'`]([^"'`]*)["'`]/gi)) {
        if (m[1] !== "no-store") other.push(`app/api/${f}: Cache-Control '${m[1]}' (the proxy sends 'no-store'; handle it in lib/securityHeaders.js)`);
      }
    }
    expect(other).toEqual([]);
  });
});

describe("the list", () => {
  test("is the issue's list, word for word (the policy above, with its nonce)", () => {
    expect(BASE_POLICY).toBe("frame-ancestors 'none'; object-src 'none'; base-uri 'self'; form-action 'self'");
    expect(SECURITY_HEADERS).toEqual({
      "X-Frame-Options": "DENY",
      "X-Content-Type-Options": "nosniff",
      "Referrer-Policy": "same-origin",
      "Permissions-Policy": "camera=(), microphone=(), geolocation=()",
    });
  });

  test("next.config turns X-Powered-By off", () => {
    const config = fs.readFileSync(path.join(__dirname, "..", "next.config.mjs"), "utf8");
    expect(config).toMatch(/poweredByHeader:\s*false/);
  });
});
