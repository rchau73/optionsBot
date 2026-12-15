// One band per bot on the overview (#404): the sold strikes and the strangle
// rows (the price chart is lib/priceChart.js). Pure helpers over the bot's
// /api/strangles/payoff (strikes, break-evens, days left). The bot does the
// math; these only place and word it. Missing data is "unknown", never 0.
import { formatPct, isNumber } from "./format";
import { earnedBar, price0 } from "./payoff";

const positive = (v) => isNumber(v) && v > 0;

/** Days left to a payoff strangle's expiry (whole days, rounded down as the bot counts DTE); null when unknown. */
export function daysLeft(sp) {
  return isNumber(sp?.dte) && sp.dte >= 0 ? Math.floor(sp.dte) : null;
}

/**
 * Every sold strike of the bot, one per side and price, with the days left of
 * the strangles on it: { side, price, label: "put 74,000 · 25 d" }, by price.
 */
export function soldStrikes(payoff) {
  const byKey = new Map();
  for (const sp of payoff?.strangles ?? []) {
    const days = daysLeft(sp);
    for (const leg of sp.legs ?? []) {
      if (!positive(leg.strike) || (leg.option_type !== "put" && leg.option_type !== "call")) continue;
      const key = `${leg.option_type}:${leg.strike}`;
      const prev = byKey.get(key) ?? { side: leg.option_type, price: leg.strike, days: [] };
      if (days != null && !prev.days.includes(days)) prev.days.push(days);
      byKey.set(key, prev);
    }
  }
  return [...byKey.values()]
    .map((s) => ({ side: s.side, price: s.price, label: `${s.side} ${price0(s.price)}${s.days.length ? ` · ${s.days.sort((a, b) => a - b).join("/")} d` : ""}` }))
    .sort((a, b) => a.price - b.price);
}

/** The shaded corridor between the lowest and the highest sold strike; null with fewer than two prices. */
export function strikeCorridor(strikes) {
  const prices = strikes.map((s) => s.price);
  if (prices.length < 2) return null;
  const low = Math.min(...prices);
  const high = Math.max(...prices);
  return high > low ? { low, high } : null;
}

const legOf = (sp, type) => (sp?.legs ?? []).find((l) => l.option_type === type) ?? null;

/** The sides a strangle does not hold: from `missing`, else a side with no leg. */
export function missingSides(sp) {
  const named = (sp?.missing ?? []).map((m) => m.option_type);
  const absent = ["put", "call"].filter((t) => !legOf(sp, t));
  return [...new Set([...named, ...absent])];
}

/**
 * A strangle row's range bar, positions in % of the bar: the break-even
 * corridor (to the bar's edge on a side that cannot lose the premium), the put
 * and call ticks, the spot dot and a stub on each side with no leg; plus the
 * spot's distance to the nearest break-even. null without a spot.
 */
export function rangeStrip(sp) {
  const spot = sp?.spot;
  if (!positive(spot)) return null;
  const put = legOf(sp, "put")?.strike;
  const call = legOf(sp, "call")?.strike;
  const beLow = sp.break_even_low;
  const beHigh = sp.break_even_high;
  const values = [put, call, beLow, beHigh, spot].filter(positive);
  const lo0 = Math.min(...values);
  const hi0 = Math.max(...values);
  const pad = Math.max((hi0 - lo0) * 0.12, spot * 0.01);
  const min = lo0 - pad;
  const span = hi0 + pad - min;
  const at = (v) => ((v - min) / span) * 100;
  const left = positive(beLow) ? at(beLow) : 0;
  const right = positive(beHigh) ? at(beHigh) : 100;
  const missing = missingSides(sp);
  const bes = [beLow, beHigh].filter(positive);
  const inside = (!positive(beLow) || spot >= beLow) && (!positive(beHigh) || spot <= beHigh);
  const pct = bes.length ? Math.min(...bes.map((b) => (Math.abs(spot - b) / spot) * 100)) : null;
  return {
    corridor: { left, width: Math.max(right - left, 0) },
    put: positive(put) ? at(put) : null,
    call: positive(call) ? at(call) : null,
    spot: at(spot),
    stubs: missing.map((side) => (side === "put" ? { side, left: 0, width: 8 } : { side, left: 92, width: 8 })),
    inside,
    distancePct: pct,
    distanceText: pct == null ? "break-evens unknown" : `spot ${formatPct(pct, 1)} ${inside ? "from" : "past"} a break-even`,
  };
}

/** "62 % of the premium kept" and the bar's width (0–100); unknown without a premium. */
export function keptOf(sp) {
  if (!isNumber(sp?.earned_pct)) return { text: "premium kept: unknown: no premium recorded", bar: 0 };
  const pct = Math.round(sp.earned_pct);
  return { text: `${pct < 0 ? "−" : ""}${Math.abs(pct)} % of the premium kept`, bar: earnedBar(sp) };
}
