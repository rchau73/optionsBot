# Phone screens: the spec for the prototype (E12, #1049)

The developer-ready spec of what changes in the monitor on a phone, the brief the designer prototypes from and a person approves.
Nothing here is built: no component, style, route or menu entry changes with this document.

The measurements and their tables stay where they are, and this spec only decides from them:
- [responsive-phone-parity.md](responsive-phone-parity.md): what desktop shows that a phone does not (#996).
- [responsive-a11y-baseline.md](responsive-a11y-baseline.md): tap targets, text size, screen reader, keyboard and focus (#763, #963).
- [responsive-a11y-contrast-candidates.md](responsive-a11y-contrast-candidates.md): the passing colours for each failing pair (#878).
- [responsive-audit.md](../../frontend/docs/responsive-audit.md): what breaks at 360 px, panel by panel (#207).
- Tickets #944 (touch sizes) and #977 (keyboard and focus).

## 1. Job and metric

- **Who:** a person who checks their bot from a phone (any role).
- **Job:** "When I look at my phone, tell me whether something is wrong and how close I am to losing, without opening a laptop."
- **Metric:** desktop items missing on a phone, and the risk items among them, as counted by the parity inventory.
  - Today: 10 missing, 2 of them risk items.
  - After the first slice: 8 missing, **0 risk items** (the target).
  - After every story: 3 missing, all accepted in section 4.
- **Guardrails:** no sideways scroll at 360 px; a loss stays as visible as a gain; no screen shows 0 for a figure it does not have; no new action and no extra click on an existing one.
- **Counter-metric:** the phone overview's data use per minute (baseline "Data use per page") is measured again after the P&L chart ships.

## 2. First slice

Risk first: the screen that says nothing, then the two risk items.

| Order | What | Item | Why first |
|---|---|---|---|
| 1 | The phone overview says that the monitor server does not answer | `monitor-error` | today the screen is blank, which reads as "nothing to worry about" |
| 2 | How old the gamma reading (GEX) is | `gex-age` | without a fresh reading the bot opens nothing, and no phone page says how old it is |
| 3 | How far the price is from each strangle's nearest break-even | `break-even-distance` | the one number that says how close a strangle is to losing |

`monitor-error` is not counted as missing, because the Account page shows it, but the phone overview itself is blank.
Everything else follows in section 11's order.

## 3. What does not change

- The desktop layout (640 px and wider).
- The phone overview's order: month's result, hedge line, market regime, what it holds, making or losing, worst case, last action, "Since you last looked".
- Every route: all the figures below are already read by the page.
- Roles: user, manager and admin see the same screens.

## 4. Every missing item, decided

**Show** puts it on the phone overview, **link** leaves it on a page the overview links to, **accept** leaves it out on a phone.

| Item | Decision | Where it goes, or why not |
|---|---|---|
| `gex-age` | show | market regime card, first line (screen B) |
| `break-even-distance` | show | "What it holds" card (screen C) |
| `regime` | show | market regime card, beside the GEX age (screen B) |
| `trend` | show | market regime card, with its reason behind "Why?" (screen B) |
| `pnl-coin` | show | "Making or losing" card (screen D) |
| `first-day-chart` | show | under the first-day steps (screen E) |
| `last-trade-detail` | link | the last action card's "All actions, explained →" already goes to Activity; nothing new on screen |
| `month-closes` | accept | a count beside a result the phone already shows |
| `totals-usd` | accept | the phone shows one bot at a time, each with its own dollars |
| `net-delta-tip` | accept | the phone has no Net delta tile; the glossary and the assistant explain the term |

The UI story for `last-trade-detail` first checks that Activity shows those numbers, then moves the item to "elsewhere" in the inventory.

## 5. Screens at 360 px

Every screen below keeps one column, no sideways scroll and controls of 44 px.
New text is 12 px or more; existing chart labels keep their size and stay a baseline finding.
A stale bot keeps today's rule: the warning with the figures' age comes first and the cards are dimmed, never hidden.

### Screen A: monitor server unreachable (first slice)

**What changes:** the overview shows a message where today it shows nothing.
**Where:** a header with "optionsBot" only, then one card in the page's main area.
The coin switch and the TESTNET / LIVE badge are left out, because the page does not know them yet.

| State | What the screen says |
|---|---|
| Loading | "Loading your bots…" |
| Monitor unreachable | Heading "The monitor is not answering". "No figure is shown: {reason}." "Your bot may still be trading. This page tries again on its own." |
| Error: no bot configured | "No bot is set up on this monitor." |
| Stale | does not apply: there are no figures yet. Once bots have loaded, a lost connection shows today's per-bot warning |

**Keyboard and screen reader:** the heading is the page's h1, inside `<main>`.
The unreachable message is a `role="alert"`, announced once; the retries do not repeat it.
There is nothing to press, so focus does not move.

### Screen B: market regime card (GEX age in the first slice; regime and trend later)

**What changes:** a line of words above the chart: the regime, a side shed if any, the trend and the GEX age.
**Where:** inside the "{coin} market regime" card, between its title and the chart; the items wrap onto two lines.
It uses the desktop band's own words, for example "NEGATIVE · confirmed", "trend bear" and "GEX 40s ago".
"Why?" (44 px) after the trend opens its reason as text under the line.

| State | What the line says |
|---|---|
| Loading | today's "Loading the summary…" for the whole screen |
| Stale gamma reading (over 5 minutes) | the age in the warning colour, then "Too old: the bot opens nothing new." |
| No gamma reading yet | "GEX unknown: no snapshot yet. The bot opens nothing new." |
| Regime or trend unknown | "regime unknown", "trend unknown", with the reason behind "Why?" |
| Error (bot not answering) | today's alert; no line and no chart |
| Monitor unreachable | screen A |

**Keyboard and screen reader:** plain text, read before the chart.
"Why?" is a button named "Why the {coin} trend is {trend}", with `aria-expanded`.
The warning is told by its words, not by its colour.
A reading that turns stale is announced once through a polite live region.

### Screen C: "What it holds" card (first slice)

**What changes:** one line per strangle: "25 d slot: spot 4.2 % from a break-even".
**Where:** under the card's range bar, closest to losing first.
A strangle past a break-even reads "past a break-even", in the loss colour, and comes first.

| State | What the card says |
|---|---|
| Loading | "Loading the strangles…" under today's sentence |
| Nothing held | today's "Nothing open right now."; no distance line |
| Stale | the lines dim with the rest of the cards |
| Strangle list could not be read | "Break-even distance unknown: {reason}." in the warning colour; the rest of the card stays |
| Price or break-evens unknown | "25 d slot: spot unknown" or "25 d slot: break-evens unknown", never 0 % |
| Monitor unreachable | screen A |

**Keyboard and screen reader:** a list, so the number of strangles is announced.
Each line is a full sentence with its slot; there is nothing to press.
"Break-even" has its glossary tip once, on the card, not on every line.

### Screen D: "Making or losing" card, P&L over time

**What changes:** the P&L chart of the shown bot, net of fees, in its own coin, with 1d, 1w and 1m buttons (1w first).
**Where:** under the month bars, above "Month by month →".
No USD switch on a phone: Details already has the dollar chart.

| State | What the chart's place says |
|---|---|
| Loading | "Loading…" |
| No history | "No history for this range yet." |
| Error | the chart's own error line; the month's figures above stay |
| Stale | dims with the rest of the cards |
| Monitor unreachable | screen A |

**Keyboard and screen reader:** the range buttons are a group named "P&L range", 44 px, with `aria-pressed`.
The chart is an image named with the current total and realised figures, so no figure depends on seeing the line.
Solid and dashed lines are explained in words under the chart.

### Screen E: first day

**What changes:** the market regime card (chart and its level buttons) appears under the first-day steps.
**Where:** after "How it works: a strangle in four pictures →".

| State | What the card says |
|---|---|
| Loading or no candles yet | the chart's own "Candles unknown" message |
| No gamma reading yet | screen B's line |
| Stale | the card dims and shows the figures' age |
| Error (bot not answering) | today's alert ("Summary unavailable: … The {coin} bot is not answering"); no first-day panel and no chart |
| Monitor unreachable | screen A |

**Keyboard and screen reader:** the steps stay first in reading and Tab order; the level buttons follow, 44 px, with `aria-pressed`.

### Screen F: another bot in trouble (only if question 2 is yes)

**What changes:** a warning that names each bot, other than the one shown, whose header would show a warning chip.
**Where:** one box under the header, above everything else, also over the first-day panel and the shown bot's own alert.
The shown bot keeps today's chips in the header, and the coin switch is how to open the other bot.

| State of the other bot | What the box says |
|---|---|
| Halted | "ETH is halted: the kill switch fired." |
| Offline | "ETH is offline: it is not answering." |
| Stale | "ETH is stale: no update in the last seconds." |
| Loop stalled | "ETH: its trading loop has stalled." |
| IM over limit | "ETH: its initial margin (IM) is over the limit." |
| One bot with two troubles | only the first that applies, in the order above |
| More than one bot in trouble | one sentence per bot in the same box, halted bots first |
| Loading, no trouble, or only one bot set up | no box; it never says that all is well |
| Monitor unreachable | screen A |

**Keyboard and screen reader:** the box is a `role="alert"`, announced when it appears or its words change, not on every refresh.
The words name the coin and the trouble, so nothing depends on colour.
There is nothing new to press, so focus does not move.

## 6. Touch sizes

Measured in the baseline (findings 1 and 5 of its ranked table, and its later tables) and tracked in #944.

**Recommendation:** under 640 px every control gets a hit area of at least 44 × 44 px and every form field 16 px text; from 640 px up the look stays as today.
Where a control is inside a dense row, the row grows rather than the targets overlapping.

## 7. Keyboard and focus

Measured in the baseline's "Keyboard and focus" and tracked in #977.

**Recommendation:** one focus ring colour for every control, the `testnet` outline that already passes.
Close and Rebalance open with focus on "Cancel", keep Tab inside and return focus to the button that opened them.
With the assistant off, its sheet opens with focus on its close button.

## 8. Contrast

The failing pairs and their candidates are in the contrast sheet.

**Recommendation:** never change the colour of a figure.
Give filled buttons and badges a darker background token of their own (the sheet's darker-background candidates for findings 2, 6 and 9).
On tinted boxes use the sheet's weaker tint (findings 3, 7, 10 and 11).
A disabled button is exempt, but its reason is printed under it, because a phone has no hover.

## 9. Menu

No page is added, renamed or removed, so `frontend/lib/menu.js` and the menu test do not change.
Each UI story that changes what a person sees updates `frontend/content/monitor-guide.md`, adds a golden question and runs `go run ./cmd/helpindex` (#483).
It also updates the parity inventory (`frontend/test/phoneParity.js`) and regenerates its sheet.

## 10. Prototype brief

Ready to post on the E12 epic with the label `prototype:review`; only a person adds `prototype:approved`.

- **Problem:** on a phone the monitor can be blank when it is cut off, and it leaves out how close a strangle is to losing and how old the gamma reading is.
- **Flow:** open the monitor on a phone → see whether it is connected and fresh → see the market and how close each strangle is → open a page for the detail.
- **Screens to prototype**, each at 360 px, on testnet sample data:
  1. Monitor server unreachable (A).
  2. Overview with the regime line (B) and the break-even lines (C), in profit and with one strangle past a break-even.
     If question 2 is yes, also with the other bot's warning (F): one bot halted, then two bots in trouble, one offline and one stale.
  3. Overview with the P&L chart (D).
  4. A new bot's first day with its chart (E).
  5. Header, menu bar and Activity filters at the new touch sizes.
  6. Close dialog with focus on "Cancel" and the new button colour.
- **States:** loading, stale, error, monitor unreachable, nothing held and gamma reading unknown (section 5).
- **Decisions:** six items shown, one linked, three accepted (section 4); one focus colour; figures keep their colours; no new page.
- **Accessibility:** sections 5 to 8; check by keyboard alone and at 200 % text.
- **Never:** a promised or forecast return, advice, or a 0 in place of an unknown figure.
- **Open questions:** below.
- **Metric:** section 1: 0 risk items missing on a phone.

### Open questions for the person

1. **The three accepted omissions** (the month's close count, the dollar totals, the net delta tip): leave them out on a phone?
   Recommendation: yes.
2. **Another bot in trouble:** a kill switch fired, or a bot offline, on the coin not shown is invisible on the phone overview.
   Add one warning box under the header, naming the coin (screen F)?
   Recommendation: yes, as story 3; it is a risk, although the inventory counts it as "elsewhere".
3. **P&L chart:** open on the overview, or folded behind a button to save data and height?
   Recommendation: open.
4. **Filled buttons' colour:** a darker token of their own, or darker text?
   Recommendation: the darker token; dark text would change how every primary button looks.
5. **Where focus starts** in Close and Rebalance: "Cancel" or the dialog's title?
   Recommendation: "Cancel", the safe choice.

## 11. UI stories that follow once approved

Each goes to Ready only after the prototype is approved (`prototype:approved` on E12).

1. **Unreachable and loading states** on the phone overview (screen A).
2. **GEX age and break-even distance** (screens B's age and C); the first slice ends here, with 0 risk items missing.
3. **Warnings from the other bot** on the phone overview (screen F), if question 2 is yes.
4. **Touch sizes** and 16 px fields (#944).
5. **Focus colour and dialog focus** (#977).
6. **Contrast tokens**, removing each fixed pair from `KNOWN_FINDINGS`.
7. **Regime and trend** on the market regime card (rest of screen B).
8. **P&L chart** on the phone (screen D).
9. **First-day chart** (screen E) and the last trade's link.

## Not in this spec

Small text in tables and charts, reflow at 200 % text and the admin pages are measured in the baseline and keep their own findings.
They are not needed to approve this prototype.
