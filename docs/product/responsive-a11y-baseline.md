# Accessibility baseline of the monitor (E12, #763)

What the monitor misses today on colour contrast, text size, tap targets, screen-reader structure and keyboard focus, ranked by the pages affected, and what each fix needs from the designer.
It measures only: no component or colour changes with it.
The fixes come with the E12 UI stories, once the prototype (#654) is approved.
For each failing contrast pair, the nearest passing colours and what each does to the same token's other pairs are in [`responsive-a11y-contrast-candidates.md`](responsive-a11y-contrast-candidates.md) (#878), the designer's decision sheet.
For the four keyboard findings (ranks 1–4 of "Keyboard and focus" below), the nearest passing focus colours, the first-focus options per dialog and the Details skip options are in [`responsive-a11y-keyboard-candidates.md`](responsive-a11y-keyboard-candidates.md) (#977), also a decision sheet and also generated.

Parity, what desktop shows and does that a phone does not, is measured apart: [`responsive-phone-parity.md`](responsive-phone-parity.md) (#996), generated from `frontend/test/phoneParity.js`.

## The bar

- **Contrast:** WCAG 2.x AA — 4.5:1 for body text, 3:1 for large text (24 px, or 18.66 px bold).
- **Text size:** at least 12 px (the story's assumption; `MIN_TEXT_PX` in `frontend/lib/a11y.js`).
- **Tap targets:** at least 44 × 44 CSS px (WCAG 2.5.5; `MIN_TAP_PX`).
- **Themes:** the monitor has one theme, dark; there is no light theme to check.

## How it is measured

- Contrast: `frontend/__tests__/a11y-tokens.test.js`, in `npm test`, from the tokens of `frontend/app/globals.css` and Tailwind's palette.
  The failures below are pinned there: a new one fails the test, a fixed one must leave the list.
- Text size and tap targets: `npm run test:phone` writes `frontend/e2e/a11y-report.json` at 360 px, report-only.
  Its `ranked` list is the browser's count of pages per finding and replaces the source estimates below once the first run is reviewed.

- Text resize and reflow (#887): the same run repeats every page with the root font size at 200 % (360 px wide) and at 320 px (normal text).
  It writes, per page and pass, under `resize` in `a11y-report.json`, with a `resize.ranked` list:
  `overflow_px`, `clipped_text` (text in an `overflow: hidden` box whose content is larger than the box)
  and `offscreen_controls` (visible controls past the screen's edge, not those inside a box that scrolls sideways by design).
  Report-only, like the rest: the run exits 0 whatever it finds.

## Findings, ranked by pages affected

Pages are the eight menu pages (Overview, Details, Positions, Income, Worst case, Activity, Account, How it works) and the assistant panel.
Contrast ratios are measured by the token test; text sizes and tap targets come from the source until the first `a11y-report.json` is reviewed; the pages are where the component is rendered in the source.

| # | Finding | Measured | Pages affected | What the fix needs | Owner |
|---|---|---|---|---|---|
| 1 | Controls under 44 × 44 px: the menu bar's links, the Account and Ask buttons in the header | source (sizes in the report) | 9: every page | a touch size for the header and menu bar on a phone (bigger hit area, same look on desktop) | designer, then developer |
| 2 | White on the red "LIVE" badge (`text-white on bg-live`) | 3.76:1 | 9: every page when the environment is live (the header; also Income, Worst case, How it works) | a darker live red, or dark text on it | designer (token) |
| 3 | Red on a light red tint (`text-loss on bg-loss/15`): the "bad" badge, form errors | 4.10:1 | 5: Overview, Details, Positions, Activity, Account | a lighter loss text on tints, or a stronger tint | designer (token) |
| 4 | Text under 12 px (`text-[9px]`–`text-[11px]`): table sub-labels, chart labels, month bars | source | 4: Overview (month bars), Details (positions, trades), Positions (payoff chart), How it works | a smallest type size of 12 px and what it does to dense tables | designer |
| 5 | Small tabs and chips: Activity filters, chart range buttons, the Close button | source (sizes in the report) | 3: Overview, Details, Activity | the same touch size as #1, with spacing so rows stay readable | designer, then developer |
| 6 | White on the red Close / Delete buttons (`text-white on bg-loss`) | 3.67:1 | 3: Overview, Details (Close), Account (Delete) | a darker red for filled buttons, kept apart from the loss colour of figures | designer (token) |
| 7 | Indigo on an indigo tint (`text-action on bg-action/20`): the Rebalance and hedge buttons | 4.24:1 | 3: Overview, Details, Positions | a lighter action text, or a stronger tint | designer (token) |
| 8 | Grey on slate (`text-slate-500 on bg-slate-800`): a disabled Rebalance / hedge button | 3.07:1 | 3: Overview, Details, Positions | WCAG exempts disabled controls; the designer decides whether the reason should read better | designer |
| 9 | White on the indigo primary button (`text-white on bg-action`) | 2.98:1 | 2: Overview (Rebalance), Account (password, download), and the admin pages | a darker action colour for filled buttons | designer (token) |
| 10 | Red on a faint red tint (`text-loss on bg-loss/10`): the "bot unreachable" banners | 4.34:1 | 2: Overview, Details (only when a bot is unreachable) | as #3 | designer (token) |
| 11 | Red on a red tint (`text-loss on bg-loss/20`): a request draft's chip | 3.85:1 | 1: the assistant panel | as #3 | designer (token) |

Ties are ordered by how often a person meets them (the header before a dialog).
The admin pages (Users, Audit, Analytics) are outside the customer's view and are counted only where noted; their small text (`DeliveryTiles`, `ReleaseTrain`, `UsageCards`) is in the report.

### Admin pages and sign-in (#883)

`npm run test:phone` measures them too since #883: `users`, `audit`, `analytics`, `analytics-delivery` (signed in as the throwaway admin) and `sign-in` (signed out), each in `a11y-report.json` at 360 px.
They enter `ranked` with the menu pages, so a finding shared with the header is counted on them as well; rows found only on these pages are marked **admin** (or **sign-in**) here.
Measured by the first reviewed run (2026-11-26, `e2e/phone-baseline.json` committed; counts at 360 px against the 44 px and 12 px bars, `resize` from #887).
The two Analytics rows are measured with their cards on screen since #925 (run of 2026-11-29): the run answers the Analytics routes with a fixed analytics fixture (`frontend/e2e/analyticsFixture.js`) and fails, naming the card, if `UsageCards`, `DeliveryTiles` or `ReleaseTrain` is missing before measuring.
The Delivery table's "PR ↕" sort button, shown only with data, entered `e2e/phone-baseline.json` with it; no other page's entry moved.

| Finding | Measured (360 px) | Pages affected | What the fix needs | Owner |
|---|---|---|---|---|
| Table actions 22 px high ("Delete" 55×22, "Reset link" 73×22), the role `select` 87×25, "Reset password" and "Sign out everywhere" 38 px, the Add user form's inputs 34 px and button 28 px | 12 controls under 44 px, 3 under 24 px; no overflow, nothing clipped at 200 % or 320 px | admin: Users | the touch size of #1 for table actions and form fields | designer, then developer |
| Filter fields and buttons 29–30 px (Apply, Clear, Export CSV, From, To, Person, Action) | 8 controls under 44 px, 1 under 24 px; at 200 % text the filter form overflows by 118 px and pushes 2 fields off screen | admin: Audit | as #1, and a filter row that wraps at large text | designer, then developer |
| Small text in the DORA tiles and the release train (`DeliveryTiles`: the week bars' labels "W44", "n/r" and values at 10–11 px; `ReleaseTrain`: the day labels and release tags at 11 px); the table's "PR ↕" sort button 29 × 44 px | 41 texts under 12 px (8 kinds), 2 controls under 44 px, 1 under 24 px (the shared "← Monitor" link, 66 × 20); at 200 % text the page overflows by 8 px and pushes the table's "Search by PR, epic or date" field off screen, nothing at 320 px | admin: Analytics · Delivery | as #4, and the touch size of #1 for the sort button | designer |
| Small text in the usage cards (`UsageCards`: Q1 "Who is active", the day bars' counts and dates at 10 px) | 14 texts under 12 px (2 kinds), 1 control under 44 px and under 24 px (the "← Monitor" link); the cohort table's caption is clipped and the page overflows by 259 px at 200 % text and by 5 px at 320 px | admin: Analytics | as #4, and a cohort table that scrolls in its own box or wraps at large text | designer |
| Inputs 34 px (Username, Password), Sign in 38 px; 14 px inputs zoom on iOS | 3 controls under 44 px, none under 24 px; no overflow, nothing clipped at 200 % or 320 px | sign-in | as #1, and 16 px inputs | designer, then developer |

### Chart labels, off-menu pages and dialogs (#990)

Since #990 `small_text` reports a chart label at the size it is drawn on screen: its font size × the SVG's scale (a `viewBox` wider than its box shrinks it), with its CSS size (`css_font_px`) and the chart named.
The same run measures Notifications (on a fixed list) and Set a new password (signed out, with a made-up token so its form shows), and checks eleven dialogs for fit at 360 × 640 and 640 × 360.
The consent notice is on every signed-in page measured (the throwaway admin has never answered); the overview waits for it before it is measured, so it is not counted as a page of its own.
First reviewed run: 2026-12-04, demo data, at 360 px; recorded in `frontend/e2e/phone-baseline.json`, no existing entry changed.

| # | Finding | Measured (360 px) | Pages or dialogs affected | What the fix needs | Owner |
|---|---|---|---|---|---|
| 1 | Regime chart labels at 11 px (Recharts draws them at their own size: ceiling, floor, flip, now, swing high and low, the axis prices) | 11 px drawn, 11 px CSS; 8 kinds | 2: Overview (phone), the assistant over it | as #4: a smallest type size of 12 px for chart labels | designer |
| 2 | Payoff chart labels drawn at about 5 px: the SVG's `viewBox` is 640 wide, shown about 330 px wide | 5.2 px (break-even, floor, ceiling, call and put stop, CSS 11 px), 5.7 px ("now …", CSS 12 px) | 1: Positions | labels sized for the drawn width (or fewer labels on a phone, the figures staying in the words under the chart) | designer, then developer |
| 3 | The three setting checkboxes 20 × 20 px | 3 controls under 24 px | 1: Notifications | the 44 px row as the target (the label already wraps the box) | designer, then developer |
| 4 | The "Unread:" label clipped at large text | `clipped_text` 2 at 200 % and at 320 px | 1: Notifications | a label box that grows with its text | developer |
| 5 | New password, Confirm new password and Set password 34 px tall; 14 px inputs zoom on iOS | 3 controls under 44 px, none under 24 px; no overflow, nothing clipped | 1: Set a new password | as sign-in: 44 px fields and 16 px inputs | designer, then developer |

Every listed dialog fits both viewports: Active sessions, Download my data, Delete my account (its first screen; it is never confirmed), the payoff modal (full screen on a phone), the futures hedge's switch-off (on a canned preview), Reset link and the account links (for a manager added to the Users list in the browser), and the notification bell's dropdown at 640 × 360.
Nothing these dialogs could send reaches a bot or the user database: the run answers or refuses every close, rebalance, hedge switch and user change in the browser, and any other write to `/api` while they are open is refused and fails the run.

Not measured, with the reason:
- the bell's dropdown at 360 × 640: under 640 px the bell opens the Notifications page instead (`dialogs.notification_bell.portrait.not_measured`); that page is measured;
- the overview's band chart (estimated about 5 px labels at 330 px): not on a phone at all, so that estimate does not apply.
  It is in the desktop overview (`hidden sm:block` in `Monitor.jsx`); the phone overview has none, and its menu's Details (pro) opens `/details`, which has none either.
  From 640 px up its drawn label size is not measured yet (`small_text` is taken at 360 px only; a follow-up);
- How it works' pictures: on demo data the menu page asks to choose a bot first, so no picture is on screen when it is measured; since #1018 the content state `how-it-works-bot` measures the page with BTC chosen (below);
- the Users page's confirmation dialog (`UserActionDialog`) and Delete my account's final screen: outside this story's list, and the final screen is one click from deleting the account.

### Content states and the WebKit pass (#1018)

The pages above are measured as the demo leaves them, so some screens a person sees were measured only empty.
Since #1018 the same run measures ten content states (eleven since #1072, the price chart below) at 360 × 800 and 390 × 844, report-only, under `content_states` of `frontend/docs/responsive-measured.json` (`frontend/docs/testing.md` "Content states"):
the assistant panel with an answer and its source chips, a report's request check, a draft request card, My requests and the NPS card (replies answered in the browser, no model call);
How it works with the BTC bot chosen; and a USDC-settled bot (`cmd/monitor-demo -underlying SOL`) on the phone overview, Positions, Income and Worst case.
Each is checked for page overflow, controls under 44 px, form fields under 16 px (iOS zooms on focus) and clipped text; screen-reader-only text, clipped on purpose, is not counted.
First reviewed run: 2026-12-07, demo data, Chromium; all ten rendered (none in `not_rendered`), the baseline's pages and dialogs unchanged.

| # | Finding | Measured (360 and 390 px) | States affected | What the fix needs | Owner |
|---|---|---|---|---|---|
| 1 | The question box ("Your question") is 14 px: iOS zooms the page when it gets focus | `small_fields`, 14 px | 4: assistant-answer, assistant-draft, assistant-request-check, assistant-survey (the box is under My requests too, not shown on that tab) | 16 px text in the question box, as sign-in's inputs (pattern 5) | designer, then developer |

No state overflows the page, has a control under 44 px or clips text, at either width; How it works' pictures and the four USDC screens have no finding.
Small text (`small_text`, chart labels at their drawn size) is not one of the four findings, so How it works' in-picture labels (9–10 px in the source) are still not measured at their drawn size: a follow-up.

### The Overview's price chart on a phone (#1072)

The phone overview's price chart is a canvas (TradingView's Lightweight Charts), so the SVG text measure above never saw it.
Since #1072 it is the content state `overview-price-chart`, measured at 360 × 800 and 390 × 844 with a breakout hedge answered in the browser (five signals on the demo's candles, `frontend/e2e/chartFixture.js`), under `content_states.states.overview-price-chart.chart` (`frontend/docs/testing.md` "Content states").
First reviewed run: 2026-12-12, demo data, Chromium; the state rendered, the baseline's pages and dialogs unchanged.

| # | Finding | Measured | Screens affected | What the fix needs (the designer's decision) | Owner |
|---|---|---|---|---|---|
| 1 | The candle readout (top-left corner: a day's open, high, low and close) cannot be reached by a tap or a drag: a tap leaves it on the last candle, a drag pans the chart; only a long press shows another day, and nothing on screen says so | `readout` at 360 px: tap no, drag no, long press yes; `ohlc_by_touch` no | 1: Overview (phone), each coin's chart | how a thumb reads a day: a tap-to-read readout (a tap picks the candle, a second tap or Reset clears it), or a visible "press and hold to read a day" hint, or both | designer, then developer |
| 2 | Signal labels overlap: the 3M view gives about 3.6 px a day at 360 px, and a label with its stop ("Long · stop 96.0k") is far wider than that, so labels on the same side of signals up to about a month apart run into each other | `signal_labels` (estimated from the bar spacing): 2 overlapping pairs of 5 at 360 px (76 px and 1 px), 1 at 390 px (72 px) | 1: Overview (phone), with the breakout hedge on | what a signal says on a phone: the arrow alone with its words in the readout, only the latest signal labelled, or a shorter default range on a phone | designer |
| 3 | The chart's canvas text at 11 px: axis prices and dates, line names and signal labels | `drawn_text`: 11 CSS px (`CHART_FONT_PX`), device scale 1 in the run, under the 12 px bar | 1: Overview (phone), each coin's chart | as #4 above: a smallest type size of 12 px for chart labels, here one constant for the whole canvas | designer |

What passes: the chart fits both widths with no horizontal overflow (310 px wide at 360, 340 at 390; candles' pane 238 and 268 px), and all 16 of its controls (range buttons, Reset view, Expand, the layer pills, the TradingView link) are 44 px tall and at least 44 px wide.
The phone parity sheet lists the readout and the signal labels as on the phone overview, with these notes (`chart-readout`, `chart-signals`).

**The WebKit pass** (`npm run test:phone:webkit`, a local run, not in CI) measures every page and these states in WebKit, iPhone Safari's engine, into `frontend/e2e/webkit-report.json`, apart from Chromium's figures.
It has not had a reviewed run yet: the WebKit browser is not installed where this story was built, so its time and findings are to be added here by the first person who runs it.

## Screen-reader structure

What a screen reader meets on each whole page (#840): landmarks, regions, heading order, the names of buttons, links and fields, table headers and dialog names.
`frontend/__tests__/a11y-pages.test.jsx` renders the eight menu pages and the phone overview, each under the menu bar as the layout puts it, on the shared fixtures (the demo's default scenario, `frontend/test/demoScenarios.json`, and `frontend/test/resultFixtures.js`).
It runs axe with only those rules and pins the counts in `frontend/__tests__/a11y-pages-baseline.json` (page → rule → nodes), every page with an entry even when it has none.
A new rule or a higher count fails naming the page, the rule and the nodes; a lower count asks for `UPDATE_A11Y=1 npm test`, never an edit by hand.
The panels one by one stay in `a11y.test.jsx` (#310), contrast in the token test above.
The overview is measured at both widths: the layout the width hides is hidden as the browser would, so the phone overview is what a phone's screen reader reads.

| # | Finding | Rule | Pages affected | Nodes | What the fix needs | Owner |
|---|---|---|---|---|---|---|
| 4 | The Delta box's heading jumps from the page's h1 to an h4 | `heading-order` | 1: Positions | 1 | the designer decides the payoff card's heading levels (the card's own title, then Delta under it); until then an h2 | designer, then developer |

Every other page — Overview (desktop and phone), Details (pro), Income, Worst case, Activity, Account, How it works — has none of these findings on the fixtures, nor has the menu bar above each page.
Ties are ordered by how often a person meets them (the overview before Positions).
Fixed by #851, with no visual change: #1 (the phone overview had no main landmark) and #2 (its "This month" heading, "Since you last looked" and footer note sat outside any landmark) — its cards, "Since you last looked" and the note, now a `<footer>`, are in one `<main>`;
#3 (the payoff card's Delta box was an `<aside>`, a page-level landmark inside the content) — it is a group named "Delta".
The assistant panel and the dialogs are measured one by one in `a11y.test.jsx`, not here: they open over a page.

## Text resize and reflow

Whether a page still shows all its content when the text is enlarged to 200 % (WCAG 1.4.4) or the screen is 320 px wide (WCAG 1.4.10).
Measured by `npm run test:phone` into `resize` of `frontend/e2e/a11y-report.json`; report-only, no component, colour or layout changed.
Counts from `resize.ranked` of the run of 2026-11-26 on demo data (pages affected, most first), out of the eight menu pages and the assistant panel; Positions, Income, Worst case, Activity and How it works have none in either pass.

| # | Finding | Pass | Pages affected | What the fix needs | Owner |
|---|---|---|---|---|---|
| 1 | Page scrolls sideways (`overflow_px` > 0) | 200 % text, 320 px | 4: account, assistant, details, overview at 200 %; details also at 320 px | the designer decides which tables wrap, stack or scroll inside their own box at these sizes | designer, then developer |
| 2 | Text clipped by its box (`clipped_text` > 0) | 200 % text, 320 px | 3: assistant, details, overview, at 200 % and at 320 px | boxes that grow with their text (no fixed height) or show the full text another way | designer, then developer |
| 3 | Controls pushed off screen (`offscreen_controls` > 0) | 200 % text | 3: assistant, details, overview at 200 %; none at 320 px | a header and menu bar that wrap or collapse instead of running past the edge | designer, then developer |

## Keyboard and focus

Whether a person with a keyboard (an external one on a phone, or a screen reader's keys) reaches every action in order and always sees where they are (WCAG 2.1.1, 2.4.3, 2.4.7; the indicator's contrast, 1.4.11).
Measured by `npm run test:phone` into `keyboard` of `frontend/e2e/a11y-report.json` (#963), at 360 × 800; report-only, no component, colour or layout changed.
- **Tab pass, every page but the assistant:** from the top of the page, Tab up to 80 stops.
  At each stop: is a focus indicator visible (an outline or box-shadow that differs from the same control unfocused), its contrast against the colour behind the control (3:1, where it can be computed), and does the stop follow reading order (top to bottom, left to right)?
  A control fixed to the screen (the floating Ask button) is left out of the order check, and a table that scrolls sideways is measured in its own coordinates.
- **Dialog pass:** Close (on Details), Rebalance (on Account) and the assistant (on the Overview), each opened with Enter on its focused button.
  The steps: focus moved inside, Tab stays inside, Escape (or Cancel) closes it, focus back on the button that opened it; each pass or fail.

Counts of the first reviewed run (2026-12-02, demo data; the rows marked #990 from the run of 2026-12-04), also kept under `keyboard` in `frontend/e2e/phone-baseline.json` (never compared: the run exits 0 whatever it finds).
"Not computed" is the browser's own two-tone ring (outline style `auto`), visible but not measurable as one colour.

| Page | Tab stops | No visible focus | Indicator under 3:1 | Not computed | Out of reading order |
|---|---|---|---|---|---|
| Overview (phone) | 23 | 0 | 7 | 1 | 0 |
| Details | 80 (the cap) | 0 | 1 | 7 | 0 |
| Positions | 24 | 0 | 1 | 0 | 0 |
| Income | 14 | 0 | 5 | 0 | 0 |
| Worst case | 13 | 0 | 1 | 0 | 0 |
| Activity | 10 | 0 | 1 | 0 | 0 |
| Account | 15 | 0 | 1 | 3 | 0 |
| How it works | 13 | 0 | 1 | 0 | 0 |
| Users (admin) | 20 | 0 | 1 | 3 | 0 |
| Audit (admin) | 13 | 0 | 1 | 1 | 0 |
| Analytics (admin) | 18 | 0 | 1 | 3 | 0 |
| Analytics · Delivery (admin) | 32 | 0 | 1 | 3 | 0 |
| Sign in | 3 | 0 | 0 | 0 | 0 |
| Notifications (#990) | 17 | 0 | 1 | 0 | 0 |
| Set a new password (#990) | 3 | 0 | 0 | 0 | 0 |

| Dialog | Focus moved inside | Tab stays inside | Escape closes | Focus returned |
|---|---|---|---|---|
| Close | fail: stays on "Close…" | fail: leaves at the first Tab | pass | fail: lands on a page control |
| Rebalance | fail: stays on "Rebalance" | fail: leaves at the first Tab | pass | fail: lands on a page control |
| Assistant (phone sheet) | fail: stays on "Ask" | pass | pass | pass |

The assistant's row is measured with the assistant off, as the check runs it (no API key): its input is disabled, so nothing inside takes focus; the panel's code focuses the input when the assistant is on, which this run cannot show.

Ranked by pages affected, with what each fix needs (the options for each of the four rows below are in the [keyboard decision sheet](responsive-a11y-keyboard-candidates.md), #977):

| # | Finding | Measured | Pages or dialogs affected | What the fix needs | Owner |
|---|---|---|---|---|---|
| 1 | Focus ring 2.9:1: Chrome's default ring colour (`#005fcc`) on the panel (`#111a2e`), on controls with `focus-visible:outline-2` and no colour of their own — the "Change it in Account" link of "Help us improve the monitor", the phone overview's ☰ Menu, BTC, ETH and its three "→" links, Income's "← Overview", coin, USD and "% of start" | focus contrast | 13: every signed-in page (Notifications since #990) | one focus colour for every control (the controls with `outline-testnet` already pass) | designer (token), then developer |
| 2 | Close and Rebalance: focus stays on the opener, Tab leaves the dialog for the page behind it, and focus does not come back to the opener | dialog steps | 2: Close, Rebalance | which control takes focus when each opens (Cancel, the safe choice, or the title) and the trap the assistant's phone sheet already has | designer, then developer |
| 3 | Assistant off: nothing inside the sheet takes focus | dialog steps | 1: the assistant (only while it is off) | where focus goes when the input is disabled (the close button or the off notice) | designer |
| 4 | Details has 80 or more Tab stops before its end (each row's controls) | Tab stops | 1: Details | whether rows need a skip link or fewer stops per row | designer |

No page has a control without a visible focus, and no page's Tab order departs from its reading order; Sign in passes every check.

## Data use per page

**Data use (#1029), report-only.** `npm run test:phone` opens each menu page at 360 px with a bot chosen (`?bot=btc`, as the menu's links do), counts every response for a minute while visible and for 15 s while hidden, and writes `frontend/e2e/data-use-report.json` (`frontend/docs/testing.md` "Data use per page").
Measured on 2026-12-09, locally, on `cmd/monitor-demo` (BTC and ETH, simulated data; the monitor's default 1 s refresh), heaviest first:

| Page | Requests/min visible | KB/min visible | Requests/min hidden | Bot requests hidden |
| --- | --- | --- | --- | --- |
| overview | 949 | 15510.0 | 0 | 0 |
| account | 967 | 14589.0 | 0 | 0 |
| details | 955 | 14582.2 | 0 | 0 |
| positions | 25 | 690.7 | 0 | 0 |
| how-it-works | 25 | 74.8 | 0 | 0 |
| worst-case | 13 | 68.1 | 0 | 0 |
| activity | 5 | 21.8 | 0 | 0 |
| income | 2 | 8.6 | 0 | 0 |

A hidden page asks for nothing (the metric: 0 requests per minute while hidden).
The three pages on the every-second poll (`useMonitor`: Overview, Account, Details) read about 15 MB a minute each while visible, about 0.9 GB an hour; every other page reads under 1 MB a minute.
Changing the visible refresh interval is a later decision from these figures; this change leaves it as it is.

## The phone ratchet (#1116)

Since #1116 the figures above stop being report-only: a pull request that touches the monitor may not make a measured screen worse.
`bash scripts/phone_ratchet.sh`, run by CI's phone job after `npm run test:phone`, compares the run with the `ratchet` section of `frontend/e2e/phone-baseline.json` (`frontend/docs/testing.md` "The phone ratchet").
Per screen: page overflow, kinds of tap target under 44 px, the smallest drawn text, focus failures and, for the menu pages, the visible requests and bytes per minute.
Every finding ranked in this document keeps its current value as the baseline: the ratchet fixes none of them, it stops them growing, while the contrast and focus decisions wait for the E12 prototype.
A fix lowers its value; `bash scripts/phone_ratchet.sh --update`, run locally and committed with the fix, writes the lower value, so the gain cannot be lost again.
First recorded 2026-12-17, locally, on the demo data: 41 screens (every page at 360 px, eleven content states at 360 and 390 px, three dialogs by keyboard).
The figures above moved a little since 2026-12-09 (Overview 988 requests and about 16.6 MB a minute); the ratchet holds the 2026-12-17 run.

## What passes

Body text (`#e2e8f0`), the muted grey and every accent colour (profit, loss, warn, testnet, call, put, action) on the page and the panels meet AA, as do the badges' green, amber, blue and purple on their tints.

## What changes this list

- A fix lands: remove its line from `KNOWN_FINDINGS` (the test asks for it) and from this table, and regenerate the candidates sheet (`UPDATE_CONTRAST_SHEET=1 npm test -- contrast-candidates`).
- A new failing pair: the token test fails naming it; the designer either fixes it or accepts it here first.
- A light theme: its tokens and pairs go into the test before it ships.
