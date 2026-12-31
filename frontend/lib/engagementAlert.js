// Engagement alerts (#1113, E13): the weekly usage report's `engagement`
// block (internal/usage/engagement.go) read for admins — one bell item under
// Needs you while a metric is in alert, and the Analytics page's "Alerts"
// block. Pure: the figures are the report's own, nothing is recomputed here.
// Counts and shares only: no name, amount or secret in any text.

import { analyticsHref } from "./analytics/usageView";

/** The bell kind (lib/notifications.js KINDS): admins only, under Needs you. */
export const ENGAGEMENT_KIND = "engagement_alert";

/** What the Alerts block says for a report written before #1113. */
export const ENGAGEMENT_ABSENT = "This report has no engagement alerts (written before #1113).";

const STATUS_TAG = { alert: "DROP", ok: "OK", too_few: "TOO FEW" };

/** The metric's line without its status word (the tag says it). */
const lineOf = (m) => String(m.line ?? "").replace(/^(ALERT|ok|recovered) /, "");

/** The metrics of the report's block in alert, in the report's order. */
export function engagementAlerts(report) {
  return (report?.engagement?.metrics ?? []).filter((m) => m.status === "alert");
}

/**
 * The Analytics page's Alerts block → { rule, alerts, recovered, rows: [{ metric,
 * tag, text, recovered }] }, or null for a report without the block.
 */
export function engagementView(report) {
  const g = report?.engagement;
  if (!g) return null;
  const rows = (g.metrics ?? []).map((m) => ({
    metric: m.metric,
    tag: m.recovered ? "RECOVERED" : (STATUS_TAG[m.status] ?? m.status),
    text: lineOf(m),
    recovered: Boolean(m.recovered),
  }));
  return { rule: g.rule ?? "", alerts: g.alerts ?? 0, recovered: g.recovered ?? 0, rows };
}

/**
 * The admin bell item for the latest report of `env`, or null when no metric
 * is in alert (so the item clears once the next report is back inside the
 * threshold). It names each metric, its two figures and the weeks, and links
 * to the Analytics page on that report.
 */
export function engagementItem(report, env) {
  const alerts = engagementAlerts(report);
  if (!alerts.length || !report?.week || typeof report.to !== "string") return null;
  const metrics = alerts.map((m) => m.metric).join(".");
  return {
    id: `engagement:${env}:${report.week}:${metrics}`.slice(0, 128),
    kind: ENGAGEMENT_KIND,
    ts: report.to,
    title: `Engagement fell in ${env}: ${alerts.map((m) => m.label).join(", ")}`,
    text: alerts.map(lineOf).join(" · "),
    href: analyticsHref(env, report.week),
  };
}
