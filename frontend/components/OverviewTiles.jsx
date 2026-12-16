import clsx from "clsx";
import MarginBar from "./MarginBar";
import StatTile from "./StatTile";
import TermTip from "./TermTip";
import { staleBotNames } from "@/lib/dataAge";
import { earnedLines, marginLines, netDeltaLines, openLines, roomFooter, usdFooter, worstLines } from "@/lib/tiles";

// The overview's tiles (#404, Net delta #666): one line per bot in its own coin
// — coins are never added together — and a footer with ≈ USD (the margin tile:
// the room left per bot). Loading shows skeleton tiles.

const TONE = { profit: "text-profit", loss: "text-loss", muted: "text-muted", flat: "" };

/** One bot's line: coin, the figure (signed, in its coin) and a note; dimmed while its figures are old (#961). */
function BotLine({ l, dim = false }) {
  return (
    <li className={clsx("flex flex-wrap items-baseline justify-between gap-x-2 tabular-nums", dim && "opacity-60")} data-testid={`tile-line-${l.bot}`}>
      <span className="text-xs font-semibold text-muted">{l.coin}</span>
      <span className={clsx("text-base font-semibold", TONE[l.tone] ?? "")}>{l.text}</span>
      {l.note && !l.unknown ? <span className="w-full text-right text-xs text-muted">{l.note}</span> : null}
      {l.hedge ? <HedgeTotal l={l} /> : null}
    </li>
  );
}

/**
 * Open now's second line while a perpetual is open (#1046): the hedge's
 * unrealised result and the total, the same size and weight whether gain or loss.
 */
function HedgeTotal({ l }) {
  return (
    <span className="flex w-full flex-wrap justify-between gap-x-2 text-sm" data-testid={`tile-hedge-${l.bot}`}>
      <span>
        <span className="text-xs text-muted">hedge </span>
        <span className={clsx("font-semibold", TONE[l.hedge.tone] ?? "")}>{l.hedge.text}</span>
      </span>
      <span>
        <span className="text-xs text-muted">total </span>
        <span className={clsx("font-semibold", TONE[l.total.tone] ?? "")}>{l.total.text}</span>
      </span>
    </span>
  );
}

function Lines({ lines, old }) {
  return <ul className="mt-1 space-y-1">{lines.map((l) => <BotLine key={l.bot} l={l} dim={old.has(l.bot)} />)}</ul>;
}

/** bots: every bot of useMonitor; loading: no bot answered yet (skeleton tiles); now (ms): dims a bot whose figures are old. */
export default function OverviewTiles({ bots, loading = false, now }) {
  if (loading) {
    return (
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-5" data-testid="tiles-loading" aria-busy="true">
        {[0, 1, 2, 3, 4].map((i) => (
          <div key={i} className="h-24 animate-pulse rounded-lg border border-line bg-panel" />
        ))}
      </div>
    );
  }
  const earned = earnedLines(bots);
  const open = openLines(bots, now);
  const worst = worstLines(bots);
  const margin = marginLines(bots);
  const delta = netDeltaLines(bots);
  const old = staleBotNames(bots, now);
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-5" data-testid="overview-tiles">
      <StatTile region label="Coins earned this month" sub="realised, net of fees" footer={usdFooter(earned)}>
        <Lines lines={earned} old={old} />
      </StatTile>
      <StatTile region label="Open now" sub="unrealised, moves with the market" footer={usdFooter(open)}>
        <Lines lines={open} old={old} />
      </StatTile>
      <StatTile region label="Worst case" sub="one very bad day (a model)" footer={usdFooter(worst)}>
        <Lines lines={worst} old={old} />
      </StatTile>
      <StatTile region label="Margin used" sub="initial margin, % of the limit" footer={roomFooter(margin)}>
        <ul className="mt-1 space-y-1">
          {margin.map((l) =>
            l.unknown ? (
              <BotLine key={l.bot} l={l} dim={old.has(l.bot)} />
            ) : (
              <li key={l.bot} data-testid={`tile-line-${l.bot}`} className={old.has(l.bot) ? "opacity-60" : undefined}>
                <MarginBar label={`${l.coin} ${l.text}`} pct={l.imPct} markers={[{ pct: l.limitPct, label: `${l.coin} IM limit ${l.limitPct}%` }]} />
              </li>
            ),
          )}
        </ul>
      </StatTile>
      <StatTile region label="Net delta" sub="the book's direction, in coin" footer={usdFooter(delta)} tip={<TermTip term="Net delta" />}>
        <Lines lines={delta} old={old} />
      </StatTile>
    </div>
  );
}
