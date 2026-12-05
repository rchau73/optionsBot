// The phone check's analytics data (#925): what the two admin Analytics routes
// answer in the browser during `npm run test:phone`, so the Analytics page's
// usage cards and the Delivery topic's tiles and release train render and are
// measured. The demo bots serve no analytics and the monitor runs without
// ANALYTICS_SALT (nothing is collected; the consent notice still shows, since
// the throwaway admin has never answered, #990), so the spec
// answers these two routes itself (phone.spec.js serveAnalytics); nothing is
// read from a file or an environment.
//
// Deterministic: fixed weeks and times, built from the Jest fixtures of the
// same reports (test/usageReport.js, test/doraReport.js, in the shapes
// cmd/usage and cmd/dora write: frontend/docs/analytics.md). Counts,
// percentages, hours and ISO times only: no name, amount, token or personal
// data — __tests__/phone-check.test.jsx checks it (fixtureLeaks).
import { doraReport } from "../test/doraReport.js";
import { usageReport } from "../test/usageReport.js";

const WEEK = "2026-W44";
const WRITTEN_AT = "2026-11-02T06:00:00Z";

/** GET /api/admin/analytics?env=stable: the usage report of the week, as the route answers it. */
export const USAGE_ANSWER = {
  env: "stable",
  envs: ["stable", "mvp"],
  current_week: WEEK,
  off: false,
  weeks: ["2026-W43", WEEK],
  week: WEEK,
  // The source file's path is the relative one: a machine's home folder is personal.
  report: usageReport(WEEK, {
    source: { file: "data/monitor/events.jsonl", missing: false, lines: 420, accepted: 410, rejected: { property: 10 }, rejected_total: 10 },
  }),
  file: `${WEEK}.json`,
  written_at: WRITTEN_AT,
  consent: null,
};

/** GET /api/admin/analytics/delivery: the delivery (DORA) report, as the route answers it. */
export const DELIVERY_ANSWER = {
  report: doraReport(),
  file: "dora.json",
  written_at: "2026-10-29T06:00:00Z",
};

/** The two routes by their path: the spec answers a request whose path is one of these. */
export const ANALYTICS_ROUTES = {
  "/api/admin/analytics": USAGE_ANSWER,
  "/api/admin/analytics/delivery": DELIVERY_ANSWER,
};

// Keys that would carry a person or money, and values that look like one.
// Whole words of a snake_case key ("margin_balance", not "rebalance").
const LEAK_KEY = /(^|_)(name|username|user_?id|email|password|token|secret|salt|amount|usd|equity|balance|pnl|premium|ip)(_|$)/i;
const LEAK_VALUE = [
  ["an email", /[^\s@]+@[^\s@]+\.[a-z]{2,}/i],
  ["an @mention", /(^|\s)@[a-z0-9-]{2,}/i],
  ["a home folder", /\/(home|Users)\//],
  ["a money amount", /[$€£]\s?\d|\d\s?(USD|BTC|ETH|USDC)\b/],
  ["a token-like string", /[A-Za-z0-9_-]{32,}/],
];

/**
 * Every place in `value` that could leak a person, an amount or a secret, one
 * line each ("report.source.file: a home folder"); [] when none. Keys are
 * checked by name, strings by what they look like.
 */
export function fixtureLeaks(value, at = "") {
  if (Array.isArray(value)) return value.flatMap((v, i) => fixtureLeaks(v, `${at}[${i}]`));
  if (value && typeof value === "object") {
    return Object.entries(value).flatMap(([k, v]) => {
      const where = at ? `${at}.${k}` : k;
      return [...(LEAK_KEY.test(k) ? [`${where}: a key named like personal or money data`] : []), ...fixtureLeaks(v, where)];
    });
  }
  if (typeof value !== "string") return [];
  return LEAK_VALUE.filter(([, re]) => re.test(value)).map(([what]) => `${at}: ${what}`);
}
