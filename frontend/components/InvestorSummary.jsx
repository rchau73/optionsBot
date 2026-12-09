import clsx from "clsx";
import Link from "next/link";
import { formatMoney, settlementUnit, summaryUnit, worstValue } from "@/lib/details";
import { formatDate, formatDateTime, formatNumber, formatPct, formatUSD, isNumber } from "@/lib/format";
import { hedgeActionWhat, isHedgeAction } from "@/lib/hedgeWords";
import { dataAge } from "@/lib/dataAge";
import { coinOf, isFirstDay } from "@/lib/overview";
import { formatSignedPct, formatSignedUSD, hasIncome, holdingLine, incomeRows, toneOf, worstCaseRows } from "@/lib/summary";
import DataAge from "./DataAge";
import FirstDayPanel from "./FirstDayPanel";
import IdleNote from "./IdleNote";

// The investor view (#246): per bot, the four answers of /api/summary — what it
// holds, income per month, the worst case now in money, the last action in
// plain words. Shown first; the developer panels below are the detail.

/** One investor summary card per bot; now (ms) dates their figures (#961). */
export default function InvestorSummary({ bots, now }) {
  if (!bots?.length) return null;
  return (
    <div className="grid gap-3 xl:grid-cols-2">
      {bots.map((bot) => (
        <BotSummary key={bot.name} bot={bot} now={now} />
      ))}
    </div>
  );
}

/** One bot's four answers, or why they cannot be shown; under them how old they are (#961). */
export function BotSummary({ bot, now }) {
  // A brand-new bot (nothing held, no trade yet) shows its first day (#321).
  if (isFirstDay(bot)) return <FirstDayPanel bot={bot} />;
  const s = bot.summary;
  const failure = bot.summaryError ?? bot.error;
  const coin = coinOf(bot);
  const title = `${bot.name.toUpperCase()} · investor summary`;
  // Old figures stay on screen, dimmed, under the warning (#961): never hidden.
  const stale = s ? dataAge(s.as_of, now, coin).stale : false;
  return (
    <section aria-label={title} className="rounded-lg border border-line bg-panel">
      <header className="flex flex-wrap items-baseline justify-between gap-2 border-b border-line px-4 py-2">
        <h2 className="text-sm font-semibold uppercase tracking-wide text-muted">{title}</h2>
      </header>
      {failure ? (
        <p role="alert" className="px-4 py-3 text-base text-warn">
          Summary unavailable: {failure}. The {coin} bot is not answering. Nothing is shown until it answers again.
        </p>
      ) : !s ? (
        <p className="px-4 py-3 text-base text-muted">Loading the summary…</p>
      ) : (
        <>
          {/* A warning comes first, where it is seen; the fresh "as of" line sits under the cards. */}
          {stale ? (
            <div className="px-4 pt-3">
              <DataAge asOf={s.as_of} now={now} coin={coin} />
            </div>
          ) : null}
          <div className={clsx("grid gap-4 p-4 md:grid-cols-2", stale && "opacity-60")} data-testid="summary-figures">
            <Holding holding={s.holding} bot={bot.name} idle={<IdleNote bot={bot} />} />
            <Income income={s.income} bot={bot.name} />
            <WorstCase wc={s.worst_case} bot={bot.name} unit={summaryUnit(s)} />
            <LastAction action={s.last_action} unit={summaryUnit(s)} />
          </div>
          {stale ? null : (
            <div className="px-4 pb-3">
              <DataAge asOf={s.as_of} now={now} coin={coin} />
            </div>
          )}
        </>
      )}
    </section>
  );
}

function Answer({ question, children }) {
  return (
    <div className="space-y-1.5">
      <h3 className="text-xs font-semibold uppercase tracking-wide text-muted">{question}</h3>
      {children}
    </div>
  );
}

/** A signed amount; the colour follows the sign, the size never changes. */
export function Signed({ children, value }) {
  const tone = toneOf(value);
  return <span className={clsx("font-semibold tabular-nums", tone === "profit" && "text-profit", tone === "loss" && "text-loss")}>{children}</span>;
}

function Holding({ holding: h, bot, idle }) {
  const howLink = (
    <Link
      href={`/how-it-works?bot=${encodeURIComponent(bot)}`}
      className="inline-flex min-h-11 items-center text-base text-testnet underline-offset-2 hover:underline focus-visible:outline focus-visible:outline-testnet"
    >
      How it works: a strangle in four pictures →
    </Link>
  );
  if (!h || !h.legs) {
    return (
      <Answer question="What it holds">
        <p className="text-base">Nothing open right now. New strangles appear here once the bot sells them.</p>
        {idle}
        {howLink}
      </Answer>
    );
  }
  return (
    <Answer question="What it holds">
      <p className="text-base font-semibold">{holdingLine(h)}</p>
      <p className="text-base tabular-nums">
        {formatNumber(h.notional_coin, 2)} {h.coin} sold ≈ {formatUSD(h.notional_usd)} of the coin
      </p>
      <p className="text-base">
        Nearest expiry {formatDate(h.nearest_expiry)}
        {isNumber(h.nearest_dte) ? ` (in ${formatNumber(h.nearest_dte, 1)} days)` : ""}
      </p>
      {idle}
      {howLink}
    </Answer>
  );
}

function Income({ income, bot }) {
  // The amounts' unit (#837): the coin for BTC and ETH, USDC for SOL and XRP.
  const coin = income?.unit || settlementUnit(income?.coin ?? "");
  const usdc = coin === "USDC"; // already dollars: no USD copy beside it
  return (
    <Answer question="Income per month (realised, net of fees)">
      {hasIncome(income) ? (
        <table className="w-full text-base tabular-nums">
          <thead className="sr-only">
            <tr>
              <th>Month</th>
              <th>{coin}</th>
              {usdc ? null : <th>USD</th>}
              <th>Closes</th>
            </tr>
          </thead>
          <tbody>
            {incomeRows(income).map((m) => (
              <tr key={m.month} className="border-b border-line/50 last:border-0">
                <th scope="row" className="py-0.5 pr-2 text-left font-normal">
                  {m.label}
                  {m.current ? <span className="text-muted"> (this month)</span> : null}
                  {/* A losing month in words, as on the Income page: colour and sign are not enough (#743). */}
                  {m.closes && m.coin < 0 ? <span className="font-semibold text-loss"> · loss</span> : null}
                </th>
                {m.closes ? (
                  <>
                    <td className="py-0.5 pr-2 text-right">
                      <Signed value={m.coin}>{formatMoney(m.coin, coin)}</Signed>
                    </td>
                    {usdc ? null : (
                      <td className="py-0.5 pr-2 text-right">
                        <Signed value={m.usd}>{formatSignedUSD(m.usd)}</Signed>
                      </td>
                    )}
                    <td className="py-0.5 text-right text-muted">
                      {m.closes} close{m.closes === 1 ? "" : "s"}
                    </td>
                  </>
                ) : (
                  <td colSpan={usdc ? 2 : 3} className="py-0.5 text-right text-muted">
                    no closes
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <p className="text-base">
          No closed trades in the last six months yet. Each month&apos;s net income (in {usdc ? "USDC" : `${coin || "coin"} and USD`}, after fees) appears
          here once the bot buys back or lets expire its first option.
        </p>
      )}
      <p className="text-base">
        Open positions now (not realised):{" "}
        <Signed value={income?.unrealised_coin}>{formatMoney(income?.unrealised_coin, coin)}</Signed>
        {usdc ? null : (
          <>
            {" "}
            · <Signed value={income?.unrealised_usd}>{formatSignedUSD(income?.unrealised_usd)}</Signed>
          </>
        )}
      </p>
      {income?.basis ? <p className="text-xs text-muted">{income.basis}</p> : null}
      <Link
        href={`/income?bot=${encodeURIComponent(bot)}`}
        className="inline-flex min-h-11 items-center text-base text-testnet underline-offset-2 hover:underline focus-visible:outline focus-visible:outline-2"
      >
        Income, month by month →
      </Link>
    </Answer>
  );
}

function WorstCase({ wc, bot, unit = wc?.coin }) {
  const rows = worstCaseRows(wc);
  // A USDC bot's loss is the model's dollar loss; its % of equity waits for a USDC balance in /api/summary (#837 follow-up).
  const usdc = unit === "USDC";
  return (
    <Answer question="Worst case now (one day)">
      {rows.length ? (
        <ul className="space-y-1 text-base tabular-nums">
          {rows.map((r) => (
            <li key={r.key}>
              If {wc.coin} {r.label} {formatPct(wc.move_pct)} to {formatUSD(r.spot)}:{" "}
              {usdc ? (
                <Signed value={r.usd}>{formatMoney(worstValue(r.coin, r.usd, unit), unit)}</Signed>
              ) : (
                <>
                  <Signed value={r.coin}>{formatMoney(r.coin, unit)}</Signed> · <Signed value={r.usd}>{formatSignedUSD(r.usd)}</Signed> ·{" "}
                  {r.pct == null ? <span className="text-muted">% of equity unknown</span> : <Signed value={r.pct}>{formatSignedPct(r.pct)} of equity</Signed>}
                </>
              )}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-base text-warn">Unknown{wc?.reason ? `: ${wc.reason}` : ""}.</p>
      )}
      {/* Plain words first (#844); the bot's own model line, with its formula, is one click away. */}
      <p className="text-base">
        <span className="font-semibold">This is a model, not a quote</span>
        {isNumber(wc?.dvol) && wc.dvol > 0 ? `: a move of ${wc.sigmas ?? 3} typical daily swings in one day (DVOL ${formatNumber(wc.dvol, 1)}, ${wc.sigmas ?? 3}σ).` : "."}
        {wc?.hedge ? " It counts the perpetual as well as the options." : ""}
      </p>
      {wc?.model ? (
        <details className="text-xs text-muted">
          <summary className="inline-flex min-h-11 cursor-pointer items-center focus-visible:outline focus-visible:outline-2 focus-visible:outline-testnet">How it is computed</summary>
          <p>{wc.model}</p>
        </details>
      ) : null}
      <Link
        href={`/worst-case?bot=${encodeURIComponent(bot)}`}
        className="inline-flex min-h-11 items-center text-base text-testnet underline-offset-2 hover:underline focus-visible:outline focus-visible:outline-testnet"
      >
        Five days in money: worst case right now →
      </Link>
    </Answer>
  );
}

function LastAction({ action, unit }) {
  if (!action) {
    return (
      <Answer question="Last action">
        <p className="text-base">No trade yet. The bot&apos;s first sale or buy-back is explained here when it happens.</p>
      </Answer>
    );
  }
  const hedge = isHedgeAction(action);
  return (
    <Answer question="Last action">
      <p className="text-base font-semibold">{action.reason || action.rule}</p>
      <p className="text-base tabular-nums">
        {formatDateTime(action.at)} ·{" "}
        {hedge ? hedgeActionWhat(action) : `${action.kind === "close" ? "bought back" : "sold"} ${formatNumber(action.qty, 2)} × ${action.instrument}`}
      </p>
      {(action.kind === "close" || hedge) && (isNumber(action.pnl_coin) || isNumber(action.pnl_usd)) ? (
        <p className="text-base">
          Result of that trade (net of fees): <Signed value={action.pnl_coin}>{formatMoney(action.pnl_coin, unit)}</Signed>
          {unit === "USDC" ? null : (
            <>
              {" "}
              · <Signed value={action.pnl_usd}>{formatSignedUSD(action.pnl_usd)}</Signed>
            </>
          )}
        </p>
      ) : null}
      {action.detail ? <p className="text-xs text-muted">{action.detail}</p> : null}
    </Answer>
  );
}
