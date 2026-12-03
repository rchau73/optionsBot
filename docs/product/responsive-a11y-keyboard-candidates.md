# Keyboard and focus: a decision sheet (E12, #977)

A decision sheet for the designer, for the four keyboard findings of the accessibility baseline (`responsive-a11y-baseline.md`, "Keyboard and focus", measured in #963): the options, and what each does to the rest of the monitor.
It changes no colour, token, class or component, and builds none of the options: the designer picks once the prototype (#654) is approved, and the fixes are later UI stories.

**Generated** by `frontend/__tests__/keyboard-candidates.test.js` from `app/globals.css`, the focus classes in `components/` and `app/`, and `e2e/phone-baseline.json`; do not edit by hand.
When a token, a surface or a control's ring changes the test fails and asks for `UPDATE_KEYBOARD_SHEET=1 npm test -- keyboard-candidates` from `frontend/`.

## #1 The focus colour

Now: Chrome's default ring `#005fcc`, lowest 2.45:1 (WCAG 1.4.11 needs 3:1). It fails on a surface where the ring is the only cue.

**The rule to decide:** one token for every control, whatever it sits on. The surfaces it must reach are:

| Surface | Colour | Where it is seen | Default ring now |
|---|---|---|---|
| `surface` | `#0b1120` | the page background: Filters, the menu bar | 3.15 ✓ |
| `panel` | `#111a2e` | every panel body, and the dialogs' own panel | 2.90 ✗ |
| `slate-800` | `#1d293d` | chips, tabs, the consent bar | 2.45 ✗ |
| `slate-900` | `#0f172b` | the assistant's and survey's text boxes | 2.98 ✗ |

Controls that draw a ring by class today (counted from the source: one per class string):

| Ring colour | Controls | Files |
|---|---|---|
| `outline-testnet` | 91 | 61 files |
| none of its own (the browser's default `#005fcc`) | 13 | `components/ConsentNotice.jsx`, `components/DashboardTiles.jsx`, `components/HedgeRows.jsx`, `components/IncomePage.jsx`, `components/InvestorSummary.jsx`, `components/Monitor.jsx`, `components/Panel.jsx`, `components/PayoffCard.jsx`, `components/PhoneOverview.jsx` |

The default-ring count is the classes with `focus-visible:outline` and no colour. A button with no ring class at all (the dialogs' buttons) shows the browser's own two-tone ring, which the keyboard pass calls "not computed"; a token class would change those too, in the fix story.

| Option | Colour | On `surface` | On `panel` | On `slate-800` | On `slate-900` | Hue moved | Distance from now |
|---|---|---|---|---|---|---|---|
| Nearest lighter blue | `#1c71d2` | 3.89 ✓ | 3.59 ✓ | 3.03 ✓ | 3.69 ✓ | 0° | 34 |
| Lighter blue with room | `#5292dc` | 5.83 ✓ | 5.37 ✓ | 4.54 ✓ | 5.53 ✓ | 0° | 98 |
| The `testnet` token | `#38bdf8` | 8.79 ✓ | 8.09 ✓ | 6.84 ✓ | 8.33 ✓ | 14° | 118 |

What each option does to the controls:

| Option | How it is found | Controls whose ring changes | Controls that keep it |
|---|---|---|---|
| Nearest lighter blue | the default ring lightened toward white in 1 % steps, hue kept, until every surface reaches 3:1 | 104 (13 default-ring controls and all 91 `outline-testnet` controls move to this colour) | 0 |
| Lighter blue with room | the same, until every surface reaches 4.5:1 (a thin 2 px ring is easier to see with room to spare) | 104 (13 default-ring controls and all 91 `outline-testnet` controls move to this colour) | 0 |
| The `testnet` token | the colour the controls with `outline-testnet` already use, so one token for all | 13 (13 default-ring controls turn `testnet` blue (no `outline-testnet` control changes)) | 91 |

Recommendation (the designer's call): the `testnet` token. It already passes on every surface, changes only the controls that fail today, and makes one token the whole rule. A new lighter blue is the choice if the ring should differ from the testnet accent.

## #2 and #3 Where focus goes when a dialog opens

First-focus options for each dialog. Each row says what the code does now; the trade-off is in words under the table.

| Dialog | Today: first focus | Today: Tab | Today: on close | Recommended first focus |
|---|---|---|---|---|
| Close (Details, `ManualClose.jsx`) | the opener "Close…" keeps focus (the dialog has no focus move) | none: Tab leaves for the page behind it | back on the page, not on "Close…" | Cancel, the safe choice |
| Rebalance (Account, `Rebalance.jsx`) | the opener "Rebalance" keeps focus | none: Tab leaves for the page behind it | back on the page, not on "Rebalance" | Cancel, the safe choice |
| Assistant, on (`AssistantPanel.jsx`) | the input takes focus when the sheet mounts (`input.current?.focus()`) | a trap on the phone sheet only (`FOCUSABLE`, first and last) | back on "Ask" (passes) | the input, as today |
| Assistant, off (`AssistantPanel.jsx`) | the input is disabled, so the focus call does nothing and focus stays on "Ask" | the phone trap runs, but its first stop is the close button | back on "Ask" (passes) | the close button, or the off notice made focusable |

The options for a dialog's first focus:

- **Cancel** (the safe choice): a keyboard user who presses Enter by reflex cancels instead of closing a position or resizing the book. One extra Tab to reach the confirm button. Right for Close and Rebalance, which place orders.
- **The title** (`tabIndex=-1`, focused by code): a screen reader reads the question first, and Enter does nothing. Costs one Tab to reach any button, and needs a focus style of its own. Right where the first action is not obviously safe.
- **The first field**: fastest to type into. Close and Rebalance have no field; the assistant's input is this option, which is why it is the recommended one there.

What the assistant's phone sheet already has, and what sharing one trap takes:

- Already in `AssistantPanel.jsx`: first focus on the input, Tab wrapping between the first and last focusable, Escape closing, and focus returning to the opener.
- To share one trap: move the Tab wrap and the opener return into one hook (`useDialogFocus(ref, { first, onClose })`), used by the three dialogs; each passes its own first-focus target. One place to test, and the assistant's desktop side panel (no trap, by design) opts out. A story of its own, after the designer picks the targets.
- Assistant off: the sheet's input is disabled, so the target must be another control. The close button keeps the sheet usable by keyboard; the off notice (made focusable) tells a screen-reader user why first.

Recommendation (the designer's call): Cancel for Close and Rebalance, the input for the assistant on, the close button for the assistant off; one shared trap that also returns focus to the opener.

## #4 Details has 80 or more Tab stops

Measured at 360 px: 80 Tab stops, the cap of the keyboard pass (`frontend/e2e/phone-baseline.json`), so the real count is higher. A keyboard user reaches the end of the page only by tabbing through each row.

| Row | Stops per row | Which |
|---|---|---|
| A leg in the positions table (`PositionsTable.jsx`) | 1–2 | the strike (opens the payoff chart), and "Close…" while the bot allows it |
| A held leg (`HeldLegs.jsx`) | 1 | the open leg's name (opens the payoff chart) |
| A trade in the history (`TradeHistory.jsx`) | 2 | the expand arrow, and "Why?" |

| Option | What a keyboard user gains | What it costs |
|---|---|---|
| A. A skip link to the end of each table ("Skip the positions table"), the first stop of the table | Jumps over dozens of stops in one key; a screen reader lists it | One link and one anchor per table; the rows stay as they are |
| B. Fewer stops per row: a row menu (one button that opens Close, Why? and the chart) | 1 stop per row instead of 2–3, so 80 stops reach about twice as many rows | A new menu control to design, build and test; one more press to reach an action; the chart link loses its direct stop |
| C. Leave it | Nothing new | The page stays at 80+ stops; a keyboard user still tabs through every row to reach what follows the table |

No option is built here. Recommendation (the designer's call): A now (cheap, no layout change); B only if the row actions grow.
