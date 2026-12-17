// The phone ratchet (#1116, epic E12): the figures the phone run measures,
// report-only until now, become one number per screen and metric, kept under
// `ratchet` in e2e/phone-baseline.json. A run may not make a number worse than
// its baseline (beyond the metric's tolerance); a better number is written
// only by an explicit `bash scripts/phone_ratchet.sh --update`, as
// scripts/check_cover.sh does for coverage. Screens with known open findings
// keep their current value as the baseline: this fixes none of them.
//
// Pure: no browser, no file system. scripts/phone_ratchet.sh
// (frontend/scripts/phone-ratchet.mjs) reads the run's three reports and the
// baseline; Jest tests this directly (__tests__/phone-ratchet.test.js).
import { MIN_TEXT_PX } from "../lib/a11y.js";
import { KEYBOARD_REASONS, OVERFLOW_TOLERANCE_PX } from "./phone.js";

/** The width the pages are ratcheted at: the small phone. */
export const RATCHET_WIDTH = "360";

/**
 * The metrics, each with the direction that is worse and a few words for the
 * failure message. `higher`: more is worse; `lower`: less is worse.
 */
export const RATCHET_METRICS = {
  overflow_px: { worse: "higher", words: "page overflow (px)" },
  small_targets: { worse: "higher", words: "kinds of tap target under 44 px" },
  smallest_text_px: { worse: "lower", words: "smallest drawn text (px)" },
  focus_failures: { worse: "higher", words: "focus failures" },
  requests_per_min: { worse: "higher", words: "requests per minute, visible" },
  bytes_per_min: { worse: "higher", words: "bytes per minute, visible" },
};

/**
 * Bytes may grow 5 % over the baseline before the check fails. An
 * assumption of the story (#1116), not a measured noise level: revisit it
 * once a few CI runs show how much the demo's responses vary.
 */
export const BYTES_TOLERANCE = 0.05;

/**
 * Requests may grow 10 % over the baseline (plus one response per endpoint)
 * before the check fails. Measured, not assumed: the first CI run of the
 * ratchet (PR #1124) counted 3.7–5.5 % more requests on account, details and
 * overview (~1000 a minute each) than the local run the baseline came from,
 * a runner's speed, not a change; twice that keeps a margin. A poller sent
 * twice as often still fails.
 */
export const REQUESTS_TOLERANCE = 0.1;

/** A chart label's drawn size is font size × the SVG's scale: a tenth of a pixel is rounding, not a change. */
export const TEXT_TOLERANCE_PX = 0.1;

/** The command that writes better values and new screens into the baseline. */
export const UPDATE_COMMAND = "bash scripts/phone_ratchet.sh --update";

const round1 = (n) => Math.round(n * 10) / 10;

// The smallest of `sizes` (numbers > 0), at most MIN_TEXT_PX: a screen with no
// text under the bar is held at the bar, so text shrinking below it fails.
function smallestText(sizes) {
  const real = sizes.filter((n) => typeof n === "number" && n > 0);
  return round1(Math.min(MIN_TEXT_PX, ...real));
}

const FOCUS_REASONS = new Set([KEYBOARD_REASONS.noFocus, KEYBOARD_REASONS.lowContrast]);

/** A page's screen name: "<page> 360 px". */
export function pageScreen(page) {
  return `${page} ${RATCHET_WIDTH} px`;
}

/**
 * The run's figures as screens → metrics, from the three reports the phone run
 * writes: `measured` (docs/responsive-measured.json: pages, content states),
 * `a11y` (e2e/a11y-report.json: small text and targets, the keyboard pass) and
 * `dataUse` (e2e/data-use-report.json). Each may be missing: its metrics are
 * then absent. → { screens: { name: { metric: value } }, allowance: { name:
 * { requests_per_min, bytes_per_min } } }, the allowance being what the
 * pollers' timing alone can add (one more response per endpoint).
 */
export function ratchetOf({ measured, a11y, dataUse } = {}) {
  const screens = {};
  const allowance = {};
  const set = (screen, metric, value) => {
    if (value === undefined || value === null || Number.isNaN(value)) return;
    (screens[screen] ??= {})[metric] = value;
  };

  // Pages at 360 px: overflow from the width report, targets and text from the a11y report.
  for (const [page, p] of Object.entries(measured?.pages ?? {})) {
    const w = p.widths?.[RATCHET_WIDTH];
    if (w) set(pageScreen(page), "overflow_px", w.overflow?.overflow_px);
  }
  for (const [page, p] of Object.entries(a11y?.pages ?? {})) {
    set(pageScreen(page), "small_targets", (p.small_targets ?? []).length);
    set(pageScreen(page), "smallest_text_px", smallestText((p.small_text ?? []).map((t) => t.font_px)));
  }
  // The keyboard pass: kinds of control without a visible focus or with one under 3:1, and each dialog's failed steps.
  const keyboard = a11y?.keyboard ?? measured?.keyboard;
  for (const [page, k] of Object.entries(keyboard?.pages ?? {})) {
    set(pageScreen(page), "focus_failures", (k.findings ?? []).filter((f) => FOCUS_REASONS.has(f.reason)).length);
  }
  for (const [name, d] of Object.entries(keyboard?.dialogs ?? {})) {
    const steps = Object.values(d.steps ?? {});
    set(`dialog ${name} (keyboard)`, "focus_failures", d.opened === false ? steps.length : steps.filter((s) => s === "fail").length);
  }

  // Content states at each of their widths; the price chart adds its drawn text.
  for (const [name, s] of Object.entries(measured?.content_states?.states ?? {})) {
    if (s.status !== "measured") continue;
    for (const [width, w] of Object.entries(s.widths ?? {})) {
      const screen = `state ${name} ${width} px`;
      set(screen, "overflow_px", w.overflow_px);
      set(screen, "small_targets", (w.small_controls ?? []).length);
      const drawn = s.chart?.widths?.[width]?.drawn_text;
      if (drawn) set(screen, "smallest_text_px", smallestText([drawn.axis_css_px, drawn.signal_label_css_px]));
    }
  }

  // Data use per menu page, visible.
  for (const [page, p] of Object.entries(dataUse?.pages ?? {})) {
    const v = p.visible;
    if (!v) continue;
    const screen = pageScreen(page);
    set(screen, "requests_per_min", v.requests_per_min);
    set(screen, "bytes_per_min", v.bytes_per_min);
    const perMin = v.window_sec > 0 ? 60 / v.window_sec : 1;
    allowance[screen] = {
      requests_per_min: Math.ceil((v.endpoints ?? 0) * perMin),
      bytes_per_min: Math.ceil((v.largest_bytes ?? 0) * perMin),
    };
  }
  return { screens, allowance };
}

/**
 * How far `metric` may move the worse way from `base` before it counts:
 * 0 for tap targets and focus failures; overflow 0 on a screen that fits, and
 * on one already overflowing the phone check's wobble (OVERFLOW_TOLERANCE_PX:
 * the width of an overflowing table follows the demo's moving prices); a tenth
 * of a pixel for text; for data use, one more response per endpoint (the
 * run's `allowance`) plus REQUESTS_TOLERANCE or BYTES_TOLERANCE of the baseline.
 */
export function toleranceOf(metric, base, allowance = {}) {
  if (metric === "overflow_px") return base > 0 ? OVERFLOW_TOLERANCE_PX : 0;
  if (metric === "smallest_text_px") return TEXT_TOLERANCE_PX;
  if (metric === "requests_per_min") return Math.ceil(base * REQUESTS_TOLERANCE) + (allowance.requests_per_min ?? 0);
  if (metric === "bytes_per_min") return Math.ceil(base * BYTES_TOLERANCE) + (allowance.bytes_per_min ?? 0);
  return 0;
}

// How much worse `now` is than `base` (positive: worse), in the metric's unit.
function worsening(metric, base, now) {
  return RATCHET_METRICS[metric]?.worse === "lower" ? base - now : now - base;
}

/**
 * The run against the baseline's `ratchet` section → { worse, better, missing },
 * one sentence each:
 * - worse: a metric beyond its tolerance, naming the screen, the metric, the baseline and the new value;
 * - missing: a screen or metric measured now and not in the baseline (a new page fails until its baseline is written),
 *   and one in the baseline that this run did not measure;
 * - better: a metric better than the baseline by more than its tolerance (the baseline can be updated).
 * The check fails on any worse or missing line.
 */
export function compareRatchet(baseline, run) {
  const base = baseline?.screens ?? {};
  const worse = [];
  const better = [];
  const missing = [];
  for (const [screen, metrics] of Object.entries(run.screens)) {
    const recorded = base[screen];
    if (!recorded) {
      missing.push(`${screen}: a new screen, not in the baseline: measure it and write its baseline with ${UPDATE_COMMAND}`);
      continue;
    }
    for (const [metric, now] of Object.entries(metrics)) {
      const was = recorded[metric];
      const words = RATCHET_METRICS[metric]?.words ?? metric;
      if (was === undefined) {
        missing.push(`${screen}: ${words} (${metric}) is not in the baseline: write it with ${UPDATE_COMMAND}`);
        continue;
      }
      const tol = toleranceOf(metric, was, run.allowance?.[screen]);
      const delta = worsening(metric, was, now);
      if (delta > tol) worse.push(`${screen}: ${words} (${metric}) is ${now}, baseline ${was} (tolerance ${tol})`);
      else if (-delta > tol) better.push(`${screen}: ${words} (${metric}) is ${now}, baseline ${was}: better, the baseline can be updated with ${UPDATE_COMMAND}`);
    }
  }
  for (const [screen, metrics] of Object.entries(base)) {
    if (!run.screens[screen]) {
      missing.push(`${screen}: in the baseline but not measured by this run (a screen that is gone leaves it with ${UPDATE_COMMAND})`);
      continue;
    }
    for (const metric of Object.keys(metrics)) {
      if (run.screens[screen][metric] === undefined) missing.push(`${screen}: ${metric} is in the baseline but not measured by this run`);
    }
  }
  return { worse: worse.sort(), better: better.sort(), missing: missing.sort() };
}

/**
 * The baseline's `ratchet` section after `--update`: every screen and metric
 * the run measured, at the run's value when it is better beyond the metric's
 * tolerance, else at the baseline's (a worse value
 * keeps its baseline: it still fails, and is raised only by editing the file
 * in a reviewed PR that says why); new screens and metrics at the run's
 * value; screens the run no longer measured dropped. Keys sorted, so the file
 * diffs cleanly.
 */
export function updateRatchet(baseline, run) {
  const base = baseline?.screens ?? {};
  const screens = {};
  for (const screen of Object.keys(run.screens).sort()) {
    const out = {};
    for (const metric of Object.keys(run.screens[screen]).sort()) {
      const now = run.screens[screen][metric];
      const was = base[screen]?.[metric];
      // Better only beyond the tolerance, as compareRatchet reports it: a value within the noise keeps its baseline.
      const better = was !== undefined && -worsening(metric, was, now) > toleranceOf(metric, was, run.allowance?.[screen]);
      out[metric] = was === undefined || better ? now : was;
    }
    screens[screen] = out;
  }
  return { tolerances: tolerancesNote(), screens };
}

/** The tolerances in words, written beside the numbers so a reader of the baseline sees them. */
export function tolerancesNote() {
  return {
    overflow_px: `0 on a screen that fits; ${OVERFLOW_TOLERANCE_PX} px on one already overflowing (moving demo prices)`,
    small_targets: "0",
    smallest_text_px: `${TEXT_TOLERANCE_PX} px (rounding)`,
    focus_failures: "0",
    requests_per_min: `${REQUESTS_TOLERANCE * 100} % (the runner's speed, REQUESTS_TOLERANCE in e2e/ratchet.js) plus one more response per endpoint the page polls (the pollers' timing)`,
    bytes_per_min: `${BYTES_TOLERANCE * 100} % (an assumption, BYTES_TOLERANCE in e2e/ratchet.js) plus each endpoint's largest response`,
  };
}

/** The reports the ratchet reads, relative to frontend/, by the name ratchetOf takes them under. */
export const RATCHET_REPORTS = {
  measured: "docs/responsive-measured.json",
  a11y: "e2e/a11y-report.json",
  dataUse: "e2e/data-use-report.json",
};

/**
 * One ratchet run, without the file system: `reports` holds each of
 * RATCHET_REPORTS parsed (or undefined when its file is missing), `baseline`
 * the parsed e2e/phone-baseline.json. → { code, out, baseline }: the exit
 * code (0 pass, 1 worse or missing, 2 cannot run), the lines to print, and
 * with `update` the whole baseline to write (other sections untouched).
 * CI never updates (as the phone check never records its baseline there, #739).
 */
export function runRatchet({ reports, baseline, update = false, ci = false }) {
  const absent = Object.entries(RATCHET_REPORTS).filter(([key]) => !reports?.[key]).map(([, file]) => `frontend/${file}`);
  if (absent.length) return { code: 2, out: [`phone ratchet: no report at ${absent.join(", ")}: run npm run test:phone first`] };
  if (update && ci) return { code: 2, out: [`phone ratchet: --update in CI: the baseline is written only locally and committed in a reviewed PR`] };
  const run = ratchetOf(reports);
  const { worse, better, missing } = compareRatchet(baseline?.ratchet, run);
  const out = [];
  if (update) {
    const next = { ...baseline, ratchet: updateRatchet(baseline?.ratchet, run) };
    out.push(`phone ratchet: baseline updated (${Object.keys(next.ratchet.screens).length} screens): review and commit frontend/e2e/phone-baseline.json`);
    if (worse.length) out.push(`Still worse than the baseline (kept; fix them, or raise them by hand in a PR that says why):`, ...worse);
    return { code: worse.length ? 1 : 0, out, baseline: next };
  }
  if (better.length) out.push(`Better than the baseline (${better.length}):`, ...better);
  if (missing.length) out.push(`Not in the baseline, or not measured (${missing.length}):`, ...missing);
  if (worse.length) out.push(`Worse than the baseline (${worse.length}):`, ...worse);
  const screens = Object.keys(run.screens).length;
  if (!worse.length && !missing.length) out.push(`phone ratchet: ${screens} screens, none worse than frontend/e2e/phone-baseline.json`);
  else out.push(`phone ratchet: failed, ${worse.length} worse and ${missing.length} not in the baseline or not measured`);
  return { code: worse.length || missing.length ? 1 : 0, out };
}
