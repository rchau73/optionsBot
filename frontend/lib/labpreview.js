// The lab's apply preview (#682, epic E9): what a manager's confirm would
// change for a finished run, and why it may not be confirmable. The confirm
// (lib/labapply.js, #741) only records the change: nothing here or there
// writes a config or a bot setting.
// Every doubt fails closed: a value that cannot be read gives no token.
import crypto from "node:crypto";
import labSettings from "@/content/lab-settings.json";
import { FRAGILITY_NOT_RUN, LAB_LABEL, fragilityOf } from "@/lib/lab";
import { catalogueKey, validateProposal } from "@/lib/labvalidate";

/** A run past this age gives no token: its 7 days of data (cmd/labrun) no longer overlap today's window. */
export const PREVIEW_MAX_AGE_DAYS = 7;

/**
 * A run whose replay on recorded books covered fewer of its days than this gives no token (#926):
 * a change is not confirmed on evidence that is mostly missing. 4 of 7 is an assumption the product
 * owner may change, like PREVIEW_MAX_AGE_DAYS; compare.LabMinReplayDays (cmd/labstats) holds the same value.
 */
export const PREVIEW_MIN_REPLAY_DAYS = 4;

/** What the preview says of a run without a 12-week history (#982): compare.HistoryNotRun, the same words. */
export const HISTORY_NOT_RUN = "the 12-week history was not run for this run";

/** What the preview says while the history pass is still running (#982). */
export const HISTORY_RUNNING = "the 12-week history is still being computed: look again later";

/**
 * A history marked running for longer than this has stopped (the runner died): the pass's own limit is
 * 60 minutes (compare.LabHistoryTimeout), plus room for the analysis before it.
 */
export const HISTORY_RUNNING_MAX_MINUTES = 90;

/** Why the run has no history in plain words; null when it has one. Never a reason to refuse. */
export function historyNote(run, now) {
  if (run.history) return null;
  const st = run.history_status;
  if (st?.state === "running") {
    const age = now - Date.parse(st.started_at);
    if (age <= HISTORY_RUNNING_MAX_MINUTES * 60 * 1000) return HISTORY_RUNNING;
    return `${HISTORY_NOT_RUN}: the history pass stopped before it finished`;
  }
  if (st?.state === "not_run" && st.note) return `${HISTORY_NOT_RUN}: ${st.note}`;
  return HISTORY_NOT_RUN;
}

/** The audit action of a preview read (auth.recordAction). */
export const PREVIEW_AUDIT_ACTION = "parameter_change_previewed";

/** What every preview says. */
export const NOTHING_APPLIED = "nothing was changed: a preview only, no config file or bot setting is touched";

const DAY_MS = 24 * 3600 * 1000;

/** A report value (always text) as the setting's own type: "0.12" → 0.12, "true" → true, "bias" stays. */
function parseValue(text) {
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

/** The account's value of a report key: one element of a list key; null when it cannot be told which. */
function accountValue(current, key) {
  if (!Array.isArray(current)) return current;
  const indices = [...key.matchAll(/\[(\d+)\]/g)];
  return indices.length === 1 ? (current[Number(indices[0][1])] ?? null) : null;
}

/** True when the report's text says the same value as the account's ("0.10" and 0.1). */
function sameValue(current, reported) {
  const text = String(reported);
  return String(current) === text || (typeof current === "number" && text.trim() !== "" && Number(text) === current);
}

/** One changed setting: { change, staleReasons }. A key the catalogue refuses counts as core policy: nobody can say it is not. */
function previewChange(diff, underlying) {
  const { status, body } = validateProposal({ key: catalogueKey(diff.key), value: parseValue(diff.proposed), underlying });
  if (status !== 200) {
    const change = { key: diff.key, title: null, tip: null, current: null, base: diff.base, proposed: diff.proposed, core_policy: true, policy_note: null };
    return { change, staleReasons: [`${diff.key}: ${body.error}`] };
  }
  const current = accountValue(body.current, diff.key);
  const change = {
    key: diff.key,
    title: body.title,
    tip: body.tip,
    current,
    base: diff.base,
    proposed: diff.proposed,
    core_policy: body.core_policy,
    policy_note: body.policy_note,
  };
  const staleReasons = [];
  if (current === null) staleReasons.push(`${diff.key}: the account's value cannot be read`);
  else if (!sameValue(current, diff.base)) staleReasons.push(`${diff.key}: the run started from ${diff.base}, the account now has ${current}`);
  if (!body.valid) staleReasons.push(`${diff.key}: ${diff.proposed} ${body.reasons.join("; ")}`);
  return { change, staleReasons };
}

/** True when the run is older than the limit; a time that cannot be read counts as too old. */
function tooOld(time, now) {
  const age = now - Date.parse(time);
  return !(age <= PREVIEW_MAX_AGE_DAYS * DAY_MS);
}

/** Why the replay's coverage is too thin to confirm on, in plain words; null when it is enough. */
function coverageReason(run) {
  const { replay_days: days, window_days: of } = run;
  if (!Number.isInteger(days) || !Number.isInteger(of)) {
    return "coverage unknown: this run was made before the lab counted the days replayed on recorded market data";
  }
  if (days < PREVIEW_MIN_REPLAY_DAYS) {
    return `the replay on recorded market data covered only ${days} of ${of} days, fewer than the ${PREVIEW_MIN_REPLAY_DAYS} needed to confirm`;
  }
  return null;
}

/**
 * The fragility check of a report (#1017): `checks` per checked setting with its cliffs, `cliffs` all of them,
 * `not_checked` the settings with the reason, `key` the first checked (kept for older readers). `checked` is
 * false and `cliffs` null when no setting was checked; `note` names what was not checked. Never a reason to refuse.
 */
function fragility(report) {
  const f = fragilityOf(report);
  if (!f) return { checked: false, key: null, cliffs: null, checks: [], not_checked: [], note: FRAGILITY_NOT_RUN };
  const missed = f.not_checked.map((n) => `${n.key} (${n.reason})`);
  return {
    checked: f.checked.length > 0,
    key: f.checked[0]?.key ?? null,
    cliffs: f.cliffs,
    checks: f.checked,
    not_checked: f.not_checked,
    note: missed.length ? `not checked for fragility: ${missed.join("; ")}` : null,
  };
}

/** The text of the audit line: the person, the account, the run and both values. */
function auditText({ person, account, run_id: runId, changes }) {
  const values = changes.map((c) => `${c.key} ${c.current ?? "unknown"} → ${c.proposed}`).join(", ");
  return `parameter change previewed: ${person}, account ${account.underlying} (${account.config ?? "no config"}), run ${runId}, ${values}`;
}

/**
 * The preview of one run (readRun's `run`) for `person` at `now` (ms). A run
 * that changed no setting → null: there is nothing to confirm. `reasons` says
 * in plain words why `confirmable` is false; the route adds the token only
 * when it is true.
 */
export function buildPreview(run, person, now) {
  const { report } = run;
  if (run.changed.length === 0) return null;
  const underlying = String(report.underlying ?? "").toUpperCase();
  const previewed = run.changed.map((d) => previewChange(d, underlying));
  const changes = previewed.map((p) => p.change);

  const staleReasons = previewed.flatMap((p) => p.staleReasons);
  if (tooOld(run.time, now)) staleReasons.unshift(`the run is older than ${PREVIEW_MAX_AGE_DAYS} days`);
  const coreKeys = changes.filter((c) => c.core_policy).map((c) => c.key);
  const hasNumbers = Boolean(run.backtest?.proposed || run.replay?.proposed);

  const reasons = [...staleReasons];
  if (coreKeys.length) reasons.push(`${coreKeys.join(", ")}: ${labSettings.policy_note}`);
  if (!hasNumbers) reasons.push("the run has no backtested numbers for the proposed value");
  const coverage = coverageReason(run);
  if (coverage) reasons.push(coverage);

  const preview = {
    run_id: run.id,
    time: run.time,
    person,
    account: { underlying, config: labSettings.configs[underlying]?.file ?? null },
    changes,
    backtested: {
      label: LAB_LABEL,
      backtest: run.backtest,
      replay: run.replay,
      replay_days: run.replay_days,
      window_days: run.window_days,
      stress_ran: run.stress_ran,
      // The standard shocks, current against proposed in percent (#998): shown, never a reason to refuse.
      stress: run.stress,
      windows: run.windows,
      // The 12-week history (#982): shown, never a reason to refuse; null with a note when it is still running or was not run.
      history: run.history ?? null,
      history_note: historyNote(run, now),
    },
    fragility: fragility(report),
    needs_product_owner: coreKeys.length > 0,
    stale: staleReasons.length > 0,
    confirmable: reasons.length === 0,
    reasons,
    // Whether this person may confirm for this account (#890): the route fills them from the apply route's check; closed until then.
    may_confirm: false,
    may_confirm_reason: null,
    confirm_token: null,
    analysis: run.analysis,
    applied: NOTHING_APPLIED,
  };
  return { ...preview, audit_line: auditText(preview) };
}

/** A confirm token is accepted for at most this long after the preview that issued it (and at least 10 minutes). */
export const CONFIRM_TOKEN_MINUTES = 15;
const TOKEN_WINDOW_MS = 5 * 60 * 1000;
const TOKEN_WINDOWS = CONFIRM_TOKEN_MINUTES / 5;

function tokenFor(preview, windowIndex, key) {
  const { run_id: runId, person, account, changes } = preview;
  const shown = { runId, person, account, changes: changes.map((c) => [c.key, c.current, c.proposed]) };
  return crypto.createHmac("sha256", key).update(`lab-apply-preview\n${windowIndex}\n${JSON.stringify(shown)}`).digest("hex");
}

/**
 * The confirm token: an HMAC of exactly what was shown to this person and of
 * the 5-minute window of `now` (ms), under the monitor's secret, so only this
 * server can issue one and it expires. The apply (lib/labapply.js) recomputes
 * it from the same run and values; it is no sign-in token.
 */
export function confirmToken(preview, key, now) {
  return tokenFor(preview, Math.floor(now / TOKEN_WINDOW_MS), key);
}

/**
 * True when `token` is the confirm token of `preview` issued in the 5-minute
 * window of `now` or one of the two before it: at most CONFIRM_TOKEN_MINUTES
 * old. Compared in constant time.
 */
export function confirmTokenMatches(token, preview, key, now) {
  if (typeof token !== "string" || !/^[0-9a-f]{64}$/.test(token)) return false;
  const given = Buffer.from(token, "hex");
  const window = Math.floor(now / TOKEN_WINDOW_MS);
  let match = false;
  for (let i = 0; i < TOKEN_WINDOWS; i++) {
    if (crypto.timingSafeEqual(given, Buffer.from(tokenFor(preview, window - i, key), "hex"))) match = true;
  }
  return match;
}
