# Tip and video screens: the spec for the prototype (E11, #1028)

The developer-ready spec of how tips, videos, empty states and risk notes appear in the monitor, the brief the designer prototypes from and a person approves.
Nothing here is built: no component, route, menu entry or content file changes with this document.
Where the spec needs something that does not exist, it says so instead of assuming it.

Sources, all in this folder or the frontend's content:
- [tip-placement.md](tip-placement.md): which term or setting sits on which page, with which video.
- `frontend/content/glossary.json` (term tips) and [tips.json](tips.json) (setting tips).
- [videos.json](videos.json) and [video-storyboards.md](video-storyboards.md).
- [empty-states.md](empty-states.md) and `frontend/content/empty-states.json`.
- `frontend/content/confirm-notes.json` (risk notes).
- The analytics event plan §2 (`docs/product/analytics/event-plan.md`).

## 1. Job and metric

- **Who:** a person new to options who reads the monitor (any role), and a manager who is not technical.
- **Job:** "When a word, a number or an empty box on this screen means nothing to me, tell me what it is and what it does to my risk, where I am."
- **Metric 1, comprehension test** ([comprehension-test.md](comprehension-test.md)): per participant at least 80 % of tasks scored 2, in 4 of 5 people, T1-T4 in a median of 5 minutes or less.
  - Run it on today's monitor before the first screen ships, for the baseline.
- **Metric 2, share of help resolved without a person** (PRD §7), from the weekly usage report's "Education" section.
  - It reports `help_resolved` answers from tips and videos against `assistant_helpful` answers; no support channel with a person is measured today.
- **Guardrails:** no screen promises a return; a close or a rebalance takes no extra click; nothing about help delays or blocks an action.
- **Counter-metric:** tip keys followed by an assistant question within 10 minutes (the report's rewrite candidates).

## 2. First slice

| Order | What | Why first |
|---|---|---|
| 1 | Risk notes in the Close and Rebalance dialogs | risk explained before a commitment; text already written; no new surface |
| 2 | Term and setting tips on Overview, Worst case and Account | comprehension tasks T1-T3 and the margin bar; Worst case and Account are small, stable pages |
| 3 | Empty states on those pages | same pages, copy already written |
| later | Details (pro), Positions, Income, Activity, How it works | see the table below |
| later | The video player | no video is recorded (section 5) |

| Page (menu key) | Roles | First slice | Reason when not |
|---|---|---|---|
| `overview` | user, manager, admin | yes | |
| `details` | user, manager, admin | only the Close dialog's note | over 60 rows on a dense table; place them after the comprehension round says which are missed |
| `positions` | user, manager, admin | no | its cards already explain in sentences; its terms are mostly on Overview |
| `income` | user, manager, admin | no | already says in words what is missing; its tips follow in story 5 |
| `worst-case` | user, manager, admin | yes | |
| `activity` | user, manager, admin | no | each line is already a plain sentence |
| `account` | user, manager, admin | yes | |
| `how-it-works` | user, manager, admin | no | the page is itself the explanation |

Which tips of the map are in the slice:
- **Overview:** the rows of `tip-placement.md` `## overview`, one "i" per term per page.
  - It sits on a tile label, the band header or the status line, never on every strangle row.
  - A "strangle row" term (`dte`, `expiry`, `premium kept`, `slot`, `strangle`) gets its "i" once, on the heading above the rows.
- **Worst case and Account:** every row of their sections.
- **Setting tips in the slice:** `iv_margin_bands[].max_im_pct`, `iv_margin_bands[].min_iv_pct`, `max_mm_pct` (Account) and `stop_loss_multiplier` (Worst case).
- **Placed on later pages:** `delta_exit_threshold`, `gamma_flip_buffer_sd`, `repair_cooldown_hours`, `roi_take_profit` (Details, Positions, How it works).
- **On no page:** `backtest.commission_per_contract`, `backtest.fill_model`, `backtest.limit_fill_rule`, `backtest.margin_call_liquidation`, `backtest.slippage_pct`,
  `delta_drift_threshold`, `dte_delta_matrix[].deltas[]`, `dte_delta_matrix[].dte`, `gex_direction`, `max_leg_size_multiple`, `min_premium`, `rollout_dte`, `strategy_id`, `underlying`.
  - The reason for each is in `tip-placement.md` "Not on any page", with the terms that are on no page.
  - The assistant already answers from these tips, and the planned Lab page (E9) shows the setting tips when it is built.
- The Overview on a phone is its own layout: the same keys go where the same label appears, and a key with no label there is left out.

## 3. Screen: term tip and setting tip

One component, `TermTip`, extended; no second tip component.

**How it opens.**
- From a term: the "i" button beside the label (`<TermTip term="margin" />`), as the Net delta tile does today.
- From a setting: the same "i" beside the value the setting controls, with the setting's key instead of a term (`lib/tips.js` `findSettingTip`).
- A click, tap, Enter or Space opens it; hover and focus may preview it as `InfoTip` does today.

**What changes in the component, for the UI story.**
- Today `InfoTip` is a `role="tooltip"` that closes on blur and on mouse leave, so a link or button inside it cannot be reached.
- With a video link or "Did this help?", it becomes a disclosure: it stays open after a click until Escape, a click outside, the "i" again or Close.
- A tooltip with text only (the stat tiles' sentences) keeps today's behaviour.

**Content, in this order.**

| | Term tip | Setting tip |
|---|---|---|
| Title | the glossary term | the setting's title in `lab-settings.json`, else its key |
| Body | `short` | `meaning`, then "Unit: {unit}" |
| Risk | `risk_income` | "If you raise it: {raise_risk}" then "{raise_income}" |
| Policy | none | `policy_note`, when present |
| Video | section 5 | section 5 |
| Footer | "Did this help?" (section 7) | the same |

- The risk line is the same size and weight as the body, never smaller and never behind a second click.
- The glossary's `long` text is not in the first slice: "Ask about this" in the assistant panel is the way to more.
- A setting tip shows no current value in the first slice: the pages that show a value show it beside the "i" already.

**States.**
- **Loading:** none; the texts are bundled with the page (`lib/tips.js`, `lib/glossary.js`), so no request is made.
- **Missing tip:** no "i" is drawn, never an empty box (`findTermTip` and `findSettingTip` return null).
- **Offline:** the tip opens as usual; the video link and "Did this help?" are hidden.
- **No consent, or not answered yet:** the tip opens as usual; nothing is sent and "Did this help?" is hidden.
- **Stale bot data:** the tip does not change; it explains words, not figures.

**Roles.** User, manager and admin see the same tips; no tip changes anything.

**Phone (360 px).**
- The tip is a sheet fixed to the bottom of the screen, full width, at most 70 % of its height, scrolling inside.
- A floating box is not used: today's 256 px box can leave the screen when the "i" is near the left edge.
- The "i" keeps its 44 px target; two "i" targets never overlap.
- The sheet has a visible "Close" button of 44 px.

**Keyboard and screen reader.**
- The "i" is a button named "About {term}", with `aria-expanded`.
- The open tip is a non-modal `role="dialog"` labelled by its title; focus moves to the title on a click or Enter, not on hover.
- Tab goes from the "i" into the tip, through the video link and the buttons, then on to the page.
- Escape closes it and returns focus to the "i"; inside a modal dialog, that Escape closes only the tip, not the dialog.
- At 200 % zoom the text reflows and nothing is clipped.

## 4. Screen: risk note in the Close and Rebalance dialogs

Copy source: `noteFor(action, { lastLeg, dryRun })` over `confirm-notes.json`; no text is written in the component.

**Close dialog** (`manual_close`), manager and admin only.
- A block headed "Before you confirm", below the facts table and above the bot's "Allowed" and "After the close" lines.
- It shows `does`, then `risks`, always open: no fold, no checkbox, no extra step.
- Under the bot's "After the close" line, which stays as it is, the note's `follows`.
- When the bot says the close would be rebuilt (`manualClose.rebuilt`, the strangle's last leg), pass `lastLeg: true`, which shows `follows_last_leg`.
- Then "Watch: {title}" for `video.manual_close`, only once it is recorded.

**Rebalance dialog** (`rebalance`), manager and admin only.
- While the preview loads, and when it has no order to send: `dry_run` only.
- With orders to send: `does`, `risks` and `follows` above the buttons; the list of orders scrolls, the note does not move out of reach.
- Then "Watch: {title}" for `video.rebalance`, only once it is recorded.
- The futures hedge switch's dialog has no note in `confirm-notes.json`, so it is not in this slice.

**Words in the note.** One line "Words used here:" with a tip for each of the note's `terms`.

**States.**
- **Loading, error, sending, done:** the dialog's own, unchanged; after "done" the note is removed, as nothing is left to decide.
- **Missing note** (`noteFor` returns null): the dialog is exactly as today; the confirm button is never blocked by help.
- **Offline or no consent:** the note shows as usual; no event is tied to it.

**Phone (360 px).** The dialog is full width and scrolls as one; the buttons stack with "Cancel" first and stay in view.

**Keyboard and screen reader.**
- The dialog traps focus, starts on "Cancel" and returns focus to the button that opened it (today's dialogs do neither; the story adds it).
- The note is part of the dialog's `aria-describedby`, so it is read before the buttons are reached.
- The risk text is not told apart by colour alone: it has its heading.

**Before external users:** the notes are draft wording and wait for counsel (`docs/legal/`).

## 5. Screen: video link and player

**Where the link sits.** Inside the tip of a row with a video in `tip-placement.md`, and in the two dialogs above; no video page and no page-level banner.
- A term's video differs by page (`delta`: summary on Overview, positions on Positions), so the screen passes the video id beside the term.
  The map is a Markdown file the monitor image does not contain: the UI story states the id at each spot and tests it against the map.
- A setting's video is the tip's own `video` field.

| Video | Where the link goes | First slice |
|---|---|---|
| `video.change_setting` | setting tips | no: it describes changing a setting, and the monitor has no such screen |
| `video.freeze` | `freeze` tip: Overview status line, Account | link built, hidden until recorded |
| `video.income_month` | Income tips | no: Income is a later page |
| `video.last_trade` | `reason` and `skipped` tips: Details, Activity | no: later pages |
| `video.manual_close` | Close dialog, `manual close` tip | link built, hidden until recorded |
| `video.margin_bar` | Account and Overview margin tips | link built, hidden until recorded |
| `video.notifications` | Bell and Notifications page tips | link built, hidden until recorded |
| `video.position_worst_case` | Worst case and Overview worst case tips | link built, hidden until recorded |
| `video.read_summary` | Overview tips | link built, hidden until recorded; storyboard to redo (question 3) |
| `video.read_usdc_bot` | `slot` and `usd` tips: Overview of a SOL or XRP bot | no: no screen links it yet, and it is not recorded |
| `video.rebalance` | Rebalance dialog, `rebalance` tip | link built, hidden until recorded |

**While a video is unrecorded** (`status: "storyboard"`, all of them today): nothing is shown.
- No link, no greyed button, no "coming soon" and no duration: the product never suggests a video that does not exist.
- The tip is complete without it.

**Once recorded** (`status: "recorded"`):
- The link reads "Watch: {title} ({duration})", from `videos.json`.
- It opens a player in a modal: title, the storyboard's risk sentence above the picture, then a native `<video controls playsinline preload="none">` with the captions track.
- No autoplay, no third-party player, no cookie from another site.
- The manifest has no file address and no risk sentence field, and the captions live under `docs/`: the video story adds all three.
- A video with performance figures needs legal review before it is published.

**States.**
- **Loading:** the player's frame with "Loading the video"; the risk sentence is already there.
- **Error or missing file:** "The video could not be loaded." and the video's `task` sentence; no retry loop.
- **Offline:** the link is hidden; a player already open shows the error state.
- **No consent:** the video plays as usual; nothing is sent.

**Phone (360 px).** The player fills the width, 16:9, with the risk sentence above and "Close" below; captions on by default.

**Keyboard and screen reader.** The link is a button named with the title and length; the modal traps focus, starts on "Close", and returns focus to the link; captions are on by default; the native controls are used.

## 6. Screen: empty states

Copy source: `emptyStateFor(panel, state)`; the states are `empty`, `loading`, `stale` and `error` of [empty-states.md](empty-states.md).

| Panel | Where | First slice |
|---|---|---|
| `monitor.header` | the header of every page | yes |
| `monitor.gex` | Overview, band header | yes |
| `monitor.summary` | Overview, each bot's block (and the phone cards) | yes |
| `monitor.panel.pnl_coin` | Overview P&L chart | yes |
| `monitor.panel.account` | Account | yes |
| `monitor.notifications` | Notifications page | no: the page is off the menu |
| `monitor.kpi` | Details, counts line | no: Details is a later page |
| `monitor.panel.activity` | Activity | no: later page |
| `monitor.panel.held` | Details | no: later page |
| `monitor.panel.orders` | Details | no: later page |
| `monitor.panel.others` | Details | no: later page |
| `monitor.panel.pnl` | Details | no: later page |
| `monitor.panel.positions` | Details | no: later page |
| `monitor.panel.trades` | Details | no: later page |

- The catalogue's sentence replaces the panel's own one-line message for that state; the error's own reason stays after it.
- Worst case and Income keep their own messages (empty-states.md "Screens with their own messages").
- An unreachable bot never looks like "nothing held", and a missing figure is never 0.
- **Phone:** the sentence wraps at 360 px in the card's place; no sideways scroll.
- **Screen reader:** a change to `stale` or `error` is announced once through a polite live region; polling does not repeat it.
- **Offline and no consent:** the sentences are bundled and show as usual; no event.

## 7. Screen: "Did this help?" and the events

**Where:** the last line of an open tip, and under the player once a video has played; not under risk notes or empty states.

**Copy:** "Did this help?" with "Yes" and "No"; after a choice, "Thanks for the answer."
- One choice per tip or video per page load; the buttons have `aria-pressed` and are 44 px.
- "No" adds "Ask the assistant", which opens the panel; it sends nothing by itself.
- The thanks line is announced politely.

**Shown only** when the person said yes to analytics and the browser is online: a question whose answer is thrown away is not asked.

| Event | Sent when | Properties |
|---|---|---|
| `tip_opened` | a tip has been open for more than 1 s, once per opening | `tip_id`, `screen` |
| `video_played` | playback starts, once per opening of the player | `video_id` |
| `video_completed` | playback reaches 90 %, once per opening | `video_id`, `watched_ms` |
| `help_resolved` | "Yes" or "No" is chosen | `tip_id` or `video_id`, `helped` |

- `tip_id` is `tipIdOf` of the glossary's own term, not of the label on screen; a setting uses its glossary key.
- `screen` is the analytics screen name (`worst_case`, not `worst-case`).
- Every event goes through `lib/track.js`: ids only, never text or an amount, nothing without consent, never retried and never awaited.
- The risk notes and empty states have no event of their own: the manual close events already count the dialog.
- The video events are first sent with the video story.

## 8. Menu

No page is added, renamed or removed, so `frontend/lib/menu.js`, the menu test and the tip placement map's sections do not change.
The tips, player and notes open where the person already is.
Each UI story still updates `frontend/content/monitor-guide.md`, adds a golden question and runs `go run ./cmd/helpindex` (#483).

## 9. Open questions for the person

1. **Unrecorded videos:** show nothing, or show the storyboard's steps as text?
   Recommendation: nothing. The steps were written to be heard over a screen, and the tip already explains the word.
2. **"Did this help?" without analytics consent:** hide it, or ask and say the answer is not kept?
   Recommendation: hide it.
3. **`video.read_summary`** describes the summary card (`InvestorSummary.jsx`), which no page shows today.
   Recommendation: redo its storyboard against the Overview before recording it.
4. **`video.change_setting`** needs a settings screen that does not exist.
   Recommendation: do not record it until the Lab page (E9) is designed, then redo it there.
   The prototype still shows what its storyboard asks for: the setting's tip, the current value and the `config_loaded` journal line.
5. **Where recorded videos are hosted:** with the monitor, or on a video site?
   Recommendation: with the monitor, so no third party sees who watches; revisit if the files make the image too large.
6. **First slice:** is Overview, Worst case, Account and the two dialogs right?
   Recommendation: yes, then reorder the later pages by what the baseline comprehension round misses.
7. **Counting "resolved without a person":** no support channel is measured.
   Recommendation: keep the tips-and-videos share of resolved help, and add the person's share when a support channel exists.

## 10. Prototype brief

Ready to post on the E11 epic with the label `prototype:review`; only a person adds `prototype:approved`.

- **Problem:** a person new to options meets words, numbers and empty boxes they cannot read, and a manager confirms actions without the risk in plain words.
- **Flow:** see a word → open its tip → (watch) → say whether it helped; open Close or Rebalance → read the note → confirm or cancel.
- **Screens to prototype**, each at desktop and 360 px, on testnet sample data:
  1. Overview with its "i" buttons placed, one term tip open (with the risk line and "Did this help?").
  2. A setting tip on Account (`max_mm_pct`), with a policy note on one that has it.
  3. The same tip with no consent and offline.
  4. Close dialog with the note, and its last-leg variant.
  5. Rebalance dialog while previewing and with orders.
  6. Video link and player, marked on the prototype itself "Example only: no video is recorded".
  7. Empty, loading, stale and error states of the Overview's panels.
  8. The change-a-setting walk of question 4.
- **Decisions:** one tip component; no new page; nothing shown for an unrecorded video; notes always open in the dialogs; bottom sheet on a phone.
- **Accessibility:** sections 3 to 7; check by keyboard alone.
- **Never:** a promised or forecast return, advice, or a hint that a video exists.
- **Open questions:** section 9.
- **Metric:** section 1.

## 11. UI stories that follow once approved

Each goes to Ready only after the prototype is approved (`prototype:approved` on E11).

1. **Risk notes** in the Close and Rebalance dialogs, with the dialogs' focus handling.
2. **Tip component and Overview:** the disclosure and bottom sheet, `tip_opened`, `help_resolved`, the Overview's rows.
3. **Worst case and Account tips,** with the setting tips.
4. **Empty states** on the Overview and Account.
5. **Later pages' tips:** Details, then Positions, Income, Activity and How it works.
6. **Video link and player:** the manifest's new fields, captions in the image, `video_played`, `video_completed`; only when a first video is recorded.
