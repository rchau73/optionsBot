# The strategy, explained

How this bot makes (and loses) money, in plain language.
No code knowledge needed.
For the technical side, see the [README](README.md).

---

> ## ⚠️ Disclaimer
>
> **This is a study project, not investment advice and not a professional trading tool.**
>
> optionsBot is a personal exercise in Go concurrency and software design that happens to run against a real crypto-derivatives exchange (Deribit).
> Every number in this document is **illustrative**: rounded, simplified and not a forecast.
>
> - **Selling options can lose many times the premium collected.** A single violent move can erase months of small gains.
> - **Crypto markets are extremely volatile**, trade 24/7 and can gap through any stop-loss.
> - **Past or backtested results do not predict future results.** The backtests in this repository run on synthetic data.
> - The bot runs on **Deribit testnet (play money) by default**.
>   Running it with real money is entirely your own decision and risk.
>
> Nothing here is a recommendation to buy or sell anything.

---

## Contents
1. [The idea in one paragraph](#1-the-idea-in-one-paragraph)
2. [Options in five minutes](#2-options-in-five-minutes)
3. [What the bot does, step by step](#3-what-the-bot-does-step-by-step)
4. [How a trade can end](#4-how-a-trade-can-end)
5. [Worked examples: wins](#5-worked-examples-wins)
6. [Worked examples: losses](#6-worked-examples-losses)
7. [Edge cases the bot handles](#7-edge-cases-the-bot-handles)
8. [Risk controls](#8-risk-controls)
9. [Market regimes and what the bot does](#9-market-regimes-and-what-the-bot-does)
10. [The parameters, in plain words](#10-the-parameters-in-plain-words)
11. [Lessons and recommendations from this study](#11-lessons-and-recommendations-from-this-study)
12. [Glossary](#12-glossary)

---

## 1. The idea in one paragraph

The bot acts like an **insurance seller**.
It sells options that pay off only if Bitcoin (or Ether) makes a big move up *or* down within the next few weeks.
Buyers pay a fee (the **premium**) up front.
Most of the time the big move doesn't come, the options expire worthless or are bought back cheaply, and the bot keeps most of the premium.
Sometimes the big move does come, and then the bot must pay out, often much more than it collected.
The whole craft is in choosing *how far away* to sell, *when to take profits*, *when to cut losses* and *when to stand aside*.

## 2. Options in five minutes

| Term | Plain meaning |
|---|---|
| **Call option** | the right to *buy* BTC at a fixed price (the **strike**) on a date. It gains value when BTC rises above the strike. |
| **Put option** | the right to *sell* BTC at the strike. It gains value when BTC falls below the strike. |
| **Premium** | the price of the option. The **seller** receives it and takes on the obligation. |
| **Expiry / DTE** | the date the option ends; *DTE* = days to expiry. |
| **Strangle** | selling one call *above* today's price and one put *below* it, same expiry. The seller profits if BTC stays between the two strikes. |
| **Delta (Δ)** | roughly, the market's estimate of the chance the option ends up "in the money". A 0.16-delta option is ≈16 % likely to pay out, so ≈84 % likely to expire worthless. |
| **Theta (Θ)** | time decay: how much value the option loses per day. Sellers *earn* theta. It speeds up in the last weeks. |
| **Gamma (Γ)** | how fast delta changes when the price moves. Sellers are *short gamma*: losses accelerate in big moves, especially close to expiry. |
| **Implied volatility (IV)** | how big a move the market is pricing in. Higher IV means higher premiums, and usually more risk. |

**Why sell options at all?** Historically, the volatility priced into options has tended to be *higher* than the volatility that actually follows (the "volatility risk premium").
Option buyers overpay for protection on average, and a disciplined seller collects that difference.
"On average" hides the problem: the losing periods are rare but large.

### The payoff of a short strangle at expiry

![Short strangle payoff](docs/strangle_payoff.png)

*Illustrative: BTC at $100,000.
Sell 0.1 BTC of the 88k put and 0.1 BTC of the 115k call for a total of about $270.
Any expiry price between 88k and 115k keeps the full $270.
The break-evens are about $85,300 and $117,700.
Beyond them, the loss grows by $100 for every $1,000 BTC moves.
There is no cap.*

## 3. What the bot does, step by step

1. **Wakes up and checks the facts.** On every start it asks Deribit what positions actually exist and rebuilds its own records from that.
   The exchange is always the source of truth.
2. **Fills its "slots".** The configuration lists slots such as *"a strangle about 25 days out at 0.16 delta"* and *"one 50 days out at 0.16 delta"* (BTC: 25 and 50 days; ETH: 30 and 50 — two slots since 2026-10-11: in the stress test two slots beat three, mostly because the third, 60-day slot found no listed expiry in its window much of the time and held the least-earning margin).
   For each empty slot it:
   - picks the listed expiry closest to the target number of days (never one that is already due to be rolled);
   - picks the call and put strikes together: both near the target delta (e.g. ≈0.16 on each side, within 0.03), choosing the pair whose deltas cancel best, so the strangle starts as close to delta-neutral as the listed strikes allow;
     only strikes with a real market count: a bid and an ask, and an implied volatility within 1.5× of the at-the-money one (a strike with only a computed mark can show the right delta for the wrong reason: on 2026-10-30 a repair chased a strike 52 % above spot for 2 hours);
   - checks each option is worth at least the minimum premium, so it doesn't take tail risk for crumbs;
   - sizes the position so the account stays inside its margin limit, asking Deribit itself what the margin would be after the trade (section 8);
   - places **limit** sell orders and follows them until they fill.
     If the market moves away it re-prices a few times; if they still don't fill it cancels and tries again later.
3. **Watches every position, every cycle** (every ~40 seconds with the shipped config) and applies the exit rules in order of urgency (section 4).
4. **Reads market structure.** It estimates how option dealers are positioned (*gamma exposure*, GEX).
   When dealers are likely to *amplify* moves (negative gamma) and the trend is clearly down, it stops selling puts and closes existing ones, because that's the side under threat.
   Calls get the same treatment in a confirmed up-trend.
5. **Even legs.** A strangle is only roughly direction-neutral when both legs have the same size.
   If they don't — one leg filled only partly, or an order filled twice — the bot buys back the extra on the larger side right away (it reduces risk, so it does this even while new entries are frozen).
   A difference left by an exit that is filling in pieces is not an uneven strangle: the bot lets that exit finish first (up to 30 min after its last piece once the exit's rule stops firing).
6. **Repairs.** If a strangle has lost one leg (rolled, or only one leg filled), it re-sells the missing leg at the same expiry and size, unless the market regime says that side is dangerous.
   A leg lost to a **stop-loss** is different: the market just moved hard against it, and selling it again at once sells into the same move.
   It waits until the market is calm again — no regime change pending, dealers not amplifying moves, and at least 3 days since the stop.
   In a two-week stress simulation (BTC −25 % and +31 %) this kept about 0.05–0.07 BTC that the immediate re-sale lost.
7. **Keeps a decision diary.** Every order, fill, close and skipped opportunity is written down together with the market at that moment: BTC price, the volatility index (DVOL), whether the option was in or out of the money and by how much, how much open interest sat at that strike, and the dealer-positioning regime.
   Every minute it also writes the profit and loss of each slot, realised and open.
   This is what lets you judge, afterwards, which settings earn money and under which conditions.
8. **Reports, and hedges only in an experiment.** If the book's overall directional exposure (net delta) grows large, it writes a hedge suggestion file.
   A human decides whether to act on it.
   The one exception is the futures hedge experiment, off by default and on test money only: while an admin has it on, the bot trades the coin's perpetual future to hold the delta near zero (section 9).
   A SOL or XRP bot starts with it on: it holds its delta with the coin's USDC perpetual, in the coin.

**SOL and XRP bots (testnet, #837).**
Since 2026-11 the mvp environment also runs a SOL and an XRP bot, the product owner's decision on #117, to build a track record before anyone judges them.
- **USDC-settled options.** Deribit lists SOL and XRP options only as linear options settled in USDC (`SOL_USDC-25DEC26-80-C`, `XRP_USDC-25DEC26-2d2-P`, where "d" is the decimal point).
  Every price, premium, fee, margin figure and result of these bots is in USDC, not in the coin; the monitor labels them so.
  An order is whole contracts: 10 SOL or 1,000 XRP each.
- **Slots 30 and 50 days at 0.16 delta** (XRP). Beyond two weeks Deribit lists only month- and quarter-end expiries for these coins, so each slot's ±10-day window (20–40 and 40–60 days) always holds one.
  **SOL trials shorter slots since 2026-12-30: 15 and 30 days, rolled at 5 days** instead of 15, with XRP as the control.
  On the recorded SOL books (2026-10-29 → 12-30) it made +2.3 % against +0.35 % for 30/50; XRP's books favoured 30/50 (+3.1 % against +0.5 %), hence one coin first.
  Every other setting is BTC's; the premium floor is about 0.1 % of the price, as BTC's 0.001 BTC: 0.07 USDC per SOL, 0.001 USDC per XRP.
- **The coin's own implied volatility instead of DVOL**, and the lowest margin band until 90 days of it exist (section 9).
- **Dealer positioning from the coin's own USDC book**, with dollar gamma.
- **The futures hedge on** from the first start (above).
- **Its own account.** Each bot trades on its own Deribit testnet subaccount with 5,000 USDC, never the BTC/ETH one: two bots on one account would cancel each other's orders and share one margin, and the start-up check refuses it.
- **What the recorded books say** (replay of 2026-10-28 → 11-26 on mainnet's recorded books, 5,000 USDC each, hedge on): SOL −2,230 USDC (−44.6 %), worst week −40.5 %; XRP −271 USDC (−5.4 %), worst week −4.9 %.
  Almost all of SOL's loss is two stop-losses on 2026-10-30 that bought back on an empty book at a placeholder ask (16 and 12 USDC for legs whose mid was near 1.4).
  These books are thin: a stop that fires on an empty book pays whatever the one quote asks.
  Since 2026-12-30 a one-sided quote (no bid, or no ask) is read at Deribit's mark, not at half the lone price: those two stops fired only because half a 16 USDC ask looked like a 5× loss, and the same replay now ends +2.2 % with no stop.
  That is why these bots run on test money first.
  The product owner accepted this on testnet (2026-11-26) with today's stop guard (wait while the spread is wide or there is no bid, at most 5 minutes, then at market).
  A cap on what such a stop may pay is studied in #907, and decided there before any live SOL or XRP run.

## 4. How a trade can end

The rules are checked in this order.
The first one that applies wins.

| Priority | Rule | Trigger (shipped config) | What the bot does |
|---|---|---|---|
| 1 | **Stop-loss** | the leg's loss reaches **2× the premium** received for it | buys it back **at market**, immediately, ahead of all other traffic; if the book is empty (ask more than 20 % above mid) it waits up to 5 minutes for the spread, re-checking each cycle |
| 2 | **Time roll** | **15 days** or fewer left | buys the leg back; once both legs are gone the slot reopens further out |
| 3 | **Delta drift** | the leg's delta falls below **0.10** (far from the price, little premium left) | buys it back; from 25 days to expiry repair re-sells a fresh leg at the target delta, same expiry; under 25 days *close only* (below) |
| 4 | **Take-profit** | **50 %** of the leg's premium is captured | buys it back; from 25 days to expiry repair re-sells a fresh leg; under 25 days *close only* (below) |
| — | **Regime shed** | negative dealer gamma + confirmed trend, with spot more than about one and a half normal days' move (1.5σ) below the gamma flip, on two snapshots in a row | closes the threatened side at market; it is sold again only once the price is back above the flip it was shed at (plus 1.5σ), or dealer gamma has been non-negative for a day |
| — | **Kill switch** | operator signal | cancels everything, buys back everything at market, then stops trading |

**Close only under 25 days** (#753): between 25 days and the time roll, a leg that meets the drift or take-profit threshold is bought back the same way, journaled "close only: < 25 DTE", and not sold again on that expiry — a fresh leg there would be time-rolled within days, paying the spread twice.
The other leg of the strangle stays under its own rules.
Once the strangle has no leg left, the slot is empty and opens a new strangle through the normal entry rules, but never on the expiry it just closed: that expiry counts as taken for the slot until it expires, so the slot uses the next free expiry or waits (`no_free_expiry`).
The 25 is fixed in code; `cmd/stress -closeonly` varies it (0 = the rule before: nothing under 25 days).

How each exit buys back (#239):

| Exit | First | Then |
|---|---|---|
| Stop-loss, MM cut, kill switch | market | — |
| Delta exit, GEX shed, leg balancing, rebalance downsize | as today: delta exit and balancing an immediate-or-cancel limit at the ask, the others at market | retried next cycle |
| **Take-profit, delta drift, time roll** | a buy limit **resting at the mid** (rounded down a tick) for one fill window (90 s, the entries' window) | whatever is left: an immediate-or-cancel limit at the ask of that moment, retried next cycle |

The three non-urgent exits are not a race, so they first try to save about half the spread.
Without a two-sided quote (no bid) or with no tick of room under the ask, they cross at the ask at once.
While the order rests, the leg keeps every other exit: a stop-loss, a delta exit, the MM cut, a GEX shed, a manual close or the kill switch cancels the resting order, books what it filled, and runs at once on what is left.
If the rule no longer applies when the window ends (the price came back), nothing is bought at the ask.
The journal marks the close's `exit_step` (`mid` or `ask`) and its detail gives the price and the bid / mid / ask at the trigger.
Stop-losses do not wait for a good price.

## 5. Worked examples: wins

All examples: BTC starts at **$100,000**, size **0.1 BTC per leg**.
On Deribit, BTC options are priced in BTC; dollar figures use the BTC price at the time and are rounded.

### Win A: calm market, take-profit
- **Day 0:** sell the 45-day 115k call at 0.012 BTC and the 88k put at 0.015 BTC.
  Premium = (0.012 + 0.015) × 0.1 = **0.0027 BTC ≈ $270**.
- **Day 18:** BTC drifts to $102,000; time decay has done its work.
  Call worth 0.007 (42 % captured, not yet), put 0.007.
  The put has captured (0.015 − 0.007) / 0.015 = 53 % ≥ 50 %, so the **take-profit fires**.
  It's bought back for 0.0007 BTC and books **+0.0008 BTC ≈ +$82**.
- The bot then **re-sells a fresh put** at ≈0.16 delta on the same expiry, collecting new premium.
  The call keeps decaying until its own rule fires.

### Win B: time roll
- **Day 30** (15 days left): BTC at $97,000.
  Call 0.002, put 0.006.
  The **time roll** closes both legs, costing (0.002 + 0.006) × 0.1 = 0.0008 BTC.
  Net on the strangle: 0.0027 − 0.0008 = **+0.0019 BTC ≈ +$185**.
- The slot is free again, so a new 45-day strangle is opened at today's prices.
  The bot never holds into the final, most dangerous weeks.

### Win C: the far leg goes quiet
- BTC rallies to $108,000.
  The put drifts far out of the money; its delta falls to 0.07.
  **Delta drift** closes it for almost nothing and re-sells a new put at 0.16 delta, closer to today's price, collecting fresh premium.
  The book stays balanced instead of becoming a lone short call.

## 6. Worked examples: losses

### Loss A: sharp drop, stop-loss
- **Day 0:** same strangle (put 88k sold at 0.015 BTC).
- **Day 6:** BTC falls 18 % to $82,000 and IV jumps.
  The put is now worth 0.045 BTC: **3× what was received**, a loss of 2× the premium.
- **Stop-loss fires:** buy back 0.1 put at market ≈ 0.045 → loss on the put = (0.045 − 0.015) × 0.1 = **−0.0030 BTC ≈ −$246**.
  The call has collapsed to ~0.002 (83 % captured), so its take-profit closes it for **+0.0010 BTC**.
- **Net ≈ −0.0020 BTC ≈ −$164.** That one move erased the profit of about two calm cycles.
- *Crypto twist:* the account's collateral is BTC, so the 18 % drop *also* shrank the account's dollar value.
  A short put on an inverse (BTC-settled) option loses twice in a crash.

### Loss B: gap through the stop
- A weekend headline sends BTC from $95,000 to $78,000 in an hour.
  By the time the stop-loss order fills, the put is at 0.06 instead of 0.045.
- Loss on the put = (0.06 − 0.015) × 0.1 = **−0.0045 BTC**, which is 3× the premium, not 2×.
  **Stop-loss levels are triggers, not guaranteed prices.**

### Loss C: whipsaw
- In a choppy range BTC drops, the regime turns negative, and puts are closed at a loss.
  Then BTC rebounds, puts are re-sold lower, and BTC drops again.
- Each step is small, but together they bleed.
  This is why regime changes use a hysteresis band and require a *confirmed* trend before acting.

### Loss D: the slow grind
- BTC trends steadily up 30 % over two months.
  The call side keeps getting stopped or rolled at a loss, and re-sold closer to the price each time.
- No single loss is large, but the strategy has "sold the rally" again and again.
  Short strangles do best in ranges and worst in persistent trends.

## 7. Edge cases the bot handles

| Situation | What happens |
|---|---|
| **Only one leg fills** before the entry times out | the filled leg is kept and tracked (it is a real short on the exchange) and the other is cancelled; repair later sells the missing leg |
| **Partial fill** (e.g. 0.1 of 0.3 BTC) | the bot records exactly what filled, never the amount it asked for |
| **A close only partly fills** (thin market) | the remainder stays tracked, with its stop-loss, and the rule fires again next cycle |
| **A roll's price-capped buy doesn't fill** | nothing is reopened; the position stays protected and it retries |
| **Internet / exchange drops** | in-flight requests fail fast; the bot reconnects and re-subscribes; if it cannot, it shuts down so the supervisor restarts it, and on start it rebuilds positions from the exchange |
| **Restart with orders resting** | it cancels this currency's stale orders and reloads the positions |
| **Exchange overloaded** | non-urgent traffic pauses (circuit breaker); stop-losses and the kill switch still go through |
| **Order rejected for a too-low price** | it retries once at the exchange's stated minimum |
| **No bid on testnet** | it prices from the ask / mark price instead of zero |
| **API key lacks permission** | trading pauses for a minute at a time instead of spamming errors |
| **Kill switch** | resting orders are cancelled first, every position is bought back at market (retrying partial fills), then the bot idles. It does not exit, because Docker would restart it straight back into trading |

## 8. Risk controls

- **Margin limit that follows the market:** the share of the account used as initial margin depends on volatility.
  When DVOL is high (rich premium, fear already priced in) up to 50 % is allowed; in the middle, 35 %; when it is low (cheap premium, often the calm before a big move), 20 %.
  When dealer positioning amplifies moves (negative gamma), 20 % applies whatever DVOL says.
  Every number is Deribit's own margin calculation, including a simulation of each new trade before it is placed.
- **A bad volatility reading is ignored:** a live DVOL reading more than 1.5× away (above or below) from the at-the-money option marks' implied volatility, or — with no marks to compare — one that jumps more than 25 % while the price moves less than 1 %, is not used.
  The last good value stays for the margin band, its daily closes and the GEX buffer (`dvol_rejected` in the journal, #796).
  On 2026-11-14/15 the testnet DVOL swung 40 ↔ 125 within minutes with spot flat and the marks near 40.
  Without marks, a new level is taken after 30 minutes.
  When DVOL stays off the marks for 2 hours, the feed itself is off, not one print: the marks' at-the-money IV is used instead until DVOL agrees with them again, journaled once (`dvol_rejected`, "replaces", #932).
  From 2026-11-26 the testnet BTC DVOL read 75–82 for days against marks near 50, and the bot kept a reading days old.
- **No knee-jerk reactions:** a change of volatility band or gamma regime must hold for two daily closes before the bot resizes anything.
  Until then it simply stops opening new positions; if the change reverts (a one-day spike), it carries on as before.
- **A day is Deribit's day:** from 08:00 UTC (05:00 BRT), when options expire and Deribit's daily candles open, to 08:00 UTC the next morning.
  Every daily close the bot reads — the trend, the futures hedge's breakouts, the volatility band and the gamma regime — is taken then, on a candle Deribit has closed.
  Until 2026-12-31 the closes were taken at 00:00 UTC on Deribit's candles 8 hours before they closed, and a breakout could be traded and undone the same night.
- **Distance to liquidation:** if maintenance margin reaches 35 % of the account's margin balance (Deribit liquidates at 100 %), positions are bought back at once, whatever else is going on.
- **Stop-loss on every leg:** 2× premium by default, executed at market with top priority; while the book is empty (ask more than 20 % above mid, a flash wick) it waits up to 5 minutes for the spread to normalise, re-checking each cycle.
- **Time exit:** nothing is held into the last ~15 days, when gamma risk is highest.
- **Regime filter:** sheds the threatened side when dealer positioning amplifies moves.
- **Premium floor:** refuses to sell options too cheap to justify their risk.
- **Validation:** nonsensical settings (deltas ≥ 0.5, slots inside the roll window, margin limits outside 0–100 %, no stop-loss) stop the bot at startup.
- **Testnet by default; live only on explicit opt-in.**
- **What is *not* covered:** the strangle has no long "wings", and outside the futures hedge experiment (section 9) the bot does not hedge automatically, so in a gap the loss is not capped.
  Even with that experiment on, a future removes direction only, so a gap still costs through gamma.
  Covered alternatives, such as iron condors, are the natural next research step.

## 9. Market regimes and what the bot does

Every rule that opens, closes or holds a position, by market state.
**This table is kept up to date with every rule change**; if the code and the table disagree, the code is wrong or the table is late, and either is a bug.

**The states** (more than one can apply at once; the strictest cell wins):

- **Normal:** the confirmed volatility band and gamma regime are unchanged, and the regime is not negative.
- **Change pending (freeze):** the DVOL band or the gamma regime changed but has not yet held for 2 daily closes (`iv_band_confirm_days`), **and confirming it would lower the margin limit**.
  New risk is frozen until it is confirmed, or until it reverts.
  A change that cannot lower the limit only shows as pending, because the current, stricter limit applies until it confirms: a DVOL band rise, a DVOL band change under a confirmed negative regime (the limit is pinned to the lowest band anyway), or the regime turning positive.
  The regime turning **negative** always freezes, even when the limit stays: it is a danger signal on its own (2026-10-15: ETH sat frozen for three days, flat, on a DVOL change that could not lift its pinned 20 % limit; 2026-10-16: ETH frozen about 8 h of 12 while the live regime flapped to positive, a change that could only lift it — #105).
- **Confirmed negative regime:** the gamma regime has been negative for 2 daily closes.
  The margin limit drops to the lowest band (20 %), and in a trend the side the price runs toward is not sold: no new puts in a down-trend, no new calls in an up-trend (dealers short gamma push the price further the way it is going).
  The side also stays unsold while the slower picture points that way, even when the trend reads neutral: no new puts while SMA9 is under SMA21 and the price is under SMA21, no new calls in the mirror case (#550).
  A bounce over SMA9 inside a falling market reads neutral for minutes; on 2026-10-28 ETH repaired a 558-lot put in such a 40-second neutral and lost 16 ETH on it.
  With no trend and no such picture both sides are sold.
  When the trend turns toward a side, every entry, repair or top-up still working on that side is cancelled at once (`regime_side`; what filled before the cancel is kept).
  The SMA trend reads the price against SMA9 with a band of 0.10 daily σ (DVOL ÷ √365, about 0.2–0.3 % of the price) around it: the price changes side of SMA9 only once it is past the band, so spot sitting on SMA9 no longer flips the trend every 40-second cycle (#243: on 2026-10-20 ETH logged 31 trend changes, and a put repair sent in a one-cycle blip filled 100 lots in a bear trend).
  Measured on a week of minute snapshots, the band cut the trend changes 83–92 % and still followed every lasting change within 8–12 minutes.
- **GEX shedding a side:** a live 60-second signal.
  The regime is negative, spot is more than 1 daily σ (DVOL ÷ √365) below the gamma flip, and there is a trend: puts are shed in a down-trend, calls in an up-trend.
  The close itself waits for the signal to hold on 2 snapshots in a row.
- **MM limit:** maintenance margin is at or above 35 % of the margin balance (`max_mm_pct`).
- **Direction (trend vs bias):** "the trend" above is the SMA trend of daily closes (`gex_direction: sma`, what every bot trades on; stable BTC trialled `bias` from 2026-10-12 to 2026-11-29 and the trial ended in favour of the SMA trend, #574).
  The bot also computes the GEX **bias** — spot more than 1.5σ above the flip in a negative regime is "bias up", more than 1.5σ below is "bias down", otherwise neutral — and records both, with what each would shed, so they can be compared on live data.
  With `gex_direction: bias` the bias replaces the trend in every rule of this table, a rally through the flip sheds calls, and a shed leg is re-sold 24 h after the shed once the bias has left its side.
  The bias counts only when it points the same way against the live flip and against the median flip of the last hour: in the hours before a daily expiry the flip can jump far from spot for a few minutes, and on 2026-10-12 and 10-14 such a jump read as a rally and shed every BTC call while the price stood still.
  That hour is kept in memory, so after a restart the bias sheds nothing until it has a full hour of flips behind it (journaled `bias_warmup`; new sales of the side it points to still wait): on 2026-10-14 a jump ten minutes after a restart filled the short window by itself and shed BTC's calls.
  A real move is shed up to an hour late; stop-losses and delta exits protect the legs meanwhile.
  Stress-tested on 2026-10-12 the bias shed 3–5× as often and returned 16–139 % less than the trend; BTC trades on it as a live trial since 2026-10-12, ETH stays on the trend as the control.
- **No fresh GEX data:** the first minute after a start (before the first GEX snapshot), or the last snapshot is more than 5 minutes old.
  The regime and trend are unknown, so the bot cannot tell which side is safe to sell.
- **A coin without DVOL (SOL, XRP):** Deribit publishes no volatility index for them, so wherever this document says DVOL these bots read the coin's own **30-day at-the-money implied volatility** ("chain ATM IV 30d", #834).
  It is the mean mark IV of the call and put at the strike nearest the price, taken on the two expiries either side of 30 days and blended to 30 days by variance (one expiry only: its own).
  The bot records one value a day; until **90 daily closes** exist it cannot rank today's value, so the margin limit stays at the lowest band (20 %) and every margin line says how far the history is ("chain ATM IV 30d: 10 of 90 days of history: lowest band").
  From the 90th day the bands apply exactly as for BTC and ETH.
  BTC and ETH keep DVOL.

| What the bot does | Normal | Change pending (freeze) | Confirmed negative regime | GEX shedding a side | MM limit |
|---|---|---|---|---|---|
| **New strangle in an empty slot** (entry) | ✅ sized to the DVOL band's IM limit | ⛔ and a working entry is cancelled | ✅ at the lowest IM limit (20 %); in a trend, or while SMA9 and the price are under SMA21 (puts; the mirror for calls, #550), the threatened side is not sold and the other leg opens alone (`regime_side`); a working entry of that side is cancelled | the shed side is not sold; the other leg opens alone | ⛔ and a working entry is cancelled |
| **Top-up toward the IM limit** (`rebalance_upsize`) | ✅ when the confirmed limit changes, at startup and on retry (15 min; from the 3rd rebalance pass in a row whose top-ups all timed out with nothing filled 30, then 60 min; top-ups the bot cancels itself don't count, a held top-up retries at 15 min) | ⛔ and a working top-up is cancelled | ✅ up to the lowest IM limit (20 %), both sides or none: in a trend it is held (`regime_side`) and retried every 15 min; a working top-up is cancelled when the trend turns | the shed side is not sold | ⛔ and a working top-up is cancelled |
| **Order size vs the market** (entries and top-ups) | each leg's order is at most 10 % of its strike's mainnet open interest, both legs at the smaller size (`liquidity_cap`, journaled with the open interest used for every capped order); a strike whose 10 % is under one lot gets no order and the slot stays empty or short. Repairs, exits, stops and the MM cut are not capped | same, when new risk may be sold | same | same | same |
| **Which strike is sold** (entries, top-ups and repairs) | the strike nearest the target delta among those with a bid and an ask, and whose implied volatility is within 1.5× (above or below) of the at-the-money option of the same expiry; when none passes, the slot or the missing leg waits (`no_strike`, journaled with the reason) and every try picks again from the current prices (#553) | same, when new risk may be sold | same | same | same |
| **Downsize to the IM limit** (`rebalance_downsize`) | ✅ when the confirmed limit falls below the IM in use. A pass with no limit change behind it (a top-up's retry, a restart, the Rebalance button) cuts only above the limit + 1.5 pp: a drift just over the limit is not bought back, and the pass's `rebalance` line says so (#555: stable BTC topped up to 20 %, then cut four legs at 20.4 % 15 min later) | ⛔ waits for confirmation | ✅ | ✅ | the MM cut acts instead |
| **First start of a brand-new bot** (no regime history) | ✅ the live gamma regime is taken as confirmed (`regime_seeded`): the bot trades at once under that market state's rules, instead of freezing for 2 daily closes. Restarts keep the confirmation | — | ✅ at once if the live regime is negative | same as Normal | same as Normal |
| **Slots rebuilt at a restart** | each strangle goes back to the slot the journal says opened it; without a record, never to a slot whose window it is beyond (DTE > target + 10) and never one expiry in two slots. A slot with no strangle of its own stays vacant (the `reconciled` lines say why) and enters only an expiry in its window, else waits (`no_expiry`) | same | same | same | same |
| **Rebalance right after a restart** | ⛔ while IM is within ±1.5 pp of the limit (`rebalance_in_band`: a deploy does not trade on market drift); outside it, top-up or downsize as above. A later confirmed limit change is met exactly | ⛔ waits for confirmation | same as Normal | same as Normal | the MM cut acts at once, band or not |
| **IM over the limit with no limit change** (a transfer out, a price move: IM > limit + 1.5 pp) | 🔔 alert only, no trade: journaled once `im_over_limit` (IM, limit, margin balance now and at the last rebalance) and shown in the monitor beside the Rebalance button until IM is back at or under the limit (`im_over_limit_cleared`). A person decides with the Rebalance dry run; entries and top-ups have no headroom meanwhile | same alert | same alert | same alert | same alert; the MM cut acts at once as always |
| **Approved margin unused** (entries allowed, IM under 60 % of the limit for 6 h with no data gap over 15 min) | 🔔 alert only, no trade: journaled once `im_under_use` (IM, limit, share of the limit used, minutes and the cause: the empty slot's last skip reason, or a top-up waiting, a slot sized down by the liquidity cap, every slot full) until IM is back at 60 % of the limit or more (`im_under_use_cleared`). The bot does not act on it: no rule is relaxed, nothing is sold | — (entries not allowed: no alert, an open one ends) | same alert | same alert | — |
| **A DVOL reading the market does not support** (more than 1.5× from the ATM option marks' IV, or without marks a jump over 25 % with spot moving under 1 %) | ⛔ not used: the last good value stays for the IV band, its daily closes and the GEX buffer; journaled once per episode `dvol_rejected` with both values, again every 30 min while it lasts; without marks a new level is taken after 30 min; off the marks for 2 h, the marks' ATM IV is used until DVOL agrees again (journaled once, #932) | same | same | same | same |
| **Stop-loss** (loss ≥ 2× premium, at market) | ✅ · waits while the book is empty (see below) | same | same | same | same |
| **Delta exit** (\|Δ\| ≥ 0.30) | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Rolls** (take-profit, delta drift, DTE) | ✅ · rest at the mid for 90 s, then the rest at the ask; any urgent exit cancels the resting order first | ✅ | ✅ | ✅ | ✅ |
| **GEX shed** (close the threatened side at market) | — | — | — | ✅ after 2 snapshots; with the futures hedge experiment on its delta method, ⛔ the legs are kept (`shed_hedged`) and the perpetual holds the delta instead, unless the hedge cannot trade (halted, last order rejected, or 3 cycles due without a fill): then ✅ as usual (`hedge_unavailable`), and ✅ as usual while the book holds one side only (`hedge_stood_down`) | ✅ |
| **Futures hedge experiment** (off by default, but on at a SOL or XRP bot's first start, #836; testnet; switched by an admin from the monitor, #657) | while on, by one of two methods. **Breakout** (BTC, ETH; from 2026-12-08): the GEX shed works as usual and the perpetual holds half the margin balance short or long, the side the daily swing breakouts of the market's perpetual give — by coin (#1040): swings of 5 days each side, BTC's confirmed 3 days after (5:3, 2026-12-29); BTC's is flipped by an opposite breakout at the daily close, or at once when a trade is 25 % against its entry, with no target; ETH's waits for both breakouts' next-day confirmation, stops at the last opposite swing (at most 15 % from the entry, moved with each new swing in its favour), takes profit at the close of the 2nd new swing in its favour and flips on an opposite breakout, holding nothing after a stop or a profit until the next breakout (`hedge_signal`); a side the bot joins days after its breakout (a start, a switch) has its own stop 25 % (ETH 15 %) against the bot's price, which closes the perpetual until the signal changes; no stand-down. **Delta**: the coin's perpetual is traded so the book's delta stays within 5 % of the margin balance (a SOL or XRP bot: its USDC perpetual, sized in the coin, the band 5 % of the USDC balance ÷ spot; IOC at the best price, at most 12 orders an hour); a rejection a retry cannot cure (maintenance lock, instrument not open, not enough funds) halts its orders, re-checked every 10 minutes (`hedge_halted`); live only, no order more than 1 % from the index (`hedge_price_away`); on testnet the benchmark is priced at the index, without funding; stops, delta exits, rolls and the MM cut still close legs; the kill switch closes only the perpetual size the bot's ledger holds and journals the rest (`perp_left_open`); while the book holds calls only or puts only the hedge stands down — its perpetual closed, the book keeps the direction the regime side chose — and hedges again once both sides are held (`hedge_stood_down`, `hedge_back`, #813: on 2026-11-05 → 11-16 the long hedge cost the calls-only books more than the calls earned). **Hedge only** (#1059; an admin's switch beside the hedge): every option leg is bought back at market at once and no option is sold (`options_off`), the perpetual alone runs its method; switching the hedge off sells options again | ✅ runs (it only reduces direction) | ✅ | ✅ instead of the shed's close | ✅ |
| **Repair after a take-profit or drift close under 25 days to expiry** (#753) | ⛔ not on that expiry (`repair_held`: close only); the slot re-enters on another expiry once its strangle has no leg | same | same | same | same |
| **Repair after a take-profit or drift roll** (25 days or more to expiry) | ✅ at once | ✅ at once | ✅ at once, except the threatened side in a trend or under the SMA21 picture above (`repair_held`; a working repair of that side is cancelled when the block starts) | ⛔ for the shed side | ⛔ |
| **Repair after a stop-loss or delta exit** | ✅ after 72 h (`repair_cooldown_hours`) | ⛔ held (`repair_held`) | ⛔ held | ⛔ for the shed side | ⛔ |
| **Top-up while a slot's leg is held after a stop-loss or manual close** | ⛔ that slot's top-up waits until the repair may run (`repair_held`: top-up held); a strangle missing a leg is never topped up, repair completes it | same | same | same | same |
| **Repair after a GEX shed** | ⛔ held until spot is back above the flip *at the shed* + 1.5σ on 2 snapshots, or the live regime has been non-negative for 24 h | same | same | ⛔ | ⛔ |
| **Balance legs** (buy back the excess of the larger leg) | ✅ · not while the smaller leg is being closed (a roll filling in pieces, a waiting stop), nor while either leg is part-way through an exit (one piece of a roll, delta exit or stop filled: it waits while the exit's rule fires, and 30 min after the last piece once it stops) | ✅ (it reduces risk) | ✅ | ✅ | ✅ |
| **Entry and top-up at the same time** | one at a time: an entry waits while a top-up works (`entry_wait_topup`), a due top-up pass waits while an entry works (`rebalance_wait_entry`) — each sizes against the book without the other's orders | same | same | same | same |
| **While a stop waits for the spread** | no entries, top-ups or repairs until it fires or is dropped | same | same | same | same |
| **Without fresh GEX data** (startup, stale snapshot) | no entries (`gex_wait`), top-ups or repairs; exits, balancing and the MM cut run | same | same | same | same |
| **MM cut** (reduce every short at market) | — | — | — | — | ✅ |
| **Churn breaker** (slot paused after 3 buy-back/re-sell round trips in 60 min) | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Manual close from the monitor** (you, at market) | ⛔ (button gray) | ⛔ | ✅ only the side the trend threatens (the one the bot no longer sells); then held like a stop-loss | ⛔ unless that side is also regime-blocked | ⛔ |

Notes:

- **Stops and rolls are not blocked by any state.** Whatever the state, a leg that hits its stop, its delta exit or a roll rule is closed; only *re-selling* waits.
- **The one wait: an empty book.** When a stop triggers but the option's ask is more than 20 % above its mid, market makers have pulled their quotes, as in a flash wick, and a market buy would pay a panic price.
  The stop waits and is re-checked every cycle: once the spread is normal it fires if it still applies, or the leg is kept if the price came back under the stop.
  It never waits more than 5 minutes (`stop_spread_max_wait_minutes`), then it buys at market.
  The MM cut never waits.
- **Top-ups back off on a book that does not trade.** A top-up that times out short is retried after 15 minutes.
  When 3 top-ups in a row filled nothing, nobody is trading at our price, so the wait doubles: 30 minutes, then 60 at most (2026-10-14 BTC: the same top-up was re-sent 6 times in 1.5 h, 12 orders, zero fills).
  A top-up that sold both its call and its put, or a confirmed limit change, starts again from 15 minutes.
  A top-up where only one side sold (usually the put; the other side is then sold by repair at the bid) counts as not filled, so it does not reset the wait (#98: 4 of 6 filled top-ups from 2026-10-22 to 10-28 sold the put only).
  Stops, exits and the MM cut never wait on it.
- **New risk is sized one step at a time.** Deribit's margin counts working orders, but the simulator the bot sizes with sees only positions.
  On 2026-10-15 a BTC entry and a top-up were sized in the same minutes, each ignoring the other: IM reached 25.7 % of a 20 % limit and the next pass bought the excess back, paying spread and fees twice.
  Now an entry waits for a working top-up and a top-up pass for a working entry — at most one order timeout (~2 min).
  Stops, exits, repairs and the MM cut never wait on it.
- **No order bigger than the market.** Margin alone said how much to sell, so on a large account an order could exceed a strike's whole market: on 2026-10-15 ETH offered 1,454 contracts of a call whose mainnet open interest was 164, filled 152 and sat one-legged at 1.9 % of a 20 % margin limit.
  Now each new leg is at most 10 % of its strike's mainnet open interest.
  A slot the cap leaves short of its share stays short: the rest is not re-sent (#103).
- **"Held" legs leave the strangle one-sided.** For example, a strangle whose put was stopped out keeps its call until the put can be re-sold.
- **The freeze stops new risk, not the structure.** A rolled leg is still re-sold during a freeze, because it restores a position the bot already held.
  A stopped leg is not.
- **Why not stop selling altogether in a negative regime?** Negative regimes are when premium is richest.
  In the stress test (19 paths, net of fees, vs holding), blocking every entry and top-up cost ETH 21–27 % of the result; blocking only the threatened side was +0.4–1.8 % on ETH and +20–24 % on BTC (2026-10-09).
- **Kill switch:** it cancels every order, books whatever a working entry had already filled, then buys back every short the *exchange* reports (not only those in the bot's book) and checks the account is flat.
  It closes the futures hedge's perpetual too, but only the size the bot's ledger holds: a perpetual beyond that stays open and is journaled (`perp_left_open`), and without a hedge position no futures order is sent.
- **Restarts:** a side closed by a stop-loss, delta exit, manual close or MM cut stays held across a restart: the bot rebuilds those holds from its journal at startup, with the original time, so the 72 h cooldown keeps running.
  A side shed by GEX is rebuilt the same way, with the flip and buffer it was shed at, so its repair waits as it would have (before 2026-10-14 a restart forgot it: a deploy 20 minutes after a shed re-sold BTC's put a day early).
  The freeze and regime conditions are rebuilt from the daily closes.

## 10. The parameters, in plain words

| Setting | Shipped value | Plain meaning | Turn it up → | Turn it down → |
|---|---|---|---|---|
| Slots (`dte_delta_matrix`) | BTC 25 d and 50 d, ETH 30 d and 50 d, all at 0.16 | which strangles to keep open | more positions | fewer positions |
| Entry delta | 0.16 | how far from the price to sell | closer: more premium, more risk | further: less premium, safer |
| `rollout_dte` | 15 days | when to stop holding | exits earlier, less gamma risk | holds longer, more decay, more risk |
| `roi_take_profit` | 50 % | how much profit is "enough" | holds longer for more | banks sooner, re-sells more often |
| `stop_loss_multiplier` | 2× | how much loss to tolerate | fewer stop-outs, bigger losses | more stop-outs, smaller losses |
| `delta_exit_threshold` | 0.30 | how far a move may go against a side before it is closed early (and paused like a stop) | fewer early exits, more 2× stops | more early exits, smaller losses each |
| `max_leg_size_multiple` | 2× | biggest new position vs a normal one | bigger positions when margin allows | smaller, steadier positions |
| `repair_cooldown_hours` | 72 h | how long a stopped-out side stays empty | longer pause after a loss | re-enters sooner |
| `delta_drift_threshold` | 0.10 | when a far leg is "dead" | refreshes legs sooner | lets legs drift further |
| `iv_margin_bands` | 50 / 35 / 20 % by DVOL band | how much of the account is at work, by market calm | larger positions | smaller positions |
| `max_mm_pct` | 35 % | safety distance from liquidation | closer to liquidation | earlier forced reductions |
| `min_premium` | 0.001 BTC / ETH | minimum price worth selling, in the coin | fewer, richer trades | more, cheaper trades |

Only these settings are in the config files.
The rest — how long a new regime must last before resizing (2 daily closes), how orders are worked, the GEX confirmation counts and timers, the stop's empty-book wait, the churn breaker, expiry choice — are fixed in code since 2026-10-14 (README "Configuration" lists them), so there are fewer dials to manage; each is still re-tested in the stress tool before it changes.

## 11. Lessons and recommendations from this study

These are observations from building and reviewing the system, not trading advice.

1. **The exit plumbing matters as much as the entry idea.** The code review behind this version found several ways a "good" strategy could quietly turn dangerous: duplicate positions after rolls, legs dropped from tracking after partial fills, a kill switch that restarted itself into the market.
   Every one of them was in order handling, not in the trading idea.
2. **Test the backtest.** The backtest once used the computer's clock instead of the simulated date and silently made zero trades.
   Results that look "fine" can be meaningless.
   Check trade counts and sanity-check against intuition.
3. **Prefer defined risk.** An iron condor (strangle + cheaper far options bought as insurance) gives up some premium to cap the worst case.
   For anything beyond a study, that trade-off is usually worth it.
4. **Size for the bad month, not the average month.** A strategy that wins 85 % of the time can still lose a year's profit in one week.
5. **Use testnet to prove mechanics, not profits.** Testnet prices are thin and sometimes synthetic; it's great for checking that fills, rolls, stops and the kill switch behave, and useless for judging returns.
   What evidence exists for returns: the weekly evidence report replays each bot's week on recorded mainnet books and, in its "replay vs live" section, shows how far that replay is from what the journal shows (in coin and as a % of the live result, net of fees), with the causes the journal records.
   A week the recorder did not fully cover is listed as not comparable rather than estimated, and a live account shows percentages only.
6. **Change one thing at a time and write down why.** Tune a parameter, record the reason and the date, and compare before/after.
   Otherwise you can't tell whether the change or the market made the difference.

## 12. Glossary

| Term | Meaning |
|---|---|
| **ATM / OTM / ITM** | at / out of / in the money: strike at, away from, or past the current price |
| **Break-even** | the price at expiry where the trade neither gains nor loses |
| **DVOL** | Deribit's 30-day implied-volatility index for BTC/ETH |
| **IV percentile** | where today's DVOL sits versus the past year (0 = lowest, 100 = highest) |
| **GEX / gamma flip** | estimated dealer gamma exposure; the price where it changes sign. Below the flip, dealer hedging tends to amplify moves |
| **Inverse option** | an option priced and settled in the coin (BTC), not in dollars |
| **Portfolio Margin** | the exchange's margin model that nets risk across all positions |
| **Perpetual** | a futures contract without expiry, often used to hedge delta |
| **Iron condor** | a strangle plus cheaper, further-out options bought to cap the maximum loss |

---

<sub>Educational study of an automated trading system — not investment advice. Options trading can lose more than the premium collected; crypto markets are highly volatile.</sub>
