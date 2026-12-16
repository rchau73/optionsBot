# Recruiting — cycle-holder interviews (E5)

**Status:** draft, **needs legal review** (legal-brief L9, L13) before any invitation is sent.
The texts contact people about an investment-related product, so they stay drafts until counsel approves them.
The product owner sends them by hand; no agent sends anything.
Part of the E5 discovery kit: `screener.md` (who counts) → `recruiting.md` (this page) → `interview-guide.md` (the call) → `interview_tally.py` (the counts).

**Where data goes:** names, contacts and the invitation list stay in `data/product/interviews/` (gitignored, never committed, never pasted into an issue or a pull request).
This file holds no name, no contact and no amount.

## 1. Who is invited

- Only a survey respondent who **agreed to be contacted** (the waiting-list / contact consent of `consent.md`).
- Only one the screener marked as a cycle holder (`screener.md` §1 and §3).
- Nobody else: no cold messages, no friends, no one who withdrew consent or asked for deletion.
- The goal is ~15 qualified interviews (PRD §6; `go-no-go.md` §7).

## 2. Rules for every message

- Plain words. It says the call is research.
- No promise of a return, no price, no offer of a service, no word that suggests one is coming.
- No money for taking part, unless the product owner decides otherwise in writing (then counsel reviews that too).
- It says how long the call takes, how the data is kept, and how to decline.
- One invitation and **one reminder after 3 days**, then stop.
  A third message is never sent; no reply means no.
- A "no", or a request to stop, is final: note it in the private list and send nothing more.

## 3. Invitation (English)

> **Subject:** 30 minutes to talk about how you handle your coins (research)
>
> Hello, you answered our survey about holding BTC or ETH and said we could write to you. Thank you.
> We would like a 30-minute call to hear, in your words, what you have tried with your coins and what was hard.
> This is research only. We are not selling anything, we do not offer any service, and nothing we say is investment advice.
> There is no payment for taking part.
> If you agree, we take notes (no recording, unless you say yes first). Your name and contact stay with the people running the research.
> What we share is anonymous: a code instead of you, no amounts. Notes are kept for 12 months at most, or less if you ask.
> You can ask to see, correct or delete them, or stop at any time.
> If you would rather not, just say so or do not reply: we will not write again after one short reminder.
> If you would like to talk, tell us two or three times that suit you.

**Reminder, 3 days later (once):**

> Hello, a short reminder of our invitation to a 30-minute research call. If it does not suit you, just say so or ignore this: we will not write again.

## 4. Convite (português)

> **Assunto:** 30 minutos para conversar sobre como você lida com suas moedas (pesquisa)
>
> Olá, você respondeu nossa pesquisa sobre quem mantém BTC ou ETH e disse que podíamos escrever. Obrigado.
> Gostaríamos de uma conversa de 30 minutos para ouvir, com suas palavras, o que você já tentou com suas moedas e o que foi difícil.
> É só pesquisa. Não vendemos nada, não oferecemos nenhum serviço e nada do que dissermos é recomendação de investimento.
> Não há pagamento por participar.
> Se você topar, tomamos notas (sem gravação, a menos que você aceite antes). Seu nome e contato ficam só com quem conduz a pesquisa.
> O que compartilhamos é anônimo: um código no lugar de você, sem valores. As notas ficam guardadas por até 12 meses, ou menos se você pedir.
> Você pode pedir para ver, corrigir ou apagar as notas, ou parar a qualquer momento.
> Se preferir não participar, é só avisar ou não responder: não escreveremos de novo depois de um breve lembrete.
> Se quiser conversar, diga dois ou três horários que sirvam para você.

**Lembrete, 3 dias depois (uma vez):**

> Olá, um breve lembrete do nosso convite para uma conversa de pesquisa de 30 minutos. Se não for um bom momento, é só avisar ou ignorar: não escreveremos de novo.

## 5. Scheduling sheet

`interviews-sheet.csv` (this folder) is the header row only; copy it to `data/product/interviews/interviews.csv`.
Its columns are exactly those `interview_tally.py` reads (the "Coding sheet" of `interview-guide.md`), so the tally accepts it.
Add one row when a call is booked: the participant code (`I01`…), the call's date, and `qualified` from the screener.
Fill the other columns after the call, as the guide says.
Never a name, e-mail, phone, amount or private text in the sheet; the tool refuses a cell that looks like one.
The list of who was invited and when stays in a separate private file under `data/product/interviews/`; only its count goes to the progress line.

## 6. Following progress

```bash
python3 scripts/product/interview_progress.py --invited 22
```

It prints counts only: invited (the number you give), scheduled (calls still to come), held, and "N of 15 qualified" (under 15 it says the sample is small).
No file prints `missing`.
Details: `scripts/product/README.md`.

## 7. At the start of each call

Read the consent reminder from `consent.md` §1 before the first question: this is research, nothing is sold, what is kept and for how long, the rights to see, correct or delete, and that they may stop at any time.
Ask for a "yes" to taking notes (and, only if wanted, a recording) and write that down as a code, never as a name.
