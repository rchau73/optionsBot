# Breakout hedge: a rule set per coin, and four studies (#1040)

Follow-up of the breakout method (#1034) and its study (`breakout-hedge.md`, PR #1038).
Data: Binance spot 1D candles, 2017-08-17 to 2026-12-08 (3,401 days per coin), the same files as #1038.
Engine: the study's Python port (`breakout_hedge_sim.py`): entries and exits at the close, stops at the stop (or the open on a gap), 0.05 % per side, 50 % of equity per trade.

## The rule sets now in the bot

| Coin | Rule set | CAGR | DD | CAGR÷DD |
|---|---|---|---|---|
| BTC | flip on an opposite breakout, 25 % emergency flip, upside breakouts confirmed (unchanged) | 42 % | 41 % | 1.02 |
| ETH | option A: both breakouts confirmed, stop at the opposite swing capped at 15 % and trailed, exit at the 2nd new swing in favour, flat between trades | 33 % | 30 % | 1.10 |

`BreakoutHedgeState` (Go) was replayed day by day against the port for both coins: the side, the entry, ETH's stop and its swing count agree on all 3,401 days (0 mismatches).
**Caution:** option A was the best of 200 configurations on this same history, so neither half below is out-of-sample.

## Item 4: four studies (none adopted)

Each variant changes one thing in the coin's rule set. The halves are the same run's equity curve cut at 2022-01-01.

**BTC** (flip + 25 % emergency)

| Variant | CAGR | DD | CAGR÷DD | 2017–21 | 2022–26 | Short PF | Trades |
|---|---|---|---|---|---|---|---|
| today | 42.1 % | 41.2 % | 1.02 | 2.04 | 0.48 | 1.11 | 50 |
| size by ATR | 59.2 % | 46.9 % | 1.26 | 2.65 | 0.55 | 1.05 | 50 |
| 200-day filter | 24.3 % | 44.3 % | 0.55 | 0.95 | 0.34 | 0.68 | 37 |
| weekly-structure filter | 28.6 % | 54.9 % | 0.52 | 1.81 | −0.05 | 0.35 | 40 |
| ATR stop 2×ATR14 | 49.2 % | 41.0 % | 1.20 | 2.08 | 0.89 | 1.30 | 58 |
| ATR stop 3×ATR14 | 43.9 % | 40.3 % | 1.09 | 1.96 | 0.84 | 1.10 | 54 |
| ATR stop 4×ATR14 | 41.2 % | 40.1 % | 1.03 | 2.03 | 0.49 | 1.01 | 52 |

**ETH** (option A)

| Variant | CAGR | DD | CAGR÷DD | 2017–21 | 2022–26 | Short PF | Trades |
|---|---|---|---|---|---|---|---|
| today | 33.4 % | 30.3 % | 1.10 | 1.88 | 0.73 | 1.15 | 71 |
| size by ATR | 42.2 % | 30.3 % | 1.39 | 2.26 | 0.82 | 1.19 | 71 |
| 200-day filter | 26.5 % | 37.6 % | 0.71 | 1.03 | 0.79 | 2.13 | 48 |
| weekly-structure filter | 20.9 % | 32.5 % | 0.64 | 1.12 | 0.29 | 1.83 | 51 |
| ATR stop 2×ATR14 | 30.6 % | 29.3 % | 1.05 | 1.43 | 0.76 | 1.33 | 75 |
| ATR stop 3×ATR14 | 38.1 % | 34.5 % | 1.11 | 1.67 | 0.71 | 1.02 | 69 |
| ATR stop 4×ATR14 | 41.1 % | 37.8 % | 1.09 | 1.77 | 0.64 | 0.91 | 67 |

The variants:
- **Size by ATR:** notional = 50 % × (median ATR14 % of the last 365 days ÷ today's ATR14 %), between 25 % and 100 % of equity, set at each entry. The mean notional is 54 % (p10 32 %, p90 79 %), so the gain is not just more size.
- **200-day filter:** a short opens only under the 200-day average, a long only over it; a blocked side stays flat.
- **Weekly-structure filter:** weekly candles (Mon–Sun) with 2/2 swings; a side is blocked when the last completed weeks made the opposite structure (higher high and higher low blocks shorts, and the reverse).
- **ATR stop:** the stop distance is k × ATR14 on the entry day instead of a fixed %: BTC's emergency flip, ETH's cap on the swing stop. 2×ATR14 is about 8.6 % of the price on BTC and 11.4 % on ETH (medians).

What they say:
- **Both filters are worse on both coins and in both halves, except the 200-day filter in ETH's 2022–26 half** (0.73 → 0.79). They skip a quarter to a third of the trades (BTC 50 → 37 and 40, ETH 71 → 48 and 51). ETH's short PF rises (1.15 → 2.13 and 1.83) because the shorts that are left win more, but the whole is worse.
- **Size by ATR is better on both coins and in both halves** (BTC 1.02 → 1.26, ETH 1.10 → 1.39). But the hedge would then hold less than half the balance in a volatile market, exactly when the strangles need it most. It changes what the hedge is for, so it needs the product owner's decision and a replay against the strangles' P&L, not this price-only test.
- **An ATR stop helps BTC** (2×ATR14: 1.02 → 1.20, the 2022–26 half 0.48 → 0.89, short PF 1.11 → 1.30). It is about the same for ETH. A fixed 10–20 % emergency on BTC whipsawed in #1034's grid, so this needs an out-of-sample check before any change: a walk-forward, or the bot's own candles from 2027.

Nothing here is adopted: the bot runs the two rule sets in the first table.
Reproduce: `python3 -I docs/studies/breakout_hedge_1040.py btc_1d.csv eth_1d.csv` (needs `breakout_hedge_sim.py` from #1038 beside it).
