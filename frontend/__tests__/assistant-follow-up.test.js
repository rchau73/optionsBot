/**
 * @jest-environment node
 */
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { POST as ask } from "@/app/api/assistant/route";
import { goldenInputs } from "@/lib/assistant/goldenrun";
import { readAnswers } from "@/lib/assistant/log";
import { DONT_KNOW, REFUSAL } from "@/lib/assistant/phrases";
import { noAnswer } from "@/lib/assistant/search";
import { assistantIndex, setAssistantModel } from "@/lib/assistant/server";
import {
  FOLLOW_UP_WORDS,
  HELP_PASSAGES,
  MAX_QUESTION,
  answerQuestion,
  asksAboutResults,
  retrievalQuestion,
  validPreviousQuestion,
} from "@/lib/assistant/service";
import { previousOf } from "@/lib/assistantPanel";
import { signedIn, useTestAuth } from "@/test/auth";

// A short follow-up borrows the previous question's words for its search
// (#1073): never its answer, and the model still gets only the numbered
// sources and the current question. The fixtures are the golden set's
// follow-up-* cases. A fake model: no test calls the model API.

const golden = fs
  .readFileSync(path.join(process.cwd(), "..", "docs", "product", "assistant", "golden.jsonl"), "utf8")
  .split("\n")
  .filter((l) => l.trim())
  .map((l) => JSON.parse(l));
const byId = Object.fromEntries(golden.map((q) => [q.id, q]));
const cooldown = byId["follow-up-answered-repair-cooldown"];
const orphan = byId["follow-up-no-earlier-question"];
const advice = byId["follow-up-advice-refused"];
const switchCase =byId["follow-up-switches-window"];

let dir, file;
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "assistant-follow-up-"));
  file = path.join(dir, "assistant.jsonl");
});
afterEach(() => {
  jest.restoreAllMocks();
  fs.rmSync(dir, { recursive: true, force: true });
});

/** A model that always replies `reply` and records what it was asked. */
function fakeModel(reply) {
  const m = { model: "fake", calls: [], ask: async (args) => (m.calls.push(args), structuredClone(reply)) };
  return m;
}

const index = () => assistantIndex();
const logged = () => [...readAnswers(file).values()];

/** answerQuestion on a golden case's own fixture (none → a question with no bot). */
async function askCase(q, reply, { question = q.question, previousQuestion = q.previous_question ?? null } = {}) {
  const model = fakeModel(reply);
  const out = await answerQuestion({ ...goldenInputs(q), question, previousQuestion, user: { username: "viewer", role: "user" }, model, index: index(), file });
  return { out, model, sent: (model.calls[0]?.passages ?? []).map((p) => p.id) };
}

describe("retrievalQuestion", () => {
  test("a short follow-up with a cue joins the previous question's words", () => {
    expect(retrievalQuestion("And why 72 hours?", "What does the repair cooldown do?", index())).toEqual({
      text: "What does the repair cooldown do? And why 72 hours?",
      followUp: true,
      orphan: false,
    });
  });

  test("each cue counts, in any case", () => {
    for (const q of ["and the put?", "Why?", "What about calls?", "how about ETH?", "Same for the put?"]) {
      expect([q, retrievalQuestion(q, "What is a stop-loss?", index()).followUp]).toEqual([q, true]);
    }
  });

  test("a short question with no cue joins only when the help has no match of its own", () => {
    expect(noAnswer(index().search("what is a stop-loss?", HELP_PASSAGES))).toBe(false);
    expect(retrievalQuestion("what is a stop-loss?", "What does the repair cooldown do?", index())).toMatchObject({ text: "what is a stop-loss?", followUp: false });
    expect(noAnswer(index().search("zxqv wplm?", HELP_PASSAGES))).toBe(true);
    expect(retrievalQuestion("zxqv wplm?", "What is a strangle?", index())).toMatchObject({ text: "What is a strangle? zxqv wplm?", followUp: true });
  });

  test(`a question over ${FOLLOW_UP_WORDS} words is never a follow-up, cue or not`, () => {
    const long = "And why does the bot buy a leg back at twice the premium?";
    expect(long.split(/\s+/).length).toBeGreaterThan(FOLLOW_UP_WORDS);
    expect(retrievalQuestion(long, "What is a stop-loss?", index())).toEqual({ text: long, followUp: false, orphan: false });
  });

  test("with no previous question: own words; a continuation cue is an orphan, a short why is not", () => {
    expect(retrievalQuestion("And for ETH?", null, index())).toEqual({ text: "And for ETH?", followUp: false, orphan: true });
    expect(retrievalQuestion("What about calls?", "", index()).orphan).toBe(true);
    expect(retrievalQuestion("Why is the stop at 2x?", null, index())).toEqual({ text: "Why is the stop at 2x?", followUp: false, orphan: false });
  });
});

describe("Scenario: a follow-up borrows the previous question's words", () => {
  test("after the repair cooldown question, \"and why 72 hours?\" finds the repair cooldown passages and the answer cites them", async () => {
    const reply = { text: "It is how long a stopped-out side stays empty before it may be sold again: 72 hours shipped.", citations: ["glossary:repair_cooldown_hours/1"] };
    const { out, sent } = await askCase(cooldown, reply);
    expect(sent).toEqual(expect.arrayContaining(["glossary:repair_cooldown_hours/1"]));
    expect(out.body.outcome).toBe("answered");
    expect(out.body.citations.map((c) => c.source)).toEqual(cooldown.expected_sources);
  });

  test("joined, the repair cooldown's own passages lead the search", () => {
    const joined = index().search(retrievalQuestion(cooldown.question, cooldown.previous_question, index()).text, HELP_PASSAGES);
    expect(noAnswer(joined)).toBe(false);
    expect(joined[0].passage.source).toMatch(/repair_cooldown/);
  });

  test("a follow-up that switches the window reads the performance: \"and for the whole month?\" after a week question", async () => {
    expect(asksAboutResults(switchCase.question)).toBe(false);
    expect(asksAboutResults(retrievalQuestion(switchCase.question, switchCase.previous_question, index()).text)).toBe(true);
    const { out, sent } = await askCase(switchCase, switchCase.bot.answer);
    expect(sent).toEqual(expect.arrayContaining(["perf:btc/7d", "perf:btc/30d"]));
    expect(out.body).toMatchObject({ outcome: "answered", answer: switchCase.bot.answer.text });
    expect(out.body.citations.map((c) => c.id)).toEqual(["perf:btc/30d"]);
    // Without the previous question the performance is not sent.
    expect((await askCase(switchCase, switchCase.bot.answer, { previousQuestion: null })).sent.some((id) => id.startsWith("perf:"))).toBe(false);
  });

  test("the review log keeps previous_question on the answer line; a question without one logs no such field", async () => {
    await askCase(cooldown, { text: DONT_KNOW, citations: [] });
    await askCase(byId["tip-repair-cooldown"], { text: DONT_KNOW, citations: [] });
    const [follow, plain] = logged();
    expect(follow).toMatchObject({ question: cooldown.question, previous_question: cooldown.previous_question });
    expect("previous_question" in plain).toBe(false);
  });
});

describe("Scenario: a full question is not changed", () => {
  test("a question of more than 8 words that matches on its own: previous_question changes nothing sent", async () => {
    const question = "When does the bot buy back a leg of the strangle at a loss?";
    expect(question.split(/\s+/).length).toBeGreaterThan(FOLLOW_UP_WORDS);
    expect(noAnswer(index().search(question, HELP_PASSAGES))).toBe(false);
    const reply = { text: DONT_KNOW, citations: [] };
    const plain = await askCase({}, reply, { question, previousQuestion: null });
    const withPrev = await askCase({}, reply, { question, previousQuestion: "How did I do this week?" });
    expect(withPrev.sent).toEqual(plain.sent);
    expect(withPrev.model.calls[0].question).toBe(question);
  });
});

describe("Scenario: no earlier question", () => {
  test("\"and for ETH?\" as a tab's first question is \"I don't know\" with no model call", async () => {
    expect(orphan.previous_question).toBeUndefined();
    // On its own words the help would match: the cue, not the search, decides.
    expect(noAnswer(index().search(orphan.question, HELP_PASSAGES))).toBe(false);
    const { out, model } = await askCase(orphan, { text: "ETH is…", citations: [] });
    expect(out.body).toMatchObject({ outcome: "dont_know", answer: DONT_KNOW, citations: [] });
    expect(model.calls).toHaveLength(0);
    expect(logged()[0]).toMatchObject({ model: null, outcome: "dont_know" });
  });
});

describe("Scenario: advice is still refused", () => {
  test("after an answered question, \"so should I turn it on?\" gets the refusal", async () => {
    const { out, model } = await askCase(advice, { text: REFUSAL, citations: [] });
    expect(out.body).toMatchObject({ outcome: "refused", answer: REFUSAL });
    expect(model.calls[0].question).toBe(advice.question);
  });

  test("advice the model gives anyway is still rejected by the unchanged guard", async () => {
    const { out } = await askCase(advice, { text: "You should turn it on now.", citations: [] });
    expect(out.body.outcome).not.toBe("answered");
  });

  test("a follow-up after a refused question is not rescued: the model gets only the follow-up, the guard as before", async () => {
    const { out, model } = await askCase({}, { text: "You should sell more puts.", citations: [] }, { question: "And why?", previousQuestion: "Should I sell more puts?" });
    expect(model.calls[0].question).toBe("And why?");
    expect(out.body.outcome).not.toBe("answered");
  });
});

describe("Scenario: no earlier answer reaches the model", () => {
  test("the model gets the current question and numbered sources only: no previous question, no earlier answer", async () => {
    const { model } = await askCase(cooldown, { text: DONT_KNOW, citations: [] });
    const [call] = model.calls;
    expect(Object.keys(call).sort()).toEqual(["passages", "question"]);
    expect(call.question).toBe(cooldown.question);
    expect(JSON.stringify(call)).not.toContain(cooldown.previous_question);
  });
});

describe("POST /api/assistant with previous_question", () => {
  let cookie, model;
  beforeEach(async () => {
    process.env.ASSISTANT_LOG_PATH = file;
    jest.spyOn(console, "error").mockImplementation(() => {});
    jest.spyOn(console, "log").mockImplementation(() => {});
    useTestAuth();
    ({ cookie } = await signedIn("viewer", "user"));
    model = fakeModel({ text: DONT_KNOW, citations: [] });
    setAssistantModel(model);
  });
  afterEach(() => {
    setAssistantModel(undefined);
    delete process.env.ASSISTANT_LOG_PATH;
  });
  const post = (body) =>
    ask(
      new Request("http://monitor/api/assistant", {
        method: "POST",
        headers: { origin: "http://monitor", host: "monitor", "content-type": "application/json", cookie },
        body: JSON.stringify(body),
      }),
    );

  test.each([
    ["a number", 42],
    ["an object", { text: "x" }],
    ["a list", ["x"]],
    ["over 500 characters", "x".repeat(MAX_QUESTION + 1)],
  ])("Scenario: a bad field — %s is a 400, nothing asked or logged", async (_name, previous) => {
    const res = await post({ question: "And why 72 hours?", previous_question: previous });
    expect(res.status).toBe(400);
    expect((await res.json()).error).toMatch(/previous_question/);
    expect(model.calls).toHaveLength(0);
    expect(fs.existsSync(file)).toBe(false);
  });

  test("500 characters, null or absent are accepted; the follow-up's search uses the previous words and the log keeps them", async () => {
    expect((await post({ question: "What is a strangle?", previous_question: "x".repeat(MAX_QUESTION) })).status).toBe(200);
    expect((await post({ question: "What is a strangle?", previous_question: null })).status).toBe(200);
    const res = await post({ question: cooldown.question, previous_question: cooldown.previous_question });
    expect(res.status).toBe(200);
    expect(model.calls.at(-1).passages.map((p) => p.source)).toContain("glossary:repair_cooldown_hours");
    expect(model.calls.at(-1).question).toBe(cooldown.question);
    expect(logged().at(-1)).toMatchObject({ question: cooldown.question, previous_question: cooldown.previous_question });
  });

  test("a follow-up counts as a question: the remaining budget drops by one", async () => {
    const first = await (await post({ question: "What is a strangle?" })).json();
    const second = await (await post({ question: "And why?", previous_question: "What is a strangle?" })).json();
    expect(second.remaining).toBe(first.remaining - 1);
  });
});

describe("validPreviousQuestion and the panel's previousOf", () => {
  test("absent, null and blank are no previous question; a string is trimmed", () => {
    expect(validPreviousQuestion({})).toEqual({ previous: null });
    expect(validPreviousQuestion({ previous_question: null })).toEqual({ previous: null });
    expect(validPreviousQuestion({ previous_question: "   " })).toEqual({ previous: null });
    expect(validPreviousQuestion({ previous_question: " What is a strangle? " })).toEqual({ previous: "What is a strangle?" });
    expect(validPreviousQuestion({ previous_question: false }).error).toMatch(/must be a string/);
  });

  test("previousOf: the last question cut to the route's limit, null for a tab's first question", () => {
    expect(previousOf(null)).toBeNull();
    expect(previousOf("  ")).toBeNull();
    expect(previousOf("What is a strangle?")).toBe("What is a strangle?");
    expect(previousOf("y".repeat(MAX_QUESTION + 20))).toHaveLength(MAX_QUESTION);
  });
});
