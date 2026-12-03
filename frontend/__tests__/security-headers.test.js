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
import { headerProblems, mergeNoStore, SECURITY_HEADERS, securityHeadersFor, withSecurityHeaders } from "@/lib/securityHeaders";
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

describe("no-store never weakens a route's Cache-Control", () => {
  test.each([
    [null, "no-store"],
    ["", "no-store"],
    ["no-store", "no-store"],
    ["private, no-store", "private, no-store"],
    ["NO-STORE, private", "NO-STORE, private"],
    ["public, max-age=600", "no-store"],
    ["private, max-age=60", "no-store, private"],
  ])("%p → %p", (current, want) => {
    expect(mergeNoStore(current)).toBe(want);
  });

  test("withSecurityHeaders keeps a route's stricter value", () => {
    const res = withSecurityHeaders(new Response(null, { headers: { "Cache-Control": "private, no-store" } }), "/api/a");
    expect(res.headers.get("Cache-Control")).toBe("private, no-store");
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
