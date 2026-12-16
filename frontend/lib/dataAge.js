// How old a bot's figures are (#961, epic E3): the investor summary, the phone
// overview, the overview's tiles and the Worst case page say "as of <time>" under
// their figures and, past STALE_AFTER_SEC, a plain-words warning, so an old
// figure is never read as current. Pure: every function takes `now` (ms), the
// time of the page's last poll; the components never read the clock (React's
// purity rule) — without a `now`, format.js's `ageSeconds` reads it, as for every other age.
import { ageSeconds } from "./format";
import { DISPLAY_TZ_LABEL, localDate, localParts } from "./time";

/**
 * The figures are old past this age (10 minutes, the issue's proposal; one place to change it).
 * Not lib/monitor.js's STALE_AFTER_SEC (5 s): that one says a poll is late, this one that a figure is too old to use.
 */
export const STALE_AFTER_SEC = 10 * 60;

/** The sentence every old or undated figure carries. */
export const DO_NOT_USE = "Do not use them to decide anything.";

/** "14:32 BRT" on the day of `now` (or without a `now`), else "2026-11-10 00:59 BRT"; null without a time. */
export function asOfTime(asOf, now) {
  const p = asOf ? localParts(asOf) : null;
  if (!p) return null;
  const clock = `${p.hour}:${p.minute} ${DISPLAY_TZ_LABEL}`;
  return now == null || localDate(asOf) === localDate(now) ? clock : `${p.year}-${p.month}-${p.day} ${clock}`;
}

/** "25 minutes", "1 hour", "3 days": whole units, rounded down, never under one minute. */
export function ageWords(sec) {
  const unit = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;
  if (sec < 3600) return unit(Math.max(1, Math.floor(sec / 60)), "minute");
  if (sec < 86400) return unit(Math.floor(sec / 3600), "hour");
  return unit(Math.floor(sec / 86400), "day");
}

/** The names of the answering bots whose summary is old or undated at `now` (the overview dims their tile lines). */
export function staleBotNames(bots, now) {
  return new Set((bots ?? []).filter((b) => b?.summary && !(b.summaryError ?? b.error) && dataAge(b.summary.as_of, now).stale).map((b) => b.name));
}

/**
 * The age of one bot's figures: { known, ageSec, stale, time, line, warning }.
 * line is "as of 14:32 BRT" (or "time unknown"); warning is null while fresh,
 * else the plain-words sentences naming the bot (coin) — a missing or unreadable
 * as_of counts as stale.
 */
export function dataAge(asOf, now, coin) {
  const bot = coin ? `the ${coin} bot` : "the bot";
  const ageSec = ageSeconds(typeof asOf === "string" ? asOf : undefined, now);
  if (ageSec == null) {
    return {
      known: false,
      ageSec: null,
      stale: true,
      time: null,
      line: "time unknown",
      warning: `Time unknown: ${bot} did not say when these figures are from. ${DO_NOT_USE}`,
    };
  }
  const time = asOfTime(asOf, now);
  const stale = ageSec > STALE_AFTER_SEC;
  return {
    known: true,
    ageSec,
    stale,
    time,
    line: `as of ${time}`,
    warning: stale ? `These figures are ${ageWords(ageSec)} old, from ${time}. ${coin ? `The ${coin} bot` : "The bot"} may not be reachable. ${DO_NOT_USE}` : null,
  };
}
