/**
 * @jest-environment node
 */
// #1113: a fall in engagement or in the Needs you follow rate is one admin
// bell item and the Analytics page's "Alerts" block, read from the weekly
// usage report's `engagement` block (internal/usage/engagement.go).
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { renderToStaticMarkup } from "react-dom/server";
import { GET as notificationsRoute } from "@/app/api/notifications/route";
import { GET as analyticsRoute } from "@/app/api/admin/analytics/route";
import NotificationList from "@/components/NotificationList";
import { AnalyticsView } from "@/components/UsageAnalytics";
import { ENGAGEMENT_KIND, engagementItem, engagementView } from "@/lib/engagementAlert";
import { ITEM_ID, KINDS } from "@/lib/notifications";
import { signedIn, useTestAuth } from "@/test/auth";
import { usageReport } from "@/test/usageReport";

jest.setTimeout(30000);

const RULE = "an alert when a figure falls 30 % or more below its mean over the 4 full weeks before, on 5 people or more in that base";
const metric = (m, status, line, over = {}) => ({ metric: m, label: LABELS[m], week: "2026-W44", status, line, ...over });
const LABELS = { weekly_active: "Weekly active people", activation: "First-session activation", needs_you_follows: "Needs you follow rate" };
const ACTIVE_ALERT = "ALERT Weekly active people fell in 2026-W44: 6 people, against a mean of 10.0 over 2026-W40 – 2026-W43 (-40 %)";

/** A report whose engagement block has the given metrics. */
const reportWith = (metrics, week = "2026-W44") => ({
  ...usageReport(week),
  engagement: {
    rule: RULE,
    fall_pct: 30,
    min_people: 5,
    base_weeks: 4,
    metrics,
    alerts: metrics.filter((m) => m.status === "alert").length,
    recovered: metrics.filter((m) => m.recovered).length,
  },
});
const ALERTING = reportWith([
  metric("weekly_active", "alert", ACTIVE_ALERT),
  metric("activation", "too_few", "First-session activation, 2026-W43: too few people to judge (2 people in the week, 3 in the base 2026-W39 – 2026-W42; 5 needed)"),
  metric("needs_you_follows", "ok", "ok Needs you follow rate, 2026-W43: 70 % of 10 people, against 75 % of 40 over 2026-W39 – 2026-W42 (-7 %)"),
]);
const RECOVERED = reportWith(
  [metric("weekly_active", "ok", "recovered Weekly active people, 2026-W45: back inside the threshold, 9 people, against a mean of 9.0 over 2026-W41 – 2026-W44 (+0 %)", { week: "2026-W45", recovered: true })],
  "2026-W45",
);

describe("Scenario: a metric falls 30 % below its 4-week mean", () => {
  test("one bell item under Needs you naming the metric, both figures and the weeks, linking to Analytics", () => {
    const item = engagementItem(ALERTING, "stable");
    expect(item.kind).toBe(ENGAGEMENT_KIND);
    expect(KINDS[ENGAGEMENT_KIND].group).toBe("needs_you");
    expect(item.id).toMatch(ITEM_ID);
    expect(item.title).toBe("Engagement fell in stable: Weekly active people");
    expect(item.text).toBe("Weekly active people fell in 2026-W44: 6 people, against a mean of 10.0 over 2026-W40 – 2026-W43 (-40 %)");
    expect(item.href).toBe("/admin/analytics?env=stable&week=2026-W44");
  });

  test("the bell's list leads the item to the Analytics page, in the same tab", () => {
    const item = { ...engagementItem(ALERTING, "stable"), group: "needs_you", read: false };
    const html = renderToStaticMarkup(<NotificationList notifications={{ view: { items: [item], needs_you: 1 }, error: null, loading: false }} />);
    expect(html).toContain('href="/admin/analytics?env=stable&amp;week=2026-W44"');
    expect(html).toContain("Open Analytics");
    expect(html).not.toContain("_blank");
  });

  test("the Analytics page shows an Alerts block above the existing cards", () => {
    const html = renderToStaticMarkup(<AnalyticsView env="stable" data={{ off: false, env: "stable", envs: ["stable", "mvp"], weeks: ["2026-W44"], week: "2026-W44", report: ALERTING }} />);
    const alerts = html.indexOf(">Alerts<");
    expect(alerts).toBeGreaterThan(-1);
    expect(alerts).toBeLessThan(html.indexOf(">Needs your attention<"));
    expect(html).toContain("1 figure fell past the threshold.");
    expect(html).toContain("DROP");
    expect(html).toContain("Rule: " + RULE);
    expect(html).toContain("TOO FEW");
  });
});

describe("Scenario: too few people", () => {
  test("a metric under the minimum says so and raises no item", () => {
    const report = reportWith([metric("activation", "too_few", "First-session activation, 2026-W43: too few people to judge (…)")]);
    expect(engagementItem(report, "stable")).toBeNull();
    expect(engagementView(report).rows[0]).toMatchObject({ tag: "TOO FEW", text: expect.stringContaining("too few people to judge") });
  });
});

describe("Scenario: recovery", () => {
  test("back inside the threshold: no bell item, and the block says it recovered", () => {
    expect(engagementItem(RECOVERED, "stable")).toBeNull();
    const v = engagementView(RECOVERED);
    expect(v.recovered).toBe(1);
    expect(v.rows[0]).toMatchObject({ tag: "RECOVERED", text: expect.stringMatching(/^Weekly active people, 2026-W45: back inside the threshold/) });
  });

  test("a report written before #1113 has no block and no item", () => {
    expect(engagementView(usageReport())).toBeNull();
    expect(engagementItem(usageReport(), "stable")).toBeNull();
  });
});

describe("the bell and the analytics route by role", () => {
  let dir;
  beforeEach(() => {
    useTestAuth();
    jest.spyOn(console, "log").mockImplementation(() => {});
    jest.spyOn(console, "error").mockImplementation(() => {});
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "engagement-"));
    process.env.USAGE_REPORTS_DIR = dir;
    process.env.ANALYTICS_SALT = "s".repeat(20); // a test value, not a secret
    process.env.MONITOR_DEPLOYMENT = "stable";
    process.env.BOT_APIS = "";
    process.env.RELEASE_NOTES_DIR = path.join(dir, "releases");
    process.env.ASSISTANT_REQUESTS_PATH = path.join(dir, "requests.jsonl");
  });
  afterEach(() => {
    jest.restoreAllMocks();
    for (const k of ["USAGE_REPORTS_DIR", "ANALYTICS_SALT", "MONITOR_DEPLOYMENT", "BOT_APIS", "RELEASE_NOTES_DIR", "ASSISTANT_REQUESTS_PATH"]) delete process.env[k];
    fs.rmSync(dir, { recursive: true, force: true });
  });
  const writeReport = (report) => {
    fs.mkdirSync(path.join(dir, "stable"), { recursive: true });
    fs.writeFileSync(path.join(dir, "stable", `${report.week}.json`), JSON.stringify(report));
  };
  const bell = async (cookie) => (await notificationsRoute(new Request("http://monitor/api/notifications", { headers: { cookie } }))).json();
  const engagementItems = (view) => view.items.filter((i) => i.kind === ENGAGEMENT_KIND);

  test("an admin sees the item, counted under Needs you; it clears when the latest report recovers", async () => {
    writeReport(ALERTING);
    const { cookie } = await signedIn("e-admin", "admin");
    let view = await bell(cookie);
    expect(engagementItems(view)).toHaveLength(1);
    expect(view.needs_you).toBeGreaterThanOrEqual(1);
    writeReport(RECOVERED);
    view = await bell(cookie);
    expect(engagementItems(view)).toHaveLength(0);
  });

  test("Scenario: a non-admin — a user or a manager sees no alert and the API refuses the alert data", async () => {
    writeReport(ALERTING);
    for (const role of ["manager", "user"]) {
      const { cookie } = await signedIn(`e-${role}`, role);
      expect(engagementItems(await bell(cookie))).toHaveLength(0);
      const res = await analyticsRoute(new Request("http://monitor/api/admin/analytics?env=stable", { headers: { cookie } }));
      expect(res.status).toBe(403);
      expect(JSON.stringify(await res.json())).not.toContain("engagement");
    }
  });

  test("analytics off (no salt): no item even with an alerting report on disk", async () => {
    writeReport(ALERTING);
    delete process.env.ANALYTICS_SALT;
    const { cookie } = await signedIn("e-admin2", "admin");
    expect(engagementItems(await bell(cookie))).toHaveLength(0);
  });
});
