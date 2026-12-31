# frontend

Folder notes for `CLAUDE.md`; UI/UX documentation lives in `frontend/README.md` (setup, structure, index) and one file per area under `frontend/docs/` (#462).

- **Docs by area** (#462): a new page, route or rule goes in its area's file, one sentence per line; a route is a heading of its own, never a table row, so two new routes land in different places.
  - `scripts/docs_nothing_lost.py <old> <new files…>` lists the sentences of an old document missing from the files it was split into (`--links` also checks the links).

- **Monitor pages and the menu** (product owner, 2026-10-27):
  - every change that adds, renames or removes a monitor page updates the menu in the same PR (`frontend/lib/menu.js`, #385), or names the page in the menu test's allow-list with its reason;
  - the test fails on a page that is in neither.
  It also updates the user-facing guide, `frontend/content/monitor-guide.md` (#418): one `##` section named as the menu item; `tests/monitor_guide_test.go` fails on a menu page with no section.
  Then re-run `go test ./tests -run Help -args -update-help` (the guide is an assistant source).
  - The planned Lab page (E9, not built): its spec, menu change and menu-test expectations are in `docs/product/lab/lab-screens.md` (#841).

- **The password rule beyond length** (#680): `guessablePasswordProblem` (`lib/auth/password.js`) is its one definition, the list is `lib/auth/commonPasswords.js`; a new way to set a password calls it (`frontend/docs/sign-in.md` "Passwords").

- **Manager–account links** (#760, epic E7): `lib/auth/accountLinks.js` (the registry's status file, the bot → account rule and the refusal in words), `account_links` in `auth.db`, `components/AccountLinksDialog.jsx` on the Users page;
  a new route that targets a bot calls `refuseOtherAccount` after its role check and is `linked: true` in `STATE_CHANGING_ROUTES`, or the role matrix fails (`frontend/docs/users-and-roles.md`).

- **Changes to your account** (#1077, epic E7): `lib/accountChanges.js` (pure: which audit lines are a change to a person's account made by someone else, and their words) and `lib/accountChangesServer.js` (reads the audit trail since the previous sign-in);
  the bell lists them under Needs you and Active sessions shows and acknowledges them (`frontend/docs/sign-in.md` "Changes to your account").
  A new audit action that changes someone else's account goes in `ACCOUNT_CHANGE_ACTIONS`, its words and the `change` property of the event plan.

- **The read matrix** (#782): a new `GET` route under `app/api` needs its row in `READ_ROUTES` (`lib/auth/routeRoles.js`: roles, `token`, why), or `__tests__/read-matrix.test.js` fails naming it.

- **The team's cards in the Ask panel** (#446, #498): `NpsCard.jsx` and `AnswersCard.jsx`, one at a time (NPS first, never both in one tab);
  their due rules share `surveyNotEligibleReason` (`lib/analytics/nps.js`) and are decided on the server from the user's row, so a new card reuses it rather than a second copy.

- **Did this help?** (#579): `components/HelpfulButtons.jsx` under an `answered` reply posts `POST /api/assistant/feedback` (a `feedback` line in `assistant.jsonl`, `frontend/docs/assistant.md` "Routes");
  `cmd/assistantreview` reports `helped`, `not_helped`, `no_feedback`, `helped_pct` (from 10 responses) and `response_pct` per kind — the person's opinion, never a measure of correctness.

- **The Overview's four answers** (#489, epic E3): `__tests__/overview-four-answers.test.jsx` renders the desktop Overview on four fixtures (profit, loss, nothing held, stale)
  and fails when a redesign drops one answer: the positions per strangle, the month net of fees in coin and USD (a loss as prominent as a gain),
  the worst case in money, and the last trade's one-click Why? (`LastTrade`, from `/api/summary`'s `last_action`).
- **The hedge's lines in plain words** (#679, epic E3): `lib/hedgeWords.js` has one sentence per `orders.Hedge*` change and `shed_hedged`, for the Activity page and "Since you last looked";
  a new hedge change needs its sentence there (`__tests__/hedge-words.test.jsx` reads the Go constants), besides the bot's own in `internal/api/explain.go`.
  A hedge trade newer than the last option trade is the Last action (#794, `kind: "hedge"`): `hedgeActionWhat` words it on the desktop summary, the phone card and the band's last trade.
- **Losses as visible as gains** (#582, epic E3): `__tests__/loss-visibility.test.jsx` renders Income, Details (pro), the phone overview, Worst case and Positions on the shared fixtures of `test/resultFixtures.js` (profit, loss, nothing held)
  and fails, naming the page, on a loss without its minus sign and unit, smaller or lighter than the gain, folded away, or a 0 shown for nothing held; a new page that shows a result gets its row in `PAGES`.
  Its checks live in `test/lossVisibility.js`.
- **Colour contrast pinned** (#763, epic E12): `__tests__/a11y-tokens.test.js` checks every text-on-background pair (`PAIRS`) against WCAG AA from `app/globals.css` and `test/tailwindPalette.js` (rules in `lib/a11y.js`);
  a new text colour needs its pair, a new failing pair fails, and a fixed one leaves `KNOWN_FINDINGS`. `npm run test:phone` writes `e2e/a11y-report.json` (small text, small tap targets at 360 px), report-only.
  The pairs and `KNOWN_FINDINGS` live in `test/contrastPairs.js`; `__tests__/contrast-candidates.test.js` (#878) writes the designer's sheet of the nearest passing colours, `docs/product/responsive-a11y-contrast-candidates.md` (`UPDATE_CONTRAST_SHEET=1` regenerates it).
  `__tests__/a11y-pages.test.jsx` (#840) pins each menu page's and the phone overview's screen-reader structure (axe, `PAGE_RULES`) in `a11y-pages-baseline.json`, ranked in `docs/product/responsive-a11y-baseline.md`; a new menu page gets its row in `PAGES`.
- **Phone parity** (#996, epic E12): `__tests__/phone-parity.test.jsx` checks the inventory of `test/phoneParity.js` (every fact and action of the desktop overview: `on_screen`, `elsewhere` with its page and taps, or `missing`).
  A new region, heading, button, link or alert on the desktop overview, and new width-dependent code under `app/` or `components/`, fail until listed (`ITEMS`, `WIDTH_BRANCHES`).
  The sheet `docs/product/responsive-phone-parity.md` is generated (`UPDATE_PARITY_SHEET=1 npm test -- phone-parity`).
- **Text resize and reflow** (#887, epic E12): the same phone run repeats each page at 200 % root font size and at 320 px (`measureResize`, `RESIZE_PASSES`)
  and writes overflow, clipped text and off-screen controls under `resize` in `e2e/a11y-report.json`, report-only; ranked in `docs/product/responsive-a11y-baseline.md`.
- **Keyboard and focus** (#963, epic E12): the same run Tabs through each page at 360 px and opens Close, Rebalance and the assistant by keyboard (`walkKeyboard`, `dialogKeyboard`; pure `summariseKeyboard`, `summariseDialogFocus`)
  and writes visible focus, focus contrast, tab order and dialog focus steps under `keyboard` in `e2e/a11y-report.json` (counts in `e2e/phone-baseline.json`, never compared), report-only.
  `__tests__/keyboard-candidates.test.js` (#977, generator `test/keyboardCandidates.js`) writes the designer's decision sheet for them, `docs/product/responsive-a11y-keyboard-candidates.md`
  (nearest passing focus colours, first focus per dialog, Details skip options; `UPDATE_KEYBOARD_SHEET=1 npm test -- keyboard-candidates` regenerates it, and the test fails when it is stale).
- **Chart labels, off-menu pages and dialogs** (#990, epic E12): `small_text` in `e2e/a11y-report.json` reports SVG text at its drawn size (font size × the SVG's scale, `drawnPx`), with its chart named.
  The run also measures `notifications` and `reset` (signed out), the overview with the consent notice it waits for, and every dialog of `DIALOG_NAMES` for fit; what each needs is answered in the browser (`DIALOGS` in `e2e/dialogs.js`, shared with the headers check), nothing reaches a bot.
  Any other write to `/api` while the dialogs are open is refused and fails the run (`isApiWrite`).
  A dialog that cannot open at a viewport goes in `DIALOGS_NOT_MEASURED` with its reason; a new dialog gets its `DIALOGS` entry and a locally recorded baseline line (`frontend/docs/testing.md`).
- **Content states and the WebKit pass** (#1018, epic E12), report-only: the same run measures `CONTENT_STATES` (`e2e/phoneStates.js`, alphabetical; setup in `e2e/contentStates.js` `STATE_SETUP`) at 360 and 390 px into `content_states` of `docs/responsive-measured.json`, never compared.
  The assistant's replies are `e2e/assistantFixture.js`, the USDC bot is a third demo (`cmd/monitor-demo -underlying SOL`) answered in the browser only (`BOT_APIS` stays BTC and ETH); a state that does not show is listed in `not_rendered` with its reason.
  A new state gets its `CONTENT_STATES` row and `STATE_SETUP` entry (`__tests__/phone-states.test.js` fails otherwise).
  `overview-price-chart` (#1072) answers a breakout hedge in the browser (`e2e/chartFixture.js`) and adds `chart`: drawn text size from `lib/chartSizes.js`, fit, controls, signal label overlaps, the readout by touch.
  `npm run test:phone:webkit` (`PHONE_WEBKIT=1`, local only) runs every page and state in WebKit into `e2e/webkit-report.json`; only an unanswered `/api` write fails it.
  Both passes open a page with `openPage` (`e2e/pageTargets.js`); every action of a state is bounded by `ACTION_TIMEOUT`, so a missing control lands in `not_rendered`.
- **Polling pauses while hidden** (#1029, epic E12): every poller goes through `pollWhileVisible` (`lib/poll.js`): nothing is read while the page is hidden, a read at once on return; a new poller uses it, never its own `setTimeout` loop.
  `e2e/datause.spec.js` (in `npm run test:phone`) writes each menu page's requests and bytes, visible and hidden, to `e2e/data-use-report.json`, ranked in `docs/product/responsive-a11y-baseline.md` "Data use per page"; it fails only on a bot read while hidden.
- **The phone ratchet** (#1116, epic E12): `bash scripts/phone_ratchet.sh` (rules in `e2e/ratchet.js`, CLI `scripts/phone-ratchet.mjs`) turns the run's reports into one number per screen and metric under `ratchet` in `e2e/phone-baseline.json`
  (overflow, kinds of tap target under 44 px, smallest drawn text, focus failures, visible requests and bytes per minute) and fails on a worse one, naming screen, metric, baseline and value; CI's phone job runs it after `npm run test:phone`.
  A new screen fails until written; `--update` (local only) writes better values and new screens, a worse one is raised only by hand in a PR that says why; tolerances in `e2e/ratchet.js` (`frontend/docs/testing.md` "The phone ratchet").
- **The four answers on the demo scenarios** (#743, epic E3): `__tests__/scenario-answers.test.jsx` renders the investor summary and the phone overview on `test/demoScenarios.json` (the demo's data for baseline, mixed, drawdown, hedged, frozen)
  and fails, naming the scenario, the layout and the question, when the first screen stops answering a question of the usability kit's key (docs/usability/e3-investor-monitor-test.md).
  On hedged (#827, the kit's section 6c) it also fails when the Last action is not the hedge trade or the worst case shown is not the one with the perpetual.
  On frozen (#975, section 6d) it also fails when the idle note is missing, folded away or in place of the holdings; the three guards (and `loss-visibility.test.jsx`) also run it idle for every reason `/api/summary` can give (`test/idleScenarios.js`).
- **The first screen in plain words** (#844, epic E3): `__tests__/first-screen-words.test.jsx` reads the four sections of the investor summary and the phone overview on every demo scenario with `longSentences` and `undefinedJargon` (`test/plainWords.js`)
  and fails naming the scenario, the layout, the section and the sentence or term; fix the wording in the component or its word map, or put a term that must stay in its `ALLOW` with a one-line reason.
  A long sentence the bot writes itself (Go) sits in `KNOWN_LONG` until fixed there; a fixed one must leave it.
  The desktop worst case shows the model in plain words, the bot's formula under "How it is computed".
