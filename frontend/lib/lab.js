// The strategy-change lab's read-only API (#539, epic E9): the comparison runs
// cmd/compare wrote (<COMPARE_DIR>/<UTC time>/report.json, read through
// lib/compare.js) with the setting changed and the headline numbers, the
// label and the risk beside every return. Nothing here writes, and nothing
// here applies a setting: a change takes effect only after a manager confirms.
import fs from "node:fs";
import path from "node:path";
import labSettings from "@/content/lab-settings.json";
import labStress from "@/content/lab-stress.json";
import { LIST_LIMIT, listReports, readReport } from "@/lib/compare";
import { catalogueKey } from "@/lib/labvalidate";

/**
 * The L10 gate (docs/legal/preliminary-answers.md, question L10): the AI
 * analysis beside a report (analysis.json, cmd/analyze) is shown only when
 * this is true. A plain constant, no setting and no env var: opening it is a
 * code change, and __tests__/lab-route.test.js pins it to false until
 * counsel's L10 answer is recorded in that file.
 */
export const L10_ANALYSIS_GATE_OPEN = false;

/** What `analysis` says while the gate is closed. */
export const ANALYSIS_WITHHELD = "withheld pending legal review";

/**
 * What `analysis` says, once the gate is open, for an analysis that quoted a
 * number the run does not contain (#1117): aianalysis.Refusal, word for word
 * (tests/aianalysis_refusal_test.go), in the file aianalysis.WithheldFile.
 */
export const ANALYSIS_REFUSED = "The analysis quoted a number the run does not contain, so it is withheld";
const ANALYSIS_WITHHELD_FILE = "analysis_withheld.json";

/** The label every lab result carries. */
export const LAB_LABEL = "backtested, not a forecast";

const pct = (part, whole) => (Number.isFinite(part) && Number.isFinite(whole) && whole > 0 ? (part / whole) * 100 : null);
const num = (v) => (Number.isFinite(v) ? v : null);

/** A folder time (20261012T093000Z) as an ISO time. */
export function runTime(id) {
  const m = /^(\d{4})(\d{2})(\d{2})T(\d{2})(\d{2})(\d{2})Z$/.exec(id);
  return m ? `${m[1]}-${m[2]}-${m[3]}T${m[4]}:${m[5]}:${m[6]}Z` : null;
}

/**
 * One config's headline in percentages only (amounts stay in the report):
 * the return with its risk beside it — worst week, drawdown and fees as % of
 * the run's starting equity. A run that did not happen or failed is null.
 */
function backtestFigures(run, equityUSD) {
  if (!run || run.error) return null;
  return {
    return_pct: num(run.return_pct),
    worst_week_pct: num(run.worst_week_pct),
    max_drawdown_pct: num(run.max_drawdown_pct),
    fees_pct: pct(run.fees_usd, equityUSD),
  };
}

function replayFigures(run, equity) {
  if (!run || run.error) return null;
  return {
    return_pct: num(run.return_pct),
    worst_week_pct: num(run.worst_week_pct),
    max_drawdown_pct: pct(run.max_drawdown, equity),
    fees_pct: pct(run.fees, equity),
  };
}

/** The base and proposed headline of one source, or null when it did not run. */
function source(section, figures, equity) {
  if (section?.ran !== true) return null;
  return { base: figures(section.base, equity), proposed: figures(section.proposed, equity) };
}

/** How often the proposal won per window (-windows), or null without them. */
function windowWins(windows) {
  const s = windows?.summary;
  if (!s) return null;
  const one = (x) => (x ? { run: x.run ?? 0, proposed_wins: x.proposed_wins ?? 0, base_wins: x.base_wins ?? 0 } : null);
  return { backtest: one(s.backtest), replay: one(s.replay) };
}

/** One config's week of the history in percentages only: { week, pct }, or null. */
const historyWeek = (w) => (w && typeof w.label === "string" ? { week: w.label, pct: num(w.pct) } : null);

/** One source of the history: weeks counted and named, percentages only (amounts stay in the report). */
function historySource(s) {
  if (!s) return null;
  return {
    run: s.run ?? 0,
    of: s.of ?? 0,
    better: s.better ?? 0,
    worse: s.worse ?? 0,
    tied: s.tied ?? 0,
    // Weeks with no data, named: never counted as a tie or a zero.
    missing: Array.isArray(s.missing) ? s.missing : [],
    worst_week: { base: historyWeek(s.worst_week_base), proposed: historyWeek(s.worst_week_proposed) },
    largest_drawdown: { base: historyWeek(s.largest_drawdown_base), proposed: historyWeek(s.largest_drawdown_proposed) },
  };
}

/**
 * The run's 12-week history (#982), week by week: how many weeks the proposal did better, worse or tied,
 * each config's worst week and largest weekly drawdown, the weeks with no data. Null for a report without
 * one (written before #982, or its history pass failed).
 */
export function historyOf(h) {
  if (!h || typeof h !== "object") return null;
  return {
    label: LAB_LABEL,
    weeks: Number.isInteger(h.weeks) ? h.weeks : null,
    from: typeof h.from === "string" ? h.from.slice(0, 10) : null,
    to: typeof h.to === "string" ? h.to.slice(0, 10) : null,
    backtest: historySource(h.backtest),
    replay: historySource(h.replay),
  };
}

/**
 * Where the history stands when the report has none (#982, compare.HistoryStatus): { state, started_at, note }
 * with state "running" (still being computed) or "not_run"; null for a report written before it.
 */
export function historyStatusOf(st) {
  if (!st || (st.state !== "running" && st.state !== "not_run")) return null;
  return {
    state: st.state,
    started_at: typeof st.started_at === "string" ? st.started_at : null,
    note: typeof st.note === "string" && st.note !== "" ? st.note : null,
  };
}

/** One config's outcome of a shock in percentages only, or null when it is missing or failed (its error is never served). */
function shockFigures(outcomes, shock) {
  const o = Array.isArray(outcomes) ? outcomes.find((x) => x?.shock === shock) : null;
  if (!o || o.error) return null;
  return { return_pct: num(o.return_pct), worst_equity_pct: num(o.worst_equity_pct), worst_mm_pct: num(o.worst_mm_pct) };
}

/** The catalogue title of a report key (dte_delta_matrix[0].dte → its "[]" entry), or null. */
function settingTitle(key) {
  const k = catalogueKey(String(key));
  return labSettings.settings.find((s) => s.key === k)?.title ?? null;
}

/**
 * The run's stress block (#998): each standard shock (content/lab-stress.json, from evidence.ShockTitles) with
 * the current and the proposed settings' return, lowest equity and highest maintenance margin in percent, the
 * captured book's time, and the changed settings the stress cannot see. Percentages only: never the outcome's
 * amounts, command or error, nor the report's source or note (they hold amounts or file paths); a stress that
 * did not run says so in one fixed sentence and shows no figure. A SOL or XRP run (#1092: `reason`
 * linear_not_validated) never shows a figure, even one in the file, and says why in its own fixed sentence.
 */
export function stressOf(stress) {
  const linear = stress?.reason === labStress.reason_linear;
  const ran = stress?.ran === true && !linear;
  const keys = Array.isArray(stress?.not_modelled) ? stress.not_modelled.filter((k) => typeof k === "string") : [];
  return {
    label: LAB_LABEL,
    ran,
    note: ran ? null : linear ? labStress.not_run_linear : labStress.not_run,
    book_at: ran && typeof stress.book_at === "string" ? stress.book_at : null,
    shocks: ran
      ? labStress.shocks.map(({ shock, title }) => ({ shock, title, base: shockFigures(stress.base, shock), proposed: shockFigures(stress.proposed, shock) }))
      : [],
    not_modelled: keys.length ? { settings: keys.map((key) => ({ key, title: settingTitle(key) })), note: labStress.not_modelled } : null,
  };
}

/** The report as served (#998): its stress section reduced to what stressOf shows, so no amount, command or path leaves. */
function servedReport(report) {
  if (!report.stress) return report;
  const keep = (outcomes) =>
    Array.isArray(outcomes) ? outcomes.map((o) => ({ shock: o?.shock ?? null, ...shockFigures([o], o?.shock), failed: Boolean(o?.error) })) : outcomes;
  const s = report.stress;
  if (s.reason === labStress.reason_linear) {
    // A USDC-settled run (#1092): the fixed code only, never an outcome.
    return { ...report, stress: { ran: false, reason: labStress.reason_linear, book_at: null, base: null, proposed: null, not_modelled: s.not_modelled ?? [] } };
  }
  return { ...report, stress: { ran: s.ran === true, book_at: s.book_at ?? null, base: keep(s.base), proposed: keep(s.proposed), not_modelled: s.not_modelled ?? [] } };
}

/** What the fragility check says when the run has none. */
export const FRAGILITY_NOT_RUN = "no fragility check was run for this setting";

/**
 * The run's fragility check across every checked setting (#1017): `neighbours` (the first, kept for older
 * readers) and `neighbours_more`, each { key, title, cliffs }, and `not_checked`, each { key, title, reason }
 * (not a number, or out of time: never read as "no sharp change"). `cliffs` is every cliff of every check,
 * null when no setting was checked. Null for a report without a check. Setting keys and reasons only: no amount.
 */
export function fragilityOf(report) {
  const checks = [report?.neighbours, ...(Array.isArray(report?.neighbours_more) ? report.neighbours_more : [])].filter(
    (n) => n && typeof n === "object",
  );
  const notChecked = (Array.isArray(report?.neighbours_not_checked) ? report.neighbours_not_checked : [])
    .filter((n) => n && typeof n.key === "string")
    .map((n) => ({ key: n.key, title: n.title || settingTitle(n.key), reason: typeof n.reason === "string" ? n.reason : "not checked" }));
  if (!checks.length && !notChecked.length) return null;
  const checked = checks.map((n) => ({
    key: n.key ?? null,
    title: n.title || (n.key ? settingTitle(n.key) : null),
    cliffs: Array.isArray(n.cliffs) ? n.cliffs : [],
  }));
  return { checked, not_checked: notChecked, cliffs: checked.length ? checked.flatMap((c) => c.cliffs) : null };
}

/** A count of days from the report, or null when it has none (a report written before #926). */
const dayCount = (v) => (Number.isInteger(v) && v >= 0 ? v : null);

/** The headline of one parsed report: what changed and the numbers that decide it. */
export function headline(report) {
  const f = fragilityOf(report);
  const stress = stressOf(report.stress);
  return {
    changed: (report.diffs ?? []).map((d) => ({ key: d.key, base: d.base, proposed: d.proposed })),
    // How many of the window's days the replay had recorded books for (#926): counts, never an amount.
    replay_days: dayCount(report.replay_days),
    window_days: dayCount(report.window_days),
    backtest: source(report.backtest, backtestFigures, report.backtest?.equity_usd),
    replay: source(report.replay, replayFigures, report.replay?.equity),
    stress,
    // Kept for older readers (#998): the same as stress.ran.
    stress_ran: stress.ran,
    windows: windowWins(report.windows),
    history: historyOf(report.history),
    history_status: report.history ? null : historyStatusOf(report.history_status),
    // Cliffs across every checked setting (#1017); null when no setting was checked.
    cliffs: f?.cliffs ? f.cliffs.length : null,
    // The settings checked and those not checked, with the reason (#1017); null without a check.
    fragility: f ? { checked: f.checked.map((c) => c.key), not_checked: f.not_checked } : null,
  };
}

/** The list row of one run: its id and time, the label and the headline. */
export function runRow(id, report) {
  return { id, time: runTime(id), underlying: report.underlying ?? "", label: LAB_LABEL, ...headline(report) };
}

/** The runs of `dir`, newest first: { runs, skipped } (lib/compare's limit and skips). */
export function listRuns(dir) {
  const { reports, skipped } = listReports(dir, LIST_LIMIT, runRow);
  return { runs: reports, skipped };
}

/**
 * The analysis of a run: the parsed analysis.json only while the L10 gate is
 * open, else the notice — and then the file is never read.
 */
export function analysisOf(dir, id, gateOpen = L10_ANALYSIS_GATE_OPEN) {
  if (!gateOpen) return ANALYSIS_WITHHELD;
  try {
    return JSON.parse(fs.readFileSync(path.join(dir, id, "analysis.json"), "utf8"));
  } catch {
    // An analysis that quoted a figure the run does not contain (#1117,
    // aianalysis.WithheldFile): the refusal alone — the file's metrics stay
    // in the runner's log, and the run's own numbers are served beside it.
    return fs.existsSync(path.join(dir, id, ANALYSIS_WITHHELD_FILE)) ? { withheld: true, text: ANALYSIS_REFUSED } : null;
  }
}

/** One run: { run } | { missing } | { error }. Only a valid id reaches the disk (the route checks it). */
export function readRun(dir, id, gateOpen = L10_ANALYSIS_GATE_OPEN) {
  const r = readReport(dir, id);
  if (!r.text) return r;
  const report = JSON.parse(r.text);
  return { run: { ...runRow(id, report), analysis: analysisOf(dir, id, gateOpen), report: servedReport(report) } };
}
