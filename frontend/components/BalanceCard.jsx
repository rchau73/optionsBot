"use client";

import clsx from "clsx";
import { useId, useState, useSyncExternalStore } from "react";
import { useBotBalance } from "@/hooks/useBotBalance";
import { CHART, balanceCard, lineLabel } from "@/lib/balance";

// The account balance in coin (#1082): one bot's card — the balance now (Deribit's
// equity: cash plus open positions at market), its change today, over 7 days,
// this month and since the start net of deposits and withdrawals, the line since
// the start and the coins gained per month. Coin first, ≈ USD second; a fall as
// large and as plain as a rise.

const TONE = { up: "text-profit", down: "text-loss", flat: "" };

function Chip({ c, compact }) {
  return (
    <li className="rounded-md border border-line bg-surface px-2 py-1.5" data-testid={`balance-change-${c.key}`}>
      <div className="text-xs text-muted">{c.label}</div>
      <div className={clsx("font-semibold tabular-nums", compact ? "text-sm" : "text-base", TONE[c.tone])}>
        {c.arrow ? <span aria-hidden="true">{c.arrow} </span> : null}
        {c.text}
      </div>
      {c.pct ? <div className="text-xs tabular-nums text-muted">{c.pct}</div> : null}
      {c.note ? <div className="text-xs text-muted">{c.note}</div> : null}
    </li>
  );
}

function PeriodPicker({ card, onPeriod }) {
  // useId: the phone and desktop layouts both render the card, so a fixed id would repeat.
  const id = useId();
  if (!card.periods || card.periods.length < 2) return null;
  return (
    <div className="mb-1 flex flex-wrap items-center gap-2 text-xs">
      <label htmlFor={id} className="text-muted">
        Line from
      </label>
      <select
        id={id}
        value={card.period}
        onChange={(e) => onPeriod(e.target.value)}
        className="min-h-11 rounded border border-line bg-surface px-2 text-xs"
        data-testid={`balance-period-${card.coin}`}
      >
        {card.periods.map((p) => (
          <option key={p.key} value={p.key}>
            {p.label}
          </option>
        ))}
      </select>
    </div>
  );
}

function PeriodChange({ card }) {
  const c = card.lineChange;
  if (!c) return null;
  return (
    <p className="mb-1 text-xs tabular-nums" data-testid={`balance-period-change-${card.coin}`}>
      <span className="text-muted">In this period: </span>
      <span className={clsx("font-semibold", TONE[c.tone])}>
        {c.arrow ? <span aria-hidden="true">{c.arrow} </span> : null}
        {c.text}
      </span>
      {c.pct ? <span className="text-muted"> ({c.pct})</span> : null}
      <span className="text-muted">{c.transfers ? ` · ${c.transfers} moved in or out, not counted` : " · deposits and withdrawals taken out"}</span>
    </p>
  );
}

function Line({ card, onPeriod }) {
  const l = card.line;
  if (!l) {
    return (
      <div>
        <PeriodPicker card={card} onPeriod={onPeriod} />
        <p className="text-xs text-muted">The line appears after the second day of history.</p>
      </div>
    );
  }
  const since = card.period === "all" ? card.startText : card.lineFromText;
  return (
    <figure className="m-0">
      <PeriodPicker card={card} onPeriod={onPeriod} />
      <PeriodChange card={card} />
      <figcaption className="mb-1 text-xs text-muted">
        Balance since {since}, in {card.unit} · dashed line = {card.period === "all" ? "where you started" : "where the period began"}
      </figcaption>
      <svg viewBox={`0 0 ${CHART.width} ${CHART.height}`} className="block h-32 w-full" role="img" aria-label={lineLabel(card)}>
        <line x1="0" x2={CHART.width} y1={l.startY} y2={l.startY} stroke="#64748b" strokeDasharray="4 4" />
        {l.months.map((m) => (
          <g key={m.x}>
            <line x1={m.x} x2={m.x} y1="4" y2="108" stroke="#1e293b" />
            <text x={m.x + 3} y="118" fontSize="9" fill="#94a3b8">
              {m.label}
            </text>
          </g>
        ))}
        {l.firstLabel ? (
          <text x="4" y="118" fontSize="9" fill="#94a3b8">
            {l.firstLabel}
          </text>
        ) : null}
        <polyline points={l.points} fill="none" stroke="#38bdf8" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
        <circle cx={l.end.x} cy={l.end.y} r="3.5" fill="#38bdf8" />
      </svg>
    </figure>
  );
}

function Months({ card }) {
  if (!card.months.length) return null;
  const label = card.months.map((m) => `${m.label} ${m.text}${m.partial ? " (so far)" : ""}`).join(", ");
  return (
    <figure className="m-0">
      <figcaption className="mb-1 text-xs text-muted">{card.unit} gained per month</figcaption>
      <svg viewBox="0 0 200 120" className="block h-32 w-full" role="img" aria-label={`${card.unit} gained per month: ${label}`}>
        <line x1="0" x2="200" y1="60" y2="60" stroke="#475569" />
        {card.months.map((m) => (
          <g key={m.month}>
            <rect x={m.x} y={m.y} width="24" height={m.h} rx="2" fill={m.tone === "down" ? "#fb7185" : "#22c55e"} opacity={m.partial ? 0.6 : 1} />
            <text x={m.x + 12} y="117" fontSize="9" textAnchor="middle" fill="#94a3b8">
              {m.label}
            </text>
          </g>
        ))}
      </svg>
      <ul className="mt-1 flex flex-wrap gap-x-3 text-xs tabular-nums" aria-hidden="true">
        {card.months.map((m) => (
          <li key={m.month}>
            <span className="text-muted">
              {m.label}
              {m.partial ? "*" : ""}
            </span>{" "}
            <span className={TONE[m.tone]}>{m.text}</span>
          </li>
        ))}
      </ul>
      {card.months.some((m) => m.partial) ? <p className="text-xs text-muted">* not a whole month</p> : null}
    </figure>
  );
}

// The line's period lives in localStorage per bot (as the Income page's unit):
// useSyncExternalStore keeps the server render (no storage: the whole history)
// and the browser in step.
const periodKey = (bot) => `balance-line-period:${bot}`;
const periodListeners = new Set();
const subscribePeriod = (fn) => {
  periodListeners.add(fn);
  window.addEventListener("storage", fn);
  return () => {
    periodListeners.delete(fn);
    window.removeEventListener("storage", fn);
  };
};

/** The line's period, remembered per bot and browser. */
function usePeriod(bot) {
  const [local, setLocal] = useState(null); // this visit's choice when storage is blocked
  const read = () => {
    try {
      return window.localStorage.getItem(periodKey(bot));
    } catch {
      return null;
    }
  };
  const saved = useSyncExternalStore(subscribePeriod, read, () => null);
  const choose = (p) => {
    setLocal(p);
    try {
      window.localStorage.setItem(periodKey(bot), p);
    } catch {
      /* storage blocked: the choice lasts this visit */
    }
    periodListeners.forEach((fn) => fn());
  };
  return [local ?? saved ?? "all", choose];
}

/** One bot's balance card. bot: the bot's name; coin: its coin; compact: the phone layout. */
export default function BalanceCard({ bot, coin, compact = false, now }) {
  const { data, error, at } = useBotBalance(bot);
  const [period, setPeriod] = usePeriod(bot);
  return <BalanceCardView card={balanceCard(data, { coin, error, now: now ?? at ?? undefined, period })} compact={compact} onPeriod={setPeriod} />;
}

/** The card for a model of lib/balance.js balanceCard (split out for the tests). */
export function BalanceCardView({ card, compact = false, onPeriod = () => {} }) {
  const title = `${card.coin} account`;
  if (card.state !== "ok") {
    return (
      <article aria-label={`${title} balance`} className="rounded-lg border border-line bg-panel p-4" data-testid={`balance-card-${card.coin}`}>
        <div className="text-sm font-semibold text-muted">{title}</div>
        {card.state === "loading" ? (
          <div className="mt-2 h-10 w-40 animate-pulse rounded bg-line" aria-busy="true" />
        ) : (
          <p role={card.state === "error" ? "alert" : undefined} className="mt-2 text-sm text-warn">
            {card.message}
          </p>
        )}
      </article>
    );
  }
  return (
    <article
      aria-label={`${title} balance`}
      className={clsx("flex flex-col gap-3 rounded-lg border bg-panel p-4", card.stale ? "border-warn" : "border-line")}
      data-testid={`balance-card-${card.coin}`}
    >
      {card.stale ? (
        <p role="status" className="rounded bg-warn/10 px-2 py-1 text-sm text-warn">
          {card.staleText}
        </p>
      ) : null}
      <div className={clsx("flex flex-wrap items-start justify-between gap-2", card.stale && "opacity-60")}>
        <div>
          <div className="text-sm font-semibold text-muted">{title}</div>
          <div className="flex items-baseline gap-2">
            <span className={clsx("font-bold tabular-nums", compact ? "text-3xl" : "text-4xl")} data-testid="balance-now">
              {card.balance}
            </span>
            <span className="text-lg font-semibold text-muted">{card.unit}</span>
          </div>
          {card.usd ? <div className="text-xs tabular-nums text-muted">{card.usd}</div> : null}
          {card.linearNote ? <div className="text-xs text-muted">{card.linearNote}</div> : null}
        </div>
        {card.age ? <div className="text-xs text-muted">Deribit · read {card.age}</div> : null}
      </div>
      <ul className={clsx("grid gap-2", compact ? "grid-cols-2" : "grid-cols-2 lg:grid-cols-4", card.stale && "opacity-60")}>
        {card.changes.map((c) => (
          <Chip key={c.key} c={c} compact={compact} />
        ))}
      </ul>
      {card.transfersNote ? <p className="text-xs text-warn">{card.transfersNote}</p> : null}
      <div className={clsx("grid gap-3", compact ? "grid-cols-1" : "grid-cols-1 md:grid-cols-[3fr_2fr]")}>
        <Line card={card} onPeriod={onPeriod} />
        <Months card={card} />
      </div>
      <dl className="grid grid-cols-1 gap-2 border-t border-line pt-2 text-sm sm:grid-cols-3">
        <div>
          <dt className="text-xs text-muted">Cash in the account</dt>
          <dd className="font-semibold tabular-nums">{card.cash ?? "—"}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted">Open positions at market</dt>
          <dd className="font-semibold tabular-nums">{card.open ?? "—"}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted">Still to collect if the options held expire worthless</dt>
          <dd className="font-semibold tabular-nums text-profit">{card.toCollect ?? "nothing held"}</dd>
        </div>
      </dl>
      <details className="text-sm">
        <summary className="inline-flex min-h-11 cursor-pointer items-center text-testnet">How is this counted?</summary>
        <div className="space-y-1 pb-1 text-xs text-muted">
          <p>The balance is Deribit&apos;s equity for {card.unit}: the cash in the account plus what the open options and the hedge are worth at today&apos;s market.</p>
          <p>Each change compares it with the balance at the start of the day, the week or the month (00:00 UTC). Deposits and withdrawals are taken out. The percentage is measured on the money that was in the account, a deposit counted only for the time it has been there.</p>
          <p>&quot;Still to collect&quot; is the premium left in the options you hold. You get it only if they expire worthless, so it is not a forecast.</p>
          {card.exchangeLogNote ? <p data-testid="balance-exchange-log">{card.exchangeLogNote}</p> : null}
          {card.transfers.length ?<p>Transfers: {card.transfers.join(" · ")}.</p> : null}
        </div>
      </details>
    </article>
  );
}
