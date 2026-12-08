# Study: how far an empty slot may reach for a free expiry (#1003)

**Question.** On 2026-12-03 stable BTC bought its 25DEC call back close-only at 22 DTE.
The 25-DTE slot then skipped `no_free_expiry` for days: its own expiry was held (closed under the close-only floor), and the next listed one, 29JAN (54 DTE on 12-05), was past its reach of 25 × `expiry_stretch` (1.5) = 37 DTE until about 12-22.
Would a longer reach (2.2: 25 → 55 DTE) earn more than waiting, and at what cost in drawdown and margin?

**The rule is unchanged.** This is a study.
`expiry_stretch` stays at its fixed 1.5 (`internal/config/fixed.go`); a change is the product owner's call.
The close-only protection holds under every stretch: an expiry closed under the floor stays held for its slot (`strategy.ClosedExpiries`), so no stretch re-sells it from that slot (`TestReplay_StretchKeepsTheCloseOnlyExpiry`).

## Method

**Replayed** — `cmd/stress -replay` runs the bot's pure rules on stable's recorded **mainnet** books (`internal/replay`); `-stretches` replays the same books once per value (`replay/stretch.go`).
Flat book on 2026-10-12, 1 BTC or 500 ETH, the bot's IM limits rebuilt from the recorded DVOL, minute GEX records where recorded.

```bash
go run ./cmd/stress -currency BTC -replay data/btc/data/market -from 2026-10-12 -to 2026-12-07 -dir data/stress/btc -equity 1 -stretches 1.5,1.8,2.2
go run ./cmd/stress -currency BTC -replay data/btc/data/market -from 2026-10-12 -to 2026-12-07 -dir data/stress/btc -equity 1 -gex none -stretches 1.5,1.8,2.2
go run ./cmd/stress -currency ETH -replay data/eth/data/market -from 2026-10-12 -to 2026-12-07 -dir data/stress/eth -config config_eth.yaml -equity 500 -stretches 1.5,1.8,2.2
```

The columns:
- **Reach:** the farthest DTE each slot may take when its own expiry is held (`marketdata.StretchHi`).
- **Net, worst week:** % of the starting balance (worst week = the worst 7 consecutive replayed days); **max drawdown** in the coin, from the peak.
- **IM avg / max:** initial margin as % of the margin balance (the replay's margin scan, not Deribit's simulator).
- **Slot-hours waiting:** slots × hours the bot would journal `no_free_expiry`, counted on the decisions where entries run (not while frozen, without fresh GEX, …) and IM is under its limit (at or over it the bot journals `margin_limit` first); **days with a wait:** UTC days with at least one.
- **Empty slot-hours:** slots × hours without a strangle, for any reason.

**Modelled** paths (`-stretch` on `cmd/stress`'s scripted shocks) were not run: on 2026-12-07 stable's captured book (`data/stress/<coin>/`) is flat with initial margin 0, so the model's margin scale is undefined (max IM NaN) and no trade is made.
Run `go run ./cmd/stress -dir data/stress/btc -shock crash -stretch 2.2 -quiet` against 1.5 once a capture has a book.

## Results (REPLAYED, 2026-10-12 → 2026-12-07 23:59 UTC, 57 days)

### BTC (minute GEX)

| Stretch | Reach (DTE) | Net (% of balance) | Worst week (%) | Max drawdown BTC | IM avg / max (%) | Return on margin (% of avg IM) | Slot-hours waiting | Days with a wait | Empty slot-hours | Entries |
|---|---|---|---|---|---|---|---|---|---|---|
| **1.5 (the bot)** | 25→37, 50→75 | +4.89 | −1.35 | 0.0514 | 14.9 / 40.4 | +32.17 | 329 | 20 | 754 | 23 |
| 1.8 | 25→45, 50→90 | +7.25 | −1.30 | 0.0514 | 16.2 / 40.4 | +43.60 | 208 | 14 | 595 | 25 |
| 2.2 | 25→55, 50→110 | +7.69 | −1.30 | 0.1167 | 17.0 / 40.4 | +44.00 | 122 | 11 | 510 | 26 |

Hourly GEX (`-gex none`) agrees: net +4.24 / +6.64 / +7.12 %, drawdown 0.0514 / 0.0514 / 0.1167 BTC, waiting 322 / 201 / 116 slot-hours.
Counted as before the review of #1022 (a wait also while IM was at or over the limit), BTC's waiting was 367 / 245 / 159 slot-hours on 21 / 15 / 12 days: 37–38 slot-hours of each were margin-bound (`margin_limit`), not `no_free_expiry`.

### ETH (minute GEX; no recording on 2026-11-20)

| Stretch | Reach (DTE) | Net (% of balance) | Worst week (%) | Max drawdown ETH | IM avg / max (%) | Return on margin (% of avg IM) | Slot-hours waiting | Days with a wait | Empty slot-hours | Entries |
|---|---|---|---|---|---|---|---|---|---|---|
| **1.5 (the bot)** | 30→45, 50→75 | −11.91 | −16.80 | 98.60 | 9.9 / 23.6 | −132.29 | 213 | 13 | 692 | 24 |
| 1.8 | 30→54, 50→90 | −12.31 | −16.94 | 98.60 | 10.0 / 24.3 | −135.76 | 84 | 8 | 504 | 24 |
| 2.2 | 30→66, 50→110 | −22.34 | −23.59 | 132.19 | 12.7 / 31.3 | −202.37 | 110 | 8 | 462 | 22 |

## Reading

- **The idle time is real.** At 1.5 a slot waited for a free expiry on 20 of 57 days on BTC (329 slot-hours) and 13 on ETH (213): the issue's "about 19 days expected" is of that order.
- **2.2 fills the slots but doubles the drawdown.** BTC earns more (+7.7 % against +4.9 %) but its worst drawdown goes from 5.1 % to 11.7 % of the balance; on ETH it loses more (−22.3 % against −11.9 %) with a worse week (−23.6 % against −16.8 %) and drawdown (132 against 99 ETH).
  The longer expiries carry more vega and more premium at risk per slot, as the issue expected.
- **1.8 is the middle ground in this window.** It cuts the waiting by about a third (BTC) to three fifths (ETH) with the same drawdown as 1.5 on both coins; BTC's net rises (+7.3 %), ETH's is level (−12.3 % against −11.9 %).

## Recommendation for the product owner

- **Keep 1.5; do not move to 2.2.** On both coins 2.2 raised the drawdown, and on ETH it lost about twice as much.
- **1.8 is worth a second look, not a change yet.** It was better or level with no larger drawdown here, but this is one 8-week window, a flat start, one gap day on ETH, hourly prices and the replay's own margin scan.
  A follow-up with the modelled shocks (once a capture has a book) and a longer recording would show whether the extra 50-DTE-slot reach (75 → 90 DTE) adds risk in a crash.

**Indicative:** about 8 weeks of recording, hourly prices, fills at the recorded ask and the floor, margin from the replay's scan; the replay has no rebalance top-ups unless `-rebalance prorata` is set.
