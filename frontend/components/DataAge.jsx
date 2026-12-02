import { dataAge } from "@/lib/dataAge";
import { coinOf } from "@/lib/overview";

// How old the figures above are (#961): "as of 14:32 BRT" while fresh; past
// STALE_AFTER_SEC, or with no time at all, the plain-words warning naming the
// bot. No live-region role: the warning is read in place, and a page keeps its
// one alert for a failed poll.

/**
 * asOf: the payload's as_of; now: ms, the time of the last poll (without it, the
 * clock when rendered, as `ageSeconds` reads it); coin: names the bot in the warning.
 */
export default function DataAge({ asOf, now, coin }) {
  const a = dataAge(asOf, now, coin);
  if (!a.stale) {
    return (
      <p className="text-sm text-muted tabular-nums" data-testid="data-age">
        {a.line}
      </p>
    );
  }
  return (
    <p className="text-base font-semibold text-warn" data-testid="data-age-warning">
      {a.warning}
    </p>
  );
}

/**
 * Under the overview's tiles, every bot at once: one line with each fresh bot's
 * time ("BTC as of 14:32 BRT · ETH as of 14:32 BRT"), then one warning per bot
 * whose figures are old or undated, and one per bot that is not answering — each
 * naming its bot, so the other bots' figures read as normal.
 */
export function DataAgeLines({ bots, now }) {
  const fresh = [];
  const warnings = [];
  for (const bot of bots ?? []) {
    const coin = coinOf(bot);
    const failure = bot.summaryError ?? bot.error;
    if (failure) warnings.push({ key: bot.name, text: `The ${coin} bot is not answering: ${failure}. Its figures are not shown.` });
    else if (bot.summary) {
      const a = dataAge(bot.summary.as_of, now, coin);
      if (a.stale) warnings.push({ key: bot.name, text: a.warning });
      else fresh.push(`${coin} ${a.line}`);
    }
  }
  if (!fresh.length && !warnings.length) return null;
  return (
    <div className="space-y-1" data-testid="data-age-lines">
      {fresh.length ? (
        <p className="text-sm text-muted tabular-nums" data-testid="data-age">
          {fresh.join(" · ")}
        </p>
      ) : null}
      {warnings.map((w) => (
        <p key={w.key} className="text-base font-semibold text-warn" data-testid={`data-age-warning-${w.key}`}>
          {w.text}
        </p>
      ))}
    </div>
  );
}