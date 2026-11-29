# Recording kit: the first three how-to videos (#935, E11)

What a person needs to record `video.read_summary`, `video.margin_bar` and `video.position_worst_case` in one sitting, 30–90 s each.
The facts and the rules are in `video-storyboards.md`; this file adds the demo to load, the clicks in order, the voice-over split per shot with its seconds, and what must not be on screen.
An agent records nothing: a person does, from this kit. No screen uses the videos yet (waiting for the E11 prototype).

## Pre-flight (before every take)

- Language: English; the monitor in its default language; the voice-over read as written (a changed word needs the storyboard, the captions and the test to change with it).
- Window: the browser at 1280x720, 100 % zoom, one tab, bookmarks bar and extensions hidden, a clean profile.
- Data: the demo monitor only (`go run ./cmd/monitor-demo -scenario <name>`), never a live bot. The TESTNET/demo badge stays visible.
- Captions: sidecar, the file named below (`captions/<id>.vtt`), the same text as the voice-over; or burned in with the same text. Check the file's times against the shot seconds.
- Length: at most 90 s. Read each shot's seconds as the longest the take may last.
- After recording: set `status` to `recorded`, add `url`, keep `captions` and `duration_sec` true, then `cp docs/product/education/videos.json frontend/content/videos.json`. `tests/videos_coverage_test.go` refuses `recorded` without the file, the caption file or with more than 90 s.

Each shot line reads: number, seconds, what is on screen, then `Say:` and the voice-over.
`tests/videos_coverage_test.go` checks the seconds add up to 90 or less, that every spoken sentence has 25 words or fewer, no undefined jargon and no promised return, and that the spoken text equals the caption file.

---

## video.read_summary

- **Scenario:** `go run ./cmd/monitor-demo -scenario mixed` (a losing month among winning ones), then open the summary card of one bot.
- **Caption file:** `captions/video.read_summary.vtt`
- **Total:** 60 s

### Shots

1. (11 s) On screen: the summary card; click nothing, highlight the TESTNET badge. Say: "This is the summary card of one bot. The badge says whether it trades on testnet, which is practice money, or live."
2. (14 s) On screen: highlight the block of what the bot holds. Say: "First, what it holds. A strangle is a pair of sold options, one call and one put. Each one is a leg. The card counts them and shows the nearest expiry."
3. (13 s) On screen: highlight the income rows, the loss month, then a month with no closes. Say: "Second, income per month, after fees. A loss has a minus sign and the same size as a gain. A month with no closes says so."
4. (12 s) On screen: highlight the worst case answer and its model label. Say: "Third, the worst case now. It estimates the loss if the price moves a lot in one day. It is a model. A real day can be worse."
5. (10 s) On screen: highlight the last action line, then scroll once to the detail panels. Say: "Last, the latest action, in plain words. Everything below this card is detail. Open it when you want to know more."

### Not to show

- The amounts of a live bot: no coin size, price, balance or P&L figure of a real account.
- A promised return, a forecast or advice, in the voice-over, the title or a caption.
- A login page, a token, an address bar with a key or a username.

---

## video.margin_bar

- **Scenario:** `go run ./cmd/monitor-demo` (the usual demo, no `-scenario`), then open the account panel.
- **Caption file:** `captions/video.margin_bar.vtt`
- **Total:** 60 s

### Shots

1. (12 s) On screen: the account panel; highlight the IM bar. Say: "Margin is what the exchange holds to cover open positions. The IM bar shows initial margin as a share of the margin balance."
2. (14 s) On screen: highlight the tick on the IM bar that marks the limit. Say: "The tick on the bar is the IM limit. The bot sizes new positions so initial margin stays under it. The limit follows the volatility band, called DVOL."
3. (10 s) On screen: highlight the line "why this limit". Say: "The monitor says why the limit is what it is now. In a confirmed negative regime it is the lowest one."
4. (12 s) On screen: highlight the MM bar, amber first, then red. Say: "The MM bar shows maintenance margin. It turns amber, then red. At the end of the bar the exchange can close positions."
5. (12 s) On screen: highlight the IM over limit badge. Say: "If initial margin goes over the limit, a badge says so. The bot only warns; it does not resize by itself."

### Not to show

- The amounts of a live bot: no margin balance, no dollar or coin figure of a real account.
- A promised return, a forecast or advice.
- A login page, a token, an address bar with a key or a username.

---

## video.position_worst_case

- **Scenario:** `go run ./cmd/monitor-demo -scenario drawdown` (an open loss near its stop, a large worst case), then open the positions table and, for the last two shots, `/worst-case?bot=<name>`.
- **Caption file:** `captions/video.position_worst_case.vtt`
- **Total:** 75 s

### Shots

1. (11 s) On screen: one row of the open positions table; highlight the strike, the type and the DTE columns. Say: "Each row is one leg of a strangle. You see its type, its strike and its days to expiry, called DTE."
2. (13 s) On screen: highlight the premium and the mark columns. Say: "The premium is what the bot was paid when it sold the option. The mark is what the option is worth now. If the mark is lower, the leg is ahead."
3. (14 s) On screen: highlight the unrealized P&L and P&L % columns, one positive and one negative row. Say: "Unrealized P&L is the result if the leg were closed now. P&L percent compares it with the premium. A negative number is a loss."
4. (12 s) On screen: highlight the stop-loss column. Say: "The stop-loss is a mark at which the bot buys the leg back to limit the loss. In a fast move, it can fill at a worse price."
5. (13 s) On screen: open the worst-case page; highlight the headline and the table of different days. Say: "The worst-case page shows what different days would do to the account. A bad day is a loss in coin, in dollars and as a share of the account."
6. (12 s) On screen: highlight the sentence "what this estimate can't promise". Say: "The page does not say how often such a day happens. A model understates crypto's biggest moves, so read it as a guide, not a limit."

### Not to show

- The amounts of a live bot: no position size, balance or P&L figure of a real account.
- A promised return, a forecast or advice; show the loss as large and as clear as a gain.
- A login page, a token, an address bar with a key or a username.
