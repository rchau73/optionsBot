"""Python port of the "Swing Breakout Hedge — Backtest" Pine strategy (daily bars), plus always-hedged variants.

mode:
  base    — the Pine script: stop (capped, trailed), exit on the Nth new swing in favour, flip on an opposite BO.
  sar     — always in: the position only ever changes by flipping on an opposite BO (no stop, no target).
  allflip — every exit (stop or target) opens the opposite side at once; flips on an opposite BO as base.
  notarget — base without the Nth-swing exit: stop (trailed) or flip; flat after a stop until the next BO.
  always  — notarget where a stop also flips: once in, always hedged one way or the other.
  sares   — sar plus an emergency stop es_pct from the entry (or from the best close since, es_trail);
            on a hit it flips (es_action 'flip') or goes flat until the next BO ('flat').
Engine as TradingView with process_orders_on_close: entries and target/flip exits fill at the close,
stops fill intrabar at the stop (or the open when it gaps past it); commission per side; size = share of equity.
"""
import csv, math, sys
from dataclasses import dataclass, field

NA = None


def load(path):
    rows = list(csv.DictReader(open(path)))
    return [(r['t'], float(r['open']), float(r['high']), float(r['low']), float(r['close'])) for r in rows]


def pivot(vals, i, left, right, high):
    """Pine ta.pivothigh/pivotlow at bar i: the value at i-right if it beats `left` bars before and `right` after."""
    c = i - right
    if c - left < 0 or c < 0:
        return NA
    v = vals[c]
    for k in range(c - left, c):
        if (vals[k] > v) if high else (vals[k] < v):
            return NA
    for k in range(c + 1, i + 1):
        if (vals[k] >= v) if high else (vals[k] <= v):
            return NA
    return v


@dataclass
class Params:
    hiL: int = 5; hiR: int = 5; loL: int = 5; loR: int = 5; trL: int = 5; trR: int = 5
    confirmUp: bool = True; confirmDn: bool = False
    exitSwings: int = 2; maxStopPct: float = 15.0
    mode: str = 'base'
    es_pct: float = 15.0; es_action: str = 'flip'; es_trail: bool = False
    qty_pct: float = 50.0; commission: float = 0.0005; capital: float = 100000.0


@dataclass
class Trade:
    side: int; t0: str; px0: float; qty: float; t1: str = ''; px1: float = 0.0; why: str = ''; pnl: float = 0.0


def run(bars, p: Params):
    H = [b[2] for b in bars]; L = [b[3] for b in bars]
    trend = 0
    res = sup = lastHigh = lastLow = NA
    pendUp = pendDn = False; pendUpHigh = pendDnLow = pendUpLevel = pendDnLevel = NA
    best = NA
    pos = 0; entryPx = stopPx = NA; entryBar = 0; favCount = 0; favRef = NA
    cash = p.capital; qty = 0.0; trades = []; cur = None
    equity_curve = []  # (date, equity marked at close, position side)

    def close_pos(i, px, why):
        nonlocal cash, qty, cur
        pnl = cur.side * qty * (px - cur.px0) - p.commission * qty * px
        cash += pnl
        cur.t1, cur.px1, cur.why, cur.pnl = bars[i][0], px, why, pnl - p.commission * qty * cur.px0  # entry fee shown on the trade
        trades.append(cur); cur = None; qty = 0.0

    def open_pos(i, side, px):
        nonlocal cash, qty, cur
        qty = p.qty_pct / 100 * cash / px
        cash -= p.commission * qty * px
        cur = Trade(side, bars[i][0], px, qty)

    def cap_stop(swing, side, ref):
        if p.maxStopPct <= 0:
            return swing
        cap = ref * (1 - side * p.maxStopPct / 100)
        if swing is NA:
            return cap
        return max(swing, cap) if side == 1 else min(swing, cap)

    for i, (t, o, h, l, c) in enumerate(bars):
        ph_b = pivot(H, i, p.hiL, p.hiR, True); pl_b = pivot(L, i, p.loL, p.loR, False)
        ph_t = pivot(H, i, p.trL, p.trR, True); pl_t = pivot(L, i, p.trL, p.trR, False)
        hiOff = p.trR if trend == 1 else p.hiR; loOff = p.trR if trend == -1 else p.loR
        newHigh = ph_t if trend == 1 else ph_b
        newLow = pl_t if trend == -1 else pl_b
        if newHigh is not NA:
            res = newHigh; lastHigh = newHigh
        if newLow is not NA:
            sup = newLow; lastLow = newLow
        # breakouts
        boUp = boDown = False; upLevel = downLevel = NA
        if pendUp:
            if c > pendUpHigh: boUp, upLevel = True, pendUpLevel
            pendUp = False
        if pendDn:
            if c < pendDnLow: boDown, downLevel = True, pendDnLevel
            pendDn = False
        if not boUp and res is not NA and c > res:
            if p.confirmUp: pendUp, pendUpHigh, pendUpLevel = True, h, res
            else: boUp, upLevel = True, res
        if not boDown and sup is not NA and c < sup:
            if p.confirmDn: pendDn, pendDnLow, pendDnLevel = True, l, sup
            else: boDown, downLevel = True, sup
        if boUp:
            trend = 1
            if res == upLevel: res = NA
            pendUp = False
        if boDown:
            trend = -1
            if sup == downLevel: sup = NA
            pendDn = False
        # hedge
        exitStop = exitTarget = exitRev = False; exitPx = NA
        if pos != 0 and p.mode == 'sares':
            es = (best if p.es_trail else entryPx) * (1 - pos * p.es_pct / 100)
            hit = (pos == 1 and l <= es) or (pos == -1 and h >= es)
            if hit or (pos == 1 and boDown) or (pos == -1 and boUp):
                old = pos
                px = (min(o, es) if pos == 1 else max(o, es)) if hit else c
                close_pos(i, px, 'emergency' if hit else 'reverse')
                pos = 0
                if hit and p.es_action == 'flip':
                    pos, entryPx, entryBar, best = -old, px, i, px
                    open_pos(i, -old, px)
            elif p.es_trail:
                best = max(best, c) if pos == 1 else min(best, c)
        elif pos != 0:
            if p.mode != 'sar' and pos == 1 and l <= stopPx:
                exitStop, exitPx = True, min(o, stopPx)
            elif p.mode != 'sar' and pos == -1 and h >= stopPx:
                exitStop, exitPx = True, max(o, stopPx)
            else:
                if pos == 1 and newLow is not NA and newLow > stopPx and newLow < c: stopPx = newLow
                if pos == -1 and newHigh is not NA and newHigh < stopPx and newHigh > c: stopPx = newHigh
                if pos == 1 and newHigh is not NA and i - hiOff > entryBar and newHigh > entryPx and (favCount == 0 or newHigh > favRef):
                    favCount += 1; favRef = newHigh
                if pos == -1 and newLow is not NA and i - loOff > entryBar and newLow < entryPx and (favCount == 0 or newLow < favRef):
                    favCount += 1; favRef = newLow
                if p.mode in ('base', 'allflip') and favCount >= p.exitSwings:
                    exitTarget, exitPx = True, c
                elif (pos == 1 and boDown) or (pos == -1 and boUp):
                    exitRev, exitPx = True, c
            if exitStop or exitTarget or exitRev:
                old = pos
                close_pos(i, exitPx, 'stop' if exitStop else 'target' if exitTarget else 'reverse')
                pos = 0; favCount = 0; favRef = NA
                if p.mode in ('allflip', 'always') and not exitRev:
                    # every exit opens the other side at once, its stop at the opposite swing (capped)
                    side = -old
                    ref = exitPx
                    stopPx = cap_stop(lastHigh if side == -1 else lastLow, side, ref)
                    if (side == -1 and stopPx <= ref) or (side == 1 and stopPx >= ref):
                        stopPx = ref * (1 - side * p.maxStopPct / 100)
                    pos, entryPx, entryBar = side, ref, i
                    open_pos(i, side, ref)
        if pos == 0 and boUp != boDown:
            side = 0
            if boUp and lastLow is not NA and lastLow < c: side = 1; stopPx = cap_stop(lastLow, 1, c)
            elif boDown and lastHigh is not NA and lastHigh > c: side = -1; stopPx = cap_stop(lastHigh, -1, c)
            if side:
                pos, entryPx, entryBar, favCount, favRef, best = side, c, i, 0, NA, c
                open_pos(i, side, c)
        eq = cash + (cur.side * qty * (c - cur.px0) if cur else 0.0)
        equity_curve.append((t, eq, pos))
    return trades, equity_curve


def stats(trades, curve, capital, years=None):
    eq = [e for _, e, _ in curve]
    peak = eq[0]; mdd = 0.0
    for e in eq:
        peak = max(peak, e); mdd = max(mdd, 1 - e / peak)
    n_years = len(eq) / 365.25
    cagr = (eq[-1] / capital) ** (1 / n_years) - 1
    rets = [eq[k] / eq[k - 1] - 1 for k in range(1, len(eq))]
    mu = sum(rets) / len(rets); sd = (sum((r - mu) ** 2 for r in rets) / len(rets)) ** .5
    g = sum(t.pnl for t in trades if t.pnl > 0); lo = -sum(t.pnl for t in trades if t.pnl < 0)
    side_pf = {}
    for s in (1, -1):
        ts = [t for t in trades if t.side == s]
        gg = sum(t.pnl for t in ts if t.pnl > 0); ll = -sum(t.pnl for t in ts if t.pnl < 0)
        side_pf[s] = gg / ll if ll else float('inf')
    inmkt = sum(1 for _, _, s in curve if s != 0) / len(curve)
    return dict(net_pct=round((eq[-1] / capital - 1) * 100), cagr=round(cagr * 100, 1), mdd=round(mdd * 100, 1),
                calmar=round(cagr / mdd, 2) if mdd else None, sharpe=round(mu / sd * 365 ** .5, 2) if sd else None,
                pf=round(g / lo, 2), pf_long=round(side_pf[1], 2), pf_short=round(side_pf[-1], 2), trades=len(trades),
                win=round(100 * sum(t.pnl > 0 for t in trades) / len(trades)), in_market=round(inmkt * 100))


if __name__ == '__main__':
    bars = load(sys.argv[1])
    for mode in ('base', 'sar', 'allflip'):
        p = Params(mode=mode)
        tr, cv = run(bars, p)
        print(mode, stats(tr, cv, p.capital))
