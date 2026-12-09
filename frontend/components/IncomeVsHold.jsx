import clsx from "clsx";
import { formatDateTime, isNumber } from "@/lib/format";
import { NOT_ENOUGH_DATA, formatStartPct, holdComparisonRows } from "@/lib/income";
import { toneOf } from "@/lib/summary";

// The income page's "is this better than holding?" card (#923, epic E3): each
// month the bot's result net of fees beside what holding the coin did, both
// as a % of that month's start balance. Percentages only, no amounts. A month
// holding won is shown exactly like one the bot won: same size and weight,
// with its sign and unit; a missing figure says so, never 0.

/** A signed % (or its note) whose colour follows the sign; the size never changes. */
function Pct({ value, note = NOT_ENOUGH_DATA }) {
  if (!isNumber(value)) return <span className="text-muted">{note}</span>;
  const tone = toneOf(value);
  return <span className={clsx("font-semibold tabular-nums", tone === "profit" && "text-profit", tone === "loss" && "text-loss")}>{formatStartPct(value)}</span>;
}

/** The card, for one bot's /api/income; coin is the amounts' unit, market the traded coin. */
export default function IncomeVsHold({ income, coin, market }) {
  const rows = holdComparisonRows(income);
  const live = income?.summary?.label === "live";
  return (
    <section aria-label="Each month, the bot beside holding the coin" className="rounded-lg border border-line bg-panel">
      <h2 className="border-b border-line px-4 pt-2 text-sm font-semibold uppercase tracking-wide text-muted">Each month, the bot beside holding the coin</h2>
      <p className="border-b border-line px-4 pb-2 text-sm text-muted">
        {live ? "Past months, realised on this account." : "Testnet: past months, realised on a practice account."} Both are a % of the balance when the month
        began.
      </p>
      <div className="overflow-x-auto">
        <table className="w-full min-w-[20rem] text-base tabular-nums">
          <thead className="text-left text-xs uppercase tracking-wide text-muted">
            <tr>
              <th className="px-4 py-2 font-medium">Month</th>
              <th className="px-2 py-2 text-right font-medium">Bot, net of fees</th>
              <th className="px-4 py-2 text-right font-medium">Holding the coin</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.month} className={clsx("border-t border-line/50", r.loss && "bg-loss/10")} data-loss={r.loss || undefined}>
                <th scope="row" className="px-4 py-1.5 text-left font-normal">
                  {r.label}
                  {r.current ? <span className="text-muted"> (so far)</span> : null}
                  {r.loss ? <span className="font-semibold text-loss"> · loss</span> : null}
                </th>
                <td className="px-2 py-1.5 text-right">
                  <Pct value={r.bot} note={r.botNote} />
                </td>
                <td className="px-4 py-1.5 text-right">
                  <Pct value={r.hold} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="border-t border-line px-4 py-2 text-sm text-muted">
        {coin === market ? (
          <>
            Holding the coin is the {market} price change in dollars. The account holds the {market} either way, so the bot&apos;s result comes on top of
            it.
          </>
        ) : (
          <>
            Holding the coin is the {market} price change: what you would have had by keeping {market} instead of {coin}.
          </>
        )}{" "}
        Past results say nothing about later months.
      </p>
      {income?.start?.to ? <p className="px-4 pb-2 text-xs text-muted">as of {formatDateTime(income.start.to)}</p> : null}
    </section>
  );
}
