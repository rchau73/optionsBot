"use client";

import clsx from "clsx";
import Link from "next/link";
import { useId, useState } from "react";
import Badge from "./Badge";
import BalanceCard from "./BalanceCard";
import DataAge from "./DataAge";
import FirstDayPanel from "./FirstDayPanel";
import HedgeLine from "./HedgeLine";
import IdleNote from "./IdleNote";
import { Signed } from "./InvestorSummary";
import MonthBars from "./MonthBars";
import PriceChart from "./PriceChart";
import { dataAge } from "@/lib/dataAge";
import { summaryUnit, formatMoney, worstValue } from "@/lib/details";
import { formatDate, formatUSD, isNumber } from "@/lib/format";
import { hedgeActionWhat, isHedgeAction } from "@/lib/hedgeWords";
import { clockHM, coinOf, isFirstDay, monthSoFar, moveSince, rangeBar, stateWords, warningChips, worstCaseLine } from "@/lib/overview";
import { formatSignedPct, formatSignedUSD } from "@/lib/summary";
import { openLines } from "@/lib/tiles";

// The overview on a phone (#320, prototype screen 5, < 640 px): one bot at a
// time with a coin switch, the month's result as the headline and four
// stacked cards. Shown under the sm breakpoint only; the desktop keeps every
// bot. Every number comes from /api/summary and /api/status.

const LINK = "inline-flex min-h-11 items-center text-base text-testnet underline-offset-2 hover:underline focus-visible:outline focus-visible:outline-2";

/**
 * bots: every bot; selected/onSelect: the bot shown (by name). Its menu opens
 * the other views, Details (pro) included (/details, #405). children go under
 * the cards inside the same <main> ("Since you last looked"), so a screen
 * reader jumps past the menu to all of it (#851).
 */
export default function PhoneOverview({ bots, selected, onSelect, now, children }) {
  const bot = bots.find((b) => b.name === selected) ?? bots[0];
  if (!bot) return null;
  const s = bot.summary;
  const failure = bot.summaryError ?? bot.error;
  // Old figures stay on screen, dimmed, under the warning (#961): never hidden.
  const at = now || undefined; // 0 before the first poll: no time yet
  const stale = s ? dataAge(s.as_of, at, coinOf(bot)).stale : false;
  return (
    <div className="space-y-3 pb-3" data-testid="phone-overview">
      <PhoneHeader bots={bots} bot={bot} onSelect={onSelect} />
      <main className="space-y-3">
        <div className="space-y-3 px-3">
          {/* The balance in coin (#1082) reads its own route, so it shows on the first day and while the summary is down. */}
          <BalanceCard bot={bot.name} coin={coinOf(bot)} compact now={at} />
          {isFirstDay(bot) ? (
            <FirstDayPanel bot={bot} headingLevel={1} />
          ) : failure ? (
            <p role="alert" className="rounded-lg border border-line bg-panel px-4 py-3 text-base text-warn">
              Summary unavailable: {failure}. The {coinOf(bot)} bot is not answering. Nothing is shown until it answers again.
            </p>
          ) : !s ? (
            <p className="text-base text-muted">Loading the summary…</p>
          ) : (
            <>
              {/* A warning comes first, where it is seen; the fresh "as of" line sits under the cards. */}
              {stale ? <DataAge asOf={s.as_of} now={at} coin={coinOf(bot)} /> : null}
              <div className={clsx("space-y-3", stale && "opacity-60")} data-testid="phone-figures">
                <Headline bot={bot} />
                <HedgeLine bot={bot} now={now} net />
                <Card title={`${coinOf(bot)} market regime`}>
                  <PriceChart bot={bot.name} status={bot.status} payoff={bot.payoff} positions={bot.positions} coin={coinOf(bot)} hedge={bot.hedge} stale={bot.stale} />
                </Card>
                <HoldsCard summary={s} bot={bot} />
                <MakingCard summary={s} bot={bot.name} open={openLines([bot], at)[0]} />
                <WorstCard summary={s} bot={bot.name} />
                <LastActionCard summary={s} bot={bot.name} />
              </div>
              {stale ? null : <DataAge asOf={s.as_of} now={at} coin={coinOf(bot)} />}
            </>
          )}
          <footer className="text-center text-xs text-muted">From the bot&apos;s journal, after fees. Worst case is an estimate. Not investment advice.</footer>
        </div>
        {children}
      </main>
    </div>
  );
}

function PhoneHeader({ bots, bot, onSelect }) {
  const [menu, setMenu] = useState(false);
  const menuId = useId();
  const live = bot.status?.environment === "live";
  return (
    <header className="border-b border-line bg-panel px-3 py-2">
      <div className="flex items-center gap-2">
        <span className="text-base font-bold">optionsBot</span>
        {bot.status ? <Badge tone={live ? "live" : "testnet"}>{live ? "LIVE" : "TESTNET"}</Badge> : null}
        <div role="group" aria-label="Coin" className="ml-auto flex overflow-hidden rounded-md border border-line">
          {bots.map((b) => (
            <button
              key={b.name}
              type="button"
              aria-pressed={b.name === bot.name}
              onClick={() => onSelect?.(b.name)}
              className={clsx(
                "min-h-11 min-w-11 px-3 text-sm font-semibold focus-visible:outline focus-visible:outline-2",
                b.name === bot.name ? "bg-testnet/20 text-testnet" : "text-muted",
              )}
            >
              {coinOf(b)}
            </button>
          ))}
        </div>
        <button
          type="button"
          aria-expanded={menu}
          aria-controls={menuId}
          onClick={() => setMenu(!menu)}
          className="min-h-11 min-w-11 rounded-md border border-line text-lg focus-visible:outline focus-visible:outline-2"
        >
          <span aria-hidden="true">☰</span>
          <span className="sr-only">Menu</span>
        </button>
      </div>
      {warningChips(bot).length ? (
        <div className="mt-2 flex flex-wrap gap-2" data-testid="phone-warnings">
          {warningChips(bot).map((w) => (
            <Badge key={w} tone="bad">
              {w}
            </Badge>
          ))}
        </div>
      ) : null}
      {menu ? (
        <nav id={menuId} aria-label="Views" className="mt-2 flex flex-col border-t border-line pt-1">
          <Link href={`/income?bot=${encodeURIComponent(bot.name)}`} className={LINK}>
            Income, month by month
          </Link>
          <Link href={`/worst-case?bot=${encodeURIComponent(bot.name)}`} className={LINK}>
            Worst case right now
          </Link>
          <Link href={`/details?bot=${encodeURIComponent(bot.name)}`} className={LINK}>
            Details (pro)
          </Link>
        </nav>
      ) : null}
    </header>
  );
}

/** "This month: +0.012 BTC after fees", then "About +$1,200 · 1–19 Oct · running normally". */
function Headline({ bot }) {
  const s = bot.summary;
  const unit = summaryUnit(s); // USDC for SOL/XRP (#837): already dollars, so no "About $" beside it
  const m = s.income?.this_month;
  const closes = m?.closes ?? 0;
  const range = monthSoFar(s.as_of);
  return (
    <div className="space-y-1">
      <h1 className="text-xl font-semibold">
        This month:{" "}
        {closes > 0 ? (
          <>
            <Signed value={m.realised_coin}>{formatMoney(m.realised_coin, unit)}</Signed> after fees
          </>
        ) : (
          <span className="text-muted">not yet: no close this month</span>
        )}
      </h1>
      <p className="text-sm text-muted">
        {[closes > 0 && unit !== "USDC" ? `About ${formatSignedUSD(m.realised_usd)}` : null, range, stateWords(bot)].filter(Boolean).join(" · ")}
      </p>
    </div>
  );
}

function Card({ title, children, loss = false }) {
  return (
    <section aria-label={title} className={clsx("space-y-2 rounded-lg border bg-panel p-3", loss ? "border-loss/60" : "border-line")}>
      <h2 className="text-xs font-semibold uppercase tracking-wide text-muted">{title}</h2>
      {children}
    </section>
  );
}

function HoldsCard({ summary: s, bot }) {
  const h = s.holding;
  const coin = s.underlying || h?.coin;
  if (!h?.legs) {
    return (
      <Card title="What it holds">
        <p className="text-base">Nothing open right now. New positions appear here once the bot sells them.</p>
        <IdleNote bot={bot} />
      </Card>
    );
  }
  const bar = rangeBar(h.nearest, s.spot);
  const expiry = formatDate(h.nearest?.expiry ?? h.nearest_expiry);
  return (
    <Card title="What it holds">
      <p className="text-base">
        {h.legs} position{h.legs === 1 ? "" : "s"}.{" "}
        {bar && !bar.missing ? (
          <>
            Nearest pays if {coin} stays between <strong>{formatUSD(bar.put)}</strong> and <strong>{formatUSD(bar.call)}</strong> until{" "}
            <strong>{expiry}</strong>.
          </>
        ) : bar?.missing ? (
          <>
            Nearest holds only its {bar.missing === "put" ? "call" : "put"} at <strong>{formatUSD(bar.strike)}</strong> until <strong>{expiry}</strong>; its{" "}
            {bar.missing} side is missing.
          </>
        ) : (
          <>Nearest expiry {expiry}; its strikes are unknown: not in this bot&apos;s summary yet.</>
        )}
      </p>
      {bar && !bar.missing ? <RangeBar bar={bar} /> : null}
      <IdleNote bot={bot} />
    </Card>
  );
}

/** The band between the two strikes with a marker at spot. */
export function RangeBar({ bar }) {
  return (
    <div data-testid="range-bar" aria-label={`Put ${formatUSD(bar.put)}, now ${formatUSD(bar.spot)}, call ${formatUSD(bar.call)}`} role="img">
      <div className="relative h-3 rounded bg-slate-800">
        <div className="absolute inset-y-0 rounded bg-profit/40" style={{ left: `${bar.bandLeft}%`, width: `${bar.bandWidth}%` }} />
        <div className={clsx("absolute -inset-y-1 w-0.5", bar.inside ? "bg-white" : "bg-loss")} style={{ left: `${bar.marker}%` }} />
      </div>
      <div className="mt-1 flex justify-between text-xs tabular-nums text-muted">
        <span>{formatUSD(bar.put)}</span>
        <span className="text-slate-200">now {formatUSD(bar.spot)}</span>
        <span>{formatUSD(bar.call)}</span>
      </div>
    </div>
  );
}

/** open: this bot's Open now line (lib/tiles openLines), whose hedge and total show while a perpetual is open (#1046). */
function MakingCard({ summary: s, bot, open }) {
  const unit = summaryUnit(s);
  const m = s.income?.this_month;
  return (
    <Card title="Making or losing">
      <dl className="grid grid-cols-2 gap-2 text-base tabular-nums">
        <div>
          <dt className="text-xs text-muted">This month</dt>
          <dd>{m?.closes ? <Signed value={m.realised_coin}>{formatMoney(m.realised_coin, unit)}</Signed> : <span className="text-muted">not yet</span>}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted">Open now</dt>
          <dd>
            {s.holding?.legs === 0 ? (
              // Beside an open (or unread) perpetual the options alone are "no options open" (#1046 review).
              <span className="text-muted">{open?.hedge ? "no options open" : "nothing open"}</span>
            ) : isNumber(s.income?.unrealised_coin) ? (
              <Signed value={s.income.unrealised_coin}>{formatMoney(s.income.unrealised_coin, unit)}</Signed>
            ) : (
              <span className="text-muted">unknown</span>
            )}
          </dd>
        </div>
        {open?.hedge ? (
          <>
            <div data-testid={`phone-hedge-${bot}`}>
              <dt className="text-xs text-muted">Hedge, open now</dt>
              <dd>{open.hedge.unknown ? <span className="text-muted">{open.hedge.text}</span> : <Signed value={open.hedge.value}>{formatMoney(open.hedge.value, unit)}</Signed>}</dd>
            </div>
            <div data-testid={`phone-total-${bot}`}>
              <dt className="text-xs text-muted">Total open</dt>
              <dd>{isNumber(open.total.value) ? <Signed value={open.total.value}>{formatMoney(open.total.value, unit)}</Signed> : <span className="text-muted">unknown</span>}</dd>
            </div>
          </>
        ) : null}
      </dl>
      <MonthBars income={s.income} />
      <Link href={`/income?bot=${encodeURIComponent(bot)}`} className={LINK}>
        Month by month →
      </Link>
    </Card>
  );
}

function WorstCard({ summary: s, bot }) {
  const coin = s.underlying;
  const unit = summaryUnit(s);
  // A USDC bot's loss is the model's dollar loss; its % of the account waits for a USDC balance in /api/summary (#837 follow-up).
  const usdc = unit === "USDC";
  const w = worstCaseLine(s.worst_case);
  return (
    <Card title="Worst case right now" loss>
      {s.holding?.legs === 0 ? (
        <p className="text-base">Nothing held: a bad day costs nothing.</p>
      ) : w.unknown ? (
        <p className="text-base text-warn">Unknown: {w.unknown}.</p>
      ) : (
        <p className="text-base">
          A very bad day ({coin} {formatSignedPct(w.move).replace("%", " %")}) would cost about{" "}
          <strong className="tabular-nums">
            {formatMoney(worstValue(w.lossCoin, w.lossUSD, unit), unit).replace(/^[+−]/, "")}
            {usdc ? null : ` (${formatUSD(w.lossUSD)})`}
          </strong>
          {usdc ? "" : `, ${w.pct == null ? "% of the account unknown" : `${Math.abs(w.pct).toFixed(1)} % of the account`}`}.
        </p>
      )}
      <Link href={`/worst-case?bot=${encodeURIComponent(bot)}`} className={LINK}>
        What the bot does then →
      </Link>
    </Card>
  );
}

function LastActionCard({ summary: s, bot }) {
  const a = s.last_action;
  const coin = s.underlying;
  const unit = summaryUnit(s);
  const at = a ? clockHM(a.at) : null;
  const move = a ? moveSince(a.spot, s.spot) : null;
  return (
    <Card title={`Last action${at ? ` · ${at}` : ""}`}>
      {a ? (
        <>
          <p className="text-base font-semibold">{a.reason || a.rule}</p>
          {isHedgeAction(a) ? <p className="text-base tabular-nums">{hedgeActionWhat(a)}</p> : null}
          <p className="text-base tabular-nums">
            {move == null ? `${coin} move since: unknown` : `${coin} ${formatSignedPct(move).replace("%", " %")} since`}
            {(a.kind === "close" || isHedgeAction(a)) && isNumber(a.pnl_coin) ? (
              <>
                {" · result "}
                <Signed value={a.pnl_coin}>{formatMoney(a.pnl_coin, unit)}</Signed>
              </>
            ) : null}
          </p>
        </>
      ) : (
        <p className="text-base">No trade yet. The bot&apos;s first sale or buy-back is explained here when it happens.</p>
      )}
      <Link href={`/activity?bot=${encodeURIComponent(bot)}`} className={LINK}>
        All actions, explained →
      </Link>
    </Card>
  );
}
