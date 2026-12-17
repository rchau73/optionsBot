# Testing the monitor

Part of the [monitor README](../README.md).
The commands are in its "Develop" section.

## Viewport check

**Viewport check (#309, every page since #425).** `npm run test:phone` has its config and tests in `e2e/`, runs Chromium only (the WebKit pass is apart, below), and needs Go for `cmd/monitor-demo`.
It starts two demo bots (BTC on 127.0.0.1:18191, ETH on :18192), and a third, SOL (USDC-settled, :18193), that only the content states read (below).
It builds and starts the monitor on 127.0.0.1:3290, wired to those two bots only.
The monitor runs with a throwaway admin and a random `AUTH_SECRET` on an in-memory user database.
It has no audit, analytics or service token, and a `.env.local` cannot redirect it.
On the same build, `e2e/headers.spec.js` (#980) checks the security headers ([`sign-in.md`](sign-in.md) "Security headers") of every menu and admin page, sign-in, the reset page, API answers, the My data download, a 401 and the redirect to sign-in.
**Script policy (#1006):** it checks that every page's `script-src` nonce differs between two requests, that every `<script>` of the page carries it and that the policy has no `'unsafe-inline'` or `'unsafe-eval'`.
It then opens every page of `viewportPages()` signed in (the assistant opened, the Overview's charts drawn), every dialog of `DIALOG_NAMES` at 640 × 360 (left with Escape), and, signed out, sign-in and the reset page, where a wrong password must be answered on the page.
A signed-in page counts as loaded once its own first `/api` request shows in its resource entries (`scriptsRan`: only its scripts send one), a signed-out page at its load event; each then waits `REPORT_SETTLE_MS` (250 ms) for a late violation report, never a fixed sleep per page.
It fails on any policy violation, one line each as page, directive and blocked source (e.g. `/positions: script-src-elem blocked an inline script`), recorded from the browser's `securitypolicyviolation` events (`watchPolicy`, `e2e/csp.js`).
The dialogs and the routes answered for them are `e2e/dialogs.js`, shared with the viewport check; any other write to `/api` is refused and fails the run (`guardApiWrites`, `e2e/contentStates.js`).
Last, it adds an inline script without the nonce to the Overview's HTML in the browser and checks it does not run, while the monitor's own scripts do (the assistant opens).
`npm run test:phone -- headers.spec` runs it alone.
It renders **every page of the menu**, plus the assistant panel opened over the overview, each at 360, 768 and 1280 px.
The page list is read from `lib/menu.js` (`viewportPages()` in `e2e/phone.js`), so a page added to the menu is checked without editing the test.
It also renders the pages a person reaches off the menu bar (#883): the admin pages of the person's menu (`ADMIN_PAGES`: `users`, `audit`, `analytics`), Analytics' Delivery topic (`analytics-delivery`, `/admin/analytics?topic=delivery`) and Sign in (`sign-in`, `/login`).
The admin pages are opened as the throwaway admin; Sign in is opened signed out, in a fresh browser context with no session (`signedOut: true`).
Since #990 it also renders Notifications (`notifications`, `/notifications`, the bell's page on a phone) and, signed out, Set a new password (`reset`, `/reset` with a made-up token, so its form shows; the token is checked only when the form is sent, which the run never does).
Notifications is measured on a fixed list answered in the browser (`e2e/notificationsFixture.js`: two items that need the person, two updates), since the demo has no request, survey or release of its own.
**Consent notice (#990):** it is on every signed-in page of the run, since the throwaway admin has never answered (`GET /api/consent` returns the stored answer whether analytics is on or not), so every signed-in page is measured with it shown.
The overview waits for it on screen before it is measured, and the browser is told the answer is "never asked" there (`CONSENT_ROUTES`; an answer is refused), so it stays measured whatever the user database holds.
**Analytics data (#925):** the monitor keeps analytics off (no `ANALYTICS_SALT`: nothing is collected), and the browser's requests to `/api/admin/analytics` and `/api/admin/analytics/delivery` are answered with the fixed fixture of `e2e/analyticsFixture.js` (`ANALYTICS_ROUTE` in `e2e/pageTargets.js`, served by `serveAnalytics` in the spec).
How a page is opened and known to be on screen (its URL, `<main>`, the Analytics cards, the assistant panel, the consent notice and the bell's list: `openPage` and `TARGET_SETUP`) is `e2e/pageTargets.js`, shared with the WebKit pass.
It is a usage report (week 2026-W44) and a delivery report built from the Jest fixtures `test/usageReport.js` and `test/doraReport.js`, in the shapes of [`analytics.md`](analytics.md): counts, percentages, hours and times only.
`__tests__/phone-check.test.jsx` checks it holds no name, amount, token or personal data (`fixtureLeaks`).
Before measuring Analytics and its Delivery topic, the run waits for their cards (`ANALYTICS_CARDS` in `e2e/phone.js`: `UsageCards`, `DeliveryTiles`, `ReleaseTrain`, each by a heading) and fails naming any that is missing (`missingCards`).
On each it measures horizontal overflow of the document and its cause (panel, table, menu bar), every control's box (kinds under 24 and 44 px), hover-only `title`s and the header's height.
**Dialogs:** each dialog of `DIALOG_NAMES` (`e2e/phone.js`) is opened from its page and checked for fit at 360 × 640 and 640 × 360: Close, Rebalance, Change password, and since #990 Active sessions, Download my data, Delete my account (its first screen only, never confirmed), the payoff modal, the futures hedge's switch-off, Reset link, the account links and the notification bell's dropdown.
How each opens is `DIALOGS` in `e2e/dialogs.js` (shared with the headers check since #1006); every one is left with Escape.
What a dialog needs is answered in the browser only, so nothing reaches a bot or the user database.
The answers are Close and Rebalance enabled (`enableOrderDialogs`), the hedge on with a canned switch-off preview (`HEDGE_ROUTES`), a manager added to the Users list with two demo accounts (`USERS_ROUTES`) and the bell's fixed list (`NOTIFICATION_ROUTES`).
Every close, rebalance, hedge switch and change to a user is refused or answered there.
While the dialogs are opened, any other write to `/api` (a method other than GET, HEAD or OPTIONS, `isApiWrite`) that no route of the spec answers is refused in the browser and fails the run, naming the request.
A dialog that cannot be opened at a viewport is listed in `DIALOGS_NOT_MEASURED` with its reason and reported as `{ opened: false, not_measured }`, the reason kept in the baseline too: the bell opens its page, not a dropdown, under 640 px.
Results: `docs/responsive-measured.json` and screenshots `test-results/phone/<page>-<width>.png`, both git-ignored.
**Baseline:** `e2e/phone-baseline.json` keeps today's overflows and small controls per page and width (`pages.<page>.widths.<width>`), so the check is green on them and fails on anything new, naming page, viewport and element (e.g. `income 360 px: page overflow now caused by Income › table (540 px wide)`).
A page not yet in the baseline is held to what the recorded pages accept at that width (the shared header and menu).
`UPDATE_PHONE_BASELINE=1 npm run test:phone` records a new baseline (also when the file is missing) and prints its entries one per line — the follow-up notes of the PR that commits it; commit it with the fix, never to hide a new overflow.
What it measures and why: [`docs/responsive-audit.md`](responsive-audit.md) "Measured in a browser".
Not part of `npm test` (Jest only).
`__tests__/phone-check.test.jsx` covers its measuring and comparing code in Jest.

### Content states

**Content states (#1018), report-only.** After the dialogs, the same run measures the screens a person sees with content, which the pages above show empty, at 360 × 800 and 390 × 844 (`STATE_WIDTHS`).
The list is `CONTENT_STATES` in `e2e/phoneStates.js`, in alphabetical order; how each is reached is `STATE_SETUP` in `e2e/contentStates.js`.
- The assistant panel with an answer and its source chips (`assistant-answer`), a report's request check (`assistant-request-check`), a draft request card (`assistant-draft`), the My requests tab (`assistant-my-requests`) and the monthly NPS card (`assistant-survey`).
  The question is typed in the panel as a person would; the reply is the fixed fixture of `e2e/assistantFixture.js`, answered in the browser: no model call (the run's monitor has no key), nothing stored.
  Flag, Did this help?, Send for review and the survey's answers are refused there.
- How it works with the BTC bot chosen (`how-it-works-bot`, `/how-it-works?bot=btc`): its pictures and cards, which the menu page (a bot picker on demo data) does not show.
- A USDC-settled bot (`usdc-overview`, `usdc-positions`, `usdc-income`, `usdc-worst-case`): a third demo bot, `cmd/monitor-demo -underlying SOL` on 127.0.0.1:18193, with every amount in USDC.
  The monitor stays wired to BTC and ETH only (`BOT_APIS`), so every other page is measured as before; while a USDC state is measured the browser is told the one bot is `sol` and its reads go to that demo (`PHONE_SOL_API`), GET only.
- The phone overview's price chart with a breakout hedge (`overview-price-chart`, `/?bot=btc`, #1072): no demo scenario runs the breakout method, so the BTC bot's `GET /api/bots/btc/hedge` is answered in the browser with `e2e/chartFixture.js` (five signals on the demo's own last 60 days, counted back from the run's day; made-up levels near the demo's price), its switch refused.
  The state shows once the chart's Signals pill is on screen (offered only when a signal is drawn on a candle).
  Besides the four findings it writes `states.overview-price-chart.chart`:
  - `widths.<360|390>` (`summariseChart`): the chart's width against the viewport, `fits` and `overflow_px` (past the viewport's edge or inside its frame), `drawn_text`, every button and link of the chart with its box and `under_44`, and `signal_labels`;
  - `drawn_text`: a canvas is not an SVG and its text cannot be read back, so the size is the chart's own constant, `CHART_FONT_PX` in `lib/chartSizes.js` (the axis, line names and signal labels), against the 12 px bar and × the device scale;
  - `signal_labels`: which labels on the same side of the candles share horizontal space, estimated from the bar spacing (the pane's width over the candles of the range shown plus the empty bars on the right) and each label's width as drawn at that size, keyed by its words and days back, no price;
  - `readout` (`readoutByTouch`, at 360 px): a second browser context with touch on (the run's session, its own write guard feeding the run's) taps, drags and long-presses the candles, each on a fresh load, and reads the corner readout; `shows_by` says per gesture whether another candle's open, high, low and close appeared, `ohlc_by_touch` answers yes or no for a tap or a drag.
    Drag and long press use Chromium's touch events (`Input.dispatchTouchEvent`); in WebKit only the tap is measured, the rest named in `not_measured`.
    The readout's text, its prices, is not kept.
Each state is measured for page overflow and its cause, controls under 44 px, form fields under 16 px (iOS zooms on focus; `measureFields` in `e2e/measure.js`) and clipped text (`measureResize`).
The results go under `content_states` in `docs/responsive-measured.json`: `states.<name>.widths.<360|390>`, `screens_with` per finding kind, `ranked` (each finding by the number of screens it is on) and `not_rendered`.
A state whose content never shows (its element, e.g. the draft card, not on screen within 20 s) is listed in `not_rendered` with the reason and has no figures: it is never counted as measured or clean.
Every click, fill, press and wait of a state is bounded by `ACTION_TIMEOUT` (20 s, `e2e/contentStates.js`): a control renamed or hidden lands in `not_rendered` instead of holding the run until its timeout.
Screenshots: `test-results/phone/state-<name>-<width>.png`.
`npm run test:phone` itself compares none of it with `e2e/phone-baseline.json`, and a content state fails no run there; since #1116 the phone ratchet (below) fails one whose overflow or small controls got worse, or one that no longer renders.
The write guard covers the states too: any write to `/api` no route answers is refused and fails the run, as for the dialogs.
`__tests__/phone-states.test.js` covers the summariser, the report, the field measure, the chart measure and its summaries, and the fixtures in Jest.

### WebKit pass

**WebKit pass (#1018), report-only, a local run.** iPhone Safari draws with WebKit, the check with Chromium.
`npm run test:phone:webkit` (`PHONE_WEBKIT=1`, the `webkit` project; `npx playwright install webkit` once) opens every page above and every content state in WebKit at 360 × 800 and 390 × 844 (`e2e/webkit.spec.js`).
It measures the same four findings and writes `e2e/webkit-report.json` (git-ignored, `engine: "webkit"`), apart from Chromium's figures; a page or state that does not render is listed in `not_rendered` with the reason.
Each page is opened with the Chromium run's `openPage`, so a page whose Analytics cards, consent notice or bell list never show is listed there too, not measured empty.
No finding fails it and it reads no baseline; only a write to `/api` no route answers fails it, as in the Chromium run.
It is not in CI: the WebKit browser and its system libraries are a second install of the job, and its run time has not been measured on CI's runner yet; `npm run test:phone` stays Chromium only.
The ranked findings of a reviewed run go in `docs/product/responsive-a11y-baseline.md` "Content states and the WebKit pass".

### Data use per page

**Data use (#1029), report-only.** Every poller of the monitor goes through `pollWhileVisible` (`lib/poll.js`): while `document.visibilityState` is hidden it asks for nothing, and on return it reads at once, then resumes its interval.
`npm run test:phone` also runs `e2e/datause.spec.js`: each menu page at 360 px, every response counted for a minute while visible, then for 15 s while hidden (`DATA_USE_WINDOWS_MS` in `e2e/dataUse.js`).
CI counts the same full minute since #1116 (`DATA_USE_CI_WINDOWS_MS`, 10 s before): the phone ratchet compares the visible figures with the baseline.
The page is told it is hidden by a `visibilitychange` event, as a phone's browser in the background does; headless Chromium keeps every tab visible.
It writes `e2e/data-use-report.json` (git-ignored): per page and state the requests (bot data `/api/bots/…`, other `/api`, assets), bytes and per-minute figures, and `ranked`, heaviest visible page first; the log prints the same ranking as a table.
Each window also records its distinct endpoints and the sum of each one's largest response (`endpoints`, `largest_bytes`): the ratchet's allowance for the pollers' timing.
The spec itself fails only on a bot data request sent while hidden (the visible figures are gated by the ratchet below); the ranking of a reviewed run goes in `docs/product/responsive-a11y-baseline.md` "Data use per page".
`npm run test:phone -- datause.spec` runs it alone; `__tests__/poll-visibility.test.jsx` covers the loop, the pollers while hidden and the report's helpers in Jest.

### In CI

**The CI job (#739).** CI's "Phone viewport check" job (`.github/workflows/ci.yml`, `phone`) sets up Go and Node, runs `npx playwright install --with-deps chromium`, then `npm run test:phone`, the full set of widths (Chromium only).
It runs on a pull request whose files need it (`scripts/agents/checkfail.py suites`, the `phone` suite): any non-doc file under `frontend/`, `cmd/monitor-demo/`, `internal/api/` (the API the demo serves) and `ci.yml`; a push to main, the nightly run and a manual run always run it.
A pull request that changes only strategy code, scripts or docs skips it, and a skipped job counts as passed for the required check.
**Reading a failure:** the log's `worse than e2e/phone-baseline.json:` lists one line per problem in the check's own words, page, viewport and element, e.g. `income 360 px: page overflow now caused by Income › table (540 px wide)`.
The screenshots (`test-results/phone/`) and `docs/responsive-measured.json` are attached to the run as the `phone-check` artifact when it fails.
**CI never records the baseline:** `recordRefusal` (`e2e/phone.js`) fails the run when the baseline is missing or `UPDATE_PHONE_BASELINE=1` is set under `CI`, and the job's last step fails if `e2e/phone-baseline.json` changed.
Recording stays a local step, committed in a reviewed PR.
A run better than the baseline passes and prints `Better than e2e/phone-baseline.json (n): the baseline can be tightened…`, one line per entry gone (`baselineSlack`).

### The phone ratchet

**The phone ratchet (#1116, epic E12).** The figures the run reports turn into one number per screen and metric, kept under `ratchet` in `e2e/phone-baseline.json`, and a screen may not get worse.
Screens: each page at 360 px (`overview 360 px`), each measured content state at 360 and 390 px (`state usdc-income 390 px`) and each dialog walked by keyboard (`dialog close (keyboard)`).
Metrics: page overflow (`overflow_px`), kinds of tap target under 44 px (`small_targets`), the smallest drawn text, held at 12 px when nothing is smaller (`smallest_text_px`), kinds of control with no visible focus or focus under 3:1, and a dialog's failed focus steps (`focus_failures`), and each menu page's visible requests and bytes per minute (`requests_per_min`, `bytes_per_min`).
Tolerances live in `e2e/ratchet.js` and are written as words in the baseline's `ratchet.tolerances`.
None for tap targets and focus failures; none for overflow on a screen that fits, and the check's 16 px wobble on one already overflowing; a tenth of a pixel for text.
For data use, one more response per endpoint the page polls (the pollers' timing), requests 10 % on top (`REQUESTS_TOLERANCE`: the first CI run counted up to 5.5 % more than the local baseline on the busiest pages) and bytes 5 % on top (`BYTES_TOLERANCE`, an assumption of the story).
`bash scripts/phone_ratchet.sh` (`frontend/scripts/phone-ratchet.mjs`) reads the last run's `docs/responsive-measured.json`, `e2e/a11y-report.json` and `e2e/data-use-report.json`; CI's phone job runs it after `npm run test:phone`, so only a pull request that needs the phone suite runs it.
It fails on a worse value, naming the screen, the metric, the baseline and the new value (e.g. `overview 360 px: kinds of tap target under 44 px (small_targets) is 9, baseline 8 (tolerance 0)`), on a screen or metric not in the baseline (a new page fails until its baseline is written) and on a baseline screen the run did not measure.
A better value passes and prints that the baseline can be updated: `bash scripts/phone_ratchet.sh --update` writes better values, new screens and drops screens no longer measured, locally only (it refuses in CI); a worse value keeps its baseline and is raised only by editing the file in a PR that says why.
`UPDATE_PHONE_BASELINE=1` leaves the `ratchet` section as it is.
The WebKit pass is not ratcheted: it does not run in CI.
`__tests__/phone-ratchet.test.js` covers the rules, one test per scenario of the story, and checks the committed section.

## The Overview's four answers

**The Overview's four answers (#489).** `__tests__/overview-four-answers.test.jsx` renders the desktop Overview with a mocked `useMonitor` on four fixtures: a profitable month, a loss, nothing held and stale data.
It fails when the page stops answering one of the four questions a newcomer asks in the first five minutes: what the bot holds, whether it makes money (net of fees, coin and USD, a loss as prominent as a gain), the worst case in money, and why it made its last trade (one click).

## Losses as visible as gains

**Losses as visible as gains (#582).** `__tests__/loss-visibility.test.jsx` extends the four answers to every other page that shows a result: Income, Details (pro), the phone overview, Worst case and Positions.
Its fixtures, in `test/resultFixtures.js`, carry the four answers' figures (the month ±0.00400 BTC, ±$410, net of fees) in the shape of each page's API: a profitable month, a loss and nothing held.
On the loss fixture each page's result must show a minus sign and its unit (colour is never the only cue), with the same size and weight classes, its own and inherited, as the gain on the profit fixture.
Worst case shows one estimate on both fixtures, so its gain is the calm day and its loss the 3σ fall of the same table.
A result inside a closed `<details>`, a `hidden` block or screen-reader-only text fails, naming the page; so does one dropped from the page.
On the nothing-held fixture each page says so in words and shows no 0.00000 or $0 standing for "nothing".
A new page that shows a result gets its row in the test's `PAGES` table.
Its checks (size and weight, folded away) are in `test/lossVisibility.js`, shared with the scenario test below.

## The four answers on the demo scenarios

**The four answers on the demo scenarios (#743).** `__tests__/scenario-answers.test.jsx` renders the desktop investor summary and the phone overview on the demo's own data for each usability scenario (baseline, mixed, drawdown, hedged, frozen), from `test/demoScenarios.json`.
It checks, from the rendered text, one answer per question of the usability kit's answer key: what is held, making or losing (each month's sign, a losing month named "· loss" on desktop and "down" in the phone's month bars), the worst case in money with its unit, and the last action with its reason.
In drawdown each loss must be in the same element, place and size as the baseline's gain, and not folded away; in mixed the open positions stay apart from the month's result.
In frozen (#975, the kit's section 6d: new risk frozen, a stopped put's repair held) the idle note must also be inside *What it holds*, shown, with its reason's sentence and what the person needs to do, beside the holdings and not in their place.
The same four checks run on the frozen demo idle for every reason `/api/summary` can give (`test/idleScenarios.js`); `first-screen-words.test.jsx` reads each of them for long sentences and undefined terms, and `loss-visibility.test.jsx` checks the frozen demo's losses against the baseline's gains.
A failure names the scenario, the layout (desktop or phone) and the question.
`test/demoScenarios.json` is what `cmd/monitor-demo` serves on `/api/positions`, `/api/status` and `/api/summary`; `tests/usability_keys_test.go` checks it against the kit's keys and rewrites it with `go test ./tests -run TestUsabilityKeys_FrontendScenariosAnswerTheKeys -args -update-scenarios` when the demo changes.

## How old the figures are

**How old the figures are (#961).** `__tests__/data-age.test.jsx` tests `lib/dataAge.js` (the limit, one second either side of it, a missing, zero or unreadable `as_of`, the age in words) and renders the investor summary, the phone overview, the Worst case page and the overview's tiles on the demo scenarios with a fixed `now`.
Each of the issue's scenarios is a `describe`: fresh data shows "as of" and its time under the cards with no warning; old data shows how many minutes old, the bot named and "Do not use them to decide anything.", the figures still on screen and dimmed; an unreachable bot is named while the other bot's lines stay normal; a missing `as_of` reads "time unknown" and counts as old.
Its guard runs the first-screen plain-words checks (`test/plainWords.js`, #844) on every age line, on every demo scenario and layout.

## Phone parity

**Phone parity (#996, epic E12).** `__tests__/phone-parity.test.jsx` renders `Monitor` on the fixture states of `test/phoneParityStates.js` (the shared result and demo fixtures, plus halted, frozen, held back, stale, bot down and monitor server down) and reads the desktop and phone layouts apart.
`test/phoneParity.js` is the one inventory: each fact or action of the desktop overview, whether it is a risk item, and its phone status: `on_screen`, `elsewhere` (page and taps from the phone overview) or `missing` (with one recommendation).
Text only a screen reader gets, and text folded away, does not count as shown.
The test fails on:
- a desktop region, heading, button, link or alert that no entry's `covers` matches, naming it;
- an `on_screen` item the phone overview stops showing, or an `elsewhere` item its page does not show, naming the item and the state;
- a `missing` item the phone overview now shows, asking for the entry to be updated;
- width-dependent code under `app/` or `components/` (`sm:hidden`, `sm:block`, `max-sm:`, `PHONE_QUERY`, `matchMedia`) that `WIDTH_BRANCHES` does not list;
- a committed `docs/product/responsive-phone-parity.md` that differs from the inventory (`UPDATE_PARITY_SHEET=1 npm test -- phone-parity` rewrites it).

An item the desktop overview shows only in a new situation needs a fixture state for it, or the completeness check cannot see it.

## Accessibility baseline

**Accessibility baseline (#310).** `__tests__/a11y.test.jsx` renders every panel and dialog (and the sign-in form) with test data and runs axe-core (`jest-axe`, helper `test/a11y.js`; colour contrast is left to the browser audit — jsdom has no layout).
Today's violations are counted per component and rule in `__tests__/a11y-baseline.json`: a new rule or a higher count fails `npm test` naming the component and the rule; a lower count fails asking to lower the baseline.
`UPDATE_A11Y=1 npm test` rewrites the file from real axe output (never hand-edit it; commit it with the fix).
A new panel or dialog gets its case in that test.
Every axe run goes through `axeCounts` or `pageAxeCounts`, which wait for the previous run (`serialAxe`, #865): axe throws "Axe is already running" when a timed-out test left its run going.

## Colour contrast, text size and tap targets

**Colour contrast (#763, epic E12).** `__tests__/a11y-tokens.test.js` measures every text-on-background pair the pages use (its `PAIRS`) from the tokens of `app/globals.css` and the Tailwind colours of `test/tailwindPalette.js`, against WCAG AA: 4.5:1 for body text, 3:1 for large text.
A background with an opacity (`bg-loss/15`) is painted over the panel first, as the browser does.
Today's failures are pinned in `KNOWN_FINDINGS`: they pass; a new failing pair fails naming it, where it is seen, its ratio and the bar; a pinned pair that now meets AA fails until it is removed.
A text colour class used in `app/` or `components/` without a pair fails too, so a new colour cannot skip the check.
The monitor has one theme (dark); a light theme added to the stylesheet fails the test until its tokens and pairs are in it.
The rules are in `lib/a11y.js` (`contrastRatio`, `meetsAA`, `tapTargetOk`, `MIN_TEXT_PX` 12, `MIN_TAP_PX` 44).

**Small text and tap targets (report-only).** `npm run test:phone` also writes `e2e/a11y-report.json`: for each page at 360 px, the texts under 12 px (`small_text`) and the controls under 44 × 44 px (`small_targets`), one entry per kind with a CSS `selector` of the first element, its size and how many there are.
**Chart labels at their drawn size (#990):** text inside an SVG is reported at the size it is drawn on screen, its font size × the SVG's scale (the vertical scale of `getScreenCTM()`: a `viewBox` twice as wide as its box draws a 12 px label at 6 px).
Each such entry carries `css_font_px` (its computed size) and `chart` (the outer `<svg>`'s `aria-label`, its `<title>`, else its panel) in the key: `Overview › chart "BTC price…" › text "…"`.
HTML text keeps its computed font size.
The spec's fixture pages (`text measure: …`) check both.
`ranked` lists every finding by the number of pages it is on, most first — the order of `docs/product/responsive-a11y-baseline.md`.
It fails nothing yet: the baseline is accepted first, as with the coverage floor; the fixes come with the E12 UI stories.

**Keyboard and focus (report-only, #963).** The same run walks each page with the keyboard at 360 × 800, the assistant aside: from the top, Tab up to 80 stops (`MAX_TAB_STOPS`), reading each stop in the page (`focusStep`, `e2e/measure.js`) and again unfocused (`unfocusedStops`).
`summariseKeyboard` (`e2e/phone.js`) lists, per page, the controls with no visible focus (no outline or box-shadow change), those whose indicator is under 3:1 against the colour behind them, and the first control reached out of reading order, each with its reason, key and selector.
It then opens Close (Details), Rebalance (Account) and the assistant (Overview) with Enter on the focused button and records pass or fail for each step: focus moved inside, Tab stays inside, Escape or Cancel closes, focus back on the opener (`dialogKeyboard` in the spec, `summariseDialogFocus`).
The results go under `keyboard` in `e2e/a11y-report.json` with a `keyboard.ranked` list shaped like `resize.ranked`, and their counts under `keyboard` in `e2e/phone-baseline.json`, which `compareToBaseline` never reads: the run exits 0 whatever it finds.
Transitions are switched off during the walk, so each stop is read in its final style.
Fixture pages in the spec (`keyboard measure: …`) check the walk on a button with its outline removed, a DOM order unlike the visual order, a row in a box that scrolls sideways and a dialog with a focus trap; `__tests__/phone-check.test.jsx` covers the summarisers on fixtures.
The counts and what each fix needs: `docs/product/responsive-a11y-baseline.md` "Keyboard and focus".
