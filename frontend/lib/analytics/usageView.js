// The admin Analytics page (#445): pure helpers over the weekly usage report
// that cmd/usage writes (data/monitor/reports/<week>.json, the usage.Report
// shape of internal/usage/report.go). Nothing here recomputes a figure: it
// only picks, labels and formats what the report already holds, so the page,
// the E13 post and the drop alert always agree.

/** The environments whose reports the page reads. */
export const REPORT_ENVS = ["stable", "mvp"];

/** An ISO week label as cmd/usage names its files ("2026-W44"). */
export const WEEK_RE = /^\d{4}-W(0[1-9]|[1-4]\d|5[0-3])$/;

/** Under this many active people the week is a small sample: usage.DropMinBase (internal/usage/drops.go), the drop check's base rule. */
export const SMALL_SAMPLE = 10;

/** Under this many answers no NPS is given: usage.NPSMinAnswers. */
export const NPS_MIN_ANSWERS = 10;

/** Q4's target: the four answers seen within 5 minutes of the first session (E3). */
export const FIRST_ANSWERS_TARGET_MS = 5 * 60 * 1000;

/** The page's topics (#473): the weekly usage report, the delivery (DORA) report. */
export const ANALYTICS_TOPICS = ["usage", "delivery"];

/**
 * ?topic=&env=&week= of the page or its route → { ok, topic, env, week }
 * (week null = the latest report) or { ok: false, error }. topic defaults to
 * usage. Usage's env defaults to this monitor's own deployment
 * (MONITOR_DEPLOYMENT) when it is one of REPORT_ENVS, else stable; Delivery's
 * to stable, production (#473).
 */
export function parseAnalyticsQuery(params, ownEnv = null) {
  const get = (k) => (typeof params?.get === "function" ? params.get(k) : params?.[k]) ?? null;
  const topic = get("topic") || ANALYTICS_TOPICS[0];
  if (!ANALYTICS_TOPICS.includes(topic)) return { ok: false, error: `topic: one of ${ANALYTICS_TOPICS.join(", ")}` };
  const fallback = topic === "usage" && REPORT_ENVS.includes(ownEnv) ? ownEnv : REPORT_ENVS[0];
  const env = get("env") || fallback;
  if (!REPORT_ENVS.includes(env)) return { ok: false, error: `env: one of ${REPORT_ENVS.join(", ")}` };
  const week = get("week") || null;
  if (week !== null && !WEEK_RE.test(week)) return { ok: false, error: "week: an ISO week such as 2026-W44" };
  return { ok: true, topic, env, week };
}

/** The ISO week label ("2026-W44") of a date, in UTC. */
export function isoWeekOf(date) {
  const d = new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate()));
  const day = d.getUTCDay() || 7; // Monday 1 … Sunday 7
  d.setUTCDate(d.getUTCDate() + 4 - day); // the week's Thursday names its year
  const year = d.getUTCFullYear();
  const week = Math.ceil(((d - Date.UTC(year, 0, 1)) / 86400000 + 1) / 7);
  return `${year}-W${String(week).padStart(2, "0")}`;
}

/** The page's URL for an environment and a week (null = the latest). */
export function analyticsHref(env, week = null) {
  const q = new URLSearchParams({ env });
  if (week) q.set("week", week);
  return `/admin/analytics?${q}`;
}

/** The weeks before and after `week` among the reported ones (sorted oldest first) → { older, newer }, null at either end. */
export function neighbourWeeks(weeks = [], week = null) {
  const i = weeks.indexOf(week);
  if (i < 0) return { older: weeks.at(-1) ?? null, newer: null };
  return { older: weeks[i - 1] ?? null, newer: weeks[i + 1] ?? null };
}

/** True while the week's active people are under SMALL_SAMPLE (a week with no events is not a sample at all). */
export function isSmallSample(report) {
  const users = report?.active?.week?.users;
  return typeof users === "number" && users < SMALL_SAMPLE;
}

const METRICS = {
  active_users: "Active people",
  help_used: "Help used (tips + videos)",
  first_answers: "First answers found",
  manual_close: "Manual-close funnel",
  rebalance: "Rebalance funnel",
  lapsed_share: "People who stopped coming back",
  activation: "New people activated in their first day",
};

/** A drop-check metric in plain words. */
export const metricLabel = (m) => METRICS[m] ?? m;

const round = (v) => Math.round(v);
const signed = (v) => `${v > 0 ? "+" : v < 0 ? "−" : ""}${Math.abs(round(v))}`;

/** One drop of the report's `drops` in one line, as the drop issue says it. */
export function dropText(d) {
  if (d.kind === "share") {
    return `${metricLabel(d.metric)}: ${round(d.current)} % of ${d.starts} people, was ${round(d.base)} % of ${d.base_starts} (${signed(d.change_pts)} pts)`;
  }
  if (d.kind === "funnel") {
    const of = d.metric === "activation" ? "new people" : "starts"; // #918: the activation share's base is new people
    return `${metricLabel(d.metric)}: ${round(d.current)} % of ${d.starts} ${of}, was ${round(d.base)} % of ${d.base_starts} (${signed(d.change_pts)} pts)`;
  }
  return `${metricLabel(d.metric)}: ${round(d.current)}, mean of the weeks before ${d.base.toFixed(1)} (${signed(d.change_pct)} %)`;
}

/** usage.LapsedLookbackWeeks: a person who visited in these weeks before and not in the week has stopped coming back (#569). */
export const LAPSED_LOOKBACK_WEEKS = 4;

const WEEKS_AWAY = [
  ["1", "1 week"],
  ["2", "2 weeks"],
  ["3", "3 weeks"],
  ["4+", "4 weeks or more"],
];

/**
 * The "Stopped coming back" card (#569) from the report's `lapsed` block →
 * { users, base, share (null under the small-sample rule), tooFew, rising
 * (the week's drop check raised lapsed_share), weeksAway [[label, n]], byRole },
 * or null when the report has none (no events, or written before #569).
 */
export function lapsedView(report) {
  const l = report?.lapsed;
  if (!l) return null;
  return {
    users: l.users,
    base: l.base,
    share: typeof l.share_pct === "number" ? l.share_pct : null,
    tooFew: Boolean(l.note),
    rising: (report.drops?.drops ?? []).some((d) => d.metric === "lapsed_share"),
    weeksAway: WEEKS_AWAY.map(([k, label]) => [label, l.weeks_away?.[k] ?? 0]),
    byRole: countRows(l.by_role).filter(([, n]) => n > 0),
  };
}

/** usage.StatusTooFew: a cohort under 10 users or 4 ended weeks has no curve claim (#607). */
export const COHORT_TOO_FEW = "too few to judge";

/** A cohort of a report written before #607 carries no status. */
export const COHORT_NOT_JUDGED = "not judged";

/**
 * The Q2 cohort table (#607) → { rows: the cohorts with people, each with its
 * status; offsets: +1 … the last week any of them has ended (a later week of a
 * younger cohort shows —, never 0); empty: the weeks with no first session }.
 */
export function cohortView(cohorts = []) {
  const rows = cohorts.filter((c) => c.users > 0).map((c) => ({ ...c, status: c.status || COHORT_NOT_JUDGED }));
  const weeks = Math.max(0, ...rows.map((c) => (c.retained ?? []).length));
  return {
    rows,
    offsets: Array.from({ length: weeks }, (_, i) => i + 1),
    empty: cohorts.filter((c) => !(c.users > 0)).map((c) => c.week),
  };
}

/** The table's screen-reader caption: what a cell is, and each cohort's curve in words. */
export function cohortCaption(rows) {
  const curves = rows.map((c) => `${c.week} ${c.status}`).join(", ");
  return `Share of each first-week cohort back in each later week; — for a week not ended. Curve: ${curves}.`;
}

/** usage.ActivationMinUsers: under this many new people a week's activation share is not given (#620). */
export const ACTIVATION_MIN_USERS = 10;

/**
 * The activation card (#620) from the report's `activation` block →
 * { latest: the report's own week (or null when it had no event), rows: the
 * weeks with events, newest first, each { week, users, overview, activated,
 * share (null when too few), median (minutes or null), tooFew }, empty: the
 * weeks with no event (noted, never a zero), windowHours, minUsers }, or null
 * for a report written before #620.
 */
export function activationView(report) {
  const a = report?.activation;
  if (!a || !Array.isArray(a.weeks)) return null;
  const rows = a.weeks
    .filter((w) => !w.no_events)
    .map((w) => ({
      week: w.week,
      users: w.users ?? 0,
      overview: w.overview ?? 0,
      activated: w.activated ?? 0,
      share: typeof w.pct === "number" ? w.pct : null,
      median: typeof w.median_minutes === "number" ? w.median_minutes : null,
      tooFew: Boolean(w.note),
    }))
    .reverse();
  const last = a.weeks.at(-1);
  return {
    latest: last && !last.no_events ? rows[0] : null,
    latestWeek: last?.week ?? null,
    rows,
    empty: a.weeks.filter((w) => w.no_events).map((w) => w.week),
    windowHours: a.window_hours ?? 24,
    minUsers: a.min_users ?? ACTIVATION_MIN_USERS,
  };
}

/** Minutes as "9 min" (whole minutes under an hour, else "1.5 h"), or "—". */
export const minutesShort = (m) => (typeof m !== "number" ? "—" : m < 60 ? `${Math.round(m)} min` : `${(m / 60).toFixed(1)} h`);

/** The screens of the week with no view, in the plan's order; "login" is never sent, so it is left out. */
export function neverOpenedScreens(report) {
  const screens = report?.panels?.screens ?? {};
  return Object.keys(screens).filter((s) => s !== "login" && screens[s] === 0);
}

/**
 * "Needs your attention", most urgent first: each drop (DROP), the flagged
 * assistant answers (FLAG), never-opened screens and panels (NEVER). Empty
 * when nothing needs a look. Each item { tag, text }.
 */
export function attentionItems(report) {
  if (!report || !report.events_in_week) return [];
  const items = (report.drops?.drops ?? []).map((d) => ({ tag: "DROP", text: dropText(d) }));
  const flagged = report.assistant?.flagged ?? 0;
  if (flagged > 0) {
    items.push({
      tag: "FLAG",
      text: `${flagged} assistant ${flagged === 1 ? "answer" : "answers"} flagged: see the weekly assistant review, data/monitor/assistant_reviews/${report.week ?? "<week>"}.md`,
    });
  }
  const screens = neverOpenedScreens(report);
  if (screens.length) items.push({ tag: "NEVER", text: `Screens never opened: ${screens.join(", ")}` });
  const panels = report.panels?.never_opened ?? [];
  if (panels.length) items.push({ tag: "NEVER", text: `Panels never opened: ${panels.join(", ")}` });
  return items;
}

/** A share in % ("42 %"), or "—" when the report has none (nothing to divide by). */
export const pctText = (v) => (typeof v === "number" ? `${round(v)} %` : "—");

/** Milliseconds as minutes ("2.5 min"), or "—". */
export const minutesText = (ms) => (typeof ms === "number" ? `${(ms / 60000).toFixed(1)} min` : "—");

/** The sum of a count map (e.g. tips opened per tip). */
export const total = (m) => Object.values(m ?? {}).reduce((a, b) => a + b, 0);

/** A count map as [key, count] rows, most first, ties by key. */
export function countRows(m) {
  return Object.entries(m ?? {}).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
}

/** What the Q3 card says when the report has no `bell` block (#1005). */
export const BELL_ABSENT = "This report has no notification bell figures (written before #1005).";

/**
 * The report's notification bell (#1005, usage.Bell) as one line per week,
 * oldest first, from the report's own counts and shares — nothing computed
 * here. A week with no events reads "no events", never 0; under the small
 * base (`min_users`) the report gives no share, so none is shown. Null for a
 * report written before #1005.
 */
export function bellView(report) {
  const b = report?.bell;
  if (!b) return null;
  const share = (p) => (typeof p === "number" ? ` (${pctText(p)})` : "");
  const weeks = (b.weeks ?? []).map((w) => {
    if (w.no_events) return { week: w.week, text: "no events", tooFew: false };
    const kinds = countRows(w.follows).filter(([, n]) => n > 0);
    const follows = kinds.length ? kinds.map(([k, n]) => `${k} ${n}`).join(", ") : "none";
    return {
      week: w.week,
      text: `opened by ${w.opened} of ${w.active} active people${share(w.opened_pct)} · followed by ${w.followed}${share(w.followed_pct)} · follows: ${follows}`,
      tooFew: Boolean(w.note),
    };
  });
  return { weeks, minUsers: b.min_users ?? SMALL_SAMPLE, needsYou: b.needs_you_acted ?? "" };
}
