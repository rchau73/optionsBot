"use client";

import Link from "next/link";
import { useState } from "react";
import { DataAgeLines } from "./DataAge";
import Header from "./Header";
import { HedgeLines } from "./HedgeLine";
import PhoneOverview from "./PhoneOverview";
import BalanceBand from "./BalanceBand";
import BotDashboards from "./BotDashboard";
import OverviewPnl from "./OverviewPnl";
import OverviewStatus from "./OverviewStatus";
import OverviewTiles from "./OverviewTiles";
import PayoffModal from "./PayoffModal";
import SinceLastVisit from "./SinceLastVisit";
import { useLastVisit } from "@/hooks/useLastVisit";
import { useMonitor } from "@/hooks/useMonitor";
import { unitOf } from "@/lib/details";
import { summarise } from "@/lib/monitor";
import { pickBot } from "@/lib/overview";
import { DISPLAY_TZ_LABEL } from "@/lib/time";

/**
 * The overview, answer first (#404): the status line and the amber "held back" lines, the balance in coin per bot (#1082), the tiles (coin first,
 * ≈ USD on the footer), one futures hedge line per bot while a hedge is shown (#666), the P&L chart (Coin per bot | USD all bots), then one band per bot — price chart
 * with the sold-strike corridor and its strangle rows, a row opening the payoff modal, then "Since you last
 * looked" (#618: this browser's last visit vs now, under the four answers). The detail panels —
 * positions, missing legs, trades, working orders, not managed, the USD P&L over every range — are their own
 * page, Details (pro) at /details (#405); Activity and Account too (/activity, /account).
 * On a phone (< 640 px) the overview shows one bot (`bot`, ?bot=) with a coin switch (#320); its menu links to
 * Details (pro).
 */
export default function Monitor({ bot = null }) {
  const { names, bots, trades, tradesComplete, hedgeEvents, error, pollMs, polledAt } = useMonitor();
  const visit = useLastVisit(bots);
  // The payoff modal (#391): { bot, strangleId, opener } — opener gets the focus back on close.
  const [chart, setChart] = useState(null);
  const openChart = (botName, strangleId, opener) => setChart({ bot: botName, strangleId, opener });
  const chartBot = chart ? bots.find((b) => b.name === chart.bot) : null;
  const [phoneBot, setPhoneBot] = useState(bot);

  const selectPhoneBot = (name) => {
    setPhoneBot(name);
    const url = new URL(window.location.href);
    url.searchParams.set("bot", name);
    window.history.replaceState(null, "", url);
  };

  const kpi = summarise(bots);
  const units = Object.fromEntries(bots.map((b) => [b.name, unitOf(b)]));

  return (
    <div className="min-h-screen">
      <div className="sm:hidden">
        <PhoneOverview bots={bots} selected={phoneBot} onSelect={selectPhoneBot} now={polledAt}>
          <div className="px-3">
            <SinceLastVisit bots={[pickBot(bots, phoneBot)].filter(Boolean)} trades={trades} tradesComplete={tradesComplete} hedgeEvents={hedgeEvents} visit={visit} now={polledAt} />
          </div>
        </PhoneOverview>
      </div>
      <div className="hidden sm:block" data-testid="desktop-monitor">
        <Header bots={bots} error={error} />
        <main className="space-y-3 p-3">
          {kpi.halted ? (
            <div role="alert" className="rounded border border-loss bg-loss/10 px-3 py-2 text-loss">
              Kill switch fired — trading is halted on at least one bot.
            </div>
          ) : null}
          <OverviewStatus bots={bots} />
          <BalanceBand bots={bots} now={polledAt || undefined} />
          <OverviewTiles bots={bots} loading={!bots.length && !error} now={polledAt || undefined} />
          <DataAgeLines bots={bots} now={polledAt || undefined} />
          <HedgeLines bots={bots} now={polledAt} />
          <OverviewPnl names={names} units={units} />
          <BotDashboards bots={bots} onOpen={openChart} />
          <SinceLastVisit bots={bots} trades={trades} tradesComplete={tradesComplete} hedgeEvents={hedgeEvents} visit={visit} now={polledAt} />
          <p>
            <Link
              href="/details"
              className="inline-flex min-h-11 items-center text-sm text-testnet underline-offset-2 hover:underline focus-visible:outline focus-visible:outline-2"
            >
              Details (pro) →
            </Link>
          </p>
          {chart ? (
            <PayoffModal
              report={chartBot?.payoff ?? null}
              error={chartBot?.payoffError ?? chartBot?.error ?? null}
              strangleId={chart.strangleId}
              opener={chart.opener}
              onClose={() => setChart(null)}
            />
          ) : null}
          <p className="text-center text-xs text-muted">
            Read-only · refreshes every {pollMs / 1000}s · times in {DISPLAY_TZ_LABEL} (UTC−3) · history and counts restored from each bot&apos;s journal · educational study, not investment advice
          </p>
        </main>
      </div>
    </div>
  );
}
