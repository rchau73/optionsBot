# Monitor guide

How to read each page of the monitor.
It is written for the person who owns the account, not for developers.
Every page has one section below, with the same name as its item in the menu bar.
The menu bar shows Overview and Details (pro) directly.
Positions, Income, Worst case, Activity and Account are under **Operational**, and How it works is under **Help**.

Three rules hold on every page.
Amounts are in the bot's coin first (BTC for the BTC bot, ETH for the ETH bot) and in US dollars second, as a smaller "about" figure.
Different coins are never added together.
A figure the monitor does not have says "unknown" or "not yet" and gives the reason; it never shows a zero in its place.

Every figure is a fact from the bot's journal or from Deribit, or a labelled estimate.
Nothing here is a forecast or advice.

A page you are not looking at (another tab, or the phone's browser in the background) asks the bots for nothing, so it uses no data; when you come back it reads at once, and until then the old figures keep their age and their STALE mark.

## Overview

The first page.
It answers one question: is the bot running, and how is it doing this month?

**The status line** at the top says whether each bot is trading ("Both trading · updated 14:02").
Under it, an amber line appears for each bot that holds something back, in plain words.
Example: "ETH sells no new puts: negative gamma regime in a bear trend".
Amber means the bot is waiting on purpose, not that it is broken.

**The five tiles**:
- *Coins earned this month*: the money kept after closes, net of Deribit fees.
  It counts only positions already closed.
- *Open now*: the profit or loss of positions still open.
  It is not realised until they close and can change every minute.
  While the bot holds a perpetual, a second line gives the hedge's own open result and the total, a loss with its minus sign, as large as a gain; the footer counts the total.
  If the hedge cannot be read, or its reading is old, the hedge and the total say "unknown", never 0, and the footer names the hedge it left out.
  With no options held, the options' line says "no options open" beside the hedge, never "nothing open".
  On a phone the *Making or losing* card adds *Hedge, open now* and *Total open* the same way.
- *Worst case*: the loss of one very bad day, as an estimate.
  The Worst case page explains it.
- *Margin used*: how much of the margin limit the bot has used.
  The bar shows the limit; the footer shows the room left.
- *Net delta*: the book's direction, in coin.
  With a futures hedge it is options plus perpetual, with both under it; without one it says "options only".
  If the hedge cannot be read, it shows the options with "hedge state unavailable".

**The futures hedge line** appears under the tiles, one per bot, while a hedge is on or a position is left open.
It shows the perpetual's size and delta and its profit and loss net of fees, and links to Details (pro).
With the breakout method it also names the side, such as "breakout short"; a perpetual not read yet shows as unknown, never as an empty position.
"Futures hedge paused" is amber and gives the reason.
With the delta method the GEX shed protects the book meanwhile, and the hedge also pauses while the book holds one side only (calls or puts): it stands down so the book keeps its direction, and comes back once both sides are held.
With the breakout method the GEX shed acts as always and the perpetual waits for its side; it never stands down for a one-sided book.
With the hedge off and flat, nothing is shown.
On a phone the line sits under the headline and also gives the net delta.

**Which hedge method runs.** The futures hedge has two methods, and every hedge text describes the one running.
- *Delta*: the GEX shed keeps its options and the perpetual holds the book's delta near zero, within a band; the Account card compares the hedge with the shed.
- *Breakout*: the perpetual holds half the margin balance long or short, set by the daily swing breakouts, and the GEX shed still buys back the threatened side as usual.
  The texts then say which side it holds, since when, what flips or closes it (BTC: an opposite breakout, or 25 % against its entry at once; ETH: its stop or its 2nd new swing in favour), and its risk: a large one-way position that loses if the price turns.
  No band, net-delta target or hedge-versus-shed comparison is shown, and the overview's hedge line starts with "breakout short" or "breakout long".
The switch on Account names the method that will run and its risk before the *Switch on* button, and How it works tells that method's story.

**Your balance, in coin** sits above the tiles, one card per bot.
It answers: is my account growing in coins?
The big number is what the account is worth now in its own coin: the cash plus the open options and the hedge at today's market, as Deribit counts it.
Under it, the change today, over the last week, this month and since the first balance, each in coin and in percent.
A balance that is higher in coin tomorrow than tonight is a gain, whatever the dollar price did.
Deposits and withdrawals are taken out of these changes, and the card names them.
Buying or selling the coin itself on Deribit's spot market (BTC for USDC, say) counts the same way: it is money you moved, not a result of the strategy.
The percentage counts a deposit only for the time it has been in the account, so new money does not make the growth look bigger.
The line shows the balance since the start, with a dashed line where you started; the bars show the coins gained each month.
*Line from* picks where the line starts: the whole history, or from the first of a month, so you can read the progress since the rules settled.
The line then starts at the close before that month, the dashed line marks that balance, and *In this period* gives the change, deposits and withdrawals taken out; the bars and the changes above keep the whole history.
The choice is remembered in this browser, per bot.
On an account that traded before the bot, the days before its own history come from Deribit's transaction log, and *How is this counted?* says until when.
Those days are the cash in the account after each day's last line, without the open positions at market.
*Still to collect* is the premium left in the options held: you get it only if they expire worthless, so it is not a forecast.
A SOL or XRP bot settles in USDC, so its card shows USDC.
An old balance is dimmed under an amber line that says how old it is.
Ask the assistant "is my balance growing?" and it answers from this card's own figures, with the deposits and withdrawals taken out; it says what happened, never what will happen.

**The profit and loss chart** has two switches: Coin or USD, and 1 day, 1 week or 1 month.
The solid line is total profit and loss, including open positions.
The dashed grey line is realised only.
A loss is shown in red and with a minus sign.

**One band per bot** shows a header with the coin, the price, the gamma regime (positive or negative), the trend (bull, bear or neutral), how old the last GEX reading is, and the margin bar.
Below it, the price chart, as wide as the band: daily candles, green for up days, grey for down days.
Red is kept for losses only.
It works like a TradingView chart: scroll or pinch to zoom, drag to move through the days (a year back), drag the price scale to stretch it, double-click it to fit.
The buttons above it pick 1 month to all days, *Reset view* goes back, and *Expand* fills the window (Esc closes it).
The chart opens as you last left it in this browser: its range, zoom and layers are remembered for each coin.
The top-left corner reads the candle under the pointer: open, high, low and close.
Each candle is one of Deribit's days: from 05:00 BRT (08:00 UTC), when options expire, to the same hour the next morning, named by the date it starts.
The bot's daily closes — the SMA trend, the breakout hedge and the margin confirmations — are taken at that hour too, so today's candle keeps moving until that hour tomorrow.
SMA9 is the green line and SMA21 the yellow one.
The other lines are the sold strikes, the swing high and low, and the gamma flip with its shed band; each is named on the price scale on the right.
Each layer can be switched off with its button under the chart.
Under the chart, one row for each strangle: its slot, expiry, days left, profit and loss in coin, and how much of the premium has been kept.
A click opens its payoff chart.

**The breakout hedge on the price chart** shows only while the futures hedge is on with the breakout method, in three layers with their own buttons.
- *Breakout levels (hedge)* (teal, dashed): the breakout high and low the hedge watches — the newest swing high and low of the daily highs and lows (wicks) not yet broken: 5 days before it, and 3 days after it on BTC (5 on ETH). They differ from the grey *Swing walls (options)*: the newest turning points of the daily closes, which the options' trend rule reads, broken or not.
- *Hedge position* (orange): the bot's own perpetual — the price it holds it at, the same as on Futures positions, and the price that closes it.
  On BTC that is the *emergency flip*, 25 % against the signal's entry; on ETH the *hedge stop*, the last swing against the trade, at most 15 % from the entry, moved with each new swing in its favour (ETH's hedge also closes at the 2nd new swing in its favour).
  When the bot took its side days after the breakout, it keeps its own stop 25 % (ETH: 15 %) against the price it joined at.
  A small white square marks each day the bot traded the perpetual for the breakout hedge, for example "Bot sold 11.6k" (the earlier delta hedge's small re-hedges are not shown).
- *Signals*: bright arrows where the hedge's rule changed side, Long ▲ under the candle and Short ▼ over it, and a dot for Stop or Exit. Each arrow names the stop that side started with, for example "Short · stop 94.7k", and a light dotted line draws it over the signal's first 4 days.
  A signal and the bot's trade can be days apart when the bot joined late.

Under the chart, one line says the side and what would flip it, for example "A daily close under $94,500 flips it short — 4.3 % away".
A short hedge flips long on a daily close above the breakout high, and only if the next day also closes above that day's high.
While that second close is awaited, the line says "An upside breakout is waiting" and names the high to beat.
If the bot's data is old or the candles were not read in the last hour, the lines are hidden and the line says why.
With the delta method or the hedge off, nothing is added.
On a phone the same chart is on the market regime card.

**The last trade** sits under each band: when it happened and what the bot sold or bought back.
One click on *Why?* opens the reason the bot recorded in its journal when it traded.
For a buy-back it also shows that trade's past result, net of fees, in coin and USD.
With the futures hedge experiment on, the last trade can be a hedge trade when it is newer than the last option trade: it says the bot bought or sold so many USD of the perpetual, and why.
A hedge close also shows its result net of fees, a loss with its minus sign.
A past result is no promise of future results.
*All actions, explained* opens the Activity page.

**Since you last looked** sits under the bands when you come back.
It compares your last visit in this browser with now, for each bot: the result of the positions closed since then, after fees, in coin and USD;
each close with its reason in plain words (take profit, time roll, exit line, stop-loss), up to five, the rest on the Activity page;
and the worst case of one very bad day then and now, said as larger, smaller or about the same.
A warning in the header that began while you were away (HALTED, OFFLINE, STALE, IM over limit) gets one line pointing at it.
With a futures hedge, the hedge's lines are listed in the same plain words as the Activity page, up to five; a line that changes the book's protection comes first with ⚠, such as a hedge that cannot trade, so the GEX shed is back on.
They come from the last 500 journal lines the bot keeps, so an older one may be missing after a long time away.
When nothing was closed or sold and the hedge did nothing it says "Nothing happened since" and the time.
The time of your visit stays in this browser only: it is not sent anywhere, so another browser or phone keeps its own.
It counts after the page has been open for 10 seconds, so a quick reload keeps the summary.
Away more than 30 days, it covers the last 30 days.
On your first visit there is no card, only a line saying what it will show next time.
*Hide until my next visit* hides it until then.

**When the bot holds nothing**, the band says "Nothing held" and the *Open now* and *Worst case* tiles say "nothing open" instead of a zero. On a phone, the *Open now* figure of the *Making or losing* card says "nothing open" and the *Worst case right now* card says "Nothing held: a bad day costs nothing."

**Why the bot is not trading** shows under the strangles (on a phone, in the *What it holds* card) when the bot holds nothing or is not opening new positions.
One sentence, from the bot's latest decision in its journal, says what it is waiting for, such as a free expiry date or fresh market-maker data.
"Not opening new positions" in amber means new risk is paused, for example while a change in volatility waits to be confirmed; "Waiting" means the bot looks again each cycle.
It also says whether you must do anything: usually nothing; after the kill switch a person must restart the bot.
When a rule holds the bot back, its sentence says the pause is on purpose, and not trading is not a loss: what the bot holds, the month's result and the worst case still show beside it.
A sale that could not be sent, for example one the exchange refused, says so instead, and the bot tries again each cycle.
*Why?* opens the journal line itself, its numbers and when it was recorded; *All actions, explained* opens the Activity page.
When no journal line says why, it reads "The bot is waiting. Details in Activity."
It says what holds the bot back now, not when trading starts again.

**A loss looks like a gain, with a minus sign**: on every page that shows a result (Overview, Income, Details (pro), Worst case, Positions) a loss has the same size and weight as a gain, a minus sign and its unit, and is never folded away. Red is only a second cue.
In the investor summary's *Income per month*, a month that lost money says "· loss" after its name, as on the Income page.

**The investor summary's worst case** says in plain words that it is a model, not a quote: a move of 3 typical daily swings in one day, from DVOL.
With a futures hedge it adds that the figure counts the perpetual as well as the options.
*How it is computed* opens the bot's own model line, with its formula.

**How old the figures are**: under the tiles, under the investor summary's cards and under the phone's cards, "as of" and a time (Brasília time, BRT) say when the bot sent the figures.
When they are more than 10 minutes old, an amber warning says how many minutes old they are and names the bot that may not be reachable: "Do not use them to decide anything."
The figures stay on screen, dimmed, so you can still see them.
A bot that sends no time reads "time unknown" and gets the same warning.
A bot that does not answer is named; the other bots' figures stay as they are.

**Colours and marks**:
- A dimmed band means the bot's data is stale; the age of the last answer is shown.
- "GEX 40s ago" turns amber after five minutes.
  Until the GEX reading is fresh again, the bot opens nothing new.
- A bot that is down says so on its band.

**When something looks wrong**:
- Stale data or a bot down: look at the header chips (STALE, OFFLINE, LOOP STALLED, HALTED).
  LOOP STALLED means the page answers but the bot's decision loop has not run for three intervals, so exits are not being checked.
- A held leg: the amber line names the rule.
  Open Positions or Details (pro), Missing legs, to see when it is released.
- A loss: open Activity for the bot's own sentence on each close, then Details (pro) for the rule and numbers.

Learn more: glossary terms *gamma regime*, *trend*, *freeze*, *margin*; OptionStrategy.md sections 3, 8 and 9.

## Income

Month by month, where the money came from.
It reads the journal's closes, after fees.

**Four tiles**: *Last 6 months, after fees*; *Average month* (with how many months were up and down); *Worst month*; *Worst week* (as a share of the account).
A switch changes the amounts between the coin and USD.

**Each month, the bot beside holding the coin**: one row per month, newest first, to answer "is this better than holding?".
- *Bot, net of fees*: the month's closes after fees.
- *Holding the coin*: what you would have if you had just kept the coin and done nothing: the coin's price change in the month.
Both are a % of the account's balance when the month began, so there are no amounts here.
A month where holding did better looks the same as a month where the bot did, with its minus sign.
"Not enough data" means the price or the balance was not recorded; "no closes" means the bot closed nothing that month.
These are past months, realised on this account (practice money on testnet); they say nothing about later months.

**The table** has one row per UTC month, newest first:
- *Paid to you*: the premium received when the options were sold.
- *Paid to buy back*: what it cost to close them.
- *Exchange fees*: Deribit's fees, shown as a negative number.
- *Futures hedge*: shown only while a month has one: the perpetual's realised result, minus its fees, with its funding.
  Its open gain or loss counts when it closes; funding comes from Deribit's reading of the position, so treat it as an estimate.
- *Result*: paid to you, minus buy-back, minus fees, plus the futures hedge.
- *Holding alone*: what the same coin would have gained or lost if it had only been held.
  In the coin it is 0 by definition; in USD it is the price change.

A month with a loss is tinted and marked "loss".
A month without closes says "no closes".
The current month says "so far".
Before the first close, every tile says "not yet", never a zero.

**% of start**: the switch's third choice shows every result as a % of the start balance.
The start balance is the account's balance on Deribit when the period began, with the time it was recorded.
Four tiles: *Bot result*, *Holding alone* (in USD; 0 % in the coin), *Bot + holding* and *Worst week*, all measured from that same time.
The table shows each month from its own first balance.
A month whose balance was recorded after it began says "partial: from" that date; a month with no balance says why and shows no %.
Because each result is a share of its own balance, two bots of different size compare directly.
To start two environments at the same time, add `&from=` and a time to the address, for example `/income?bot=btc&from=2026-10-28T11:45Z`.
The worst week needs 7 days after the start balance; before that it says "not yet" and when it will be known.

**When something looks wrong**: a loss month is normal data, not an error; the table keeps it in the open.
"Unknown" in *holding alone* means the price for that month was not recorded.
Testnet income is practice money, not real income.

Learn more: glossary terms *income over months*, *holding the coin*, *worst month*, *worst week*, *start balance*, *% of start*, *premium*, *exchange fees*; OptionStrategy.md section 4.

## Worst case

An estimate of what one very bad day would cost the positions held right now.
It is a model, not a measurement and not a forecast.

**The headline** is the worse of the two big-move days (down and up), as a loss in coin, in USD and as a share of the account.

**The five rows** show what different days would do: a very bad fall (−3 daily standard deviations), a bad fall (−2), a quiet day (0), a strong rise (+2) and a very strong rise (+3).
Each row has the price move in percent, how big that is in typical daily swings, and the result with its sign, in coin and USD.
A typical daily swing comes from DVOL, the market's own measure of expected volatility.

**With the futures hedge open**, every figure includes the perpetual's gain or loss at the moved price, counted from its average price, so a row can include gain or loss the perpetual already holds.
A second line under the headline gives the options alone.

No row says how often such a day happens.
The model understates how large crypto moves can be, and there is no measured figure.

**What the bot does on a bad day** is shown beside it: it closes a leg when its price reaches the stop-loss multiple of what it was sold for.
A stop is a trigger, and a fast move can fill it at a worse price than the stop level.

**When something looks wrong**: "unknown" means the model could not run, for example no position is held or DVOL is missing; the reason is written next to it.
A stale page keeps the last figures and says "Not updating", naming the bot.
The headline's "Estimated at" is the figures' time; once they are more than 10 minutes old, a warning above them says how old they are and not to decide anything from them, and the figures are dimmed.

Learn more: glossary terms *worst case*, *stop-loss*, *DVOL*, *delta exit*; OptionStrategy.md sections 6 and 8.

## Positions

One card for each strangle the bot holds: a put and a call sold on the same expiry.
Cards are ordered by slot, shortest first.

**The card** has a title (coin, slot in days, expiry), the time of its data and the **premium earned so far**: a bar and words such as "62 % of the premium earned".
A negative share means the position is at a loss.

**The payoff chart**: the horizontal axis is the coin's price; the vertical axis is profit and loss in coin.
- The dashed curve is the result on the expiry date.
- The solid curve is the result if the position were bought back now, from a model.
- Green fill is a gain.
  Hatched fill is a loss.
  Hatching is used so the loss does not rely on colour alone.
- The "now" marker shows today's price and the position's result at that price.
- Vertical lines mark the strikes (the *floor* is the put, the *ceiling* is the call), the break-evens at expiry, each leg's exit line (where its delta would reach the delta-exit threshold) and each leg's stop-loss level.
  Each kind has a button to hide it.

**The delta box** gives the strangle's net delta in coin and in USD for a 1 % move, then each leg's.
A negative delta means the position gains if the price falls.

**With a futures hedge**, two more blocks come first, for that bot only:
- *The whole book, for a one-day move*: a chart and a table of the book's result at −10, −5, +5 and +10 %, with the hedge (solid) and the options alone (dashed), coin first.
  It is a model, not a quote.
  With the delta method the hedge takes out the slope (delta), not the curve (gamma): the book still loses on a big move either way.
  With the breakout method the hedge does not offset the options: it is a one-way position that adds to the book's gain or loss on a move.
- *The hedge card*: the perpetual's size, delta and net delta, average and mark, unrealised and realised results, and funding.

**Each strangle's hedge share**: while the bot holds a perpetual, every payoff chart includes that strangle's part of it, here, on the overview cards and in the window that opens from a leg.
A strangle's share is the perpetual × its part of the options' net delta, so the shares add up to the whole perpetual.
- The chart opens with its hedge share: the solid blue curve is bought back today, the dashed light blue curve is at expiry, and the faint line is the options alone today.
- Two buttons switch between *With its hedge share* and *Options only*; the compact overview card has no buttons.
- The delta box adds this strangle's delta, its hedge share and the net.
- A table gives the result at −20, −10, −5, +5, +10 and +20 %, options only and with its hedge share, coin first, USD at the moved price.
- Break-evens, exit lines and stop levels stay the options' own, because they are option rules; the legend lists where the hedged curve at expiry crosses zero.
The hedge is drawn as held now.
With the delta method the bot re-hedges each time the book's delta leaves its band, so a real move lands near the solid blue curve, minus fees.
With the breakout method the hedge keeps its size until its signal flips or closes it, and the note under the table says so.

When the options' net delta is inside the hedge band (with the breakout method: too small to share the perpetual out), the shares would blow up, so the hedge is not split.
Each card then shows the options alone with the line "Hedge counted on the whole book" and a link to the whole-book block.
With the hedge off and no perpetual, the card is the same as without a hedge.

**When something looks wrong**:
- A card that says a side is missing ("no call held: repair waiting") has one leg only.
  The reason in brackets is the rule that holds the repair: a stop cooldown, a GEX shed, the confirmed regime side, the margin limit, or "close only" — the leg was bought back under 25 days to expiry and is not sold again on that expiry.
- "Unknown" in the today curve means an implied volatility was missing for a leg.
  The expiry curve is still drawn.

Learn more: glossary terms *strangle*, *break-even*, *exit line*, *delta*, *stop-loss*, *missing leg*, *repair*; OptionStrategy.md sections 3, 4 and 5.

## How it works

The bot's method in four pictures, using the strangle you hold.
If none is held, an example is shown and is labelled as an example.
While a futures hedge is on or holds a position, the introduction says so in one sentence, by its method.
With the delta method the perpetual offsets the options' direction; with the breakout method it is held long or short by the daily price breakouts, not against the options.

**1. One position, two legs**: the put (the floor) and the call (the ceiling), each with its strike, what it commits to on the expiry date and the premium paid now, in coin.

**2. What you end with on the expiry date**: a chart of the result at expiry.
Between the strikes, all the premium is kept.
Beyond a break-even, a loss grows; that zone is hatched.
The dashed line is today's price.

**3. How the bot defends the position**: five cards, the first four in the order the rules are applied:
- *Take profit*: buy back when enough of the premium has been kept.
  From 25 days to expiry the leg is sold again on the same expiry; under 25 it is only bought back, and once the strangle has no leg left the slot opens a new one on another expiry.
- *Exit line*: buy back when a leg's delta reaches the delta-exit threshold, because the move looks real.
- *Stop-loss*: buy back at market when the price of the option reaches the stop multiple.
- *Wait, then repair*: after a stop, the bot waits the repair cooldown before it sells that side again.
- *Market turns*: this card follows the futures hedge.
  With the delta method on, the bot keeps both legs and the perpetual cancels the lean.
  Paused or not holding, the GEX shed protects the book until the hedge can trade.
  With the breakout method, on or off, it is the GEX shed: the breakout hedge adds to it and does not replace it.
  Off, it is the GEX shed, and the hedge can be turned on in Account.

**4. The safety net: a futures hedge**: a testnet experiment, with its state beside the title: ON, PAUSED, NOT HOLDING or OFF.
With the delta method, a picture shows the options' delta and the perpetual's delta as bars, the net as a dot and the hedge band shaded, from the bot's live figures, with the same numbers in words under it.
With the hedge off and flat there is no perpetual bar.
Four cards say what it does, what it replaces, what it does not do and where you see it.
The hedge removes the lean, not the curve, with the delta method: a big move still costs money.
With the breakout method there is no delta picture and no band.
A line says what the perpetual holds now and why: a daily close past a swing, or the emergency stop after a move against the previous side's entry.
Cards say that the GEX shed still acts, what flips or closes the hedge, and its risk: a large one-way position that loses if the price turns.
The page says the perpetual "holds" a side only when it really does; before its first trade, with the hedge off, or after a late join's own stop, it names the signal and what the perpetual holds apart.
If the hedge cannot be read, the page says the live figures are unavailable and keeps the explanation without numbers.

**When something looks wrong**: "exit lines move with the market (unknown …)" means the model has no volatility figure at the moment.
The explanations are the same words as the glossary.

Learn more: glossary terms *premium*, *delta*, *strike*, *expiry*, *margin*, *perpetual*, *hedge band*, *coin delta* (with the breakout method, *breakout hedge* in place of the last two); OptionStrategy.md sections 1 to 4.

## Activity

What the bot did and why, in plain sentences, from its own journal.
Entries are grouped by day (Today, Yesterday, then dates), and the time is in 24-hour format.

**The filters**:
- *Everything*.
- *Money in or out*: opens and closes, and the futures hedge's trades.
- *Protection*: stop-loss, delta exit, GEX shed, maintenance-margin cut, kill switch, manual close, freezes and every action by a person; also a futures hedge trade, and a hedge that stopped holding the book.
- *Waiting*: skips and holds, such as waiting for fresh GEX, a repair held after a stop, no free expiry, or a futures hedge order that waits or found nothing to fill.

**Each entry** has a time, an icon with a text name, a bold first line and the rest of the sentence.
An arrow down is money in (an option sold).
An arrow up is a buy-back.
A shield is protection.
A clock is waiting.
A person is an action by a person, with their name and role.
Opens show *Paid to you*; closes show *Result*, both in coin, signed.

**The futures hedge's lines** say what the hedge did and why, with their numbers, in the words of the method that ran when the line was written.
With the delta method a trade names its side and size in USD of the perpetual, and the book's coin delta before and after against its band: "Sold 30,000 USD of the perpetual to bring the book's coin delta back inside its band (it was +0.4200 BTC, about +0.0200 BTC after; the band is ±0.3000 BTC)."
The delta after is an estimate from the fill's size and price.
With the breakout method a trade names its side and size and the signal's reason, with no band or delta: "Sold 30,000 USD of the perpetual to follow the daily breakout signal: a side or nothing."
An order that filled in part or not at all says so.
Closing the hedge shows its *Result* net of its fee, a loss with its minus sign.
When the hedge cannot trade, the line says so; with the delta method it adds that the GEX shed is back on, with the breakout method that the perpetual may miss its side while the GEX shed acts as always.
Switching the hedge on or off, a pause and its end are worded by the method the same way.
A leg the shed would have bought back and the delta hedge kept has its own line.

**An ignored volatility reading** has its own line: the bot ignores a DVOL reading that disagrees with the option prices by more than 1.5 times, or that jumps more than 25 % while the price moves less than 1 %.
The line gives the reading and the value kept, which stays in use for the margin band and the GEX buffer.
A long episode is written again every 30 minutes; without option prices to compare with, a new level is taken after 30 minutes.
When DVOL still disagrees with the option prices after 2 hours, the bot stops keeping the old value and uses the options' own at-the-money volatility instead, until DVOL agrees with them again.
That switch is written once, in the same line, with DVOL, the options' volatility and the value it replaces.

**A position the exchange no longer holds** has its own line: the bot checks its book against the exchange every cycle, and a short the exchange no longer holds on two checks in a row is taken out of the book.
The line names the option, the size on the exchange and in the book, and the contracts removed.
No buy-back price was recorded for them, so their result is missing from the realised profit and loss; the line says so.
A stop-loss whose market order goes on filling after the exchange's first answer is not such a line: the bot reads the order back and books every part with its own price.

**When something looks wrong**: a long run of Waiting entries means a rule is holding the bot back; the sentence names it.
"Show earlier days" adds three more days.
An empty journal says so.
The raw entries, with all their numbers, are under Details (pro).

Learn more: glossary terms *skipped*, *hold*, *freeze*, *shed*, *kill switch*; OptionStrategy.md section 9.

## Account

The account as Deribit reports it, plus the margin policy each bot applies.
Figures here are Deribit's; the monitor does not recompute them.

**Account totals**: the margin model, whether cross collateral is on, and equity, margin balance, initial margin (IM) and maintenance margin (MM) in USD, with IM and MM bars.
A bar turns amber from half of its limit and red from four fifths.
Deribit liquidates positions when MM reaches 100 %.
Then one block per asset: balance, equity, available, withdrawable and reserved.

**Margin policy per bot**:
- IM used against the active limit, and why that limit applies (the DVOL band, or a negative gamma regime).
- MM used against its limit.
- Whether new entries are allowed or frozen, with the reason.
- Any pending limit change with its countdown, for example "1 of 2 daily closes".

**The Rebalance button** resizes the positions towards the current limit.
A dry run shows the plan and sends nothing.
A real run asks for confirmation, and only a manager or an admin may run it.
When IM is over the limit by 1.5 points or less and the limit has not changed, the plan buys nothing back: that is market drift, and the positions are shown as kept.
Further over, it buys back toward the limit as before.
<!-- guide: route:POST /api/bots/[bot]/rebalance -->

**Accounts you can act on** says which exchange accounts you may close or rebalance on, so a refusal is no surprise.
- An admin sees "All accounts."
- A manager an admin has linked to some accounts sees those accounts, then "Actions on any other account are refused. An admin changes this on the Users page."
- A manager with no link sees "All accounts (no links set)."
- A user sees "You can look, not change. Ask a manager or an admin."
If your accounts cannot be read, the card says "We could not read your accounts. Try again." and lists none; the Try again button reads them once more.
The card shows account names and ids only, never a key or a password.

**Futures hedge (experiment, testnet)**: one card per bot.
Off by default; it runs one of two methods, and the card, its tip and the switch window describe the one that runs.
With the delta method on, the GEX shed keeps its legs and the bot trades the coin's perpetual future to hold the book's direction (delta) near zero.
The delta card shows the options' delta, the perpetual and the net delta, how many hedge orders went out in the last hour, and the comparison with the shed since the experiment started: positive when the hedge did better, negative (in red, with its minus sign) when the shed did.
With the breakout method on, the GEX shed still buys back the threatened side and the perpetual holds half the margin balance long or short by the daily swing breakouts.
The breakout card shows a *Breakout side* line: what the perpetual holds now and why, what flips or closes it, and its risk, a large one-way position that loses if the price turns; it has no net-delta target, band or comparison with the shed.
The switch window names the method that will run and its risk above the confirm button; with the breakout method, switching off gives no shed warning, because the shed already acts.
The comparison is an estimate: the side that is not trading is followed on paper.
On testnet the comparison is priced at the index: fills and marks at the index price, funding left out, because the testnet perpetual trades about 3.5 % from the index; the card says "benchmark priced at the index (testnet)".
If the hedge cannot trade, the GEX shed works as usual until it can, so the book is never left with neither; the card shows "Not holding" with the reason.
When the exchange will not take its orders for a reason a retry cannot cure, such as scheduled maintenance or too few funds, the card shows "Paused" with the reason: no hedge orders are sent, the bot looks again every 10 minutes and resumes by itself.
Only an admin may switch it.
A SOL or XRP bot, whose options are settled in USDC, starts with the hedge on: at its first start on testnet the bot switches it on by itself, and the card and the journal name "first start" as who switched it.
Once an admin switches it off, it stays off after a restart.
Its perpetual is the coin's USDC perpetual, such as SOL_USDC-PERPETUAL: its size is in the coin (for example 2.8 SOL) and is shown in USD at its average price, and its orders are whole steps of the exchange's minimum size.
Its results, fees and funding are paid in USDC, and the card shows them in USDC; its deltas and its band stay quantities of the coin.
Switching off first shows what it would do: the perpetual bought back or sold at market with its result and fee, the delta and the margin before and after, and what a 5 % or 10 % move would cost the options without the hedge.
If that preview cannot be read, the window says so and the admin can still switch off.
If the perpetual cannot be closed, the experiment stays on.
The kill switch closes the perpetual too, but only the size the bot itself holds: a perpetual beyond that, such as one held by hand, stays open for you to close, and the journal says so (`perp_left_open`).
Without a hedge position the kill switch sends no futures order.
The hedge's perpetual is the bot's own position, so "Not managed by the bot" does not list it: only the part beyond what the bot holds.
The hedge also shows on Overview, Positions and Details (pro).
The terms on the card have a plain-words tip each, in the help: coin delta, perpetual, inverse perpetual, hedge band, hedge vs shed, hedge unavailable and kill switch perpetual.
A hedge band is how far the coin delta may drift from zero before the hedge trades: 5 % of the margin balance.
<!-- guide: route:POST /api/bots/[bot]/hedge -->

**Not managed by the bot** lists any other position on the account, for example one bought by hand.
No bot trades these, but they use margin, so they are shown.

**Privacy** has your usage analytics switch, showing your answer (Yes, No or Not asked yet).
Switching it off stops collection at once, and events already stored stay until you delete your account.
It also has your switch for the monthly question in the assistant.
It is off after you choose "Don't ask me again"; turn it back on here.

**When something looks wrong**:
- "IM over limit since …" means margin used is above the limit.
  The bot only warns; it sells and buys nothing to correct it by itself.
- "Frozen" means new risk waits for a limit change to be confirmed on daily closes.
  Exits and repairs continue.
- STALE or a failed poll means the figures are old.

Learn more: glossary terms *margin*, *IM limit*, *MM limit*, *freeze*, *rebalance*, *IM over limit*; OptionStrategy.md section 8.

## Details (pro)

The numbers page for an active trader.
Figures come first and graphics are small.
All figures are in coin first, with USD smaller beside them.

**The top line** counts bots online, orders sent and filled, closes and entries skipped, since a date.
The **section bar** jumps to Positions, Missing legs, Trades, Working orders and Not managed, and to Futures hedge while one is shown.
A section is amber when it needs attention.

**Futures hedge**, under Open positions, while a hedge is on or a position is left open: one row per bot with the perpetual's position, its delta and the net delta, average and mark, unrealised, realised less fees, and funding ("left out on testnet" when the benchmark is priced at the index).
With the delta method the row says how close the hedge holds the delta; with the breakout method it says "breakout short" or "breakout long", the target as a share of the margin balance, and that the GEX shed still acts, with no band.
It also says how many orders went out in the last hour, and links to the switch on Account.
A row whose perpetual was not read for two cycles is dimmed with its age; a perpetual not read since the bot started reads "side unknown", never flat.

**Open positions**: one line per leg, grouped by strangle.
Columns include quantity, entry and mark prices, *premium kept*, profit and loss, *Position Δ*, *|Δ| per contract → exit* (amber from 80 % of the threshold), distance out of the money, the stop level and the greeks.
*Position Δ*: the delta of what you hold (one contract's Δ × the size, sign of the short), in coin, then in USD for a +1 % move.
The legs add up to the strangle, the strangles to the book; the foot rows add the futures hedge.
Example: a put at Δ −0.227, 0.2 sold, is +0.045 BTC; with a call at Δ +0.088, 0.2 sold (−0.018 BTC), the strangle's net is +0.028 BTC.
*|Δ| per contract → exit* is one contract's delta, the number the delta exit checks — don't add it up.
Under the last strangle of each bot, *All options* sums its position Δ, and while a futures hedge is shown, *Futures hedge* gives the perpetual's delta and *Book* the two together.
With the delta method the Book row's note gives the coin delta the hedge holds flat, which also counts the options' own value moving with the price, and whether it is inside the hedge band.
With the breakout method the note says the hedge is a breakout hedge, not held flat: the Book's delta includes a one-way position by design.
*Close…* appears only where the manual-close rule allows it: a leg on the side the confirmed regime blocks.

*Opened* is when the bot sold the leg, with its age.
A roll or a repair opens a new leg on another strike, so a leg that showed a large gain can be replaced by one that starts a little negative: the opening fees and the spread come first, and time decay earns them back.
<!-- guide: route:POST /api/bots/[bot]/close -->

**Missing legs**: one row for each one-legged strangle.
It shows who holds the repair (a stop, a GEX shed, the regime side, or "close only": not sold again on that expiry), the market now and when the hold ends.

**Trades and results**: realised profit and loss per coin, the win rate, average win against average loss, results by exit reason and by slot, and one line per trade.
A caret opens the rule and its numbers.
*Why?* on a row asks the assistant to explain it.

**Working orders**: orders still resting, with fill progress and time left before the fill timeout.

**When something looks wrong**: a working order past its fill timeout, or a position no bot manages, turns its section amber.
A loss is red and is never hidden.

Learn more: glossary terms *premium kept*, *delta exit*, *stop hold*, *working order*, *win rate*, *avg win*, *avg loss*; OptionStrategy.md sections 4, 6 and 9.

## The assistant

The **Ask** button at the bottom right of every page opens a panel.
You write a question; it answers from the published help (the strategy guide, this guide, the settings reference, the settings' tips and the glossary) and from the bot's journal of the last seven days.

**How to read an answer**: each answer lists its sources as chips.
A chip opens the document section, the glossary term or the trade in Details (pro).
Check the source: answers can be wrong.
The line under the answer says whether it came from the help, from your journal, or was refused.
Ask what a setting does, such as "what does the repair cooldown do?", and the answer uses the words of that setting's tip, with a chip named "Tip: repair cooldown".

**Short follow-ups**: after an answer you can ask a short follow-up in your own words, such as "and why 72 hours?" after "what does the repair cooldown do?", or "and for the whole month?" after "how did I do this week?".
The assistant uses the words of your previous question in this tab to find the sources, never its earlier answer, and the follow-up counts as a question in your hourly limit.
A follow-up with no question before it, such as "and for ETH?" as the first question, gets "I don't know": ask the whole question instead.
Advice is still refused, so "so should I turn it on?" after an answer gets the refusal.

**What it will not do**: it gives no advice and no forecasts.
It says "I don't know" when the sources do not cover the question.
A question about money or timing, such as "should I close this?" or "where will the price go?", is refused.
It answers in its own words and never just sends you to read a document.
When it cannot back an answer with the bot's records and the help, it says it couldn't confirm an answer and won't guess.
It answers in English, whatever language you write in: its checks for advice and forecasts read English only, so an answer in another language is never shown.

**How did I do this week or this month?**: ask about your results, such as "how did I do this month?", "what was my worst week?" or "did I beat just holding my coin?", and the answer reads the bot's figures for the last 7 and 30 days.
They are net P&L after fees in coin and in USD, the return on the account, what holding the coin did over the same days, the largest fall and the worst week with its dates.
Its chip names the window, and the answer says whether the figures are testnet or live.
For a SOL or XRP bot every amount is in USDC, not in SOL or XRP, and the answer compares the bot with holding the coin in USD only.
A loss is shown with its minus sign, in the same words as a gain.
A figure the bot could not measure, such as the return when no balance was recorded, is called unknown with the reason; days with no records are named, never filled in.
These are past results: a question about future results, such as "will I make money next month?", is refused.

**Why is nothing open, or why is my margin unused?**: ask, such as "why is nothing open right now?" or "why isn't it opening more trades?", and the answer reads the bot's book as it is now.
It says whether the bot may open trades and, if not, why: waiting for a fresh reading of the market makers' positioning (GEX), new trades frozen by the margin policy, or the kill switch.
It gives the margin in use against its limit as percentages, how many slots hold a strangle, the latest reason each empty slot recorded, and a repair held for its cooldown.
When every slot is full and the margin is near its limit, it says so; whether to change a limit is your decision, and the assistant does not advise it.
When the bot does not answer, the reason is called unknown, never guessed.

**What is the futures hedge doing, and why did it trade the perpetual?**: ask, such as "what is the hedge doing?" or "why did it sell the perpetual?", and the answer reads the bot's hedge as it is now.
It says whether the hedge is on, off or cannot trade, and why: no futures connection, the exchange refusing its orders, a book holding one side only, or the kill switch.
It gives the perpetual's side and size as a percentage of the margin balance and the newest hedge order with its reason, in the words of the method that sent it.
With the delta method it adds the book's coin delta against its band, and an order's reason is such as a sale of the perpetual to bring the delta back inside its band.
With the breakout method there is no band, and an order's reason is to follow the daily breakout signal (a side or nothing); the rest of that answer is below.
It also says how many days the trial has run and whether it needs more days or has not started, with its risks; whether to switch the hedge on is your decision, and the assistant does not advise it or predict its result.
With the breakout method on, the answer is different: it gives the daily breakout signal and the side the perpetual holds (or that it holds nothing until the next breakout, or that it is not holding the signal's side and why), and its size as a percentage of the margin balance.
It names the market price levels the rule watches, the swing lines that flip or open it, its stops and a breakout waiting for confirmation, as what would change it, never as a forecast of the price.
It says the GEX shed still buys back a threatened side of the options, and gives no coin delta, band or trial verdict, which belong to the delta method only.
Percentages only, never an amount; when the bot does not answer, the hedge is called unknown.

**What could I lose right now?**: ask, such as "what is the worst case now?" or "what happens on a bad day?", and the answer gives the bot's own modelled one-day moves, the same as its page.
For each move (a fall or a rise of 2 or 3 times a typical day's swing, and no move) it gives the move of the coin's price and the book's result as a percentage of equity, with the DVOL the model used.
It says this is a model of one day, not a limit and not a forecast: a larger move can lose more.
With a perpetual open it gives the figures with it and the options alone.
For a SOL or XRP bot it gives the moves but not yet the result as a share of the account; the page shows the results in USDC.
When the bot holds nothing it says there is no open position, never a 0 % loss; when the model cannot be computed it says why; when the bot does not answer, the figures are called unknown.
Percentages only, never an amount; its source link opens that page, and whether a loss will happen, or what to do about it, is still refused.

**Why?** buttons on trade rows (Details and Activity) ask for the reason behind one trade, using the facts the journal recorded for it: the rule, its numbers, the instrument, the time and the market then.

**A question from the team**: about once a month, a "1" on the Ask button means one optional question is waiting: how likely you are to recommend the monitor, from 0 to 10.
A score of 9 or 10 asks what we do best; 0 to 8 asks what to improve first.
A comment is optional and stays private with your account.
"Not now" or × closes it until next month; "Don't ask me again" turns it off (Account, Privacy turns it back on).
It appears only if you said yes to usage analytics, and never in your first 14 days.
The assistant works the same whether you answer or not.

**Limits and flags**: each person has a number of questions an hour, shown under the box.
*Flag* marks an answer for review.
Questions and answers are logged for review, never the account's keys.
<!-- guide: route:POST /api/assistant, route:POST /api/assistant/flag -->

**Did this help?**: under an answer, *Helped* and *Didn't help* tell the team whether it solved your question, in one click and without writing anything.
The choice can be changed once.
*Didn't help* also offers *Report it as wrong*, which flags the answer; nothing is flagged unless you press it.
The buttons appear only under an answer, not under "I don't know", a refusal, the safe fallback reply or a request draft.
Your choice is your opinion of the answer, not a check of whether it was correct; the weekly review counts the choices, never your question.
<!-- guide: route:POST /api/assistant/feedback -->

**How to report a bug or ask for a feature**: describe it in the Ask box with what you saw, where (the page, the bot and the time) and the evidence (a number, a journal entry or the steps to see it again).
When something is missing, the assistant lists what to add.
When it has enough, it shows a draft request, a bug or an enhancement.
Nothing is sent until you press *Send for review*; *Edit* changes any field and *Discard* drops it.
A sent request goes to a private review queue, not to the public repository, and amounts, account details and personal data are removed before anything is made public.
Each person may send 10 requests a day.

**My requests**: the tab in the Ask panel lists the requests you sent, newest first, with their status (In review, Filed, Fixed, Not planned, Not a bug, Duplicate or Needs info) and the team's note.
You see only your own.
A request close to an existing ticket or to an earlier request becomes Duplicate, and the note names it.
One with no journal entry or P&L point cited and fewer than two steps comes back as Needs info, and the note says what is missing.
One the help already explains becomes Not a bug.
An accepted one becomes Filed, with a link to its public issue, which carries the request's id and never your name.
<!-- guide: route:POST /api/assistant/requests -->

**When something looks wrong**: a dimmed Ask button means the assistant is off or not set up; hover for the reason.
"Retry" appears when a request failed.

Learn more: OptionStrategy.md section 12; the glossary.
Features that are not menu pages (the survey, sign-in, consent, roles, environments, videos and the admin pages) are described in the sections below.

## The monthly survey

<!-- guide: survey:nps, route:POST /api/survey, route:POST /api/survey/nps -->

The survey is one optional question in the Ask panel: how likely you are to recommend the monitor, from 0 to 10.
This is the NPS survey.

**How to answer the NPS survey**: when it is due, a "1" shows on the Ask button.
Open Ask and the question is the first card.
Pick a number from 0 to 10.
A score of 9 or 10 then asks what we do best.
A score of 0 to 8 asks what to improve first.
Choose from the short list of reasons and add a comment if you want; the comment is optional and stays private with your account.
The answer never includes amounts.

**How to skip the survey**: "Not now" or × closes it until next month.
"Don't ask me again" turns it off.
Account, Privacy has a switch that turns it back on.
The assistant works the same whether you answer or not.

**Do I have to answer the survey?** No. The survey is optional, and skipping it is one click.
Answering or skipping changes nothing else in the monitor, and nothing in what the bots do.
Whether to answer is your choice.

**Is my survey answer in the audit trail?** Only the fact that you answered, and which survey, with your username and the time.
Your score, reasons and comment are not in it.
Turning the survey off or back on is recorded the same way.

**How long is my survey comment kept?** At most 24 months.
Once a day the monitor erases every comment older than that; your score and the reasons you picked stay.
Deleting your account erases the comment at once.

**When it shows**: at most once every 30 days, counted from the day it was shown, answered or not.
It shows only when you said yes to usage analytics, only after your account is 14 days old and you have signed in at least 3 times, and not while a bot's last 7 days is a net loss or cannot be read.

**Can I open the survey myself?** No. You cannot trigger it on demand: it appears once every 30 days when you have agreed to analytics.
When it is due you can still answer it in the Ask panel, or skip it.

Learn more: "Analytics and your consent" and "The assistant" in this guide.

## The four answers questions

<!-- guide: survey:answers, route:POST /api/survey/answers -->

The four answers questions are two optional questions in the Ask panel: what you came to check today, and what was hardest to find.
Each offers the same five choices: what it holds, making or losing, the worst case, why the last trade, or none of these.

**How to answer the four answers questions**: when they are due, a "1" shows on the Ask button.
Open Ask and the questions are the first card.
Pick one choice for either question, or for both, and press Send.
You can leave one blank.
There is no text box, and the answer never includes amounts.

**How to skip the four answers questions**: "Not now" or × closes the card.
Closing the Ask panel without answering skips it too.
It is not asked again for 30 days.

**When the four answers questions show**: at most once every 30 days, counted from the day they were shown, answered or not.
They show only when you said yes to usage analytics, only after your account is 14 days old and you have signed in at least 3 times.
They never show in the same session as the monthly survey, nor within 7 days after it.
Once shown on one device or tab, they do not show on another.

Learn more: "The monthly survey" and "Analytics and your consent" in this guide.

## Sign-in and password

<!-- guide: screen:login, route:POST /api/auth/login, route:POST /api/auth/logout, route:POST /api/auth/refresh, route:POST /api/auth/password, route:POST /api/auth/reset -->

You sign in at the sign-in page with a username and password.
Every page and every part of the monitor needs a signed-in session; without one you are sent to the sign-in page.
A session is kept alive while you use the monitor and ends after 14 days or when you sign out.
It also ends by itself when nobody uses it for a while: after 12 hours for an admin, after 14 days for a manager or a user.
Then the sign-in page says so, for example "You were signed out because the session was not used for 12 hours.", so a browser an admin forgot open cannot close positions or change users.

**How to change your password**: choose Change password in the account menu.
Enter the current password and the new one twice.
The new one must differ from the current one and be at least 12 characters.
Your sessions on other devices end when you change it.

**Which passwords are refused**: besides the 12 characters, a new password is refused when it is too common or contains your username, and the form says which.
Too common means it is on a list of about 1,000 common passwords, even with capitals, with look-alikes such as p@ssw0rd, or with digits or symbols added before or after.
The rule applies to a new user, a password change and both kinds of reset.
A password you already have keeps working, and a refused password on a reset link leaves the link usable.

**Locked after wrong passwords**: 5 wrong passwords in 15 minutes lock your username for 15 minutes.
Wait, or ask an admin to unlock it on the Users page; then you can sign in at once with your password.

**How to reset a forgotten password**: ask an admin.
An admin issues a single-use reset link on the Users page.
Open the link, choose a new password and sign in with it.
The link works once and then stops working.

**Signed out everywhere**: a password change, a password reset, a role change or the deletion of your account signs you out on every device.
Sign in again to continue.

Learn more: "Roles" in this guide.

## Active sessions

<!-- guide: route:DELETE /api/auth/sessions/[id] -->

Active sessions lists every browser where you are signed in to the monitor, whatever your role. You can sign out the ones you don't recognise, such as a lost phone or a shared computer, without changing your password.

**How to see where I am signed in**: choose Active sessions in the account menu. Each row shows the browser, when it signed in and when it was last used. The browser you are using is marked This browser. No address is kept or shown.

**When did I last sign in, and did someone try my password?** The first line of Active sessions shows your previous sign-in and how many wrong passwords were typed for your username since.
For example "Last sign-in:" with its date and time, then "3 wrong-password attempts since."
On your first sign-in it reads "This is your first sign-in." and shows no count.
The count starts again from 0 each time you sign in.
If your username is locked after too many wrong passwords, it says until when.

**Not you?** If that sign-in or those attempts were not you, choose Change your password in the same window, then sign out the browsers you don't recognise.
Only you see this line; it never shows an address.

**Changes to your account**: below that line, Active sessions lists what someone else changed on your account since your previous sign-in.
That is a password reset by an admin or with a reset link, a role change, or all your sessions signed out.
Opening the window marks these items read in the bell.

**How to sign out another device**: choose Sign out on its row. From that moment the browser can no longer change anything, and it goes to the sign-in page within 15 minutes, when its sign-in renews and fails. Until then it can still read pages.

**Signing out this browser**: use Sign out in the account menu. Active sessions does not sign out the browser you are using.

Learn more: "Sign-in and password" in this guide.

## Download my data

You can download a copy of what the monitor keeps about you, whatever your role, without asking an admin.

**How to download my data**: choose Download my data in the account menu. The window says what the file holds. Choose Download the file and your browser saves one JSON file.

**What the file holds**: your account details, your analytics choice, the browsers where you are signed in, your survey answers with any text you wrote, your usage events and the audit lines of what you did. It holds only your own data. It holds no password, no password hash, no sign-in token and no address. Audit lines where an admin acted on your account are not in it yet.

**When a part is missing**: if the monitor cannot read one part, the file still holds the others and names that part unavailable, with the reason.

**How often**: you can download it 3 times an hour. A 4th try says how many minutes to wait.

**Keeping it safe**: the file is yours. It shows how and when you used the monitor, so keep it somewhere safe. Each download is recorded in the audit trail with how many items each part held, never what they say.

Learn more: "Active sessions" and "Deleting your account" in this guide.

## Deleting your account

<!-- guide: survey:exit, route:DELETE /api/auth/account -->

You can delete your own monitor account at any time, whatever your role.

**How to delete my account**: choose Delete my account in the account menu.
The first screen says what is deleted: your sign-in, your usage analytics events and your survey answers, with any text you wrote.
It cannot be undone.
Press Continue, then Delete my account.

**What deleting my account does not touch**: your exchange accounts and funds.
The bots keep trading, and deposits and withdrawals stay on the exchange.

**The question before you go**: below the delete button, one optional question asks the main reason you leave.
Pick a reason, or Other with a few words if you want.
Skip and delete, or ×, deletes the account at once without an answer; so does Delete my account with nothing picked.
The answer is kept only if you said yes to usage analytics, and it is deleted with your account.
Where the team has switched on the anonymous count of leaving reasons, the reason you picked first adds one to a count per week and reason, with no name, account or text, so the team can see why people leave; with Skip, or without a yes to analytics, nothing is counted.
Escape or Back returns to the first screen without deleting.
The question is optional: skipping it is one click and never stops you leaving.

**Why can't I delete my account as an admin?** The monitor always keeps one admin.
If you are the only admin, make another person an admin on the Users page first, then delete your account.

Learn more: "Analytics and your consent" in this guide.

## Roles

There are three roles.
A **user** may see every page.
A **manager** may do what a user does and also close a leg by hand and rebalance by hand, including the dry run.
An **admin** may do what a manager does and also use the admin pages: Users, Audit and Analytics.
Only an admin may export the audit trail.

**Who can rebalance?** Managers and admins.
Closing a leg by hand is the same.
A user may still see the buttons, but the monitor refuses the action and the bot receives nothing.
The role is checked each time you act, so a role change takes effect at once.

**Is every action checked and recorded?** Yes.
Every action that changes something is checked on the server against your role, whatever the page shows: the wrong role is refused and nothing changes.
An allowed action is recorded in the audit trail with your username, the action and the time.

**Can I check a setting value before a comparison run?** Managers and admins can.
The monitor says whether the value is inside the range the bot accepts and, if not, which rule it breaks in plain words.
Rules that depend on a whole list, such as the margin bands' "the lowest band starts at 0", are listed and said not checked, because one value does not show which band it replaces.
It also says whether the setting is a core policy, where a new default needs the product owner, what the setting does to risk and income, and its current value.
The check changes nothing: no config file or bot setting is touched.
No screen shows it yet.

<!-- guide: route:POST /api/lab/validate -->

**Can I ask for a comparison run of a setting I am thinking of changing?** Managers and admins can.
You send one or more proposed values, and each one is checked first in the same way.
If a value breaks a rule, the monitor gives the reason and nothing is queued.
A valid request waits in a queue with the status queued, and the audit trail records your username.
A runner takes one request at a time and compares the bot's current settings with yours on the last seven days of past data, and also tries each number you changed a little higher and a little lower.
The status then goes to running, and then to done, or to failed with a short reason.
A request that has not run within a day is marked expired.
You may have three requests waiting or running at a time.
A finished run appears in the list of runs, in percentages only, labelled "backtested, not a forecast".
After the seven days, the runner also looks back over the last 12 whole weeks, one week at a time, so one calm week does not decide a change.
This 12-week history says in how many weeks your setting did better, worse or the same, and the worst week and largest drop of each setting.
A week with no data is named and never counted as a tie or a zero: with recorded market data for only 2 of the 12 weeks, the replay says 2 of 12.
While the history is being computed, which can take up to an hour, the run is already done and the preview says the history is still being computed.
If the history could not run, the run is still done and the preview says the 12-week history was not run, with the reason.
The history is shown beside the seven-day numbers and does not change what may be confirmed.
The request changes nothing: no config file or bot setting is touched, and a change takes effect only after a manager confirms it.
No screen shows it yet.

<!-- guide: route:POST /api/lab/requests -->

**Can I see what confirming a comparison run would change?** Managers and admins can ask for a preview of a finished run.
It shows each setting with its current value and the proposed one, the account, your username and the run's numbers, labelled "backtested, not a forecast", with any fragile spots the run found.
If the setting is a core policy, the preview says a product owner must approve it.
If the run is more than seven days old, or the value it started from is no longer the account's, the preview says the run is stale.
In both cases, or when the run has no numbers for the proposed value, it cannot be confirmed, and the preview says why.
The preview also shows how many of the run's 7 days the replay on recorded market data covered.
A run whose replay covered fewer than 4 of the 7 days cannot be confirmed either: the preview says the replay covered too few days and gives no confirm token.
A run made before the lab counted those days says "coverage unknown" and gives no confirm token; ask for a new comparison run to confirm the change.
The run and its preview also show the stress test: five standard shocks, such as a crash or a rally of about 30 % in two weeks, played on the account's captured order book.
For each shock they show the return, the lowest equity and the highest maintenance margin of the current and of the proposed settings, in percent, and the time the book was captured.
Some settings, such as the repair cool-down, are not part of the stress test: the preview names them and says the stress figures cannot show their change, so two equal rows do not mean no extra risk.
If no captured order book was found, the stress test says it did not run and shows no figure; a shock that failed for one setting shows only the other.
A run for a SOL or XRP bot shows no stress figure: the shocks are checked only for options settled in the coin (BTC and ETH), not yet for options settled in USDC, and the run says so in one sentence.
The stress figures are shown beside the others and do not change what may be confirmed.
The fragile spots are counted across every setting that was checked, and each one is named.
A setting that was not checked is named with the reason: a choice or an on/off setting has no "a little higher" to try, a check that ran out of its 20-minute time limit is not checked, and neither is a number with no value 10 % or 20 % away to try (a proposed 0, for example).
Nor is a number whose runs gave no backtest or replay figures for two values to compare (no data for the week, or every run failed).
Not checked never means no fragile spot: nothing is known about that setting either way.
The fragility check is shown beside the other figures and does not change what may be confirmed.
The preview also says whether you may confirm it for this account, before you click: a manager linked only to other accounts sees why not, and gets no confirm token.
The audit trail records one line with your username, the account, the run and both values.
The preview changes nothing: no config file or bot setting is touched.
No screen shows it yet.

**What happens when I confirm a change from a comparison run?** Managers and admins can confirm a change the preview said may be confirmed, with the preview's confirm token.
The token works once, only for you, only for that run and those values, and for at most 15 minutes; after that, open the preview again.
The monitor checks everything again when you confirm: your role, the value's range, whether the run is finished and still current, and whether the setting is a core policy.
A manager linked to some accounts is refused on a run for a bot of another account.
A core policy is refused: a new default needs the product owner, not a manager's confirm.
A confirmed change is recorded, and the audit trail records one line with your username, the account, the run, the old and the new value.
The answer repeats that the result was backtested, not a forecast, and shows the risks next to it: the worst week, the largest drawdown and the fees in percent, any fragile spots, and each setting that was not checked for them.
Confirming records the change only: nothing is applied to a running bot, no config file is written and no order is placed.
A recorded change reaches the bot only through a reviewed pull request: the lab never applies it by itself.
No screen shows it yet.

<!-- guide: route:POST /api/lab/runs/[id]/apply -->

**Can I decide to leave a setting as it is after a comparison run?** Yes: managers and admins can drop a finished run's proposal instead of confirming it.
The monitor records that decision once, so the lab counts the runs that end in a decision, not only the confirmed changes.
The same role and account checks as a confirm apply.
A dropped proposal can no longer be confirmed, and a confirmed change cannot be dropped.
The audit trail records one line with your username, the account and the run; the drop itself keeps only a short code for you, never a setting value or an amount.
Dropping changes nothing: no config file is written, no bot is restarted and no order is placed.
No screen shows it yet.

<!-- guide: route:POST /api/lab/runs/[id]/drop -->

**Can the assistant tell me what a comparison run showed?** Managers and admins can ask it, for example "what did my last comparison show?".
It answers from the lab's latest runs: the return, the worst week, the drawdown and the fees of the current and the proposed settings, in percentages only, labelled backtested, with the worst week and the drawdown beside each return, and it names the run it read.
A request still queued or running, or one that failed or expired, is answered with its status and its reason; with no run at all the answer is that it is unknown.
The written analysis of a run is not available yet, so the assistant does not quote it.
It does not advise whether to apply a change.
A user who asks gets no run figure.

**Can the assistant tell me what my role lets me do, and why I cannot do something?** Yes: ask it, for example "why can't I close this position?" or "what can I do with my role?".
It answers from your own role only: what your role may see and do, and, for something it may not do, which roles may and that an admin can give you another role on the Users page.
A manager linked to some accounts is told that their actions on a bot apply only to the accounts they are linked to, and which ones.
It reads nothing about anyone else: no other person's name, email or role reaches the answer.
It never changes a role, a link or a setting, and never says how to get around a refusal.
A vague message such as "it does not work" gets a question back about what you tried and where.

Each environment has its own people and roles.

Learn more: "Sign-in and password" and "For admins" in this guide.

## The lab follow-up

**What is the lab follow-up?** After a change confirmed from a comparison run reaches the bot, the lab follow-up puts the run's backtested numbers beside what the bot realised in the days after.
It shows the return, the worst week, the largest drawdown and the fees in percent of equity, labelled "backtested, not a forecast" and "realised, one short window", and the gap between them in percentage points.
It names the settings that changed, never their values or an amount.
The window is 7 days from the day the change reached the bot.
It is read-only: it changes no setting and places no order.
No screen shows it yet.
The assistant explains how to read a follow-up; it does not read your follow-up's numbers, which belong to the Lab page.

**Why did my applied change do worse than its backtest?** A backtest replays recorded market history: it is not a forecast.
The realised window is short, so luck matters: one week of live trading can differ from the backtest by chance alone.
Fees, fills and the market of that week differ from the replay.
A gap between the two is a comparison, not a verdict on the change.
A realised worst week or drawdown deeper than the backtest's is flagged in words.
Every follow-up ends with the line that a single week is not evidence; the lab is judged after several recorded changes.

**What does "too early to judge" mean?** The window is not over: fewer than 7 whole UTC days have passed since the change reached the bot.
No gap is shown until it is over.

**What does "no data" mean?** No P&L point exists in the window, so there is nothing to compare.
No gap is shown either.

**How does a confirmed change reach the bot?** The lab never applies a change by itself.
A recorded change reaches the bot only through a reviewed pull request that changes the setting in the config files.
A person's merge is the approval, and the usual deploy restarts the bot with the new setting.

## Analytics and your consent

<!-- guide: route:POST /api/consent, route:POST /api/events -->

The monitor collects usage analytics only if you say yes.
Your answer is stored with your account.
Until you answer, or if you say no, nothing is collected.

**What the monitor collects about me**: which pages and features are used and how (for example that a help video was played), under a random session code.
Events outside a fixed list are refused.
**What it does not collect**: no keys, no passwords, no amounts, no positions, no orders and no text you type in the assistant.

**The consent question**: the first time you sign in, a card above the page asks once whether the monitor may record how you use it.
Yes and No look the same and nothing is chosen for you.
The card has no close button: an answer closes it, and it does not come back.
It never covers the page, and nothing is sent until you say yes.
If your answer could not be saved, the card says "Not saved" and offers Try again.

**How to say yes or no**: on that card, or at any time in Account, Privacy, where the usage analytics switch shows your answer (Yes, No or Not asked yet).
Saying no stops collection at once.
Every change of your answer is recorded in the audit trail.

**What saying no changes**: no usage events are recorded, and the monthly survey and the four answers questions do not show.
No feature is hidden: every page, the assistant, the bell and the bots work the same.
You can change your answer at any time in Account, Privacy.

**What happens to events already stored**: they stay until you ask for their deletion.
Deleting your account deletes them (Delete my account in the account menu); an admin can also delete them on request.

Learn more: "The monthly survey" in this guide.

## Which environment you are looking at

Each environment is a separate monitor with its own bot, Deribit account, people and passwords.
The header shows which one you are in.
**Stable** is the release track, where a tagged version runs. **mvp** runs the newest version of the code, where changes are tried first.
A **testnet** label means the bot trades on Deribit's test exchange with test money, not real capital.
Numbers from the two environments are never added together.

Learn more: OptionStrategy.md section 12.

## SOL and XRP bots

The mvp monitor also shows a SOL and an XRP bot, beside BTC and ETH, as two more chips in the coin selector; every page that lists bots lists them too.
They trade options on Deribit's test exchange with test money: 5,000 USDC each, on an account of their own.
Their options are settled in USDC, so every amount they show — premium, fees, profit and loss, margin, worst case — is in **USDC**, not in SOL or XRP.
A BTC or ETH bot still shows its amounts in its own coin with a USD figure beside them; USDC is already dollars, so a SOL or XRP amount has no USD copy beside it.
The worst case of a SOL or XRP bot shows its loss in USDC but not yet its share of the account.
Each order is whole contracts: 10 SOL or 1,000 XRP.
They sell a strangle about 15 and about 30 days out on SOL, about 30 and about 50 days out on XRP, and their futures hedge is on from the first start (Positions shows the perpetual).
For their first 90 days the margin limit stays at the lowest band, because these coins have no volatility index and the bot needs 90 days of their own implied volatility to rank it.
The assistant reads their prices as the bot has them: an XRP strike of 2.2 and a spot of 2.1834 keep their decimals, and their volatility is called "chain ATM IV 30d", the coin's own 30-day at-the-money implied volatility, never DVOL.

Learn more: OptionStrategy.md section 3, "SOL and XRP bots".

## How-to videos

Short how-to videos explain one task each: reading the summary card, one position and the worst case, why the last trade, the margin bar, why entries are frozen, closing a leg by hand, previewing a rebalance, and income month by month.
They run 45 to 75 seconds and have captions.
They are planned: none plays in the monitor yet.

Learn more: "The assistant" in this guide.

## For admins

These pages are for the admin role only.
A manager or a user who opens one is refused.

**Users**: lists the people of this environment with role, email, when created and last sign-in.
An admin creates a user (a username of 3 to 64 letters, digits, dots, underscores or hyphens, and a password of at least 12 characters), changes a role, resets a password, issues a single-use reset link, signs a person out everywhere, or deletes a user.
Every change signs that person out everywhere.
There is always at least one admin, and you cannot delete yourself.

**Unused accounts**: each row of the Users page shows when the person last signed in, in your time zone, or "never".
A row with no sign-in for 90 days shows the tag "Unused for 90 days".
A person who never signed in shows "never", and once the account is more than 90 days old also the tag "Never signed in, created N days ago".
The Unused button above the list shows only the tagged rows, in the same order, and its number is how many there are; press it again to see everyone.
The tag changes nothing by itself: the person keeps their role, sessions and password, and can still sign in.
To remove an account nobody uses, delete it or lower its role with the row's own buttons, as for any change.
The 90 days are fixed, not a setting.
<!-- guide: page:/admin/users, route:POST /api/admin/users, route:PATCH /api/admin/users/[id], route:DELETE /api/admin/users/[id], route:POST /api/admin/users/[id]/password, route:POST /api/admin/users/[id]/reset-link, route:POST /api/admin/users/[id]/signout -->

**Unlock a locked username**: after 5 wrong passwords in 15 minutes a username is locked for 15 minutes.
The person's row on the Users page then shows "Locked until" and the time, and an Unlock button.
Unlock asks you to confirm: they can sign in again now, and their failed attempts are forgotten.
If you think someone else is guessing the password, reset it instead.
Unlock does not sign the person out or in, and does not change their password.
Each unlock is recorded in the audit trail with your username and the person's, never any password.
<!-- guide: route:POST /api/admin/users/[id]/unlock -->

**Accounts a manager manages**: the Accounts column of the Users page says what each person may act on.
An admin acts on every account, and a user on none.
A manager with no linked account acts on every account of this environment, as before.
Edit accounts on a manager's row lists the accounts of the account registry with a box each; tick the ones the manager manages, read what follows, then Save accounts.
From then on the monitor refuses that manager's close, rebalance or confirm of a lab run on a bot of any other account, and says which account they do not manage; the bot receives nothing.
Untick every box to give the manager every account again.
Each account added or removed is recorded in the audit trail with your username, the manager and the account.
Do not link an adviser who is not the account owner until counsel has approved it.
<!-- guide: route:PUT /api/admin/users/[id]/accounts -->

**Audit**: the trail of who did what: sign-ins, user changes, role changes, consent changes, closes and rebalances by hand, and survey answers (which survey only, never the answer).
It is read-only.
<!-- guide: page:/admin/audit -->

**Audit export**: Export CSV, next to the filters, downloads the lines that match the filters you applied, newest first, for example one person's lines for one week.
The columns are time (UTC), person, role, action, target and detail; the chain's fingerprints are left out, as on the page.
A value a spreadsheet would run as a formula starts with an apostrophe, so it is read as text.
One file holds the newest 50,000 lines at most; when there are more, the page says the export was cut, and narrower filters get the older ones.
Only an admin may export, and the file is a copy of personal data, so keep it as carefully as the trail.
Each export is recorded in the trail itself as audit_exported, with your username, the filters and the number of lines, never the lines.
When the monitor keeps its users in memory, the button is disabled because the trail is off.
<!-- guide: route:GET /api/admin/audit/export -->

**Audit chain**: each line of the audit trail carries a fingerprint of the line before it, so a line changed or removed by hand shows.
Under the filters the Audit page says "Chain intact" with how many lines were checked, or "Chain broken at line N" with its time and why: a line before it was removed, reordered or edited, or this line was edited or is damaged.
Check again runs the check once more.
A broken chain hides no line: the trail below still lists every line.
Lines written before the chain began are legacy and are named as not covered.
When the trail grows past its size limit it continues in a new file, and the check and the pages read across both.
Nothing is ever deleted.
The check shows tampering; it cannot stop someone who can rewrite the whole trail.
<!-- guide: route:GET /api/admin/audit/verify -->

**Analytics**: the weekly usage report (Usage), built only from the events of people who said yes.
A Delivery view is not on the page yet.
<!-- guide: page:/admin/analytics, screen:analytics -->

**Stopped coming back** (on Analytics): how many people visited in the 4 weeks before and did not visit this week, by weeks since their last visit and by role.
Counts only, never a name.
When their share rises 20 points or more over the 3 weeks before, the card shows DROP and sits under "Needs your attention".
Under 10 people it gives a small-sample note and no share.
Nobody gone shows "No one stopped coming back".

**Do they come back** (Q2 on Analytics): each group of people who first came in the same week, and the share of them back in each of the 12 weeks after.
A week that has not ended yet shows —, never 0 %.
The Curve column says whether the group's return has levelled off: **flattening** when each of its last 3 weeks is within 5 points of the week before, **falling** when one dropped by more, **rising** when one rose by more.
Under 10 people, or before 4 weeks have ended, it says **too few to judge** and makes no claim.
On a phone the table scrolls sideways inside its card.

**Activation in the first day** (on Analytics): of the people whose first visit fell in a week, how many opened the Overview and then the worst case, a trade's reason, a tip or the assistant within 24 hours of that first visit.
It shows "8 of 12", the share and the median minutes to that answer, for the last 12 weeks.
When the week's share falls 20 points or more under the 3 weeks before, "New people activated in their first day" shows as a DROP under "Needs your attention", with both shares.
Under 10 new people, in the week or in those 3 weeks, it says **too few to judge**, gives no share and raises no alert.
A week with no events is named under the table, never counted as zero.
Only people who said yes to analytics are counted.

**Notification bell** (in Q3 on Analytics): for this week and the 3 before, how many of the week's active people opened the bell, how many followed an item, and the follows by kind (survey, request, bot event, what's new).
Under 10 active people a week shows counts and no share.
A week with no events reads "no events", never 0.
The last line is the share of Needs you items acted on within 7 days, by kind (survey, request needing more): of the people the bell listed such an item in a week, how many followed one of the same kind in those days.
Under 10 people listed it shows counts and no share; a week whose window has not ended reads "not yet", never a low share.
It shows a link between the item and the follow, not proof the item caused it.
A report from before the bell reported listed items says "not measured", never a zero share.
A report written before this was added says it has no bell figures.

**Alerts** (at the top of Analytics, above the cards): three figures compared with the mean of the 4 full weeks before — weekly active people, first-session activation and the Needs you follow rate.
A fall of 30 % or more shows DROP with both figures and the weeks; the bar is an assumption the report states.
Activation is judged a day after its week ends and the Needs you follow rate 7 days after, so they name an earlier week than the report's.
Under 5 people in those weeks, or in the week for a share, it says **too few people to judge** and raises no alert.
A figure that fell the week before and is back inside the bar shows RECOVERED.
While a figure is in DROP, admins also get one item under Needs you in the bell; it clears when the next report recovers.
A report written before this was added says it has no engagement alerts.

Learn more: "Roles" and "Analytics and your consent" in this guide.

## Notifications

<!-- guide: route:POST /api/notifications -->

The **bell** in the menu bar, before your name, lists what happened to your book and your requests, and what waits for you.
On a phone it opens the Notifications page.

**Needs you** (counted on the bell): a short question from the team is waiting, a request you sent needs more from you, or wrong passwords were typed for your username since your previous sign-in.
Their buttons open the question or My requests in the assistant.
The wrong-password item stays until you open Active sessions in the account menu, where you see when you last signed in.

**Changes to your account** (under Needs you): when someone else changes your account, the bell tells you.
That is when an admin resets your password, a reset link sets it, your role changes, or all your sessions are signed out.
Each item says what changed, who did it with their role, and when.
For example: "An admin (ana) reset your password on" a date and time, then "If you did not expect this, tell an admin."
The bell lists up to 5, newest first, made since your previous sign-in.
Changes you make yourself, such as changing your own password, are not listed.
These items stay until you open Active sessions in the account menu, which shows them too.
You only ever see changes to your own account.

**Engagement fell** (admins only, under Needs you): when the latest weekly usage report has a figure in DROP, the bell shows one item naming it, its two figures and the weeks.
"Open Analytics" opens that report; the item clears once a later report is back inside the bar.
Managers and users never see it.

**The number on the bell**: how many items under Needs you you have not read yet.
Above 9 it shows 9+; with nothing unread there is no number.
Updates and What's new are never counted.

**Updates** (listed, never counted): what the bot did to your book on the page's bot (a stop-loss, a delta exit, the kill switch, a sell cancelled because new risk is frozen, initial margin over the limit), each with the journal's plain sentence and *Why?*; the status of your requests (accepted as a public issue, declined with its reason, shipped); and one What's new note per release.
Fills and skips are never notifications.

**What's new**: one short note per release of the monitor, saying what changed.
It sits under Updates, is never counted on the bell, and can be turned off in the settings.

**Reading**: an unread item has a dot and bold text.
Following an item marks it read; "Mark all read" marks the whole list.
Read marks are kept with your account, so your other devices agree.
Items are kept 90 days.

**Settings**: the Notifications page turns each kind of update off or on.
What needs you cannot be turned off; the question from the team has its own "Don't ask me again".
**In the monitor only**: notifications are shown only in the monitor, under the bell.
Nothing is sent by e-mail or to your phone, and nothing is promotional.

**When something looks wrong**: if the bot does not answer, the list says its events could not be read and still shows the rest.
