# Study: a swing-breakout futures hedge, and always-full strangles

**Question.** After the 2026-12-03/04 fall (BTC 59k → 45k, DVOL 64 → 142), can a directional hedge on the perpetual, driven by daily swing breakouts, protect the strangles better than the delta hedge — and would it let the bot keep both legs of every strangle sold (no GEX shed)?

**Outcome (the product owner's call, 2026-12-08/09).** The breakout signal became the futures hedge's `breakout` method (PR #1034, `internal/strategy/breakout.go`), live on mvp BTC since 2026-12-09 with the GEX shed kept.
Always-full strangles were **not** adopted: they lost far more in the recorded fall.

## What happened on 2026-12-03/04 (stable BTC journal)

| Time (UTC) | Event | Result |
|---|---|---|
| 12-03 05:29 | GEX shed closed the 3 puts (negative regime, bear trend, spot 57.6k) | −0.022 BTC |
| 12-03 15:20 | Repair re-sold a call alone (67000-C, 1.1 lots at 0.0145 BTC, DVOL 64); puts held by the regime side | — |
| 12-04 23:17 | Spot 44.9k (−16 %), DVOL 142: the call's mark 0.0145 → 0.0462 BTC, stop at 2.19× | −0.0366 BTC |

- The margin stayed within policy: IM 18–21.6 % of a 20 % limit, then 6–7 %. Under a confirmed negative regime the limit is the lowest band by design ("DVOL band would allow 35 %").
- The loss was **vega** (volatility doubled) on the lone untested leg, made worse by coin pricing (a mark in BTC rises as BTC falls). A delta hedge would have bought the perpetual against the short call's delta and lost on the fall: it removes the delta gain and leaves the vega loss.

## The signal (TradingView, then a Python port)

The rules came from the product owner and were built as two Pine scripts in the owner's TradingView account ("Swing Breakout Signals (S/R BO)", "Swing Breakout Hedge — Backtest"):
- A swing high beats the N daily highs before and after it (Pine `ta.pivothigh`: an equal high before still counts, one after does not); a swing low the same with lows.
- A breakout is a daily close past the newest unbroken line; an upside one may need the next close above the breakout day's high (confirmation).
- `breakout_hedge_sim.py` (this folder) is the Python port; on Binance BTCUSDT 1D its trades match the TradingView export (72 of 86 in order — the rest differ only after a quirk of the Pine strategy engine with the target exit, which the final rules dropped).
  `BreakoutHedgeState` (Go) equals the port day by day over 2017-08-17 … 2026-12-08 (3,401 days, 0 mismatches).

### Versions tried (BTCUSDT 1D 2017–2026, 50 % of equity per trade, 0.05 % fees, 2 ticks slippage; the hedge alone)

Exit on the 2nd new swing in favour, stop at the opposite swing (TradingView):

| Swings | Confirmation | Stop cap | Net | Max DD | PF all / long / short |
|---|---|---|---|---|---|
| 5/5 | none | none | +597 % | 32.7 % | 1.60 / 2.00 / 1.20 |
| 5/5 | both sides | none | +552 % | 32.5 % | 2.04 / 3.97 / 1.03 |
| 5/5, 3/3 with the trend | both sides | none | +434 % | 46.8 % | 1.77 / 2.71 / 1.09 |
| **5/5** | **long only** | **15 %** | **+693 %** | **23.4 %** | **1.88 / 3.80 / 1.15** |
| 3/3 | none | 15 % | +211 % | 32.5 % | 1.31 / 1.62 / 0.99 |
| 3/3 | both sides | 15 % | +339 % | 22.7 % | 1.69 / 2.16 / 1.24 |
| 3/3 | long only | 15 % | +195 % | 29.8 % | 1.39 / 2.22 / 0.97 |

- 4h (2022–2026) was rejected: the short's PF fell under 1 and fees took ~60 % of the profit (350 trades of ~4 days); a hedge must hold through a fall, not trade its noise.
- Confirmation helps upside breakouts (false breaks) and hurts downside ones (falls are fast: a late entry with a far stop, the FTX and Oct–Nov 2026 falls missed).
- Without a cap the far swing made single trades −43 % … −92 %; the 15 % cap removed that tail.

Always hedged (Python port, no target exit; 5/5, long confirmed):

| Variant | CAGR | Max DD | CAGR ÷ DD | Sharpe | Short PF | In market | Worst trade |
|---|---|---|---|---|---|---|---|
| with the 2nd-swing exit (reference) | 26 % | 39 % | 0.69 | 1.00 | 1.16 | 59 % | −15 % |
| no target; stop → flat | 34 % | 47 % | 0.71 | 1.09 | 0.97 | 74 % | −15 % |
| no target; stop → flip | 32 % | 49 % | 0.66 | 0.98 | 0.81 | 99 % | −15 % |
| flip on the opposite breakout only | 41 % | 40 % | 1.02 | 1.18 | 1.12 | 99 % | −50 % |
| **+ emergency stop 25 % that flips** | **42 %** | **41 %** | **1.02** | **1.20** | **1.11** | 99 % | **−25 %** |
| + emergency stop 10–20 % | 33–37 % | 52–60 % | 0.61–0.65 | 0.99–1.09 | 0.81–1.02 | 99 % | −12 … −20 % |
| + trailing emergency 15–25 % | 9–20 % | 59 % | 0.15–0.33 | 0.4–0.7 | 0.5–0.7 | 99 % | — |

- The 25 % stop fired 3 times in 9 years (the −50 % and −25 % trades); tighter ones whipsaw inside normal trends (May 2021: +30 % → −11 % at 15 %).
- Chosen and built: flip on the opposite breakout, emergency 25 % that flips, 5/5, long confirmed, short not, 50 % of the balance.

## The hedge against the bot's own losses

`data/historical/options.csv` is synthetic (BTC 177k in October), so the only real P&L is the live journal: stable BTC 2026-10-09 → 12-08 (BTC −42 %).
- Strangles −0.23 BTC (−10.8k USD); a 1-BTC short on the breakout signal +27.3k USD (≈ +0.57 BTC); the coin collateral itself −36.8k USD.
- The bot lost on 33 days; the hedge was short on 31 of them (+14.5k vs −18.0k). Week by week it was positive in every losing week; day by day it is not (bounce days hurt both).
- One falling market only: the long side protecting the calls in a rally is untested on real bot data.

## Always-full strangles: the replay

`cmd/stress -replay -fullstrangle today,full,hedged` on the recorded books 2026-10-12 → 12-08 (`full` = hedged's relaxed rules — no shed, no regime-side hold, a stopped leg re-sold after 24 h — without the perpetual):

| Rules | Net (1× costs) | Worst week | Max MM | −20 % gap loss |
|---|---|---|---|---|
| today | +0.039 BTC (+3.4 %) | −2.2 % | 22.3 % | 38 % |
| full | −0.327 BTC (−28.1 %) | −23.2 % | 34.7 % | 61 % |
| hedged (delta) | −0.327 BTC (−28.1 %) | −23.3 % | 32.9 % | 58 % |

With the breakout hedge added day by day (`-daysout`, an inverse perpetual sized at H × the margin balance), the replay of `full` goes from −28 % to +10 % at H = 0.5 and `today` from +3 % to +42 %; in this window every hedge variant was short throughout, so it cannot rank them.
The replay is optimistic in level (today's rules +0.04 BTC against the bot's −0.23 BTC over the same weeks): compare rules, not values.

**Reading:** in a fall, gamma and vega dominate a delta-neutral strangle; the GEX shed is what saved the book, and the breakout short adds to it. Keep the shed.

## Reproduce

```bash
# the replay and its days (recorded books, journal start and limits)
go run ./cmd/stress -currency BTC -replay data/btc/data/market -from 2026-10-12 -dir data/stress/btc -journal data/btc/orders.log \
  -start journal -limits journal -rebalance prorata -fullstrangle today,full,hedged -costs 1,2 -daysout /tmp/days
# the signal and its variants on daily candles (CSV t,open,high,low,close)
python3 -I docs/studies/breakout_hedge_sim.py btc_1d.csv
```

Not modelled: the perpetual's margin in the bot's margin model, funding, and a rally window with the bot's real book.

**Follow-ups:**
- The late-join stop (#1041) is in `internal/strategy/CLAUDE.md`, under "Late join".
- The per-coin rule sets (#1040) and the four studies (ATR sizing, a 200-day filter, an ATR stop, a weekly-structure filter) are in `breakout-hedge-rulesets.md`. ETH runs option A, BTC still flips.
