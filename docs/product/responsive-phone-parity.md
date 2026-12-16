# Phone parity of the monitor (E12, #996)

What the desktop overview shows and does, and where each thing is on a phone (under 640 px).
Generated from `frontend/test/phoneParity.js`: do not edit by hand, regenerate with `UPDATE_PARITY_SHEET=1 npm test -- phone-parity` (from `frontend/`).
`frontend/__tests__/phone-parity.test.jsx` checks every claim against the rendered pages.
This sheet decides nothing: it is for the designer, and each fix waits for the approved prototype (#163).

## The metric

- Desktop items: 63 (29 on the phone overview, 24 elsewhere, 10 missing).
- **Missing on a phone: 10**, of which **risk items: 2** (target after the prototype's stories: 0).
- A risk item is one about a halt, something held back, margin, the worst case, direction, or stale or unread data.
- Source: the inventory; owner: PM.

## Missing on a phone

Risk items first. The options for each: **show** (show it on the phone overview), **link** (link to a page that shows it), **accept** (accept the omission, with the reason).

| Item | Risk | On desktop | Options | Recommendation | Why |
| --- | --- | --- | --- | --- | --- |
| How old the market's gamma reading (GEX) is (`gex-age`) | yes | Bot band badge | show · link · accept | **show** | Without a fresh GEX the bot opens nothing; no phone page says how old the reading is. |
| How far the price is from each strangle's nearest break-even (`break-even-distance`) | yes | Strangle row | show · link · accept | **show** | It is the one number that says how close a strangle is to losing; Positions draws it but never states it. |
| How many positions closed this month (`month-closes`) | no | Note under the month's figure | show · link · accept | **accept** | A count beside a result the phone shows; Details lists every close but does not total the month's. |
| All bots together in dollars (month, open, worst case, net delta) (`totals-usd`) | no | Footer of each money tile | show · link · accept | **accept** | A sum across coins is a reading aid; the phone shows one bot at a time, each with its own dollars. |
| What net delta means (the i button) (`net-delta-tip`) | no | Tile: Net delta | show · link · accept | **accept** | The phone has no Net delta tile; the term is in the glossary and the assistant explains it. |
| P&L chart over time, one per bot in its own coin (`pnl-coin`) | no | P&L, net of fees (Coin) | show · link · accept | **show** | The trend of the result is how a person sees a slow loss; no page draws it in coin. |
| The gamma regime now (POSITIVE or NEGATIVE, confirmed or live) (`regime`) | no | Bot band badge | show · link · accept | **show** | It is why the bot pauses or holds a side back; the phone's chart draws the flip but never says the regime. |
| The trend (bull, bear, neutral) and why (`trend`) | no | Bot band badge and its i button | show · link · accept | **show** | With the regime it decides which side the bot sells; it fits on the market regime card. |
| The numbers behind the last trade's rule (`last-trade-detail`) | no | Inside Why? | show · link · accept | **link** | A trader's detail: the Activity link beside the card is the place for it. |
| On a new bot's first day: the price, its chart and the chart's levels (`first-day-chart`) | no | Bot band, beside the first-day steps | show · link · accept | **show** | A new person sees the steps but not the market the bot is reading; the chart card fits under them. |

## Elsewhere

On another page; taps are counted from the phone overview, through its links or the menu bar.

| Item | Risk | On desktop | Page | Taps | Note |
| --- | --- | --- | --- | --- | --- |
| The monitor server does not answer (`monitor-error`) | yes | Header, red badge | Account | 2 | The phone overview itself is blank in this state: only the menu bar shows. |
| How fresh each bot's figures are (age and time of the last update) (`data-age`) | yes | Header chip (● 5s ago) and the status line (updated 14:02) | Account | 2 |  |
| Kill switch fired on a bot other than the one shown (`halted-other`) | yes | Red banner, status line, that bot's chip | Details (pro) | 1 | The overview itself shows nothing, and Details says a bot halted without naming which one; the Account header's chip names it, 2 taps. |
| A bot other than the one shown is stale or offline (`stale-other`) | yes | Status line and that bot's chip | Account | 2 | The overview itself shows nothing about the other bot; the Account header carries its chip. |
| What the bot holds back and why (a side it does not sell) (`held-back`) | yes | Amber line under the status line | Details (pro) | 1 |  |
| Why new trades are paused (`freeze-reason`) | yes | Amber line under the status line | Account | 2 | When the journal has a line, the phone's idle note says it in general words only. |
| Margin used against its limit, and the room left (`margin`) | yes | Tile: Margin used, and the bar on each bot band | Account | 2 | Account shows used and limit; the room left is the difference. |
| The book's direction (net delta of the options) (`net-delta`) | yes | Tile: Net delta | Details (pro) | 1 |  |
| A side shed past the gamma flip (`shed`) | yes | Bot band badge (puts shed) | Details (pro) | 1 |  |
| Each strangle: slot, expiry and P&L (`strangles`) | yes | Strangle rows | Positions | 2 |  |
| A strangle with a side not held (`missing-side`) | yes | Amber note on the row | Positions | 2 |  |
| The strangle list could not be read (`strangles-unknown`) | yes | Alert in place of the rows | Positions | 2 | The phone's cards come from the summary and stay true; Positions shows the failure. |
| Which local environment and version run (STABLE or MVP) (`deployment`) | no | Header chip | Account | 2 |  |
| DVOL, the market's expected swing (`dvol`) | no | Header chip and each bot band | Account | 2 |  |
| IV percentile (how high DVOL is against its own past) (`iv-percentile`) | no | Header chip | Account | 2 |  |
| Open positions' result in dollars (`open-usd`) | no | Footer of Open now | Details (pro) | 1 |  |
| P&L chart in dollars, all bots, over 1d, 1w or 1m (`pnl-usd`) | no | P&L, net of fees (USD) | Details (pro): P&L panel opened | 2 |  |
| The other bots' figures (`other-bots`) | no | Every bot is on the same screen | Phone overview: other coin | 1 |  |
| Days left on each strangle (`days-left`) | no | Strangle row | Details (pro) | 1 |  |
| Premium kept on each strangle (`premium-kept`) | no | Strangle row | Positions | 2 |  |
| Open a strangle's payoff chart (`payoff-open`) | no | Click a strangle row | Positions | 2 | Positions draws every strangle's chart, with no further tap. |
| The last trade: sold or bought back, how much, which option (`last-trade-what`) | no | Last trade line | Activity | 1 |  |
| Go to Details (pro) (`details-link`) | no | Link at the foot, and the menu bar | Details (pro) | 1 |  |
| How often the page refreshes, the time zone, and where history comes from (`footer`) | no | Foot of the page | Details (pro) | 1 | The phone overview's times carry no time zone; Details states it. |

## On the phone overview

| Item | Risk | On desktop | Note |
| --- | --- | --- | --- |
| Testnet or live money (`environment`) | yes | Header, each bot's chip |  |
| The bot shown is stale or offline (`stale-offline`) | yes | Header chip |  |
| The bot stopped checking exits and stop-losses (LOOP STALLED) (`loop-stalled`) | yes | Header chip |  |
| Initial margin over its limit (`im-over`) | yes | Header chip |  |
| Kill switch fired on the bot shown (`halted`) | yes | Red banner and HALTED chip |  |
| Whether the bot trades normally (`bot-state`) | yes | Status line |  |
| New trades are paused (`frozen`) | yes | Amber line under the status line |  |
| Why it is not trading, with its Why? button (`idle`) | yes | Under the strangle rows |  |
| Worst case: one very bad day, in coin, dollars and % of the account (`worst`) | yes | Tile: Worst case |  |
| Net delta with the futures hedge (`net-delta-hedged`) | yes | Tile: Net delta |  |
| The futures hedge's state, size and P&L, linking to its row (`hedge-line`) | yes | Line under the tiles |  |
| The bot is down: nothing is shown until it answers (`bot-down`) | yes | Bot band alert and the tiles |  |
| The monitor's name (`title`) | no | Header, top left |  |
| The coin's price now (`spot`) | no | Header chip and each bot band |  |
| What the account is worth now in coin, and whether it is growing (today, 7 days, month, since the start) (`balance-coin`) | no | Your balance, in coin: one card per bot, above the tiles |  |
| Coins earned this month, net of fees (`month-coin`) | no | Tile: Coins earned this month |  |
| This month's result in dollars (`month-usd`) | no | Footer of Coins earned this month |  |
| Open positions' result now (not realised) (`open-coin`) | no | Tile: Open now |  |
| Which coin each block is about (`band`) | no | Bot band heading |  |
| Price chart: daily candles, a year to scroll back through (`chart`) | no | Bot band chart |  |
| Show or hide the chart's layers (SMA9, SMA21, swing walls, flip band, sold strikes, breakout levels, hedge position, signals) (`chart-levels`) | no | Pills under the chart |  |
| Pick the chart's range (1M to All), reset the view or expand it to the whole window (`chart-view`) | no | Buttons above the chart |  |
| The figures of the candle under the pointer: its day, open, high, low and close (`chart-readout`) | no | Top-left corner of the price chart, following the mouse | The last candle's figures always show. Another candle's appear only after a long press, which nothing on screen tells; a tap does not, and a drag pans the chart (phone run at 360 px, content state overview-price-chart). |
| The breakout hedge's signals on the price chart: Long ▲ and Short ▼ arrows, Stop and Exit dots, each with its label (`chart-signals`) | no | Price chart, on the signal's candle (the Signals layer) | Drawn on the canvas at 11 px, under the 12 px bar. At 360 px the 3M view gives about 3.6 px a day, so labels on the same side of signals up to about a month apart overlap (2 pairs of the run's 5 signals at 360 px, 1 at 390 px; estimated from the bar spacing). |
| The last trade: when and why (`last-trade`) | no | Last trade line and its Why? |  |
| The last trade's result, net of fees (`last-trade-result`) | no | Inside Why? |  |
| Go to every action, explained (`all-actions`) | no | Link under the band |  |
| Since you last looked: closes, result, worst case then and now, hide it (`since`) | no | Card under the bot bands |  |
| A new bot's first day: what is done, what comes next, how it earns (`first-day`) | no | Bot band |  |

## Other screens that differ by width

Every place under `app/` and `components/` that shows, hides or behaves differently by width. Layout-only classes (columns, spacing) are not listed.

| File | What differs | Parity |
| --- | --- | --- |
| `components/AskButton.jsx` | The Ask button shows its icon only under 640 px; its name stays for a screen reader. | on_screen |
| `components/AssistantPanel.jsx` | The assistant is a full-screen sheet with a focus trap on a phone, a side panel on desktop. Same content. | on_screen |
| `components/Monitor.jsx` | The overview is two layouts: PhoneOverview under 640 px, the desktop one above. The items above are its parity. | see the items above |
| `components/NotificationBell.jsx` | The bell opens the /notifications page on a phone, a dropdown on desktop. Same list. | elsewhere: Notifications, 1 tap |
