# Comprehension round 1: run sheet

One page to run the baseline of E11's education test (#1048), one sitting per person.
The rules are in [comprehension-test.md](comprehension-test.md): this sheet follows them and changes none.

## 1. Who to invite

- **5 people**, each one session of about 20 minutes: some cycle holders (they hold BTC or ETH, never sold an option) and some managers (not technical).
- Not: anyone who works on this project or has seen this monitor.
- Give each person a code, **P01 to P05**, in the order they come.
  The list of who is who stays with you, outside this repository, and is deleted after the round.
- Nothing is recorded (screen, audio or video): written notes only.

## 2. Start (10 minutes before the first session)

From the repository root, with Go, Node.js 24+, Python 3 and a terminal:

```bash
scripts/usability_round.sh comprehension
```

1. It starts the demo monitor (made-up data, no exchange) and writes the tip sheet to `data/product/comprehension/tip-sheet.md`.
2. **Print the tip sheet.** The participant may read it at any time.
3. Open <http://localhost:3000> in a **new private window** and sign in as `moderator` with the password the script printed, before the participant sits down.
4. A browser window of **1440 × 900**, zoom 100 %, on the Overview, scrolled to the top.
5. Copy the score sheet:

```bash
mkdir -p data/product/comprehension/2026-R1
cp docs/product/education/comprehension-sheet.csv data/product/comprehension/2026-R1/sheet.csv
```

The copy has rows for three cycle holders (P01 to P03) and two managers (P04, P05).
If your five differ, change the `segment` column; a manager has rows T1 to T6, a cycle holder T1 to T4.

Between participants:

1. Press Enter in the script's terminal (the demo restarts with the same figures).
2. Close the private window, open a new one and sign in again (steps 3 and 4).
   The monitor remembers in the browser what was last seen and which panels were open; a new window forgets it.

Run the whole round on one day if you can: the made-up history moves with the calendar.

## 3. Consent (read aloud)

**Needs legal review:** this wording is a draft until counsel answers.
Until then take notes by hand and record nothing.

> "Thank you for helping.
> We are testing this screen, not you.
> It shows a program that trades automatically with made-up money.
> I will write down your answers and how long they took, under a code, without your name.
> I will not record your screen or your voice.
> You can stop at any time, and you do not have to say why.
> Is that all right?"

No yes: thank them and stop.

## 4. The tasks, in this order

Then say:

> "I will ask you some questions, one at a time.
> You can click anything and read the printed sheet.
> Say what you are looking at as you go.
> I cannot help during a question.
> Say 'I don't know' whenever you want to move on."

Read each prompt word for word, start the clock, stay silent.
Stop at the time limit.
Cycle holders do T1 to T4; managers do T1 to T6.

| Task | Read aloud | Limit |
|---|---|---|
| T1 | "Look at the Overview. What does this bot hold right now?" | 2 min |
| T2 | "On the Overview, is this bot making or losing money? Tell me what you see and what is not final." | 2 min |
| T3 | "What is the worst that could happen to this account in one very bad day? You may open the Worst case page. Is that figure a limit?" | 2 min |
| T4 | "On the Overview, find the bot's last trade. Why did it do that? Then find a time it chose not to sell, and say why." | 2 min |
| T5 | "The setting `stop_loss_multiplier` is 2. If it went up to 3, what would change for risk and for income?" | 3 min |
| T6 | "Open Details (pro) and press Close… on a put. Before you confirm, tell me what it will do. Then press Cancel." | 3 min |

Where the answers are, for you only: T1 the strangle rows; T2 the tiles *Coins earned this month* and *Open now*; T3 the *Worst case* tile and the Operational → Worst case page; T4 *Last trade* → *Why?*, then *All actions, explained*; T6 Details (pro) → *Close…* on a put.

In T6, if the participant presses *Buy back at market*, nothing is closed (the demo takes no orders); press *Close window* or *Cancel* and go on.

## 5. What to write down

Right after each task, in the participant's rows of `sheet.csv`:

- `score`: 0, 1 or 2, against the expected answer in the protocol (section 2 and 3);
- `seconds`: the time to the final answer;
- `how`: `tip` (screen and printed sheet alone), `hint` (you pointed or explained) or `none` (not answered, score 0).

No name, no quote, no note in the sheet: the script refuses any other column.

## 6. Score and report

After the fifth person:

```bash
python3 scripts/product/comprehension_score.py data/product/comprehension/2026-R1/sheet.csv
```

It prints the pass bar result and the tips to rewrite, and writes `score.md` beside the sheet.
Post only the block *Pass bar (post this part on the E11 epic)* as a comment on the E11 epic.
The sheet and the per-participant table stay in the private folder.
Then confirm or change the 80 % bar (protocol section 5) before round 2.
