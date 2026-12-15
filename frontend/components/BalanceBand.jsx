"use client";

import BalanceCard from "./BalanceCard";
import { coinOf } from "@/lib/overview";

/**
 * The overview's first answer (#1082): what each account is worth now in its
 * own coin and whether it is growing — one card per bot, coins never added
 * together. Above the tiles; the tiles, the price chart and the positions follow
 * unchanged.
 */
export default function BalanceBand({ bots, now }) {
  if (!bots?.length) return null;
  return (
    <section aria-labelledby="balance-heading" className="space-y-2" data-testid="balance-band">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="balance-heading" className="text-sm font-semibold uppercase tracking-wide text-muted">
          Your balance, in coin
        </h2>
        <p className="text-xs text-muted">What Deribit says each account is worth now: cash plus open positions at market. Deposits and withdrawals are not counted as gains.</p>
      </div>
      <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
        {bots.map((b) => (
          <BalanceCard key={b.name} bot={b.name} coin={coinOf(b)} now={now} />
        ))}
      </div>
    </section>
  );
}
