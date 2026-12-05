// Pure helpers of the phone-width check (#309, every page since #425): the
// pages to measure, turn what the browser measured (e2e/measure.js) into the
// report, and compare a report with the recorded baseline. No browser, no
// file system: Jest tests them directly.
import { MIN_TAP_PX, MIN_TEXT_PX, contrastRatio, mix, parseColor, tapTargetOk, toHex } from "../lib/a11y.js";
import { ADMIN_PAGES, menuItems } from "../lib/menu.js";

/** Every page is measured at these widths (#425): a small phone, a tablet upright, a laptop. */
export const WIDTHS = [
  { name: "360", width: 360, height: 800 }, // small Android
  { name: "768", width: 768, height: 1024 }, // iPad portrait
  { name: "1280", width: 1280, height: 800 }, // laptop
];

/** The assistant panel, measured open over the overview (it is on every signed-in page). */
export const ASSISTANT_PAGE = { name: "assistant", path: "/", assistant: true, signedOut: false };

/**
 * Pages a person reaches on a phone that are not menu-bar items (#883), so
 * menuItems() alone misses them:
 * - the admin pages (lib/menu.js ADMIN_PAGES) are links in the person's menu,
 *   shown to admins only — the check signs in as a throwaway admin, so it can
 *   open them; a page added to ADMIN_PAGES is measured without editing this;
 * - Analytics' Delivery topic is the same route with ?topic=delivery, a
 *   different screen (DORA tiles, release train, the table of what went live);
 * - sign-in shows no menu at all (lib/menu.js NO_MENU) and is measured signed
 *   out, in a fresh browser context (signedOut: true).
 */
export const DELIVERY_PAGE = { name: "analytics-delivery", path: "/admin/analytics?topic=delivery", assistant: false, signedOut: false };
export const SIGN_IN_PAGE = { name: "sign-in", path: "/login", assistant: false, signedOut: true };
/**
 * Two more pages off the menu bar (#990): Notifications, the bell's page on a
 * phone (measured with the fixed list of e2e/notificationsFixture.js, answered
 * in the browser), and Set a new password, the reset link's page, signed out,
 * with a made-up token so its form is shown (without one it shows only "This
 * link is incomplete"); the token is checked only when the form is sent, which
 * the check never does.
 */
export const NOTIFICATIONS_PAGE = { name: "notifications", path: "/notifications", assistant: false, signedOut: false };
export const RESET_PAGE = { name: "reset", path: "/reset?token=phone-check-not-a-real-token", assistant: false, signedOut: true };

/**
 * What the check measures, each { name, path, assistant, signedOut }: every
 * page of the menu (lib/menu.js — a page added there is measured without
 * editing the check), the assistant panel opened, then the admin pages, the
 * Delivery topic, Notifications, sign-in and Set a new password.
 */
export function viewportPages() {
  const pages = menuItems("/").map((item) => ({ name: item.key, path: item.href, assistant: false, signedOut: false }));
  const admin = (ADMIN_PAGES ?? []).map((item) => ({ name: item.key, path: item.href, assistant: false, signedOut: false }));
  return [...pages, ASSISTANT_PAGE, ...admin, DELIVERY_PAGE, NOTIFICATIONS_PAGE, SIGN_IN_PAGE, RESET_PAGE];
}

/**
 * Whether a browser request would change something (#990): any method but
 * GET, HEAD or OPTIONS to the monitor's /api. While the dialogs are opened,
 * such a request that no in-browser route answered is refused and fails the run.
 */
export function isApiWrite(method, url) {
  if (["GET", "HEAD", "OPTIONS"].includes(String(method).toUpperCase())) return false;
  return new URL(url, "http://localhost").pathname.startsWith("/api/");
}

/**
 * The dialogs whose fit is checked at both DIALOG_VIEWPORTS, in the order the
 * spec opens them (e2e/phone.spec.js DIALOGS holds how each is opened).
 */
export const DIALOG_NAMES = [
  "close",
  "rebalance",
  "change_password",
  "active_sessions",
  "download_my_data",
  "delete_account",
  "payoff",
  "hedge_switch_off",
  "reset_link",
  "account_links",
  "notification_bell",
];

/**
 * A dialog that cannot be opened at a viewport, with the reason (#990): it is
 * listed in the report as not measured, never silently skipped.
 */
export const DIALOGS_NOT_MEASURED = {
  notification_bell: {
    portrait: "under 640 px the bell opens the /notifications page instead of a dropdown (measured as pages.notifications)",
  },
};

/**
 * The cards each Analytics page must show before it is measured (#925), each
 * found by a heading it always renders on data: the usage cards (UsageCards)
 * on Analytics, the DORA tiles (DeliveryTiles) and the release train
 * (ReleaseTrain) on its Delivery topic. Without them the page would be
 * measured on its loading or empty state.
 */
export const ANALYTICS_CARDS = {
  analytics: [
    { card: "UsageCards", heading: "Needs your attention" },
    { card: "UsageCards", heading: "Q1 · Who is active" },
    { card: "UsageCards", heading: "Data behind this page" },
  ],
  "analytics-delivery": [
    { card: "DeliveryTiles", heading: "Deployment frequency" },
    { card: "ReleaseTrain", heading: "Release train" },
  ],
};

/**
 * The cards of page `name` (ANALYTICS_CARDS) whose heading is not among
 * `headings` (the page's heading texts), one line each naming the card; []
 * when all are there, and for a page with no cards to wait for.
 */
export function missingCards(name, headings) {
  const seen = new Set((headings ?? []).map((h) => String(h).replace(/\s+/g, " ").trim()));
  return (ANALYTICS_CARDS[name] ?? []).filter((c) => !seen.has(c.heading)).map((c) => `${c.card} (heading "${c.heading}")`);
}

/** The path part of a page's address ("/admin/analytics?topic=delivery" → "/admin/analytics"): what the browser's URL must stay on. */
export function pagePathname(target) {
  return new URL(target.path, "http://localhost").pathname;
}

/** Where each dialog must fit: a small phone held upright and on its side. */
export const DIALOG_VIEWPORTS = [
  { name: "portrait", width: 360, height: 640 },
  { name: "landscape", width: 640, height: 360 },
];

export const TARGET_AAA = 44; // WCAG 2.5.5
export const TARGET_AA = 24; // WCAG 2.2, 2.5.8

// Demo data moves (prices, new events), so lengths wobble a little between
// runs: a measurement is worse only beyond these margins.
export const OVERFLOW_TOLERANCE_PX = 16;
export const HEADER_TOLERANCE_PX = 24;

/**
 * A label stable across runs: spaces collapsed, numbers replaced by "#"
 * (prices, counts and times change on demo data) with their sign, since a
 * demo P&L turns from + to − between runs (#896), at most 40 characters.
 */
export function normaliseLabel(text) {
  const s = String(text ?? "")
    .replace(/\s+/g, " ")
    .trim()
    .replace(/[+\u2212-]?(\$?)\d+([.,:]\d+)*/g, "$1#");
  return s.length > 40 ? `${s.slice(0, 39)}…` : s;
}

/** "Open positions › button "Close"": where a control is and what it says. */
export function controlKey(c) {
  return `${normaliseLabel(c.panel) || "Page"} › ${c.kind} "${normaliseLabel(c.label) || "(no label)"}"`;
}

/**
 * The kinds of control under `limit` px (width or height), each with its
 * smallest box, sorted by key — one entry per kind, however many rows repeat it.
 */
export function smallKinds(controls, limit) {
  const by = new Map();
  for (const c of controls) {
    if (Math.min(c.width, c.height) >= limit) continue;
    const key = controlKey(c);
    const prev = by.get(key);
    const w = Math.round(c.width);
    const h = Math.round(c.height);
    if (!prev) by.set(key, { key, width: w, height: h, count: 1 });
    else {
      prev.count += 1;
      if (Math.min(w, h) < Math.min(prev.width, prev.height)) Object.assign(prev, { width: w, height: h });
    }
  }
  return [...by.values()].sort((a, b) => a.key.localeCompare(b.key));
}

/** One width's raw measurement (measurePage's result) → its part of the report. */
export function summariseWidth(viewport, raw) {
  const controls = raw.controls ?? [];
  const under = (n) => controls.filter((c) => Math.min(c.width, c.height) < n).length;
  const titleKinds = [...new Set((raw.titleOnly ?? []).map((t) => `${normaliseLabel(t.panel) || "Page"} › ${normaliseLabel(t.label) || t.tag}`))].sort();
  return {
    viewport: { width: viewport.width, height: viewport.height },
    overflow: {
      scroll_width: raw.overflow.scrollWidth,
      client_width: raw.overflow.clientWidth,
      overflow_px: Math.max(0, raw.overflow.scrollWidth - raw.overflow.clientWidth),
      causes: (raw.overflow.causes ?? []).map((c) => ({ panel: normaliseLabel(c.panel), element: c.element, width_px: Math.round(c.width) })),
    },
    controls: {
      total: controls.length,
      [`under_${TARGET_AAA}`]: under(TARGET_AAA),
      [`under_${TARGET_AA}`]: under(TARGET_AA),
      [`under_${TARGET_AA}_kinds`]: smallKinds(controls, TARGET_AA),
      [`under_${TARGET_AAA}_kinds`]: smallKinds(controls, TARGET_AAA),
    },
    title_only: { count: (raw.titleOnly ?? []).length, kinds: titleKinds },
    header_height_px: Math.round(raw.headerHeight ?? 0),
  };
}

/**
 * A dialog's box in one viewport → { width, height, top, bottom, fits }; with
 * `notMeasured` (why it cannot be opened there), { opened: false, fits: false, not_measured }.
 */
export function summariseDialog(viewport, box, notMeasured = "") {
  if (notMeasured) return { opened: false, fits: false, not_measured: notMeasured };
  if (!box) return { opened: false, fits: false };
  const fits = box.top >= 0 && box.left >= 0 && box.bottom <= viewport.height && box.right <= viewport.width;
  return {
    opened: true,
    width_px: Math.round(box.width),
    height_px: Math.round(box.height),
    top_px: Math.round(box.top),
    bottom_px: Math.round(box.bottom),
    fits,
  };
}

/** What the baseline keeps of one width's measurement: only what compareToBaseline reads. */
function widthBaseline(w) {
  return {
    overflow_px: w.overflow.overflow_px,
    overflow_causes: w.overflow.causes.map(causeKey).sort(),
    [`under_${TARGET_AA}`]: w.controls[`under_${TARGET_AA}_kinds`].map((k) => k.key),
    [`under_${TARGET_AAA}`]: w.controls[`under_${TARGET_AAA}_kinds`].map((k) => k.key),
    title_only: w.title_only.kinds,
    header_height_px: w.header_height_px,
  };
}

/** What the baseline keeps of a report: each page's widths, and whether each dialog fit. */
export function baselineOf(report) {
  const pages = {};
  for (const [page, p] of Object.entries(report.pages)) {
    pages[page] = { widths: Object.fromEntries(Object.entries(p.widths).map(([w, m]) => [w, widthBaseline(m)])) };
  }
  const dialogs = {};
  for (const [name, d] of Object.entries(report.dialogs ?? {})) {
    // A viewport where the dialog cannot open keeps its reason, so `fits: false` is not read as a dialog that does not fit.
    dialogs[name] = Object.fromEntries(Object.entries(d).map(([vp, m]) => [vp, m.not_measured ? { fits: m.fits, not_measured: m.not_measured } : { fits: m.fits }]));
  }
  const baseline = { pages, dialogs };
  // The keyboard pass (#963) is recorded with it, report-only: compareToBaseline never reads it.
  if (report.keyboard) baseline.keyboard = keyboardBaseline(report.keyboard);
  return baseline;
}

function causeKey(c) {
  return `${c.panel} › ${c.element}`;
}

/**
 * What a page missing from the baseline is held to at one width: what the
 * recorded pages accept there (the shared header, menu bar and panels), their
 * largest overflow and header. So a page added to the menu is checked at once:
 * a new cause of overflow or a new small control on it fails.
 */
function sharedBaseline(baseline, width) {
  const all = Object.values(baseline.pages ?? {})
    .map((p) => p.widths?.[width])
    .filter(Boolean);
  const union = (field) => [...new Set(all.flatMap((b) => b[field] ?? []))].sort();
  return {
    overflow_px: Math.max(0, ...all.map((b) => b.overflow_px)),
    overflow_causes: union("overflow_causes"),
    [`under_${TARGET_AA}`]: union(`under_${TARGET_AA}`),
    [`under_${TARGET_AAA}`]: union(`under_${TARGET_AAA}`),
    title_only: union("title_only"),
    header_height_px: Math.max(0, ...all.map((b) => b.header_height_px)),
  };
}

/**
 * Every way `report` is worse than `baseline`, one sentence each naming the
 * page, the viewport and what got worse; [] when nothing did. Today's failures
 * are in the baseline and pass; only something new fails: a new cause of page
 * overflow or more overflow, a new kind of control under 24 or 44 px, a new
 * hover-only explanation, a taller header, a dialog that no longer fits. A
 * page missing from the baseline is held to what the recorded pages accept
 * (sharedBaseline); a width missing from a recorded page fails.
 */
export function compareToBaseline(baseline, report) {
  const problems = [];
  for (const [page, p] of Object.entries(report.pages)) {
    const recorded = baseline.pages?.[page];
    for (const [name, w] of Object.entries(p.widths)) {
      const at = `${page} ${name} px`;
      const base = recorded ? recorded.widths?.[name] : sharedBaseline(baseline, name);
      if (!base) {
        problems.push(`${at}: not in the baseline (record it with UPDATE_PHONE_BASELINE=1)`);
        continue;
      }
      for (const c of w.overflow.causes) {
        if (!base.overflow_causes.includes(causeKey(c))) problems.push(`${at}: page overflow now caused by ${causeKey(c)} (${c.width_px} px wide)`);
      }
      if (w.overflow.overflow_px > base.overflow_px + OVERFLOW_TOLERANCE_PX) {
        problems.push(`${at}: page overflows by ${w.overflow.overflow_px} px, baseline ${base.overflow_px} px`);
      }
      for (const limit of [TARGET_AA, TARGET_AAA]) {
        const known = new Set(base[`under_${limit}`]);
        for (const k of w.controls[`under_${limit}_kinds`]) {
          if (!known.has(k.key)) problems.push(`${at}: new control under ${limit} px: ${k.key} (${k.width}×${k.height} px)`);
        }
      }
      const titles = new Set(base.title_only);
      for (const t of w.title_only.kinds) {
        if (!titles.has(t)) problems.push(`${at}: new hover-only explanation (title): ${t}`);
      }
      if (w.header_height_px > base.header_height_px + HEADER_TOLERANCE_PX) {
        problems.push(`${at}: header ${w.header_height_px} px tall, baseline ${base.header_height_px} px`);
      }
    }
  }
  for (const [name, d] of Object.entries(report.dialogs ?? {})) {
    for (const [vp, m] of Object.entries(d)) {
      if (baseline.dialogs?.[name]?.[vp]?.fits && !m.fits) problems.push(`${name} dialog no longer fits ${vp}`);
    }
  }
  return problems;
}

/**
 * What the baseline accepts that `report` no longer shows, one line each
 * naming page, viewport and element: the check passes, and these say the
 * baseline can be tightened (a local, reviewed UPDATE_PHONE_BASELINE=1 run,
 * #739). A recorded page no longer measured is listed once.
 */
export function baselineSlack(baseline, report) {
  const slack = [];
  const tighten = "gone: the baseline can be tightened";
  for (const [page, recorded] of Object.entries(baseline.pages ?? {})) {
    const measured = report.pages?.[page];
    if (!measured) {
      slack.push(`${page}: in the baseline but no longer measured: the baseline can be tightened`);
      continue;
    }
    for (const [name, base] of Object.entries(recorded.widths ?? {})) {
      const w = measured.widths?.[name];
      if (!w) continue;
      const at = `${page} ${name} px`;
      const causes = new Set(w.overflow.causes.map(causeKey));
      for (const c of base.overflow_causes ?? []) if (!causes.has(c)) slack.push(`${at}: page overflow caused by ${c} ${tighten}`);
      for (const limit of [TARGET_AA, TARGET_AAA]) {
        const now = new Set(w.controls[`under_${limit}_kinds`].map((k) => k.key));
        for (const k of base[`under_${limit}`] ?? []) if (!now.has(k)) slack.push(`${at}: control under ${limit} px ${k} ${tighten}`);
      }
      const titles = new Set(w.title_only.kinds);
      for (const t of base.title_only ?? []) if (!titles.has(t)) slack.push(`${at}: hover-only explanation (title) ${t} ${tighten}`);
    }
  }
  return slack;
}

/**
 * Why this run may not write the baseline, or "" when it may: CI never
 * records it (#739), so a missing baseline or UPDATE_PHONE_BASELINE=1 there
 * fails instead of turning today's measurements into the new baseline.
 */
export function recordRefusal(env, baselineExists) {
  const wants = env.UPDATE_PHONE_BASELINE === "1" || !baselineExists;
  if (!wants || !env.CI) return "";
  const why = baselineExists ? "UPDATE_PHONE_BASELINE=1 is set" : "e2e/phone-baseline.json is missing";
  return `${why} in CI: the baseline is recorded only locally (UPDATE_PHONE_BASELINE=1 npm run test:phone) and committed in a reviewed PR`;
}

/**
 * The baseline's overflows and controls under 24 px, one line each naming
 * page, viewport and element: the follow-up notes of the PR that records it
 * (#425). The spec prints them after recording.
 */
export function baselineNotes(baseline) {
  const notes = [];
  for (const [page, p] of Object.entries(baseline.pages ?? {})) {
    for (const [w, b] of Object.entries(p.widths ?? {})) {
      for (const c of b.overflow_causes) notes.push(`${page} ${w} px: page overflows by ${b.overflow_px} px, caused by ${c}`);
      for (const k of b[`under_${TARGET_AA}`]) notes.push(`${page} ${w} px: control under ${TARGET_AA} px: ${k}`);
    }
  }
  return notes;
}

// --- The accessibility report (#763): report-only, it fails nothing yet ---

/** The phone width the accessibility report is taken at. */
export const A11Y_WIDTH = "360";

// Findings of one kind, one entry per key (rows repeat on demo data), each
// with the first element's selector, its smallest size and how many there are.
function groupFindings(items, keyOf, sizeOf) {
  const by = new Map();
  for (const it of items) {
    const key = keyOf(it);
    const prev = by.get(key);
    if (!prev) by.set(key, { key, selector: it.selector ?? "", ...sizeOf(it), count: 1 });
    else prev.count += 1;
  }
  return [...by.values()].sort((a, b) => a.key.localeCompare(b.key));
}

/**
 * The size a text is drawn at on screen (#990): a chart label inside an SVG
 * scaled by its viewBox is drawn at its font size × the SVG's scale
 * (measurePage's `drawnPx`); any other text at its computed font size.
 */
export function drawnTextPx(t) {
  return typeof t.drawnPx === "number" && t.drawnPx > 0 ? t.drawnPx : t.fontPx;
}

// A small text's key: where it is, the chart it is drawn in (SVG text), what it says.
function textKey(t) {
  const chart = t.chart ? ` › chart "${normaliseLabel(t.chart)}"` : "";
  return `${normaliseLabel(t.panel) || "Page"}${chart} › ${t.tag} "${normaliseLabel(t.text) || "(no text)"}"`;
}

/**
 * One page's raw measurement (measurePage's result) → its accessibility
 * findings: text drawn under MIN_TEXT_PX (a chart label at its size on
 * screen, with its CSS font size and the chart named, #990) and controls
 * under MIN_TAP_PX × MIN_TAP_PX, each with a selector.
 */
export function a11yOfPage(raw) {
  const smallText = (raw.texts ?? []).filter((t) => drawnTextPx(t) > 0 && drawnTextPx(t) < MIN_TEXT_PX);
  const smallTargets = (raw.controls ?? []).filter((c) => !tapTargetOk(c.width, c.height));
  return {
    small_text: groupFindings(smallText, textKey, (t) =>
      t.chart ? { font_px: drawnTextPx(t), css_font_px: t.fontPx, chart: t.chart } : { font_px: t.fontPx },
    ),
    small_targets: groupFindings(smallTargets, controlKey, (c) => ({ width: Math.round(c.width), height: Math.round(c.height) })),
  };
}

/**
 * Every finding of `pages` ({ name: a11yOfPage result }) ranked by the number
 * of pages it is on, most first, then by kind and key: { kind, key, pages, page_count }.
 * The order of docs/product/responsive-a11y-baseline.md.
 */
export function rankA11y(pages) {
  const by = new Map();
  for (const [page, p] of Object.entries(pages)) {
    for (const [kind, list] of [
      ["small_text", p.small_text],
      ["small_target", p.small_targets],
    ]) {
      for (const f of list ?? []) {
        const id = `${kind}|${f.key}`;
        if (!by.has(id)) by.set(id, { kind, key: f.key, pages: [] });
        by.get(id).pages.push(page);
      }
    }
  }
  return [...by.values()]
    .map((f) => ({ ...f, pages: f.pages.sort(), page_count: f.pages.length }))
    .sort((a, b) => b.page_count - a.page_count || a.kind.localeCompare(b.kind) || a.key.localeCompare(b.key));
}

/**
 * What e2e/a11y-report.json holds: the bar, each page's findings at 360 px, the
 * ranked list and, when `resize` ({ page: { pass: summariseResize result } })
 * is given (#887), each page's counts at 200 % text size and at 320 px, ranked;
 * and when `keyboard` (keyboardReport's result) is given (#963), the keyboard
 * and focus pass.
 */
export function a11yReport(pages, generatedAt, resize, keyboard) {
  const report = {
    generated_at: generatedAt,
    viewport_px: Number(A11Y_WIDTH),
    bar: { min_text_px: MIN_TEXT_PX, min_tap_px: MIN_TAP_PX },
    report_only: true,
    pages,
    ranked: rankA11y(pages),
  };
  if (resize) {
    report.resize = { passes: RESIZE_PASSES.map((p) => ({ name: p.name, font_scale: p.fontScale, width_px: p.width })), pages: resize, ranked: rankResize(resize) };
  }
  if (keyboard) report.keyboard = keyboard;
  return report;
}

// --- Text resize and reflow (#887): 200 % text size and a 320 px screen, report-only ---

/** The two extra passes on every page: the root font size doubled, and a very narrow screen. */
export const RESIZE_PASSES = [
  { name: "text_200", fontScale: 2, width: 360, height: 800 },
  { name: "width_320", fontScale: 1, width: 320, height: 800 },
];

/** One pass's raw measurement (measureResize's result) → counts and the kinds behind them. */
export function summariseResize(raw) {
  const kinds = (items, keyOf) => [...new Set(items.map(keyOf))].sort();
  const clipped = raw.clipped ?? [];
  const offscreen = raw.offscreen ?? [];
  return {
    overflow_px: Math.max(0, Math.round(raw.overflowPx ?? 0)),
    clipped_text: clipped.length,
    offscreen_controls: offscreen.length,
    clipped_kinds: kinds(clipped, (c) => `${c.tag} "${normaliseLabel(c.text) || "(no text)"}" (${c.selector})`),
    offscreen_kinds: kinds(offscreen, (c) => `${c.kind} "${normaliseLabel(c.label) || "(no label)"}" (${c.selector})`),
  };
}

/**
 * Pages with a problem in a pass, ranked by pages affected, most first:
 * { pass, kind: overflow|clipped_text|offscreen_control, pages, page_count }.
 */
export function rankResize(pages) {
  const by = new Map();
  const add = (pass, kind, page) => {
    const id = `${pass}|${kind}`;
    if (!by.has(id)) by.set(id, { pass, kind, pages: [] });
    by.get(id).pages.push(page);
  };
  for (const [page, passes] of Object.entries(pages)) {
    for (const [pass, m] of Object.entries(passes)) {
      if (m.overflow_px > 0) add(pass, "overflow", page);
      if (m.clipped_text > 0) add(pass, "clipped_text", page);
      if (m.offscreen_controls > 0) add(pass, "offscreen_control", page);
    }
  }
  return sortRanked(by);
}

// { pass, kind, pages } entries → ranked by pages affected, most first, then pass and kind.
function sortRanked(by) {
  return [...by.values()]
    .map((f) => ({ ...f, pages: f.pages.sort(), page_count: f.pages.length }))
    .sort((a, b) => b.page_count - a.page_count || a.pass.localeCompare(b.pass) || a.kind.localeCompare(b.kind));
}

// --- Keyboard and focus (#963): visible focus, tab order, dialog focus, report-only ---

/** The keyboard pass runs at the phone width: 360 × 800. */
export const KEYBOARD_VIEWPORT = { width: 360, height: 800 };
/** Tab stops walked per page at most: a page with more is marked `truncated`. */
export const MAX_TAB_STOPS = 80;
/** A focus indicator's contrast against what is behind it (WCAG 1.4.11, non-text contrast). */
export const FOCUS_CONTRAST_MIN = 3;
/** Pixels of slack before two stops count as out of reading order (sub-pixel layout, borders). */
export const ORDER_TOLERANCE_PX = 4;

/** The reasons a page's keyboard findings carry. */
export const KEYBOARD_REASONS = {
  noFocus: "no visible focus",
  lowContrast: "focus indicator under 3:1",
  order: "tab order differs from reading order",
};

/**
 * A computed CSS colour → { r, g, b, a } (0–255, alpha 0–1), or null when
 * unreadable. Reads what a browser's computed style returns (rgb(), rgba(),
 * the space form with "/ alpha", "transparent") and, through parseColor, hex
 * and oklch.
 */
export function cssColor(css) {
  const s = String(css ?? "").trim().toLowerCase();
  if (!s) return null;
  if (s === "transparent") return { r: 0, g: 0, b: 0, a: 0 };
  const m = s.match(/^rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)(?:\s*[,/]\s*([\d.]+)(%?))?\s*\)$/);
  if (m) {
    const a = m[4] === undefined ? 1 : m[5] ? Number(m[4]) / 100 : Number(m[4]);
    return { r: Number(m[1]), g: Number(m[2]), b: Number(m[3]), a };
  }
  try {
    return { ...parseColor(s), a: 1 };
  } catch {
    return null;
  }
}

// "a, b(c, d), e" → ["a", "b(c, d)", "e"]: a box-shadow list split into its shadows.
function splitShadows(s) {
  const out = [];
  let depth = 0;
  let cur = "";
  for (const ch of s) {
    if (ch === "(") depth += 1;
    if (ch === ")") depth -= 1;
    if (ch === "," && depth === 0) {
      out.push(cur.trim());
      cur = "";
    } else cur += ch;
  }
  if (cur.trim()) out.push(cur.trim());
  return out;
}

/** The shadows of a computed box-shadow a person can see: not transparent, not all lengths 0. Each { text, color } (color null when unreadable). */
export function visibleShadows(boxShadow) {
  if (!boxShadow || boxShadow === "none") return [];
  return splitShadows(boxShadow).flatMap((text) => {
    const colorText = text.match(/rgba?\([^)]*\)|oklch\([^)]*\)|#[0-9a-f]{3,8}\b/i)?.[0] ?? "";
    const lengths = (text.replace(colorText, "").match(/-?[\d.]+px/g) ?? []).map(parseFloat);
    const color = cssColor(colorText);
    if ((color && color.a === 0) || !lengths.some((n) => n !== 0)) return [];
    return [{ text, color }];
  });
}

// An outline a person can see: a style, a width above 0, not transparent.
function ringOf(style) {
  const o = style?.outline ?? {};
  const width = parseFloat(o.width) || 0;
  if (!o.style || o.style === "none" || o.style === "hidden" || width <= 0) return null;
  const color = cssColor(o.color);
  if (color && color.a === 0) return null;
  return { style: o.style, color, text: `${o.style} ${width}px ${o.color}` };
}

/**
 * Whether focus shows on a control: its outline or box-shadow while focused
 * differs from the same control unfocused (null: unknown, read as none).
 * → { visible, by: "outline" | "box-shadow" | null, color }: the indicator's
 * colour, null when it cannot be read — the browser's own ring (outline style
 * "auto") is drawn in two tones, so its contrast is not computed.
 */
export function focusIndicator(focused, unfocused) {
  const ring = ringOf(focused);
  const before = ringOf(unfocused);
  if (ring && (!before || ring.text !== before.text)) return { visible: true, by: "outline", color: ring.style === "auto" ? null : ring.color };
  const was = new Set(visibleShadows(unfocused?.boxShadow).map((s) => s.text));
  const added = visibleShadows(focused?.boxShadow).find((s) => !was.has(s.text));
  if (added) return { visible: true, by: "box-shadow", color: added.color };
  return { visible: false, by: null, color: null };
}

/**
 * The indicator colour's contrast against the background behind the control
 * (a computed colour string), rounded to 0.01; null when either is unknown or
 * the background is not opaque (the colour under it is not known).
 */
export function focusContrast(color, background) {
  const bg = cssColor(background);
  if (!color || !bg || bg.a < 1) return null;
  const fg = color.a < 1 ? mix(color, bg, color.a) : color;
  return Math.round(contrastRatio(fg, bg) * 100) / 100;
}

/**
 * Whether `next` comes before `prev` in reading order (boxes in document
 * coordinates): on the same row (their heights overlap) it is to the left;
 * otherwise it is wholly above.
 */
export function outOfOrder(prev, next) {
  const overlap = Math.min(prev.bottom, next.bottom) - Math.max(prev.top, next.top);
  if (overlap > ORDER_TOLERANCE_PX) return next.left < prev.left - ORDER_TOLERANCE_PX;
  return next.bottom <= prev.top + ORDER_TOLERANCE_PX;
}

const hasBox = (b) => Boolean(b) && b.right > b.left && b.bottom > b.top;

/**
 * One page's Tab stops (focusStep's results, each with `unfocused` from
 * unfocusedStops) → its keyboard findings: the controls without a visible
 * focus indicator, those whose indicator is under 3:1, and the first control
 * reached out of reading order, each { reason, key, selector, count } (one
 * entry per kind of control; a low-contrast one keeps its lowest `ratio` and
 * the two colours as hex, the order one the control before it, `after`).
 */
export function summariseKeyboard(stops, truncated = false) {
  const by = new Map();
  const add = (reason, s, extra = {}) => {
    const key = controlKey(s);
    const id = `${reason}|${key}`;
    const prev = by.get(id);
    if (!prev) by.set(id, { reason, key, selector: s.selector ?? "", count: 1, ...extra });
    else {
      prev.count += 1;
      if (extra.ratio !== undefined && extra.ratio < prev.ratio) prev.ratio = extra.ratio;
    }
  };
  let noFocus = 0;
  let lowContrast = 0;
  let unknown = 0;
  let outOfOrderCount = 0;
  let first = null;
  let placed = null;
  for (const s of stops) {
    const ind = focusIndicator(s.focused, s.unfocused);
    if (!ind.visible) {
      noFocus += 1;
      add(KEYBOARD_REASONS.noFocus, s);
    } else {
      const ratio = focusContrast(ind.color, s.background);
      if (ratio === null) unknown += 1;
      else if (ratio < FOCUS_CONTRAST_MIN) {
        lowContrast += 1;
        // The two colours, for the designer: the indicator (as painted, opaque) and what is behind it.
        add(KEYBOARD_REASONS.lowContrast, s, { ratio, color: toHex(ind.color), background: toHex(cssColor(s.background)) });
      }
    }
    // A control fixed to the screen moves with the scroll: not compared for order.
    if (s.fixed || !hasBox(s.box)) continue;
    if (placed && outOfOrder(placed.box, s.box)) {
      outOfOrderCount += 1;
      if (!first) {
        first = { key: controlKey(s), selector: s.selector ?? "", after: controlKey(placed) };
        add(KEYBOARD_REASONS.order, s, { after: first.after });
      }
    }
    placed = s;
  }
  return {
    stops: stops.length,
    truncated,
    focus: { no_visible_focus: noFocus, low_contrast: lowContrast, contrast_unknown: unknown },
    tab_order: { in_order: outOfOrderCount === 0, out_of_order: outOfOrderCount, first_out_of_order: first },
    findings: [...by.values()].sort((a, b) => a.reason.localeCompare(b.reason) || a.key.localeCompare(b.key)),
  };
}

/** The steps of the dialog check, in order. */
export const DIALOG_STEPS = ["focus_moved_inside", "tab_stays_inside", "closes", "focus_returned"];

/**
 * One dialog's keyboard check → pass or fail per step. `raw`: { opened,
 * movedInside (focus inside after opening), tabs (after each Tab press, was
 * focus inside), closedBy ("escape" | "cancel" | ""), returned (focus back on
 * the opener), focusAfterOpen / focusAfterClose (where focus was, in words) }.
 * A step that could not run (the dialog never opened, never closed) is "not run".
 */
export function summariseDialogFocus(raw) {
  const step = (ok) => (ok ? "pass" : "fail");
  if (!raw?.opened) return { opened: false, steps: Object.fromEntries(DIALOG_STEPS.map((s) => [s, "not run"])) };
  const tabs = raw.tabs ?? [];
  const left = tabs.indexOf(false);
  return {
    opened: true,
    tab_presses: tabs.length,
    left_after_tab: left === -1 ? null : left + 1,
    closed_by: raw.closedBy || null,
    focus_after_open: raw.focusAfterOpen ?? null,
    focus_after_close: raw.focusAfterClose ?? null,
    steps: {
      focus_moved_inside: step(raw.movedInside),
      tab_stays_inside: tabs.length ? step(left === -1) : "not run",
      closes: step(Boolean(raw.closedBy)),
      focus_returned: raw.closedBy ? step(raw.returned) : "not run",
    },
  };
}

const DIALOG_FAILURE = {
  focus_moved_inside: "focus_not_moved_inside",
  tab_stays_inside: "tab_leaves_dialog",
  closes: "not_closed",
  focus_returned: "focus_not_returned",
};

/**
 * Pages and dialogs with a keyboard problem, ranked by how many they are,
 * most first — the shape of resize.ranked: { pass: "tab" | "dialog", kind,
 * pages, page_count } (a dialog's name stands in its `pages`).
 */
export function rankKeyboard(pages, dialogs = {}) {
  const by = new Map();
  const add = (pass, kind, page) => {
    const id = `${pass}|${kind}`;
    if (!by.has(id)) by.set(id, { pass, kind, pages: [] });
    by.get(id).pages.push(page);
  };
  for (const [page, p] of Object.entries(pages)) {
    if (p.focus.no_visible_focus > 0) add("tab", "no_visible_focus", page);
    if (p.focus.low_contrast > 0) add("tab", "low_focus_contrast", page);
    if (!p.tab_order.in_order) add("tab", "tab_order", page);
  }
  for (const [name, d] of Object.entries(dialogs)) {
    if (!d.opened) add("dialog", "not_opened", name);
    for (const s of DIALOG_STEPS) if (d.steps[s] === "fail") add("dialog", DIALOG_FAILURE[s], name);
  }
  return sortRanked(by);
}

/** The `keyboard` block of e2e/a11y-report.json: the bar, each page's and dialog's results, ranked. Report-only. */
export function keyboardReport(pages, dialogs = {}) {
  return {
    viewport_px: KEYBOARD_VIEWPORT.width,
    max_stops: MAX_TAB_STOPS,
    bar: { focus_contrast: FOCUS_CONTRAST_MIN },
    report_only: true,
    pages,
    dialogs,
    ranked: rankKeyboard(pages, dialogs),
  };
}

/** What e2e/phone-baseline.json keeps of the keyboard pass: counts per page, steps per dialog. Never compared. */
export function keyboardBaseline(keyboard) {
  const pages = Object.fromEntries(
    Object.entries(keyboard.pages ?? {}).map(([name, p]) => [
      name,
      { stops: p.stops, no_visible_focus: p.focus.no_visible_focus, low_focus_contrast: p.focus.low_contrast, out_of_order: p.tab_order.out_of_order },
    ]),
  );
  const dialogs = Object.fromEntries(Object.entries(keyboard.dialogs ?? {}).map(([name, d]) => [name, d.steps]));
  return { pages, dialogs };
}
