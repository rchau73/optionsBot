# Comprehension test: tips, videos and the monitor (E11)

How E11's outcome is tested with real people (#338): *a non-technical user can read the monitor and a manager can set up a strategy using only the tips and videos.*
Run it **before** any education UI is built, on the monitor as it is today, to get a baseline, and again after each E11 release.
To run a round, follow [comprehension-run-sheet.md](comprehension-run-sheet.md) (#1048).

## 1. Who takes part

- **5 people per round.** Two segments, mixed in a round: **cycle holder** (new to options; the investor persona; `holder` on the score sheet) and **manager** (not technical; sets up strategies for others).
- **Recruitment notes** say only the segment, how the person was reached (a channel, not a name) and the date.
  No name, email, phone number or employer.
  A participant is `P01`…`P05` in this round and nowhere else.
- **Recording and consent:** screen or voice recording and the consent text are **needs legal review** (`docs/legal/`, LGPD).
  Until counsel approves, take notes by hand, no recording, and tell the person the monitor shows practice data.
- **Setup:** `scripts/usability_round.sh comprehension` starts the demo monitor with three strangles, closed months, a last trade, a skipped entry and puts that can be closed by hand.
  The data is made up and held still, so every participant sees the same screen: no live account, no real amounts.
  The facilitator reads the prompt aloud, then stays silent; a hint is logged (see section 4).

## 2. Tasks

Each task: the **prompt** read aloud, the **expected answer**, the **glossary keys**, and the **time limit**.
The expected answer is taken from the `short` and `risk_income` of the glossary entries named (`frontend/content/glossary.json`); a correct answer says the same thing in other words.
Tasks T1-T4 are the four questions E3 uses; T5 and T6 are for managers (segment `manager` only; cycle holders do T1-T4).

### T1 · What does the bot hold?

- **Prompt:** "Look at the Overview. What does this bot hold right now?"
- **Expected answer:** It holds three open strangles: each is a sold call above the price and a sold put below it, with the same expiry. Each sold option is a position the account holds now.
- **Glossary keys:** `strangle`, `position`
- **Time limit:** 2 min

### T2 · Is it making or losing money?

- **Prompt:** "On the Overview, is this bot making or losing money? Tell me what you see and what is not final."
- **Expected answer:** Coins earned this month is profit or loss after fees, in coin and in dollars. It is realized P&L, locked in by closed legs. Open now is unrealized P&L, of the open legs: it can still change a lot, so a profit on paper is not yet income.
- **Glossary keys:** `p&l`, `realized p&l`, `unrealized p&l`
- **Time limit:** 2 min

### T3 · What is the worst case?

- **Prompt:** "What is the worst that could happen to this account in one very bad day? You may open the Worst case page. Is that figure a limit?"
- **Expected answer:** The worst case is a model's estimate of what one very bad day would cost, in coin and in dollars. A short strangle loses in a big move either way, and a stop-loss caps the loss on most moves, but a sudden gap can still go past it. The estimate is not a limit: a real day can lose more.
- **Glossary keys:** `strangle`, `stop-loss`, `worst case`
- **Time limit:** 2 min

### T4 · Why did it do its last trade?

- **Prompt:** "On the Overview, find the bot's last trade. Why did it do that? Then find a time it chose not to sell, and say why."
- **Expected answer:** The last trade bought a call back to take its profit; Why? shows the reason the bot recorded. A close buys a leg back and turns open P&L into realized P&L. A skipped entry is also written down, with its reason: here the bot does not sell one side, because market makers' positioning favours strong moves and the price trend runs toward that side, so it sells only the other side for now.
- **Glossary keys:** `reason`, `close`, `skipped`
- **Time limit:** 2 min

### T5 · What does this setting do? (manager)

- **Prompt:** "The setting `stop_loss_multiplier` is 2. If it went up to 3, what would change for risk and for income?"
- **Expected answer:** Up means fewer stop-outs but bigger losses each; down means more stop-outs and smaller losses each. (For comparison with `repair_cooldown_hours`: up is a longer pause after a loss, less income meanwhile.) The participant names both risk and income.
- **Glossary keys:** `stop_loss_multiplier`, `repair_cooldown_hours`
- **Time limit:** 3 min

### T6 · What will this manual close do? (manager)

- **Prompt:** "Open Details (pro) and press Close… on a put. Before you confirm, tell me what it will do. Then press Cancel."
- **Expected answer:** It buys that put back at market now. It removes that leg's risk and income, and pays the asking price and a fee. The result so far becomes realized. The side is then held like after a stop-loss: the bot does not sell it again for a while.
- **Glossary keys:** `manual close`, `realized p&l`, `stop hold`
- **Time limit:** 3 min

## 3. Scoring

For each task, the facilitator scores the answer without help:

| Score | Meaning |
|---|---|
| **0** | wrong, or no answer in the time limit, or the participant states a return or a forecast as fact |
| **1** | partly right: the main point is there, one needed point is missing or wrong (for example, "it is making money" without saying part of it is not final) |
| **2** | right: all the points of the expected answer, in the participant's words |

Score on the answer's meaning, not its wording.
Note the time to the answer, to the second.

## 4. Self-service

For every task, log how the answer was reached, in one of three codes:

- `tip` — found with the screen, the tips or a video alone (the E11 UI, once it exists; before that, the printed tip sheet);
- `hint` — the facilitator had to point to where to look or to explain a word;
- `none` — not answered (the score is 0).

**Self-service understanding** (the PRD's metric, §7) = tasks answered `tip` ÷ tasks asked, over the round.
The facilitator never counts a `hint` as `tip`.

The tip sheet is the glossary and tip text of every key above, in alphabetical order:

```bash
python3 scripts/product/comprehension_tipsheet.py --out data/product/comprehension/tip-sheet.md
```

## 5. Pass bar

**Assumption, to confirm after the first round:**

- at least **80 %** of a participant's tasks scored **2**, in at least **4 of the 5** participants; and
- a **median of 5 minutes or less** for T1-T4 together, over the participants.

With four tasks, a cycle holder reaches 80 % only with all four scored 2; a manager needs five of six.
The first round sets the baseline; if everyone passes or no one does, the bar is wrong, and the product owner changes it before the second round.
A pass is not a claim about returns, only about whether the screen is understood.

## 6. Where results go

- **Each round's raw results** (scores, times, codes, notes) are stored **only** under `data/product/comprehension/<round>/` (private, gitignored).
  Never in the repository, never with a name.
- **Only the aggregate** goes to the E11 epic issue: number of participants per segment, share of tasks scored 2 per task, the median time for T1-T4, the self-service share, and the pass bar result.
  No quote that could identify a person.
- A task that most participants scored under 2 becomes a story on the board (a tip, a video or a wording to fix), not an edit made during the round.

## 6a. Scoring a round with the script (#718, #1048)

Fill one score sheet per round: copy [comprehension-sheet.csv](comprehension-sheet.csv), one row per participant and task.

| Column | Value |
|---|---|
| `participant` | `P01`… (a code, never a name) |
| `segment` | `holder` (T1-T4) or `manager` (T1-T6) |
| `task` | `T1`…`T6` |
| `score` | `0`, `1` or `2` (section 3) |
| `seconds` | whole seconds to the answer |
| `how` | `tip`, `hint` or `none` (section 4) |
| `round` | the round id, e.g. `2026-R1` |

```bash
python3 scripts/product/comprehension_score.py data/product/comprehension/2026-R1/sheet.csv
python3 scripts/product/comprehension_score.py docs/product/education/comprehension-sheet-example.csv --out-dir data/product/comprehension/example   # a synthetic filled sheet
```

- **The pass bar** of section 5, with the aggregate of section 6 in one block to post, then the result per participant (stays private).
- **Per tip:** each task's score counts for each of its glossary keys: 2 is `correct`, 1 is `partly`, 0 is `wrong`.
  A key two tasks name (`strangle`, `realized p&l`) keeps the participant's worse score.
  A key passes at 80 % of the people asked answering `correct`; under 5 people it is `not enough people`, counted as neither.
  So the keys only managers are asked get no verdict in a mixed round: read their task's share instead.
- **The tips to rewrite,** most wrong first, with their video id.
- **Refused:** a column it does not know (a name, an e-mail, free text; the error names the column), a participant that is not a code, a task missing for a participant or given twice.
  Nothing is written.
- **Output:** `score.md` and `score.json` in `data/product/comprehension/<round>/` (gitignored; `--out-dir` refuses anywhere else).
- **The bar** is `PASS_BAR_PCT` (80 %) at the top of the script, the assumption of section 5: confirm it after the first round and edit that one line.

The script also takes a table with one row per participant and tip key (`participant`, `key`, `answer`, `seconds`, `round`; `comprehension-example.csv`), which gives the per-tip result only, with the change since the round before.

```bash
python3 scripts/product/comprehension_score.py data/product/comprehension/results.csv            # the latest round in the file
python3 scripts/product/comprehension_score.py results.json --round 2026-R2 -json
```

## 7. Running a round (checklist)

1. Start the demo monitor and print the tip sheet (the run sheet, section 2).
2. Welcome the person with the run sheet's words; say that the monitor shows practice data and that the test checks the screen, not them.
3. Read each prompt aloud; start the clock; stay silent. Log hints.
4. Score at once (section 3); write the time and the code (section 4).
5. Thank them; delete any note that names them; store the sheet under `data/product/comprehension/<round>/`.
6. After five people: score the sheet (section 6a) and post the aggregate on the E11 epic.
