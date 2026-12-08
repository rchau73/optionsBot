// Pure helpers of the content states and the WebKit pass (#1018), report-only:
// the screens a person sees with content (assistant answers and drafts, How it
// works with a bot, a USDC bot) and, on the iPhone's browser engine, every
// page. What the browser measured (e2e/measure.js measurePage, measureResize,
// measureFields) becomes four findings per screen and width: page overflow,
// small controls, form fields under 16 px and clipped text. Nothing here is
// compared with e2e/phone-baseline.json: it fails no run. No browser, no file
// system: Jest tests it directly (__tests__/phone-states.test.js).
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

/** A screen that was measured: its figures per width (STATE_WIDTHS names). */
export function measuredState(what, path, widths) {
  return { what, path, status: "measured", widths };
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
