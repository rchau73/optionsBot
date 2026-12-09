# Study: the 2× stop on far calls in a volatility spike (#1000)

**Question.** On 2026-12-04 at about 23:20 UTC both stable bots' 2× stop bought back a 29JAN27 call about 50 % out of the money (BTC 67000-C, ETH 2100-C) while price was falling away from the strike.
Both legs had |Δ| 0.22–0.24; implied volatility had roughly doubled (DVOL 64 → 142 on BTC, 64 → 110 on ETH).
Would a stop that tells a move towards the strike from a jump in implied volatility have done better, and what would it risk?

**The rule is unchanged.** This is a study.
A change to the exits is a core policy and the product owner's call.
Every new `cmd/stress` option defaults to today's behaviour.

## Variants

| Rule | What it does |
|---|---|
| `today` | the bot: a leg whose loss reaches `stop_loss_multiplier` (2×) its premium is bought back at market (after the spread guard) |
| `deltagate:M` | (a) of the issue: no premium stop while the leg has a live mark and \|Δ\| < its slot's entry delta + M; the delta exit at 0.30 still acts; a stale mark stops as today |
| `fallcall:K` | (b) of the issue: a **call**'s stop is at K× while spot is below the spot it was sold at; puts, and calls once spot is back above, stop at 2× |

At the entry delta 0.16: `deltagate:0.05` gates up to |Δ| 0.21 (it would still have stopped both 12-04 calls), `deltagate:0.10` up to 0.26 (it would have held them), `deltagate:0.14` up to 0.30 (only the delta exit is left).
The rule is the pure `replay.StopMultiple`; the replay passes its multiple to the bot's own `strategy.EvaluateLeg`, so the order of the exit rules is unchanged.

## Method

Two tools, labelled in every table:
- **Replayed** — `cmd/stress -replay` runs the bot's pure rules on stable's recorded **mainnet** books (`internal/replay`).
  `-stopvariants all` replays the same books once per rule (`replay/stopvariant.go`).
- **Modelled** — `cmd/stress`'s scripted shocks on the book captured in `data/stress/<coin>/` with `-stopvariant <rule>`, one run per rule.
  `-shock crashrally` (new) is a three-day crash of about −25 % with DVOL near doubling, then a rally that takes most of it back: the issue's "rally after a crash".

```bash
go run ./cmd/stress -currency BTC -replay data/btc/data/market -from 2026-10-12 -dir data/stress/btc -equity 1 -stopvariants all
go run ./cmd/stress -currency BTC -replay data/btc/data/market -from 2026-10-12 -dir data/stress/btc -equity 1 -gex none -stopvariants all
go run ./cmd/stress -currency ETH -replay data/eth/data/market -from 2026-10-12 -dir data/stress/eth -config config_eth.yaml -equity 500 -stopvariants all
go run ./cmd/stress -currency ETH -replay data/eth/data/market -from 2026-10-12 -dir data/stress/eth -config config_eth.yaml -equity 500 -gex none -stopvariants all
go run ./cmd/stress -currency ETH -replay data/eth/data/market -from 2026-12-03 -dir data/stress/eth -config config_eth.yaml -journal data/eth/orders.log -start journal -limits journal -gex none -stopvariants all
go run ./cmd/stress -dir data/stress/btc -shock crashrally -stopvariant deltagate:0.1 -quiet
go run ./cmd/stress -dir data/stress/eth -currency ETH -volscale 1.4 -slots 30,50 -shock crashrally -stopvariant fallcall:3 -quiet
```

The columns:
- **Net, worst week, max drawdown, peak IM, max MM:** % of the starting margin balance (worst week = the worst 7 consecutive replayed days).
- **Stop P&L:** what the stops realised, net of fees, as % of the premium their legs received.
- **Paid over the mid a day later:** Σ (stop price − the option's recorded mid 24 h later) × size, as % of those legs' premium, for stops under the delta exit (the ones the variants could hold).
- **Stops held:** legs whose 2× stop the rule held at least once (the leg may still be stopped or exited later).

## What the bots did: every stop in the journals

The issue's metric, over all recorded history (stable and mvp, BTC and ETH journals, every `closed` line with `close_reason` `stop_loss`), against stable's recorded mainnet book a day later.

| Env | Coin | When (UTC) | Leg | \|Δ\| | DVOL | Spread at the stop (%) | Stop P&L (% of premium) | Paid over the mid a day later (% of premium) |
|---|---|---|---|---|---|---|---|---|
| stable | BTC | 2026-12-04 23:17 | 29JAN27-67000-C | 0.24 | 142 | 5.4 | −228 | +266 |
| stable | ETH | 2026-12-04 23:22 | 29JAN27-2100-C | 0.22 | 110 | 12.4 | −250 | +254 |
| mvp | ETH | 2026-12-04 23:22 | 29JAN27-2000-C | 0.25 | 110 | 12.0 | −231 | +230 |

How it was computed (by hand, no tool):
- the legs, fills, |Δ|, DVOL and spread are the `stop_loss` `closed` lines of `data/{btc,eth}/orders.log` in each environment and their market snapshot; the premium is the price of the leg's entry `filled` line;
- "a day later" is the option's mid (bid + ask) ÷ 2 in stable's first hourly mainnet book at least 24 h after the stop: `data/<coin>/data/market/2026-12-06.csv.gz`, 00:00 UTC (BTC 67000-C 0.0085 / 0.0095, ETH 2100-C 0.0125 / 0.0135, ETH 2000-C 0.0155 / 0.017);
- Stop P&L = (premium − stop price) ÷ premium; paid over the mid a day later = (stop price − that mid) ÷ the premium per option (sizes cancel).
  The replay's own column uses the same formula (`replay.StopsDayLater`).

- **All the stops the bots ever made are these three, on one night**, all under the delta exit, all calls, all in a fall.
- Each paid about 2.3–2.7× the leg's premium more than the option's mid a day later: the spike reverted within hours.
- The stops filled on **testnet**, whose book showed a normal spread (5–12 %), so the spread guard (20 %) did not wait.
  Stable's mainnet recording shows the BTC call at 0.0105 / 0.0695 (Δ 0.247) in the next hourly book (00:00 UTC), and at 0.0085 / 0.0105 three hours later.
- The ETH figures are for the size the journal booked; #999 says part of the position was not booked.

## Results — replayed

All replayed tables were re-run on 2026-12-07 after review round 1 fixed the replay's `fallcall`: a sale's spot is now the replay's spot, as in the bot's book, not the sold expiry's future (in contango a small rally had counted as a fall).
Which stops each rule holds did not change; the figures moved only because the recording now reaches 2026-12-07 03:00, which shifts every row of a table alike.

### The 12-04 episode, from the journal's book (2026-12-03 → 12-07 03:00, hourly)

The recorded books for 2026-12-04 are available and were used; the replay starts from each bot's journal book and its own IM limits.

| Coin | Rule | Net | Worst week | Max drawdown | Peak IM | Max MM | Stops | Stop P&L | Stops held | Paid over the mid a day later |
|---|---|---|---|---|---|---|---|---|---|---|
| ETH | today | −0.08 | −0.08 | 3.09 | 4.3 | 3.4 | 1 | −252 | 0 | +259 (1 of 1) |
| ETH | deltagate:0.05 | −0.08 | −0.08 | 3.09 | 4.3 | 3.4 | 1 | −252 | 0 | +259 (1 of 1) |
| ETH | deltagate:0.10 | +0.30 | +0.30 | 2.92 | 4.3 | 3.4 | 0 | — | 1 | — |
| ETH | deltagate:0.14 | +0.30 | +0.30 | 2.92 | 4.3 | 3.4 | 0 | — | 1 | — |
| ETH | fallcall:3 | +0.30 | +0.30 | 2.92 | 4.3 | 3.4 | 0 | — | 1 | — |
| ETH | fallcall:4 | +0.30 | +0.30 | 2.92 | 4.3 | 3.4 | 0 | — | 1 | — |

- **ETH reproduces the stop**: the 2100-C at the 00:00 UTC book (mid 0.0505, 2.7× the premium), −252 % of premium, +259 % over the mid a day later.
  `deltagate:0.10` and up and both `fallcall` rules hold it, +0.38 pt of the balance and a smaller drawdown; `deltagate:0.05` does not (|Δ| 0.24 ≥ 0.21).
  This leg comes from the journal's book, whose sale spot was always the snapshot's spot, so the review fix cannot change this table.
- **BTC does not reproduce it.** At the recorded hourly mid the 67000-C peaked at 1.76× its premium (mid 0.04 at 00:00 UTC, the ask 0.0695): under the stop.
  Testnet marked it 0.0462 (2.19×) at 23:17; an hourly mainnet book cannot show that minute. Every BTC rule gives the same result.
  The BTC journal book at 12-03 also holds 27NOV legs the journal never closed at expiry; they settle at the first step, so the BTC net (−27 %) is that artefact and the same in every row.

### All recorded history (flat book from 2026-10-12 to 12-07 03:00, about 8 weeks)

| Coin, decisions | Rule | Net | Worst week | Max drawdown | Peak IM | Max MM | Stops | Stop P&L | Stops held | Paid over the mid a day later | Delta exits | Delta exit P&L |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| ETH, hourly | today | −0.00 | −5.31 | 9.52 | 19.5 | 15.6 | 1 | −227 | 0 | +234 (1 of 1) | 3 | −180 |
| ETH, hourly | deltagate:0.05 | −0.00 | −5.31 | 9.52 | 19.5 | 15.6 | 1 | −227 | 1 | +234 (1 of 1) | 3 | −180 |
| ETH, hourly | deltagate:0.10 | −0.00 | −5.31 | 9.52 | 19.5 | 15.6 | 1 | −227 | 1 | +234 (1 of 1) | 3 | −180 |
| ETH, hourly | deltagate:0.14 | +0.43 | −5.31 | 9.52 | 19.5 | 15.6 | 0 | — | 2 | — | 3 | −180 |
| ETH, hourly | fallcall:3 | +0.43 | −5.31 | 9.52 | 19.5 | 15.6 | 0 | — | 1 | — | 3 | −180 |
| ETH, hourly | fallcall:4 | +0.43 | −5.31 | 9.52 | 19.5 | 15.6 | 0 | — | 1 | — | 3 | −180 |
| ETH, minute | today | −12.21 | −16.80 | 19.72 | 23.6 | 18.9 | 2 | −608 | 0 | +601 (2 of 2) | 3 | −178 |
| ETH, minute | deltagate:0.05 | −0.01 | −5.30 | 9.50 | 23.6 | 18.9 | 1 | −227 | 1 | +232 (1 of 1) | 3 | −180 |
| ETH, minute | deltagate:0.10 | −0.01 | −5.30 | 9.50 | 23.6 | 18.9 | 1 | −227 | 1 | +232 (1 of 1) | 3 | −180 |
| ETH, minute | deltagate:0.14 | +0.42 | −5.30 | 9.50 | 23.6 | 18.9 | 0 | — | 2 | — | 3 | −180 |
| ETH, minute | fallcall:3 | −11.77 | −16.80 | 19.72 | 23.6 | 18.9 | 1 | −707 | 1 | +697 (1 of 1) | 3 | −178 |
| ETH, minute | fallcall:4 | −11.77 | −16.80 | 19.72 | 23.6 | 18.9 | 1 | −707 | 1 | +697 (1 of 1) | 3 | −178 |
| BTC, hourly | every rule | +3.56 | −1.35 | 5.14 | 38.8 | 31.0 | 0 | — | 0 | — | 3 | −139 |
| BTC, minute | every rule | +4.21 | −1.35 | 5.14 | 40.4 | 32.3 | 0 | — | 0 | — | 2 | −143 |

- The replay sells its own strikes and times, so its legs are not the bots' (on 12-05 00:00 ETH's replay held a 29JAN27 2000-C at |Δ| 0.27, the same night's spike).
- **ETH hourly:** the one stop (that 2000-C) is held by `deltagate:0.14` and both `fallcall` rules (ETH fell from about 1,580 at the sale, so it is a real fall), +0.43 pt; worst week, drawdown, peak IM and max MM are unchanged.
  `deltagate:0.05`/`0.10` "held" a 2800-C on 2026-11-03 08:00 that today's spread guard also let go (the book was empty and had recovered an hour later), so their rows equal today's.
- **ETH minute:** today's −12 % is the stale-book stop of `docs/studies/delta-exit.md` (11-03 08:00, a 25DEC 2800-C on an empty book: the 5-minute guard runs out on the same hourly book).
  The live bot sees a fresh book within the 5 minutes; read the hourly rows.
- **BTC:** no stop in 8 weeks at the recorded mids; the variants change nothing.

## Results — modelled (scripted shocks, the book of `data/stress/<coin>/`)

Every rule gave the **same** result on every shock, for both coins (no stop held anywhere), so one row per shock:

| Coin | Shock | Net (% of balance) | Stops | Delta exits | Worst equity (% vs start) | Max MM (%) |
|---|---|---|---|---|---|---|
| BTC | crash | +0.49 | 0 | 3 | −4.09 | 29.6 |
| BTC | crash40 | +4.99 | 0 | 3 | −8.09 | 26.1 |
| BTC | crashrally | −3.34 | 0 | 5 | −12.44 | 30.8 |
| BTC | flash | +9.25 | 1 | 0 | −8.65 | 16.2 |
| BTC | rally | +1.18 | 0 | 4 | −2.37 | 17.7 |
| BTC | chop | +6.53 | 0 | 0 | −0.39 | 33.9 |
| ETH | crash | +20.63 | 0 | 0 | −0.53 | 25.7 |
| ETH | crash40 | −10.48 | 0 | 2 | −22.95 | 33.5 |
| ETH | crashrally | −8.29 | 0 | 2 | −22.90 | 33.5 |
| ETH | rally | +6.00 | 0 | 4 | −0.53 | 25.7 |
| ETH | chop | +14.64 | 0 | 0 | −0.53 | 25.7 |

(ETH `flash`, the 80 % wick, liquidates the book under every rule, as before this study.)

- **The model cannot make the 12-04 case.** Its option prices are Black–Scholes on DVOL with a fixed skew, so a far leg's price and delta move together: a 16-delta leg reaches |Δ| 0.30 (the delta exit) before a 2× loss, and no rule is ever asked to hold a stop.
  The flash wick's one BTC stop is a put in a fall with |Δ| past every gate.
- So the modelled runs show the variants do not change the shocks the stop was tuned on, but they **cannot measure the tail the issue names**: a far call held through a volatility jump that is followed by a real rally.
  The next section adds that shock (#1024).

## Results — modelled with an implied-volatility jump (#1024)

**Modelled, not replayed.** Added 2026-12-09 for #1024; every figure below comes from a scripted path, not from a recording.

The shock (`replay.IVJump`, `cmd/stress -shock ivjump | ivjumprally`):
- days 1–2: spot falls slowly (−0.5 %, −1 %), so it is below every leg's sale and `fallcall` applies;
- day 2 at 20:00 UTC (the decision nearest 21:00 at 6 decisions a day): **every option's price ×3.5 at the same delta for 4 hours** (`-ivjump 3.5 -ivjumphours 4`, the defaults), then back to the model.
  3.5× is what the 12-04 stops paid (3.3–3.5× the premium); at 3× the calls had decayed just enough to stay under today's 2× loss, and no rule was asked to hold them;
- then `ivjump`: two quiet weeks, the spike **reverts**; `ivjumprally`: a rally of about +46 % (BTC; +69 % ETH with `-volscale 1.4`) with DVOL up a third, **through the captured call's strike** (the `IVJUMP` line says `through`).
- The paths' DVOL is a % of the captured DVOL, so the book is not repriced by a DVOL the market never had; the spike is in the prices only.
- The book is mvp's capture of 2026-12-06 (`data/stress/<coin>/` in the mvp clone): one short 29JAN27 call at |Δ| 0.18 (BTC 63000-C) and 0.16 (ETH 2000-C).
  Stable's capture is flat (no positions), so **no stable table**.
  The model prices the captured call above 3× its premium at the start, so it is stopped on day 0 under every rule (the "day 0 jump" of the README's limits); the legs the spike tests are the ones the bot opens on days 0–1, at |Δ| 0.14–0.16 when the spike comes.

```bash
go run ./cmd/stress -dir <mvp>/data/stress/btc -shock ivjump -stopvariant today
go run ./cmd/stress -dir <mvp>/data/stress/btc -shock ivjumprally -stopvariant fallcall:3
go run ./cmd/stress -dir <mvp>/data/stress/eth -currency ETH -volscale 1.4 -slots 30,50 -shock ivjump -stopvariant fallcall:3
```

| Coin | Shock | Rule | Net (% of balance) | vs today (pt) | Worst equity (% vs start) | Max MM (%) | Stops | Stops held | MM cuts | Delta exits |
|---|---|---|---|---|---|---|---|---|---|---|
| BTC | ivjump (reverts) | today | −37.81 | | −45.18 | 28.8 | 5 | 0 | 0 | 0 |
| BTC | ivjump (reverts) | fallcall:3 | −38.22 | −0.41 | −44.62 | 28.8 | 3 | 2 | 2 | 0 |
| BTC | ivjumprally | today | −43.63 | | −48.19 | 31.2 | 5 | 0 | 0 | 2 |
| BTC | ivjumprally | fallcall:3 | −43.49 | +0.14 | −46.53 | 28.8 | 3 | 2 | 2 | 2 |
| ETH | ivjump (reverts) | today | −47.38 | | −58.49 | 30.4 | 5 | 0 | 0 | 0 |
| ETH | ivjump (reverts) | fallcall:3 | −50.59 | −3.21 | −57.83 | 34.6 | 3 | 2 | 2 | 0 |
| ETH | ivjumprally | today | −55.68 | | −58.59 | 34.8 | 5 | 0 | 0 | 2 |
| ETH | ivjumprally | fallcall:3 | −55.42 | +0.26 | −57.83 | 34.6 | 3 | 2 | 2 | 2 |

Stops include the captured call's day-0 stop; MM cuts are counted from the day-by-day table (the run without `-quiet`).
Max MM is read after each decision's actions, so the spike's own MM, cut at once, does not show in it.

- **The shock now changes the outcome** in both cases (the issue's metric, shocks where a stop rule changes the outcome: 0 → 2, on both coins): today stops both short calls at the spike (2.2–2.6× loss), `fallcall:3` holds them.
- **But the held calls do not survive the spike.** The model raises IM with the prices (×3.5), MM passes its limit, and the MM cut buys back 75–80 % of each held call at the spike's price, at market.
  So the looser stop mostly changes *which rule* pays the spike, not whether it is paid.
- **Reverts:** the looser stop did worse, by −0.41 pt (BTC) and −3.21 pt (ETH).
  Today's book was empty after its stops and re-entered during the spike at the inflated prices, then took profit as they fell back; `fallcall:3` kept a cut-down book and sold nothing new.
- **Rally:** the looser stop's extra loss is **none here**: +0.14 pt (BTC) and +0.26 pt (ETH), with a smaller worst equity.
  The 20–25 % of each call the MM cut left was closed by the delta exit at |Δ| 0.30 early in the rally; today's re-entered calls met the same delta exit.
- **Every row loses 38–56 %**, mostly the puts: the jump lifts every option ×3.5, and puts have no looser rule, so they are stopped at 3.5× under both rules.
  This is harsher than 12-04, where only the far calls were stopped; read the "vs today" column, not the levels.

What this cannot say:
- **One scripted path per case, one book, modelled prices, margin and fills.** The spike's size and length are chosen, the 12-04 night is one sample.
- The MM cut decides most of the result. How far IM really rises in such a spike (Deribit's portfolio margin, not the model's ×3.5 scan) decides whether a held call survives; the model cannot tell.
- A spike in the calls alone (a skew move) would leave the puts and much of the IM alone; that was not modelled.

## What the numbers say

- **Every stop in the bots' history was this case.** Three stops, one night, far calls in a fall at |Δ| 0.22–0.25, each paying about 2.5× its premium above the price a day later.
- **Where the replay reproduces it (ETH), holding it was better**: +0.38 to +0.43 pt of the balance, with the same or a smaller worst week, drawdown, peak IM and max MM.
  `deltagate:0.05` is too tight to hold the 12-04 legs; `deltagate:0.10` holds the journal's leg but not the replay's own (|Δ| 0.27); `deltagate:0.14` and `fallcall:3`/`4` hold both.
- **BTC shows nothing either way**: no stop in 8 weeks of replay, and its 12-04 spike falls between hourly books.
- **The sample is one episode.** Two to three stops in all, one reverting spike; the variants never met a reversal in the recording, and the model cannot make one.

**Indicative:** about 8 weeks of recording with one gap day for ETH (2026-11-20), hourly prices (a spike shorter than an hour is seen only if a book lands in it), the replay's own margin scan rather than Deribit's simulator, fills at the recorded ask.
The 12-04 fills were on testnet, the day-later prices are mainnet's.

## Recommendation (for the product owner)

- **No change from this study alone**, as the ticket asked: the variants won in the one episode the data holds, but nothing here tests their risk.
- If the product owner wants to go further, the evidence favours `fallcall:3` over a delta gate:
  - it held every 12-04-type stop in the replay (re-checked after the round-1 fix: the fall is measured from the spot at the sale);
  - it keeps a stop on every leg (3× instead of 2× on a call only while spot is below its sale, 2× again once spot is back above it);
  - the delta exit at 0.30 is unchanged.
  `deltagate:0.14` removes the premium stop below the delta exit for every leg, puts included, and leaves only the delta exit; that is a larger change for the same result here.
- Before any change, measure the tail the model misses: add a scripted implied-volatility jump to `cmd/stress` (prices up 3× at constant delta for a few hours, then either back or a real rally through the strike), and re-run on a longer recording.
  Done for the jump (#1024, "Results — modelled with an implied-volatility jump"): in the model `fallcall:3` neither saved nor cost much in the rally (+0.1 to +0.3 pt), cost −0.4 to −3.2 pt when the spike reverted, and its held calls were mostly bought back by the MM cut at the spike's price.
  It adds no case for `fallcall:3`; the longer recording is still to come.
- A narrower, separate question: the mainnet book's spread (0.0105 / 0.0695) would have made the spread guard wait, but the testnet book the stop traded on looked normal; see Follow-ups in the PR.
