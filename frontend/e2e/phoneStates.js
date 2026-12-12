// Pure helpers of the content states and the WebKit pass (#1018), report-only:
// the screens a person sees with content (assistant answers and drafts, How it
// works with a bot, a USDC bot) and, on the iPhone's browser engine, every
// page. What the browser measured (e2e/measure.js measurePage, measureResize,
// measureFields) becomes four findings per screen and width: page overflow,
// small controls, form fields under 16 px and clipped text. Nothing here is
// compared with e2e/phone-baseline.json: it fails no run. No browser, no file
// system: Jest tests it directly (__tests__/phone-states.test.js).
import { MIN_TEXT_PX } from "../lib/a11y.js";
import { CHART_FONT_PX, CHART_RANGES, DEFAULT_RANGE, RIGHT_OFFSET_BARS, SIGNAL_SIZE } from "../lib/chartSizes.js";
import { TARGET_AAA, normaliseLabel, smallKinds } from "./phone.js";

/** Both passes measure at a small Android and an iPhone 12–15 (#1018). */
export const STATE_WIDTHS = [
  { name: "360", width: 360, height: 800 },
  { name: "390", width: 390, height: 844 },
];

/** iOS Safari zooms the page when a form field under this size gets focus (responsive-audit.md pattern 5). */
export const FIELD_MIN_PX = 16;

/** The demo's USDC-settled bot (cmd/monitor-demo -underlying SOL), answered in the browser only. */
export const USDC_BOT = "sol";

/**
 * The content states, each { name, path, what }, in alphabetical order of
 * name: the page each opens on and what it shows. How each is reached and
 * what is answered in the browser is e2e/contentStates.js (STATE_SETUP).
 */
export const CONTENT_STATES = [
  { name: "assistant-answer", path: "/", what: "the assistant panel with an answer, its source chips and Did this help?" },
  { name: "assistant-draft", path: "/", what: "the assistant panel with a report's draft request card" },
  { name: "assistant-my-requests", path: "/", what: "the assistant panel's My requests tab with three requests" },
  { name: "assistant-request-check", path: "/", what: "the assistant panel with a report's request check (two items missing)" },
  { name: "assistant-survey", path: "/", what: "the assistant panel with the monthly NPS question card" },
  { name: "how-it-works-bot", path: "/how-it-works?bot=btc", what: "How it works with the BTC bot chosen: its pictures and cards" },
  { name: "overview-price-chart", path: "/?bot=btc", what: "the phone overview's price chart with a breakout hedge: its levels, signal arrows and labels" },
  { name: "usdc-income", path: `/income?bot=${USDC_BOT}`, what: "Income of a USDC-settled bot" },
  { name: "usdc-overview", path: `/?bot=${USDC_BOT}`, what: "the phone overview of a USDC-settled bot" },
  { name: "usdc-positions", path: `/positions?bot=${USDC_BOT}`, what: "Positions of a USDC-settled bot" },
  { name: "usdc-worst-case", path: `/worst-case?bot=${USDC_BOT}`, what: "Worst case of a USDC-settled bot" },
];

/** The finding kinds, in the order the report and the ranked list use. */
export const STATE_FINDINGS = ["overflow", "small_control", "small_field", "clipped_text"];

/**
 * One screen at one width → its four findings. `raw` is { page: measurePage(),
 * resize: measureResize(), fields: measureFields() }; controls under 44 px are
 * one entry per kind (smallKinds), fields and clipped texts one per label.
 */
export function summarisePhoneState(raw) {
  const page = raw?.page ?? {};
  const overflow = page.overflow ?? { scrollWidth: 0, clientWidth: 0, causes: [] };
  const small = smallKinds(page.controls ?? [], TARGET_AAA);
  const fields = (raw?.fields ?? []).filter((f) => f.fontPx > 0 && f.fontPx < FIELD_MIN_PX);
  const byKey = (items, keyOf) => {
    const by = new Map();
    for (const it of items) {
      const key = keyOf(it);
      if (by.has(key)) by.get(key).count += 1;
      else by.set(key, { key, selector: it.selector ?? "", count: 1, ...(it.fontPx ? { font_px: it.fontPx } : {}) });
    }
    return [...by.values()].sort((a, b) => a.key.localeCompare(b.key));
  };
  return {
    overflow_px: Math.max(0, Math.round((overflow.scrollWidth ?? 0) - (overflow.clientWidth ?? 0))),
    overflow_causes: (overflow.causes ?? []).map((c) => `${normaliseLabel(c.panel)} › ${c.element}`).sort(),
    small_controls: small.map((k) => ({ key: k.key, width: k.width, height: k.height, count: k.count })),
    small_fields: byKey(fields, (f) => `${normaliseLabel(f.panel) || "Page"} › ${f.kind} "${normaliseLabel(f.label) || "(no label)"}"`),
    // Screen-reader-only text is clipped on purpose (measureResize marks it srOnly): not a finding.
    clipped_text: byKey((raw?.resize?.clipped ?? []).filter((c) => !c.srOnly), (c) => `${c.tag} "${normaliseLabel(c.text) || "(no text)"}"`),
  };
}

/**
 * A screen that was measured: its figures per width (STATE_WIDTHS names), and
 * what a state measures beyond the four findings (`more`, e.g. the price chart's `chart`).
 */
export function measuredState(what, path, widths, more = {}) {
  return { what, path, status: "measured", widths, ...more };
}

/**
 * A screen that did not render (its setup or the element that shows its state
 * never appeared): listed with the reason, never counted as measured or passing.
 */
export function notRenderedState(what, path, error) {
  const reason = String(error?.message ?? error ?? "").split("\n")[0].trim() || "it did not render (no reason given)";
  return { what, path, status: "not_rendered", reason };
}

// Whether one width's figures hold a finding of `kind`.
function hasFinding(w, kind) {
  if (kind === "overflow") return w.overflow_px > 0;
  if (kind === "small_control") return w.small_controls.length > 0;
  if (kind === "small_field") return w.small_fields.length > 0;
  return w.clipped_text.length > 0;
}

/**
 * Every finding of `states` ranked by the number of screens it is on, most
 * first, then kind and key: { kind, key, screens, screen_count }. A key names
 * what it is (the control, the field, the text, or the overflow's causes).
 * Only measured screens count; the order of docs/product/responsive-a11y-baseline.md.
 */
export function rankPhoneStates(states) {
  const by = new Map();
  const add = (kind, key, screen) => {
    const id = `${kind}|${key}`;
    if (!by.has(id)) by.set(id, { kind, key, screens: new Set() });
    by.get(id).screens.add(screen);
  };
  for (const [name, s] of Object.entries(states)) {
    if (s.status !== "measured") continue;
    for (const w of Object.values(s.widths)) {
      if (w.overflow_px > 0) add("overflow", w.overflow_causes.join(", ") || "(no cause named)", name);
      for (const c of w.small_controls) add("small_control", c.key, name);
      for (const f of w.small_fields) add("small_field", f.key, name);
      for (const c of w.clipped_text) add("clipped_text", c.key, name);
    }
  }
  return [...by.values()]
    .map((f) => ({ kind: f.kind, key: f.key, screens: [...f.screens].sort(), screen_count: f.screens.size }))
    .sort((a, b) => b.screen_count - a.screen_count || STATE_FINDINGS.indexOf(a.kind) - STATE_FINDINGS.indexOf(b.kind) || a.key.localeCompare(b.key));
}

/**
 * The report of a pass (`engine`: chromium or webkit): the widths, each
 * screen's figures, the screens that did not render with their reasons, per
 * kind the screens with a finding, and the ranked list. `report_only`: it
 * fails no run.
 */
export function phoneStatesReport(engine, states, generatedAt) {
  const measured = Object.entries(states).filter(([, s]) => s.status === "measured");
  const screensWith = Object.fromEntries(
    STATE_FINDINGS.map((kind) => [kind, measured.filter(([, s]) => Object.values(s.widths).some((w) => hasFinding(w, kind))).map(([n]) => n).sort()]),
  );
  return {
    generated_at: generatedAt,
    engine,
    report_only: true,
    widths: STATE_WIDTHS.map((w) => ({ name: w.name, width: w.width, height: w.height })),
    bar: { min_tap_px: TARGET_AAA, field_min_px: FIELD_MIN_PX },
    measured: measured.length,
    not_rendered: Object.entries(states)
      .filter(([, s]) => s.status !== "measured")
      .map(([name, s]) => ({ name, reason: s.reason }))
      .sort((a, b) => a.name.localeCompare(b.name)),
    screens_with: screensWith,
    states,
    ranked: rankPhoneStates(states),
  };
}

// --- The Overview's price chart (#1072), report-only ---------------------------

/** The phone overview's BTC price chart: the <figure> the content state "overview-price-chart" measures. */
export const CHART_SELECTOR = '[data-testid="phone-overview"] figure[data-testid="price-chart-BTC"]';

/**
 * The size the chart draws its canvas text at. A canvas is not an SVG: no
 * text can be read back, so the size is the chart's own constant
 * (lib/chartSizes.js CHART_FONT_PX, which the library draws the axis, the
 * line names and the signal labels at), in CSS px against the 12 px bar, and
 * × the device scale in device pixels.
 */
export function chartDrawnText(dpr = 1) {
  const scale = dpr > 0 ? dpr : 1;
  return {
    axis_css_px: CHART_FONT_PX,
    signal_label_css_px: CHART_FONT_PX,
    signal_arrow_size: SIGNAL_SIZE,
    device_scale: scale,
    device_px: CHART_FONT_PX * scale,
    min_text_px: MIN_TEXT_PX,
    under_min: CHART_FONT_PX < MIN_TEXT_PX,
    source: "lib/chartSizes.js CHART_FONT_PX: the library draws the axis, the line names and the signal labels at the layout's fontSize",
  };
}

/** The days the pressed range button shows (0: every candle); the chart's default range when none is pressed. */
export function rangeDaysOf(controls = []) {
  const pressed = controls.find((c) => c.pressed && CHART_RANGES.some((r) => r.key === c.label));
  const key = pressed?.label ?? DEFAULT_RANGE;
  return CHART_RANGES.find((r) => r.key === key)?.days ?? 0;
}

/**
 * Which signal labels share horizontal space on the same side of the candles
 * (Long under them, Short, Stop and Exit over them). Estimated, as a canvas
 * cannot be read back: each label is centred on its candle, x from the bar
 * spacing (the pane's width over the bars shown: the range, or every candle,
 * plus RIGHT_OFFSET_BARS empty ones), its width as drawn at CHART_FONT_PX.
 * signals: [{ key, index (its candle, 0 = oldest), position, width }].
 * Two labels overlap when their centres are nearer than half their widths
 * together; gap_px is how far apart their edges are (negative: overlapping).
 */
export function signalLabelOverlaps(signals, { paneWidth = 0, candles = 0, rangeDays = 0 } = {}) {
  const zoomed = rangeDays > 0 && candles > rangeDays;
  const first = zoomed ? candles - 1 - rangeDays : 0;
  const bars = (zoomed ? rangeDays + 1 : candles) + RIGHT_OFFSET_BARS;
  const spacing = paneWidth > 0 && candles > 0 ? paneWidth / bars : 0;
  const placed = (signals ?? [])
    .filter((s) => Number.isInteger(s.index) && s.index >= first && s.index < candles)
    .map((s) => ({ ...s, x: (s.index - first + 0.5) * spacing }));
  const pairs = [];
  for (let i = 0; i < placed.length; i++) {
    for (let j = i + 1; j < placed.length; j++) {
      const a = placed[i];
      const b = placed[j];
      if (a.position !== b.position) continue;
      const gap = Math.abs(a.x - b.x) - (a.width + b.width) / 2;
      if (gap < 0) pairs.push({ a: a.key, b: b.key, gap_px: Math.floor(gap) });
    }
  }
  return {
    method: "estimated from the bar spacing and each label's drawn width (a canvas is not readable)",
    bar_spacing_px: Math.round(spacing * 10) / 10,
    shown: placed.length,
    off_range: (signals ?? []).length - placed.length,
    overlap: pairs.length > 0,
    overlapping_pairs: pairs,
  };
}

/**
 * One width of the chart: measureChart's reading → its width against the
 * viewport, any horizontal overflow (past the viewport's edge or inside its
 * frame), the drawn text size, every control against 44 px, and the signal
 * labels' overlaps. `signals`: e2e/chartFixture.js CHART_SIGNALS (their label
 * widths are the reading's `label_widths`, in the same order); the demo's
 * candles run to today, so a signal `days_ago` days back is candle
 * candles − 1 − days_ago. No price or amount is kept.
 */
export function summariseChart(raw, signals = []) {
  if (!raw) return { found: false };
  const fig = raw.figure ?? { left: 0, right: 0, width: 0 };
  const overflow = Math.max(0, Math.round(fig.right - raw.viewport), Math.round(-fig.left), Math.round(raw.frame?.overflow_px ?? 0));
  const controls = (raw.controls ?? []).map((c) => ({
    group: c.group,
    label: c.label,
    width: Math.round(c.width),
    height: Math.round(c.height),
    under_44: c.width < TARGET_AAA || c.height < TARGET_AAA,
  }));
  const candles = raw.candles ?? 0;
  const labels = signals.map((s, i) => ({
    key: `${s.label.replace(/\s*·\s*stop .*$/, "")} (${s.days_ago} days ago)`,
    index: candles - 1 - s.days_ago,
    position: s.position,
    width: raw.label_widths?.[i] ?? 0,
  }));
  return {
    found: true,
    viewport_px: raw.viewport,
    chart_width_px: Math.round(fig.width),
    pane_width_px: Math.round(raw.pane?.width ?? 0),
    fits: overflow === 0,
    overflow_px: overflow,
    drawn_text: chartDrawnText(raw.dpr),
    controls,
    controls_under_44: controls.filter((c) => c.under_44).length,
    signal_labels: signalLabelOverlaps(labels, { paneWidth: raw.pane?.width ?? 0, candles, rangeDays: rangeDaysOf(raw.controls) }),
  };
}

const DAY_RE = /\b\d{4}-\d{2}-\d{2}\b/;
const OHLC_RE = /\bO \S+ H \S+ L \S+ C \S+/;

/**
 * Whether a gesture brought up another candle's figures in the chart's
 * corner readout: "yes" when its day changed from `before` and it shows an
 * open, high, low and close; "no" otherwise; "not measured" without a reading.
 */
export function readoutAnswer(before, after) {
  if (typeof after !== "string") return "not measured";
  const was = typeof before === "string" ? before.match(DAY_RE)?.[0] : null;
  const now = after.match(DAY_RE)?.[0];
  return now && now !== was && OHLC_RE.test(after) ? "yes" : "no";
}

/**
 * The touch readout at 360 px: raw { width, before, tap, drag, long_press,
 * not_measured, error } (the readout's text before and after each gesture)
 * → for each gesture yes, no or not measured, and `ohlc_by_touch`: does a tap
 * or a drag show a candle's open, high, low and close. The readout's text
 * itself (its prices) is not kept.
 */
export function summariseReadout(raw) {
  const r = raw ?? {};
  if (r.error) return { width: r.width ?? null, ohlc_by_touch: "not measured", reason: String(r.error).split("\n")[0] };
  const by = { tap: readoutAnswer(r.before, r.tap), drag: readoutAnswer(r.before, r.drag), long_press: readoutAnswer(r.before, r.long_press) };
  const touched = [by.tap, by.drag];
  const ohlc = touched.includes("yes") ? "yes" : touched.every((a) => a === "not measured") ? "not measured" : "no";
  return { width: r.width ?? null, shows_by: by, ohlc_by_touch: ohlc, ...(r.not_measured ? { not_measured: r.not_measured } : {}) };
}
