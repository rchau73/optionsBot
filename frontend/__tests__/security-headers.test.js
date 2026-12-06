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
import { headerProblems, SECURITY_HEADERS, securityHeadersFor, withSecurityHeaders } from "@/lib/securityHeaders";
import { sessionCookie, useTestAuth } from "@/test/auth";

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

describe("headerProblems names the path and the header", () => {
  test("a missing header", () => {
    const h = new Headers(securityHeadersFor("/"));
    h.delete("X-Frame-Options");
    expect(headerProblems("/", h)).toEqual(["/: X-Frame-Options missing"]);
  });

  test("a wrong value, a missing no-store and X-Powered-By", () => {
    const h = { ...Object.fromEntries(Object.entries(securityHeadersFor("/api/x")).map(([k, v]) => [k.toLowerCase(), v])) };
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
    expect(securityHeadersFor("/")).not.toHaveProperty("Cache-Control");
    expect(securityHeadersFor("/apiary")).not.toHaveProperty("Cache-Control");
    expect(securityHeadersFor("/api")).toHaveProperty("Cache-Control", "no-store");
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
    const res = withSecurityHeaders(new Response(null, { headers: { "Cache-Control": "private, max-age=60" } }), "/api/a");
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
  test("is the issue's list, word for word", () => {
    expect(SECURITY_HEADERS).toEqual({
      "Content-Security-Policy": "frame-ancestors 'none'; object-src 'none'; base-uri 'self'; form-action 'self'",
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
