// What the phone check answers in the browser to measure the assistant panel
// with content (#1018): an answer with source chips, a report's request check,
// a draft request card, My requests and the monthly NPS card. The monitor in
// the check has no model key, so these are the shapes its routes answer
// (POST /api/assistant, GET /api/assistant/requests, GET /api/survey/nps,
// frontend/docs/assistant.md), fixed here: no model call, nothing stored,
// and every write is refused. No name, amount, token or personal data —
// __tests__/phone-states.test.js checks it (fixtureLeaks).
import { CHECKLIST, DRAFT_TEXT, NEEDS_INFO_TEXT } from "../lib/assistantRequests.js";

const checklist = (missing) => CHECKLIST.map((c) => ({ ...c, ok: !missing.includes(c.key) }));

/** GET /api/assistant: on, with questions left (the check's monitor has no key, so it would answer "off"). */
export const ASSISTANT_STATE = { enabled: true, remaining: 27 };

/** POST /api/assistant, answered: three source chips (two help passages, the journal) and Did this help? under it. */
export const ANSWERED = {
  id: "a-phone-1",
  answer:
    "The bot sells a call and a put around the price and earns their premium while the price stays between them. When the market turns against one side, it closes that leg early, by the rules on the How it works page.",
  outcome: "answered",
  citations: [
    { id: "OptionStrategy.md#market-regimes", source: "OptionStrategy.md#market-regimes", title: "Market regimes and what the bot does" },
    { id: "frontend/content/monitor-guide.md#worst-case", source: "frontend/content/monitor-guide.md#worst-case", title: "Monitor guide: Worst case" },
    { id: "journal:btc", source: "journal:btc", title: "btc journal" },
  ],
  remaining: 26,
};

/** POST /api/assistant, a report missing two of the four items: the request check, no card. */
export const NEEDS_INFO = {
  id: "a-phone-2",
  answer: NEEDS_INFO_TEXT,
  outcome: "needs_info",
  citations: [],
  checklist: checklist(["where", "evidence"]),
  remaining: 26,
};

/** POST /api/assistant, a report with evidence: the draft request card (Send for review · Edit · Discard). */
export const DRAFT = {
  id: "a-phone-3",
  answer: DRAFT_TEXT,
  outcome: "draft",
  citations: [
    { id: "pnl:btc/2026-11-30T14:00:00Z", source: "pnl:btc", title: "btc P&L history at 2026-11-30T14:00:00Z" },
    { id: "journal:btc", source: "journal:btc", title: "btc journal" },
  ],
  checklist: checklist([]),
  draft: {
    kind: "bug",
    title: "The P&L chart dropped for one hour",
    what: "The total on the P&L chart fell for one hour, then came back",
    where: "Overview · btc · 2026-11-30 14:00 UTC",
    expected: "No drop without a trade or a journal entry",
    evidence: [
      { text: "The P&L history point at 14:00 UTC is below the ones around it", citation: "pnl:btc/2026-11-30T14:00:00Z" },
      { text: "No journal entry between 09:12 and 18:40", citation: "journal:btc" },
    ],
    steps: [],
  },
  remaining: 26,
};

/** GET /api/assistant/requests: one request in each common state, newest first. */
export const MY_REQUESTS = {
  requests: [
    { id: "R-0013", ts: "2026-11-30T10:00:00Z", kind: "enhancement", title: "Export the month table as CSV", status: "in_review", note: null, issue_url: null },
    { id: "R-0012", ts: "2026-11-29T10:00:00Z", kind: "bug", title: "The P&L chart dropped for one hour", status: "needs_info", note: "Which bot was it on, and at what time?", issue_url: null },
    { id: "R-0011", ts: "2026-11-28T10:00:00Z", kind: "bug", title: "A gap in the regime chart", status: "not_a_bug", note: "The journal explains it: the bot restarted.", issue_url: null },
  ],
};

/** GET /api/survey/nps: due, not opted out. */
export const NPS_DUE = { due: true, reason: null, opted_out: false };

/** GET /api/survey/answers: not due (NPS goes first, never both). */
export const ANSWERS_NOT_DUE = { due: false };

/**
 * The questions each assistant state asks, typed in the panel as a person
 * would, and the reply the browser answers it with.
 */
export const ASSISTANT_REPLIES = {
  "assistant-answer": { question: "How does the bot earn?", reply: ANSWERED },
  "assistant-request-check": { question: "Bug: the chart is wrong", reply: NEEDS_INFO },
  "assistant-draft": { question: "Bug: the P&L chart dropped at 14:00 UTC on btc and came back an hour later", reply: DRAFT },
};

/** Everything above, for the leak check. */
export const ASSISTANT_FIXTURES = { ASSISTANT_STATE, ANSWERED, NEEDS_INFO, DRAFT, MY_REQUESTS, NPS_DUE, ANSWERS_NOT_DUE };
