# Menu and pages

Part of the [monitor README](../README.md). The pages, panels and charts of the monitor, and the menu.

## What you see

### Menu bar (every signed-in page; #385)

`components/MenuBar.jsx` is in `app/layout.jsx`, inside `Suspense` because it reads `?bot=`.
Its items come from `lib/menu.js` (`menuGroups`, #450): **Overview · Details (pro) · Operational ▾** (Positions, Income, Worst case, Activity, Account) **· Help ▾** (How it works).
A dropdown is filled like a current page while one of its pages is shown.
It closes on Escape, a click outside or a choice (`components/useDismiss.js`, shared with the person's menu).
`menuItems` stays the flat list of every page in that order (the analytics screens and the phone check read it).
Then comes the **notification bell**, pushed right (#447, below).
The last item is **the signed-in person's menu**, labelled with their name, e.g. "bob ▾" (`components/UserMenu.jsx`, #394; "Account ▾" when the name cannot be read).
It holds Users and Audit for an admin, Change password, Active sessions (#584) and Sign out.
The name and role come from the access token in `app/layout.jsx` (`lib/auth/viewer.js`, display only: the routes re-check the role).
The pages' own headers no longer carry it.
The current page is marked `aria-current="page"` and shown as a filled pill, or its dropdown is (none on the admin pages).
Every link carries the page's `?bot=`, else the first configured bot (`/api/bots`), so the chosen bot is kept from page to page (the phone overview's BTC | ETH switch rewrites `?bot=`, the menu follows).
**Details (pro)** is its own page, `/details?bot=<name>` (#405, below); the old `/?view=details` link redirects there (`detailsRedirect` in `lib/menu.js`, keeping a valid `?bot=`).
Items are `min-h-11` (44 px) and wrap on a phone.
Not shown on `/login` and `/reset`.
The TESTNET / LIVE badges and warning chips stay in each page's own header

### Notification bell (every signed-in page, before the person's menu; `/notifications?bot=<name>` on a phone; #447, prototype "Notifications: the bell in the menu bar" approved on #164)

The parts are:
- `components/NotificationBell.jsx` in the menu bar and `components/NotificationList.jsx`.
- `components/NotificationsPage.jsx` (`app/notifications/page.jsx`), which is in the menu test's allow-list because the bell opens it.
- `components/NotificationSettings.jsx`.

Data comes from `GET /api/notifications?bot=` every minute (`hooks/useNotifications.js`).
The rules are in `lib/notifications.js`, and `lib/notificationsServer.js` builds the list on the server.
Nothing is stored but the person's read marks and settings (`auth.db` `notification_reads`, `notification_settings`).

**Needs you** is counted on the bell's badge:
- *a short question from the team is waiting* (#446's due rule on the user's row and the losing-week rule, as the Ask button);
- *your request needs more* (a `needs_info` status of the private queue, `requests_status.jsonl`);
- *wrong-password attempts on your account* (kind `security`, #803: wrong passwords typed for the person's username since their previous sign-in, from `users`; read when Active sessions is opened, [Sign-in](sign-in.md#sign-in-summary)).
  It has no button: the text points to Active sessions in the account menu.

**Updates** are listed, never counted:
- The page's bot's journal events from `/api/events`: a close by stop-loss, delta exit or the kill switch, a working sell cancelled by `risk_frozen`, and `im_over_limit`.
  Never fills, skips or other events.
  Each has the event's `plain` sentence and **Why?** (the assistant with its journal sequence number, `/api/explain`).
- The status of the person's requests: accepted as public #N with its link, declined with its reason, or shipped.
- One **What's new** note per promoted release, `docs/product/releases/<tag>.md`, written by a person (`lib/releases.js`; compose mounts main's copy of the folder, `<envs>/history/releases`, as `RELEASE_NOTES_DIR`, #979); an HTML comment in a note is never shown.

Every role gets every kind.
Items are from the last 90 days, newest first.
Unread is a dot **and** bold text (and a spoken "Unread:").
Following an item marks it read, and **Mark all read** marks the list.
This is per person on the server, so a second device agrees.
The call is `POST /api/notifications?bot=` with `{"action": "read", "ids"}`, `{"action": "read_all"}` or `{"action": "setting", "kind", "enabled"}` (same-origin JSON).
A Needs you kind cannot be turned off: 400.
The bell is a `<button>` named "Notifications, 2 need you" (`bellLabel`); on a desktop it opens a dropdown `dialog` that keeps focus and closes on Escape or a click outside (focus back on the bell); under 640 px it opens the page.
The page adds the settings: each Updates kind on or off; the survey's own "Don't ask me again" stays in its card.
No e-mail, no push, nothing promotional, no "act now".
A bot that does not answer is named and the rest still listed.
Analytics: `notifications_opened`, `notification_followed` (`kind`) and `needs_you_listed` (`kind`, once per Needs you item per browser, #1099)

### Positions page (its own page, `/positions?bot=<name>`; #391)

"Positions · <coin>": `app/positions/page.jsx` → `components/PositionsPage.jsx`.
`hooks/usePayoff.js` polls `/api/strangles/payoff` every `MONITOR_POLL_MS`, no faster than 5 s, and the bot's hedge with it.
While a hedge is shown (#666), `components/BookPayoffPanel.jsx` (the book for a one-day move, chart and table from the view's `book_scenarios`; the hedge solid, options only dashed) and `components/HedgeCard.jsx` come before the strangle cards, also with nothing else open.
At the top is a **BTC | ETH** switch.
It uses `aria-pressed` and 44 px targets, and rewrites `?bot=` (the first bot without it).
Below it is one card per strangle, ordered by its slot's DTE (`components/PayoffCard.jsx`).
- The title is "<coin> · <DTE> d slot · <expiry>" with "as of HH:MM".
- The **premium earned so far** bar and words: "62 % of the premium earned · +0.0058 of +0.0094 BTC".
  A loss reads "−43 %" and the bar is empty.
- A one-legged strangle's missing side: "no call held: repair waiting (<held_legs reason>)".
- The **chart** (`components/PayoffChart.jsx`, an SVG scaled to the card, helpers in `lib/payoff.js`) has x = the coin's price and y = P&L in coin.
  - The **at-expiry** curve is dashed.
  - The **today** curve is solid (bought back now: Black–Scholes on each leg's IV).
  - The area between 0 and the today curve is filled: **gain** solid green, **loss** hatched (pattern, not colour alone).
    It fills towards the expiry curve as days pass.
  - The **now** marker is the spot line and a dot on the today curve, with "now 82,400 · +0.0058 BTC (+$478)".
  - Vertical lines mark the strikes ("floor" put, "ceiling" call), the break-evens at expiry, and each leg's **exit line** (|Δ| at `delta_exit_threshold`) and **stop-loss level**.
  - Each line is labelled, and each kind is toggled by its legend button (`aria-pressed`, 44 px).
- The **delta box** is beside the chart (below it on a phone).
  It shows the strangle's net delta, "Δ −0.12 BTC · −$99 per +1 %" (short-signed), each leg's, and the whole bot's.
- **With a hedge share** (#695, `components/PayoffHedge.jsx`; the numbers come from the API's `hedge_*` fields) the chart opens on the hedged curves: today solid sky, at expiry dashed light sky, today's options-only curve faint.
  - The hatched and gain areas and the now dot follow the hedged today curve.
  - The two-button switch "With its hedge share / Options only" (`aria-pressed`) is on the full card and the modal; the compact card draws the hedged curves without it.
  - The delta box adds this strangle · its hedge share · net, in the hedge's own coin delta; below the chart is the moves table and the copy on the hedge being drawn as held now.
  - Break-evens, exit lines and stop levels stay the options'; the legend lists the hedged curve's zeros.
- **Perpetual held, not split** (`hedge.split` false): the card shows the options alone and "Hedge counted on the whole book (short X BTC) → see Positions", a link to the book panel (`#book-payoff`).
The chart's `aria-label` is its text alternative (the expiry payoff, where today's curve gains and loses, both curves with a hedge share, the current point).
A missing IV, spot or curve says "unknown: <reason>" and draws no today curve, never zeros.
**On the overview** each strangle is a compact row (`components/StrangleRow.jsx`, #404; the mini payoff charts are on this page only), a button that opens the **modal**.
**Modal** (`components/PayoffModal.jsx`): the full card for one strangle, opened from a compact card, the instrument of a row in Open positions or the open leg of a row in Missing legs (each a button, `aria-haspopup="dialog"`); `role="dialog"`, Esc or × closes it, Tab stays inside, focus returns to what opened it; full screen on a phone.
Data from each poll's `/api/strangles/payoff` (`fetchBotState` → `payoff`, `payoffError`: an older bot without the route shows "Charts unknown", the rest of the bot unchanged).
Any signed-in role

### Details (pro) (its own page, `/details`; #405, E3 prototype "Details (pro) — data first, small graphics")

for the active trader, numbers first and graphics small: `app/details/page.jsx` → `components/DetailsPage.jsx` (`hooks/useMonitor.js`, every bot; the existing APIs only — `/api/status` with `held_legs`, `/api/positions`, `/api/trades`, `/api/orders`, `/api/account`, and `delta_exit_threshold` from `/api/summary`), helpers in `lib/details.js`.
**Coin first, USD second:** P&L is in each bot's coin with fixed decimals (BTC 5, ETH 4, `formatCoinFirst`), USD only as a small "≈ $…" beside it (`approxUSD`); coins are never added together — where both bots appear, a BTC column and an ETH column.
From top to bottom:
- The **title and one text line of counts**: bots online, orders sent · filled, closes, entries skipped, since <date>, updated <time>.
  There are no tiles.
- A **sticky section bar** of anchor links with their counts: Positions · Missing legs · Trades · Working orders · Not managed.
  A link is amber when its section needs attention (a missing leg, a working order past its fill timeout, a position no bot manages).
- **Open positions** (`components/PositionsTable.jsx`, sticky header, scrolls inside its box).
  - It is grouped by strangle by default.
    A group reads "BTC · 25-day slot · expires 13 Nov · 16 days" with the group's P&L in coin ≈ USD, "net +0.028 BTC · +$21 per +1 %" in the Position Δ column (the sum of its legs, "—" while a leg has no greeks), Θ sum, Vega sum and Γ ×10⁻⁵.
  - There is one line per leg:
    - a call/put chip and the strike (mono; the full instrument in its `title`, a click opens the strangle's payoff modal);
    - qty, and entry → mark;
    - **premium kept**: a 64 px diverging bar around 0, −100..+100 % (`components/MicroBar.jsx`), and the %;
    - P&L in coin ≈ USD;
    - **Position Δ** (#715): `positionDelta` (`lib/details.js`) = Δ × qty, negative for a short call, positive for a short put, "−0.018 BTC" then the USD per +1 % muted; neutral colour;
    - **|Δ| per contract → exit**: a 64 px bar up to `delta_exit_threshold` with an amber tick at its end, amber from 80 % of it (0.24 for 0.30); its tooltip says it is one contract's delta, not to be added up;
    - OTM %, stop at, Θ/day, Vega and Γ ×10⁻⁵;
    - **Close…** (outlined red, the bot's reason in its tooltip) only where the manual-close rule allows it, otherwise the cell is empty.
  - A missing leg is its own row "not held: <hold>" linking to Missing legs.
  - The table's foot has rows per bot (`bookDelta`, from every leg, not the filtered ones): *All options* (Σ position Δ and long/short/flat in words; "hedge state unavailable" when `/api/hedge` failed);
    while `hedgeShown`, *Futures hedge · <perpetual> short $…* (`perp_delta_coin`) and *Book* (the two added; its note the `net_delta_coin` inside or outside ±`band_coin`, the sum in its tooltip;
    under `method: "breakout"` the note says "breakout hedge, not held flat" and no band, #1046).
  - The filters (bot, strategy, type, moneyness, group by) are in the panel header.

**Missing legs** (`components/HeldLegs.jsx`) has one row each:
- the leg: bot, put/call chip, slot, expiry, and the leg it pairs with;
- held by: a chip, with the bot's reason in its tooltip;
- the market now: confirmed regime, bias and SMA trend;
- spot vs flip + buffer: a 120 px bar with the band shaded, the flip's tick and spot's dot, then the numbers;
- when it is released, in plain words: the cooldown's time, the snapshots counted and the release hours.

**Trades and results** (`components/TradeHistory.jsx`):
- The summary line has realized per coin with ≈ USD under it.
  It has the win rate with a win/loss dot strip (`components/DotStrip.jsx`, `role="img"` "5 of 9 won"), avg win ÷ avg loss (×), and opens.
- **By exit reason** (closes, won dots, BTC, ETH) and **By slot** (closes, won dots, realized in that slot's coin) sit side by side, stacked on a phone.
- Then comes the **log**, one line per trade:
  - time, bot, and an open/close chip;
  - the leg in short mono, "27 Nov 2,850 C", then slot, qty and price;
  - the reason chip and the first sentence of `plain`;
  - P&L in coin ≈ USD, % kept, and spot · DVOL.
- A line's caret (`aria-expanded`) opens a detail row with the full `plain`, the rule and its numbers (mono), and the greeks + instrument.
- The filters are All / Opens / Closes, bot and exit reason.
**Futures hedge** (#666, `components/HedgeRows.jsx`, `id="hedge"`), under Open positions while one is shown: one row per bot, six figures that stack on a phone, the pause in amber, a link to the switch on Account; a read that failed says "hedge state unavailable".
The section bar gains its link only then.
**The hedge's words per method** (#1046): `methodWords` (`lib/futuresHedge.js`, pure, over `/api/hedge`'s `method`, `breakout`, `breakout_target_usd`) words every hedge surface: the Account card (`components/FuturesHedge.jsx`) and its switch dialog, these rows and the Positions card (`HedgeWords`), the overview's hedge line, How it works' picture 4 and the assistant's hedge passage.
Under breakout they give the side held and why, that the GEX shed still acts, what flips or closes it (per coin from the data: BTC's emergency flip, ETH's stop and swing exit) and `BREAKOUT_RISK`;
the Account card shows *Breakout side* instead of *Net delta* and no hedge-versus-shed block, How it works no delta picture. The delta method's sentences are unchanged.
**Working orders** and **Not managed by the bot**: one line each when empty, else their tables, the explanation in the title's tooltip.
`unmanagedPositions` subtracts each hedge's own size from its perpetual, so only the excess is listed, with its share of the figures; on Account too.
States: skeleton rows while loading, a stale bot's groups dimmed with the age of its last answer, a bot down says so above the table, an empty section is one line, a loss is red and nothing is hidden.
The bars are `aria-hidden` beside their number; section links, row carets and Close… are all keyboard-focusable.
Analytics: `details_section_jump` (`section`) and `details_trade_expand`.
Any signed-in role (Close… for a manager or an admin, as before)

### Activity page (its own page, `/activity?bot=<name>`; #385, E3 prototype screen 4)

"What the bot did, and why · <coin>": `app/activity/page.jsx` → `components/ActivityPage.jsx`, data from `/api/events` (the last 500 the bot keeps) and every open and close of `/api/trades` (`hooks/useActivity.js`, every 30 s), helpers in `lib/activity.js`.
The futures hedge's lines read from `lib/hedgeWords.js` (#679): one sentence per `orders.Hedge*` change and `shed_hedged`, with the numbers of the journal line; the bot's `plain` stays the fallback, and `__tests__/hedge-words.test.jsx` fails on a Go constant without a sentence.
There are four filters (`aria-pressed`):
- **Everything**.
- **Money in or out**: opens and closes.
- **Protection**: stop-loss, delta exit, GEX shed, MM cut, kill switch and manual close.
  Also a working sell cancelled by a freeze, the regime side, a shed or the kill switch, `risk_limit` frozen / MM breach, and every person's action.
- **Waiting**: skips and holds such as `gex_wait`, `repair_held`, `stop_deferred`, `no_free_expiry`, `bias_warmup`, `liquidity_cap`, `rebalance_wait_entry`, …
An event the mapping does not know is under Everything only, never dropped; `submitted` and `amended` (order mechanics) are left to Details (pro).
Entries are in day groups (BRT): **Today**, **Yesterday**, then the date.
Each entry has these parts:
- The time (HH:MM, monospace).
- A round icon with a text name: arrow down = money in, arrow up = bought back, shield = protection, clock = waiting, person = a person's action with "By <user> (<role>)".
- A **bold first line**: the `plain` sentence up to its first colon-and-space or full stop.
  The rest of the sentence follows it.
- **Paid to you** (opens) or **Result** (closes) in coin, signed and coloured by sign.
Three days at first, **Show earlier days** adds three.
Footer: "Every line comes from the bot's journal.
The raw entries, with all their numbers, are under Details (pro)." No `?bot=`, loading ("Not yet"), unavailable ("Unknown: <reason>"), a failed refresh (keeps the entries, "Not updating") and an empty journal each say so.
Any signed-in role

### Overview, answer first (#404; prototype "Overview — answer first" approved on #137)

**Coin first, USD second**: headline numbers are in each bot's coin with fixed decimals (BTC 5, ETH 4; `lib/tiles.js` `fmtCoin`), USD only as a secondary "≈ $… at today's prices" line, different coins never added together.
Top to bottom (`components/Monitor.jsx`): **1.
Status line** (`components/OverviewStatus.jsx`): a dot and "Both trading · updated 14:02" (or each bot's state, e.g. "BTC trading · ETH new trades paused"); below it one amber line per bot that holds something back, in plain words from its `held_legs` and a freeze (e.g. "ETH sells no new puts: negative gamma regime in a bear trend"; `heldBackLines`).
**2.
Your balance, in coin** (`components/BalanceBand.jsx`, below; #1082).
**3.
Five tiles** (`components/OverviewTiles.jsx` on `StatTile`, one row from `lg`, 2 columns below):
- *Coins earned this month* (realised, net of fees).
- *Open now* (unrealised).
- *Worst case* (one very bad day, with % of each account).
- *Margin used* (% of limit, a `MarginBar` per bot).
- *Net delta* (#666, `netDeltaLines`: options + perpetual with both under it; "options only" otherwise, or with "hedge state unavailable" from the payoff's `bot_net_delta`).

Under the tiles, `components/HedgeLine.jsx`: one line per bot while the hedge is on, paused or left with a position, a link (`min-h-11`) to `/details#hedge` (`details_section_jump`, `section: hedge`); off and flat, nothing.
The phone shows its one bot's line, with the net delta, under the headline.
States and copy live in `lib/futuresHedge.js`; `fetchBotState` reads the hedge each poll (`hedge`, `hedgeError`).

Each tile has one line per bot in its coin.
The footer is the ≈ USD sum, and a bot without a figure is named: "· without ETH".
The margin footer is the room left per bot.
Tiles are skeletons while loading, and a missing figure reads "unknown: <reason>", never 0.
Under the tiles, **how old the figures are** (`components/DataAge.jsx` `DataAgeLines`, helpers in `lib/dataAge.js`, #961):
- one line with each fresh bot's time, "BTC as of 14:32 BRT · ETH as of 14:32 BRT", from `/api/summary`'s `as_of`;
- past `STALE_AFTER_SEC` (10 minutes), one amber line per old bot: "These figures are 25 minutes old, from 14:07 BRT. The BTC bot may not be reachable. Do not use them to decide anything.", and that bot's tile lines are dimmed, never hidden;
- a summary with no `as_of` reads "Time unknown: the BTC bot did not say when these figures are from." and counts as old;
- a bot that is not answering: "The BTC bot is not answering: <reason>. Its figures are not shown."; the other bots' lines stay as they are.
The age is counted to the last poll (`useMonitor`'s `polledAt`), so it keeps growing while a bot is silent.
`lib/monitor.js`'s own `STALE_AFTER_SEC` (5 s, the header's STALE chip) is a different limit: a late poll, not an old figure.
**3.
P&L chart** (`components/OverviewPnl.jsx`, not a folding panel) has two switches:
- **Coin | USD**: Coin is the default, one small chart per bot; USD is one chart for all bots.
- **1d | 1w | 1m**: 1w is the default.

Both are buttons with `aria-pressed`, remembered per browser (`monitor.overview_pnl.unit`, `monitor.overview_pnl.range`).
The total is a solid line over a light area, realised is a dashed grey line, and there is a zero line.
Each chart's header reads "now … · realised …".
**4.
One band per bot** (`components/BotDashboard.jsx`, `aria-label` "<coin> dashboard").
- The header has the coin, spot, regime chip, trend chip with its ⓘ, "GEX n s ago" and DVOL.
  The margin bar "x % of limit" is on the right.
- The **price chart** (`components/PriceChart.jsx`, TradingView's Lightweight Charts on a canvas, helpers in `lib/priceChart.js`) takes the band's whole width, above the strangle rows (the product owner, 2026-12-11: bigger, less crowded).
  The phone overview shows the same component.
  - It draws daily candles: up green, down neutral grey (`#64748b`), so red always means a loss.
    A year of completed days comes from `GET /api/chart` (read when the chart opens and every 5 minutes), the mainnet perpetual's (the breakout signal's market), which wins a day both have; `/api/status` adds today's live candle and any day the chart has not read yet.
  - It opens on the last 3 months; 1M · 3M · 6M · 1Y · All pick a range, *Reset view* goes back to it, *Expand* fills the window (Esc or *Close* ends it).
  - It opens as it was last left in this browser, per coin (`lib/chartView.js`, 2026-12-29): the range, the zoom and pan (kept as bars back from the latest candle) and the layers; the first time it opens on the last 3 months.
  - The wheel or a pinch zooms, a drag pans the days, a drag on the price axis stretches it up or down, a double-click on an axis fits it again, as on TradingView.
  - Days run along the bottom, prices on the right, with a faint grid and a crosshair; the corner reads the candle under it (open, high, low, close) or, at rest, the last day and the spot.
  - SMA9 is solid green (`#4ade80`, lighter than the up candles), SMA21 solid yellow (`#facc15`).
  - The swing walls, the flip and its shed band, the median flip (bias only) and the sold strikes ("put 74,000 · 25 d") are price lines named on the price axis, never over the candles.
  - The pills are SMA9 · SMA21 · Swing walls (options) · Flip ± shed band · Median flip (bias) · Sold strikes · Breakout levels (hedge) · Hedge position · Signals (`aria-pressed`, all on); a pill shows only when its layer has something to draw.

Under the chart is one **strangle row** per strangle (`components/StrangleRow.jsx`, a button).
- It shows the slot, expiry, days left, and P&L in coin with ≈ USD below.
- It has a range bar: the break-even corridor, a purple put tick, a blue call tick, the spot dot, and a hatched amber stub on a side with no leg.
- It says "spot x % from a break-even" ("past" outside it, red).
- It says "x % of the premium kept" with a small bar.
- It has an amber note when a leg is held back (`missingLine`).
- A click opens the payoff modal, and focus returns to the row.
A stale bot's band is dimmed with its age; a bot that is down says so; no strangles: "Nothing held: the bot opens a strangle when a slot is vacant and margin allows"; a brand-new bot shows its first-day panel in the list's place.
Under the rows, **why it is not trading** (`components/IdleNote.jsx`, #781), from `/api/summary`'s `idle`, shown only when the bot holds no strangle (and works no entry) or entries are blocked.
- One sentence per reason from one map, `lib/idleWords.js` (every `strategy.Skip*` reason and `halted`): what the bot waits for and whether a person must act; any other reason reads "The bot is waiting. Details in Activity."
- Blocked reads "Not opening new positions." in amber, text-base semibold like the holdings line; otherwise "Waiting.".
- A one-click *Why?* (44 px) opens the journal line's own sentence, its numbers and its time; *All actions, explained →* opens Activity.
- The phone overview's *What it holds* card and the investor summary show the same note; `__tests__/idle-words.test.jsx` fails on a Go skip reason without a sentence.
- Each sentence a bot can show while idle says the pause is on purpose, and none says "error", implies a loss or states a return (#975; `NOT_ON_PURPOSE` in `lib/idleWords.js` lists the exceptions, each with its reason).
- The first-screen guards render the demo's `frozen` scenario idle for each reason `/api/summary` can give (`test/idleScenarios.js`, read from `internal/api/idle.go`): the four answers still hold, the note beside them ("The four answers on the demo scenarios" in `testing.md`).
- The header's held-back line (frozen, held legs) is unchanged; this line answers the positions question in place.
**5. Since you last looked** (`components/SinceLastVisit.jsx`, helpers in `lib/sincevisit.js`, #618), under the four answers (`overview-four-answers.test.jsx` pins the order).
- The last visit is a time kept only in this browser (`localStorage`, `monitor.lastVisit.<bot>`, with that moment's worst case and header warnings; `hooks/useLastVisit.js`).
  It is written once the page has been open and visible for 10 s, then at most once a minute while it stays visible, so a quick reload keeps the summary.
  No request carries it and no analytics event is sent.
- One block per bot:
  - the result of the closes since then, net of fees, in coin and USD (a loss with its minus sign and "▼ loss", as large as a gain);
  - each close with its reason in plain words (take profit, time roll, exit line, stop-loss; at most 5 rows, then "and n more" and "All in Activity →");
  - the futures hedge's lines (`hedgeSince`, #679; `useMonitor`'s `hedgeEvents`, from the 500 events the bot keeps): at most 5 rows, those that change the book's protection first with ⚠, a close of the perpetual with its result;
  - the legs sold, and the worst case (3 σ day) then vs now: larger, smaller or about the same (within 10 %), with both figures.
- A header warning (HALTED, OFFLINE, STALE, IM over limit) that began since the last visit gets a one-line pointer; the chip stays in the header.
- States:
  - no stored visit → no card, only "Next time you come back, this shows what changed since this visit.";
  - nothing closed or sold → "Nothing happened since <time>"; closes still loading → "Loading the closes…"; a bot down → "Closes unknown: <reason>";
  - a worst case not recorded → "unknown: <reason>", never 0; away more than 30 days → the window is the last 30 days and says so.
- "Hide until my next visit" hides it (`monitor.lastVisit.dismissed`) until a newer visit is stored; on a phone the card is under the phone overview, for the coin shown.
- No page is added, renamed or removed, so the menu is unchanged.

**6.** A "Details (pro) →" link to `/details` (#405: the detail panels are that page now), then the footer.
Analytics: `overview_unit_toggle` (`unit`) and `overview_layer_toggle` (`layer`)

### Balance in coin (#1082)

The overview's answer to "is my account growing in coins?" (prototype "Overview — account balance in coin" approved on #1082): `components/BalanceBand.jsx` under the status line, one `components/BalanceCard.jsx` per bot (2 columns from `xl`), and the same card, compact, first in the phone overview's figures.
Each card reads its bot's `/api/balance` every `BALANCE_POLL_MS` (`hooks/useBotBalance.js`, through `pollWhileVisible`); the model is `lib/balance.js` `balanceCard`.
- The balance now, large, in the settlement currency with fixed decimals (BTC 4, ETH 3, USDC 2; `digitsOf`), then "≈ $… at $… · the dollar value moves with the price"; a SOL or XRP card shows USDC and says it grows in USDC, not in its coin.
- Four chips: *Today*, *Last 7 days*, *This month*, *Since <first balance>*, each signed in the unit with ▲/▼ and its %; a change that rounds to 0 is plain.
  A chip names a deposit or withdrawal it left out ("+0.2000 BTC deposited, not counted") and a period the history does not cover ("since 2026-12-02, when the history starts").
- The line since the first balance (one point per UTC day, the start as a dashed line, month starts marked) and the coins gained per month (the last 6; a loss hangs under the zero line, a month not over is paler and starred).
- *Line from* (a `select`, `min-h-11`; `linePeriods`, `periodPoints`, `periodChange`): the whole history or from the first of a month; the line then starts at the reading before that month and *In this period* gives its change net of the transfers after that reading (the % only when nothing moved in or out).
  Only the line is cut: the chips and the month bars keep the whole history; the choice is kept per bot in `localStorage` (`balance-line-period:<bot>`), and one no longer in the history falls back to the whole history.
- *Cash in the account*, *Open positions at market* and *Still to collect if the options held expire worthless* (the premium left in the short options; "nothing held" without one).
- *How is this counted?* (`details`, `min-h-11`) explains the three in plain words and lists the transfers.
States: loading (a skeleton), not answering ("The balance could not be read: …", amber), no balance yet (the bot's reason), stale past `STALE_AFTER_SEC` (an amber line first, "Balance from 25 minutes ago (…)", the figures dimmed), transfers unreadable (an amber line: the changes may include them).

### Overview dashboard (first block, one section per bot; #394 — superseded by #404 above: the tiles moved to the top row, the strangle cards became rows, the regime chart became the band's price chart)

charts first, few words (`components/BotDashboard.jsx`, helpers in `lib/regime.js`).
Per bot, top to bottom, **the header line** has:
- The coin and spot.
- A **regime badge**: POSITIVE / NEGATIVE from `market.gex_regime`.
  It adds "· confirmed" when the margin policy has confirmed the same regime on its daily closes (`risk.status.regime_known` / `regime_negative`), else "· live".
  A red "puts shed" / "calls shed" badge shows per side `held_legs` holds by a GEX shed.
- A **trend badge** (bull · bear · neutral, the direction the rules use, `trend`) with an ⓘ tooltip giving its reason (`sma.reason`, `SMATrendOf`).
  Under `gex_direction: bias` the tooltip gives the GEX bias and the SMA trend.
- The **GEX freshness** (`gex_as_of`): "GEX 40s ago", amber past 5 min, or "GEX unknown: no snapshot yet".

The warning chips stay in the page header.

**The price chart** on this dashboard was the Recharts regime chart (#394); since 2026-12-11 it is `components/PriceChart.jsx`, described under the bot band above. Besides the lines there:

- The **breakout hedge** (#1036, `lib/breakout.js` `breakoutView` over `/api/hedge`), only while the hedge is on with `method: "breakout"`, in three layers:
  - *Breakout levels*: the active swing high and low of the breakout rules (`breakout.resistance` / `support`), teal dashed, named "breakout high/low (hedge)" (never the walls' slate); the walls' lines end "(options)": closes, newest pivot broken or not, against the hedge's highs/lows, newest unbroken.
  - *Hedge position*: the bot's own perpetual — its entry at the perpetual's average price (`perp_avg_price`, the same as Futures positions), its own stop, the swing stop (ETH) or the emergency flip (BTC), orange — and a small white square on each day the bot traded the perpetual ("Bot sold 11.6k", from `/api/chart`'s `hedge_trades`, the journal's fills netted per day).
  - *Signals*: the breakout signals as bright arrows (size 1.6), Long ▲ under the candle, Short ▼ over it, Stop and Exit as dots; an arrow names its starting stop (`signals[].stop`: BTC's emergency flip, ETH's capped swing stop, "Short · stop 94.7k") and draws it as a light dotted line over its first 4 candles, cut before the next signal and kept out of the price scale's fit (`stopSegments`).
  A signal and the bot's trade can be days apart: a late join trades when the bot starts or switches, and keeps its own stop.
  `components/BreakoutNote.jsx` under the chart gives the side and the close that would flip it, with its distance from spot.
  The bot stale, `breakout_read_at` older than an hour, or no candles → the note says why and no line or marker is drawn; the delta method or the hedge off → nothing.

Every layer toggles from its pill (`aria-pressed`, 44 px, wraps on a phone).
The chart's `aria-label` (and a `figcaption`) is its text alternative.
It gives regime, trend and reason, spot vs the flip and its band, spot vs SMA9 / SMA21, and the swings.
No candles → "Candles unknown: …", never a flat chart.
**The strangle payoff cards** (#391, `BotStrangles` of `components/StrangleCards.jsx`), ordered by DTE.
**Four stat tiles** (`components/DashboardTiles.jsx`):
- *This month* is realised, net of fees, in signed coin, e.g. "≈ +$410 · 1–27 Oct · as of 15:00".
  It also shows the six month bars of `components/MonthBars.jsx`, and links to the income page.
- *Open now* is unrealised coin and USD, marked "not realised".
- *Worst case* is the worse 3σ day as a signed loss in coin, USD and % of the account, with the move.
  It links to the worst-case page.
- *Margin used* is IM ÷ the active limit, e.g. "71 % of limit" or "IM 14.2 % of 20 % limit".
  It has a meter with the limit as a tick, and shows MM against its cap once over half of it.
Each tile's plain-words sentence is in its ⓘ tooltip (`components/InfoTip.jsx`: hover, focus or tap, `role="tooltip"` — never hover-only).
Missing data says "unknown: <reason>", never 0.
A brand-new bot shows its first-day panel instead of the tiles.
Then **the two P&L charts** (below), side by side from `xl`, open for every role.
Nothing after them: the detail panels (positions, missing legs, other positions, trades and working orders) are the **Details (pro)** page (#405); Activity and Account are their own pages too

### Investor summary (`components/InvestorSummary.jsx`; #246)

no longer on the overview (#394): its four answers moved into the dashboard tiles' tooltips; the component's `Signed` and `BotSummary` remain for the phone overview and the first-day panel.
The holder's four answers come from `/api/summary` (`components/InvestorSummary.jsx`, helpers in `lib/summary.js`), fetched with each poll:
- **What it holds**: strangles, legs, calls/puts, coin sold and its USD value, and nearest expiry.
- **Income per month**: the last 6 UTC months, newest first.
  Each has realised net of fees in coin and USD with its sign, and the number of closes.
  A month without closes says "no closes", never zeros.
  The open book's unrealised P&L is added.
- **Worst case now**: the one-day move each way in coin, USD and % of equity, signed.
  It says "% of equity unknown" without the equity, and "Unknown: reason" when spot or DVOL is missing.
  The API's model label sits beside it in the same type size.
- The **last action** in the journal's plain words, with its time, size, instrument and, for a close, its net result.
Losses and gains share size and weight; only the colour and the sign differ.
Empty states: nothing held, no closes yet (says what appears and when), no trade yet; a failed `/api/summary` or a bot that stopped answering → "Summary unavailable: …. The BTC bot is not answering.", no numbers.
Under the four answers, "as of 14:32 BRT" (#961, `components/DataAge.jsx`); past 10 minutes, or with no `as_of`, the warning of the overview's tiles takes its place above the answers and the answers are dimmed, still shown.
Everything below is the detail on demand

### Phone overview (under 640 px only; #320)

`components/PhoneOverview.jsx`, helpers in `lib/overview.js`: **one bot at a time** (`?bot=<name>`, the first bot without it) instead of the header, dashboards and panels; under the headline, that bot's **price chart** (the same `components/PriceChart.jsx`, at the screen's width, its pills wrapping).
Compact header: "optionsBot", the TESTNET / LIVE chip, a **BTC | ETH** switch (`aria-pressed`, 44 px; it rewrites `?bot=`), a menu (Income, month by month · Worst case right now · **Details (pro)**, a link to `/details?bot=<name>`, #405) and the header's warnings as text badges (HALTED, OFFLINE / STALE, LOOP STALLED, IM over limit).
**Headline (h1)**: "This month: <±coin> after fees" (or "not yet: no close this month"), under it "About <±USD> · 1–19 Oct · running normally" (or the warning in words).
There are four stacked cards:
- **What it holds** reads "<n> positions.
  Nearest pays if <coin> stays between $put and $call until <expiry>", from `holding.nearest`.
  It has a **range bar**: the band between the strikes and a marker at spot, white inside the band and red outside.
  A one-legged nearest strangle names its missing side instead.
- **Making or losing** shows *This month* and *Open now*, signed.
  It has six month bars, with a loss bar hatched.
  The bars' label reads e.g. "Last 6 months: 5 up, July down".
  It links to the income page.
- **Worst case right now** is loss-styled: "A very bad day (<coin> −x %) would cost about <coin> (<USD>), y % of the account".
  It uses the worse of the two 3σ days.
  It reads "Unknown: <reason>" when not computed, and links to the worst-case page.
- **Last action · HH:MM** shows the plain-words sentence, the coin's move since (from `last_action.spot`) and a close's result in coin.
  A hedge trade (#794, `kind: "hedge"`) adds "sold/bought <USD> of the perpetual" and, for a hedge close, its result.
  "All actions, explained" opens the Activity page, `/activity?bot=<name>`, #385.
Under the cards, "as of 14:32 BRT" (#961); past 10 minutes, or with no `as_of`, the same warning as the overview's tiles sits above the headline and the headline and cards are dimmed, still shown.
A bot that is not answering reads "Summary unavailable: …. The BTC bot is not answering.".
Footer: "From the bot's journal, after fees.
Worst case is an estimate.
Not investment advice." The desktop (640 px and up) is unchanged and shows every bot

### First-day panel (a brand-new bot; #321)

`components/FirstDayPanel.jsx`, in place of that bot's investor summary (and as the phone overview's headline) while the bot **holds nothing and its journal has no trade** (`isFirstDay`: `holding.legs` 0 and `last_action` null).
It says "Your <coin> bot started <20 minutes> ago" (from `/api/status` `uptime_sec`), then four steps:
- **Done** Connected to your account: the balance from `/api/status` `account.equity`, and "practice on testnet" off live.
- **Reading the market**:
  - *Now · about 1 more minute* until the first GEX snapshot (`market.gex_regime`).
  - *Now · waiting: …* in plain words while `risk.status.frozen`, e.g. "the market's mood must hold for 2 days".
  - Done after.
- **First positions**: *Next*, then *Now* once the market is read · usually within the hour.
- **Worst case, in money**: *Then*.

It ends with "While you wait: how it earns, in 60 seconds".
The first fill replaces it with the summary; a bot that is flat after trading keeps the summary's empty states.
No video button until E11's videos exist

### Header

one chip per bot (on the overview and the Account page): TESTNET / LIVE, data freshness (turns STALE / OFFLINE), **LOOP STALLED** when the API answers but the decision loop has not cycled for 3 intervals (no exits or stop-losses are being checked), HALTED after a kill switch, **IM over limit** (`risk.im_over_limit`), spot, DVOL, IV percentile.
The GEX regime, trend, SMA levels and the gamma flip with its ±1σ shed band (`flip_buffer_pct` = `gamma_flip_buffer_sd` × DVOL ÷ √365) are drawn on each bot's regime chart instead (#394); the person's menu is the menu bar's last item

### KPI strip

no longer shown (#405): Details (pro)'s line of counts replaced it; `components/KpiStrip.jsx` is kept for now.
It showed bots online, open legs, pending orders, orders sent / filled, closes, skipped entries, realised / open / total P&L (USD at spot) — **since the journal began** (the date is shown), restored when a bot restarts

### Account & collateral (its own page, `/account?bot=<name>`; #394)

The menu's **Account** item: `app/account/page.jsx` → `components/AccountPage.jsx`.
It uses `hooks/useMonitor.js` for every bot.
The account is shared, so every bot's policy row is shown, and `?bot=` only keeps the menu's choice.
The page has the header chips, then this panel's content, and **Not managed by the bot** below it.
No longer on the overview.
The Rebalance button and its dialog keep their roles and confirmation.
It shows the shared Deribit account, as Deribit reports it:
- The margin model (cross/segregated · portfolio/standard) and cross collateral on/off.
- USD totals (equity, margin balance, IM, MM) with **IM % / MM % bars**.
  The bars are amber from 50 % and red from 80 %; Deribit liquidates at MM 100 %.
- Per asset: balance, equity, margin balance, available, withdrawable, IM and MM (and projected, without the nearest expiry), IM % / MM %, and reserved.
Flags STALE data, a failed poll and high margin.
**Margin policy per bot** shows:
- IM used vs the active limit, and *why* (DVOL band, or negative gamma).
- MM used vs its limit.
- Whether new entries are allowed or FROZEN (with the reason).
- Any pending change with its countdown, e.g. *DVOL → band ≥70: 1 of 2 daily closes*.
- Beside the Rebalance button, an amber *IM over limit since HH:MM:SS — review with a dry run* badge while the bot reports `risk.im_over_limit`.
  That means IM is above the limit with no rebalance due; the bot resizes nothing by itself.
The limits are drawn as ticks on the IM / MM bars

### Open positions

On Details (pro) since #405, one line per leg (its layout there).
There is one row per bot + slot + strike.
Positions on the same strike (partial fills, rebalance top-ups) are merged and marked **×n**.
A merged row has the summed qty and P&L, the qty-weighted entry and the first stop to fire.
The columns are:
- instrument, slot (DTE · Δ) and call/put;
- **side**: SELL = short, premium collected; BUY = long, premium paid (e.g. an iron-condor wing);
- strike, DTE, qty, entry and mark;
- unrealized P&L (coin and USD);
- **P&L %**: unrealized P&L as % of the premium.
  +50% = half the premium is profit, and −100% = loss equal to the premium.
  The stop-loss fires at −200% with `stop_loss_multiplier: 2`.
- stop-loss mark;
- ITM/ATM/OTM and distance;
- Δ Γ Θ Vega.
Filter by bot, strategy, type, moneyness; group by strategy, slot, expiry or type; each group header totals unrealized P&L (coin and USD), **P&L %** (group P&L ÷ group premium, in USD) and the **position Greeks** (each leg's per-option Greek × qty, negative for shorts — so the header is on a different scale than the per-option Greeks in the rows; Δ and Γ blank when a group mixes BTC and ETH).
**Close…** button per row (manual buy-back at market): rendered only while the bot's regime-side block covers that leg's side — a confirmed negative gamma regime with puts in a bear trend or calls in a bull trend — outlined red with the bot's reason on hover; otherwise the cell is empty (#405).
A confirmation window shows the cost at the ask, the confirmed and live gamma regime, the flip ±1σ and the trend, and what the bot does next — **red** when the close would be rebuilt (the strangle's last leg: its slot is re-entered).
Needs `BOT_ADMIN_TOKEN` on the monitor and the bots; the proxy adds it server-side.
A manager or an admin only (Roles, below): a user gets 403

### Missing legs

On Details (pro) since #405 (its columns there).
There is one row per one-legged strangle (`/api/status` → `held_legs`, built by the bot from the same gate chain repair runs).
A row shows:
- the rule holding the repair now (regime side, stop hold, GEX anchor, GEX shedding, MM limit, …) and its reason;
- the confirmed regime, the bot's SMA trend and the reference script's bias (spot vs flip, negative regime);
- the **live flip + buffer** next to the **anchor flip + buffer** a GEX-shed leg waits on (snapshots counted, release hours), each with spot's distance to it;
- the stop cooldown's end

### Not managed by the bot

every other position on the account, of any kind (a hand-bought hedge, a future, …): side, size, average price, mark, P&L, Δ and its IM / MM, as Deribit reports them.
No bot trades or sizes these, but they use margin, so they are never hidden.
Collapsible; says "unavailable" (not "none") when the list could not be read

### Trade history & profitability

on Details (pro) since #405 as "Trades and results" (summary line, dot strips, one line per trade with a detail row; its layout there; the **details** toggle below is gone: each row's caret opens its detail row, folded for every role).
It covers every open and close since the journal began.
- Realized P&L (USD at each close, and per coin), closes and win rate.
- Average win vs average loss, and their ratio.
- P&L by exit reason and by slot (worst first).
- The list itself, with these columns:
  - time, bot, instrument, slot, qty and price;
  - the reason **with the rule and numbers that fired it**, e.g. "leg balance: call 262 vs put 162 … not a stop";
  - the option's **Δ (position Δ = −Δ × qty) · Θ · Vega at that moment**;
  - P&L coin/USD, P&L %, days held, and spot · DVOL at that moment.
**The reason cell leads with the bot's plain-words sentence** (`plain`, #287); the rule label and its numbers fold under a **details** toggle (`components/Details.jsx`, `<button aria-expanded>`), open at first for a manager or an admin, folded for a user (the role from the page's access token, `lib/auth/viewer.js` — a display default only).
A row without `plain` (an older bot) shows the rule and numbers as before, with no toggle; the generic "no plain-words explanation yet" sentence is shown as it is.
The filters by bot, open/close and exit reason read the underlying fields, never the sentence.
The activity feed shows the same reason and Δ on each close.
Collapsible

### Activity

**no longer on the overview** (#394): the Activity page above is the place.
`components/ActivityFeed.jsx` (the former panel) is kept for now.
Its feed holds:
- orders sent, re-priced, cancelled, opened and closed (take-profit, rolls, stop-loss, GEX shed, kill switch);
- skipped entries with the reason;
- margin-policy changes: entries frozen/unfrozen, IM limit changed, rebalance and MM breach, with DVOL, IV percentile and regime;
- **SMA trend changes** (`trend_changed`): old → new trend, the condition that fired, spot, SMA9, SMA21 and the swings.
  There is one per change, under either direction source.

Each has its market context (spot, DVOL, moneyness, open interest, regime).
**Each item's first line is the bot's plain-words sentence** (`plain`, #287) beside its time, bot and badge; the technical line (event, rule detail) and the market context fold under **details**, open at first for a manager or an admin, folded for a user.
An item without `plain` (an older bot) shows the technical line and context as before, no empty line; the generic sentence is shown as it is, and no event is hidden.
The tabs filter on the event, not the sentence

### P&L chart (Details (pro), "P&L in USD (every range)" since #404)

total and realized P&L across bots (USD), plus one dashed line per bot (BTC, ETH) when several run, so each coin's contribution is visible.
**Live** = the last 15 minutes of stored history, then this session every refresh (a reload never starts empty); **1h · 6h · 1d · 1w · 1m · All** = the bots' stored history (survives restarts), about 300 points per range.
Opens on **1w** (#394); a range the person picks is remembered per browser (`monitor.pnl.range`, `hooks/useStoredChoice.js`)

### P&L in coin (not shown since #404: the overview's P&L chart is Coin by default)

each bot's realized and total P&L **in its own coin** (BTC, ETH), net of fees, from the same stored history: the coin's own price moves are left out, so it shows whether the strategy is growing the coin stack.
One chart per bot (coins cannot be summed); **1h · 6h · 1d · 1w · 1m · All**, opens on **1w**, the choice remembered per browser on its own (`monitor.pnl_coin.range`)

### Working orders

entry/repair orders still on the book: fill progress, limit, time left before the fill timeout, age

### Worst case right now (its own page, `/worst-case?bot=<name>`; #318)

linked from the investor summary's worst-case answer; `app/worst-case/page.jsx` → `components/WorstCaseView.jsx` (polls `/api/summary` with `hooks/useBotSummary.js`, every `MONITOR_POLL_MS` but no faster than 5 s) → `components/WorstCaseReport.jsx`, helpers in `lib/worstcase.js`.
Header: **← Overview** back link, the bot, its TESTNET / LIVE badge.
**Headline**: the worse of the two 3σ days as a loss in coin, USD and % of the account, with the time it was estimated.
**What different days would do**: five rows from `worst_case.scenarios`.
- The rows are −3σ very bad, −2σ bad, 0 quiet, +2σ strong rise and +3σ very strong rise.
- Each row shows the move in whole %, how big it is in typical-day swings, and the result signed in coin · USD.
- It also shows the % of the account, signed, or "unknown: no equity reading".
- The table scrolls inside its card on a phone.
- **No row says how often such a day happens**, because a normal model understates crypto's tails and there is no measured figure.
**What the bot does on a bad day** (the stop multiple from `stop_loss_multiple`: "twice" for 2) and **What this estimate can't promise**, side by side from `md`, stacked on a phone; **How it's worked out** folded (`<details>`).
A loss carries a "▼ loss" mark beside its colour; gains and losses share size and weight.
Nothing held, DVOL or spot unknown, or an older bot without `scenarios` → the reason in words, no table and no zeros; loading → "Not yet"; a failed poll keeps the last figures under "Not updating: …. The BTC bot is not answering.".
The headline's "Estimated at HH:MM" is the figures' time; past 10 minutes since `as_of` (counted to the last poll, `useBotSummary`'s `polledAt`), or with no `as_of`, the overview's warning sits above the report and the report is dimmed, still shown (#961).
No `?bot=` → links to each bot's page.
Any signed-in role

### How it works (its own page, `/how-it-works?bot=<name>`; #322, E3 prototype screen 7)

linked from the investor summary's "What it holds" answer ("How it works: a strangle in four pictures →"); `app/how-it-works/page.jsx` → `components/HowItWorksView.jsx` (polls `/api/summary` with `hooks/useBotSummary.js` and the hedge with `hooks/useBotHedge.js`) → `components/HowItWorks.jsx`, `components/HowItWorksHedge.jsx`, helpers in `lib/howitworks.js` and `lib/howitworksHedge.js`.
Header: views nav **← Overview · How it works** (current), the bot, its TESTNET / LIVE badge. h1 "How your <coin> earns, in four pictures"; the intro adds one sentence on the perpetual while `hedgeShown`.
**1 · One position, two legs**: the put (the floor) and the call (the ceiling) of `strangle` — strike, what it promises on the expiry date, "paid now" in coin — with today's price between them and the total paid.
**2 · What you end with on <expiry>**: an SVG of the coin-settled payoff at expiry (keep all the payment between the strikes, zero at the break-evens, a hatched "loss grows" zone beyond; dashed line at today's price), a legend *you earn* / *you lose (hatched)*, the break-evens in text and a full `aria-label`.
**3 · How the bot defends you**: a price line (floor, ceiling, today, the exit lines when `exit_lines`; otherwise "exit lines move with the market (unknown: <reason>)").
Then five cards: take profit, exit line, stop-loss ("twice" from `stop_loss_multiple`), wait then repair (days from `repair_cooldown_hours`), Market turns (`marketTurnsWords`: on, paused or not holding, off, kill switch, unknown).
**4 · The safety net: a futures hedge** (#696): the state's badge (`hedgeStory`) and "testnet experiment"; an SVG of the options' delta and the perpetual's as bars, the net as a dot and the hedge band shaded, with the same numbers in its `aria-label` and the line under it (`deltaWords`).
No position → no perpetual bar; nothing held → says so instead of the picture; a failed poll drops the figures ("Live figures unavailable: …"); an old perpetual reading says "Not updating".
The four cards and the testnet-only note always read; the band and the order cap are the API's, plain words without them.
**Words you'll see in Details (pro)**: leg, strike, premium, delta (+ "The exit line is a delta of <`delta_exit_threshold`>"), expiry, margin, perpetual, hedge band, coin delta — each card's text is the glossary's `short` (`content/glossary.json`, one source of words).
No two-legged strangle held (`strangle` null) → the same page under "Example: a BTC (an ETH) strangle like the ones the bot sells" with fixed example figures and why, never zeros.
Loading → "Not yet"; a failed poll keeps the last figures under "Not updating: …".
No `?bot=` → links to each bot's page.
Any signed-in role

**Summary first, detail on demand (#288, #394, #404, #405).** The overview's P&L chart is not a panel: it never folds.
The detail is its own page, Details (pro): Open positions, Missing legs, Trades and results, Working orders, Not managed by the bot and the P&L in USD over every range.
It is reached from the menu or the overview's "Details (pro) →" link.
Its sections are not folded (the section bar jumps between them).
The exception is the "P&L in USD (every range)" panel at its end, folded at first and remembered per browser under `monitor.panel.pnl`.
The header's warnings (STALE, OFFLINE, LOOP STALLED, HALTED, IM over limit) are never folded.

### Income page

`/income?bot=<name>` (#319, prototype screen 3 of E3; `app/income/page.jsx`, `components/IncomePage.jsx`, helpers in `lib/income.js`, data from `/api/income` refreshed every minute by `hooks/useIncome.js`), reached from the investor summary's "Income, month by month →" link.
Header: "← Overview", "Income · <coin>", the TESTNET / LIVE badge and a **<coin> | USD** toggle (`aria-pressed`, remembered per browser under `income.unit`).
Four tiles: **Last 6 months, after fees** (with "% more <coin> than holding", or why it is unknown), **Average month** ("n months up, m down"), **Worst month** (with the coin's recorded move that month, omitted when not recorded) and **Worst week** (dates and % of the account; in coin in both units: the P&L history is in coin).
The card "Each month, the bot beside holding the coin" (#923, `components/IncomeVsHold.jsx`, pure `holdComparisonRows`), in the coin and USD views: newest first, **Bot, net of fees** and **Holding the coin**, both a signed % of the month's own start balance (`/api/income`'s `start.months` `result_pct` and `hold_pct`, no new field); percentages only, no amounts.
It says "Testnet: past months, realised on a practice account." (or "realised on this account" when live) and that past results say nothing about later months.
A month holding won has the same size and weight as one the bot won; a loss month is tinted and labelled "· loss"; a missing % says "not enough data" ("no closes" for the bot in a month it closed nothing), never 0.
The card "Each month, where the money came from": newest first — month ("(so far)" for the current one), paid to you, paid to buy back and exchange fees (negative), result, holding alone; a loss month is tinted and labelled "· loss"; a month without closes says "no closes"; holding alone is 0 in coin, the USD change in USD, "unknown: <reason>" when not recorded.
Then "How the income works" and the footnotes (UTC months, closes only, testnet is practice, not investment advice).
The worst week's % is left out, with the reason, when the week began before the first recorded balance (#629: stable's 8–15 Oct was divided by the 28 Oct balance).

**% of start** (#629, `components/IncomeStartView.jsx`, `/api/income`'s `start`): the toggle's third choice, also reached from the 6-month tile's "See it as a % of the start balance".
The **Start balance** strip: Deribit's margin balance in coin and USD, when it was recorded and where it comes from.
Four tiles as signed % of it: **Bot result** (closes after the start, after fees), **Holding alone** (USD; 0 % in coin), **Bot + holding** (USD) and **Worst week** (the worst 7 days since the start, open positions at their marks; "not yet" with when it will be known before 7 days).
The table "Each month, as a % of its start balance": start balance, bot result, holding alone, bot + holding; each month from its own first balance, "partial: from <date>" when it was recorded after the month began, "no %: <reason>" when there is none.
`/income?bot=<name>&from=<time>` (e.g. `2026-10-28T11:45Z`) starts it at the first balance at or after that time, so stable and mvp line up on one start.
No balance at all says so; a % is never shown as 0 for missing data.
Loading, unavailable (with the reason), a failed refresh (keeps the last figures and says so) and no `?bot=` each have their own message; every missing figure says "not yet" or "unknown", never 0.
The table scrolls inside its card at phone width; the toggle and links are 44 px targets.

### Every page

**The panels follow the window** (CSS only, no resize listeners).
On wide screens (`lg` and up) the Activity panel is as tall as its row: the P&L charts and working orders beside it, and never less than 20rem or 70 % of the window.
Its list scrolls inside it.
The P&L charts scale with the window height between a minimum and a maximum (`clamp()` on `vh`), and so does the rebalance dialog's action list.
On narrow screens the panels stack and the Activity list keeps a bounded height (60 % of the window, at least 20rem) with its own scroll bar.
What breaks at phone and tablet widths (360, 390, 768 px), touch-target sizes and the contrast of every token pair are in the [responsive audit](responsive-audit.md) (#207), the input of E12's prototype.

**Every P&L on the page is net of Deribit fees** (opening fees on open legs; opening share + closing fee on closes).
Closes journaled before fees were recorded (2026-10-06) are gross.
Counts, realized P&L, the activity feed and the trade history are **restored from each bot's journal** (`orders.log`) when it starts, so a restart of a bot or of the monitor loses nothing.
The P&L chart's ranges come from each bot's `data/pnl_history.jsonl` (one point every 60 s, kept for a year); its realized line is the journal's, so the chart, the KPIs and the trade history agree.
To start a fresh history, see `--reset-history` in `docs/operations.md`.
Other history (positions, events, change markers) is a later phase of the [dashboard spec](../../.claude/skills/option-bot-specialist/references/dashboard.md).
