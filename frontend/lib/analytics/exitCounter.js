// Server-side only: the anonymous weekly count of exit reasons (#947,
// docs/product/analytics/surveys.md §3). When a person deletes their own
// account after answering the exit question (and said yes to analytics), the
// deletion adds 1 to the count of (ISO week, reason_code) in a small JSON file
// beside the user database, then deletes their events and answers as before.
// The file holds no user id, session, username, free text or time finer than
// the week: { "weeks": { "2026-W48": { "price": 2 } } }. cmd/usage reads it
// ("Why people left"). Off unless EXIT_REASON_COUNTS=on, until counsel answers
// C4 (surveys.md §6). Explicit extensions, Node's own imports only.
import fs from "node:fs";
import path from "node:path";
import { DAY_MS, EVENT_RETENTION_DAYS } from "./retention.js";

export const EXIT_COUNTS_FILE = "exit_reasons.json";

/** The exit question's codes (surveys.md §4); any other code is counted as "other". */
export const EXIT_REASON_CODES = ["value_unclear", "losses", "too_complex", "price", "trust", "switched", "other"];

/** How old an exit answer may be and still count for the deletion that follows it: the screen sends it seconds before. */
export const EXIT_ANSWER_FRESH_MS = 10 * 60 * 1000;

/** True only when EXIT_REASON_COUNTS is "on" (off by default: counsel's C4 is open). */
export function exitCountsEnabled(raw = process.env.EXIT_REASON_COUNTS) {
  return raw === "on";
}

/** EXIT_COUNTS_PATH, default exit_reasons.json beside the user database; null when the database is in memory. */
export function exitCountsPath(dbPath, raw = process.env.EXIT_COUNTS_PATH) {
  if (raw) return raw;
  return dbPath === ":memory:" ? null : path.join(path.dirname(dbPath), EXIT_COUNTS_FILE);
}

/** A code of the exit question, or "other" for anything else. */
export function exitReasonCode(code) {
  return EXIT_REASON_CODES.includes(code) ? code : "other";
}

/** The ISO week of a UTC time in ms, e.g. "2026-W48" (the week of its Thursday). */
export function isoWeek(ms) {
  const d = new Date(ms);
  const day = (d.getUTCDay() + 6) % 7; // Monday 0 … Sunday 6
  const thursday = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate() - day + 3);
  const year = new Date(thursday).getUTCFullYear();
  const week = 1 + Math.floor((thursday - Date.UTC(year, 0, 1)) / (7 * DAY_MS));
  return `${year}-W${String(week).padStart(2, "0")}`;
}

/** The Monday 00:00 UTC (ms) of an ISO week label, or NaN when it is not one. */
export function weekStart(label) {
  const m = /^(\d{4})-W(\d{2})$/.exec(label);
  if (!m) return NaN;
  const jan4 = Date.UTC(Number(m[1]), 0, 4);
  const week1Monday = jan4 - ((new Date(jan4).getUTCDay() + 6) % 7) * DAY_MS;
  return week1Monday + (Number(m[2]) - 1) * 7 * DAY_MS;
}

/**
 * The counts with one more for (isoWeek(nowMs), reason), weeks older than
 * `days` dropped (the event plan's 13 months) and anything that is not a week
 * of code → whole-number count left out. Pure.
 */
export function addExit(counts, reason, nowMs, days = EVENT_RETENTION_DAYS) {
  const oldest = nowMs - days * DAY_MS;
  const weeks = {};
  for (const [week, codes] of Object.entries(counts?.weeks ?? {})) {
    // A week is kept while any of it is within `days`; a label that is not a week (NaN) is dropped.
    if (!(weekStart(week) + 7 * DAY_MS > oldest) || !codes || typeof codes !== "object") continue;
    const kept = {};
    for (const [code, n] of Object.entries(codes)) {
      if (Number.isInteger(n) && n > 0) kept[exitReasonCode(code)] = (kept[exitReasonCode(code)] ?? 0) + n;
    }
    if (Object.keys(kept).length > 0) weeks[week] = kept;
  }
  const week = isoWeek(nowMs);
  const code = exitReasonCode(reason);
  weeks[week] = { ...weeks[week], [code]: (weeks[week]?.[code] ?? 0) + 1 };
  return { weeks };
}

/**
 * The counter on `file`: (reason, nowMs) adds one and rewrites the file
 * atomically (temp file + rename, mode 0600). Throws when it cannot read or
 * write it; the caller never lets that stop a deletion.
 */
export function exitCounter(file) {
  return (reason, nowMs) => {
    let counts = { weeks: {} };
    try {
      counts = JSON.parse(fs.readFileSync(file, "utf8"));
    } catch (err) {
      if (err.code !== "ENOENT") throw err;
    }
    const next = addExit(counts, reason, nowMs);
    fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
    const tmp = `${file}.tmp`;
    fs.writeFileSync(tmp, `${JSON.stringify(next, null, 2)}\n`, { mode: 0o600 });
    fs.renameSync(tmp, file);
  };
}
