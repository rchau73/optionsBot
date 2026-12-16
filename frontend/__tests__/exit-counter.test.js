/**
 * @jest-environment node
 */
// The anonymous weekly exit-reason count (#947, surveys.md §3): kept when a
// person deletes their account, read by cmd/usage ("Why people left").
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import {
  addExit,
  EXIT_ANSWER_FRESH_MS,
  EXIT_COUNTS_FILE,
  EXIT_REASON_CODES,
  exitCounter,
  exitCountsEnabled,
  exitCountsPath,
  exitReasonCode,
  isoWeek,
  weekStart,
} from "@/lib/analytics/exitCounter";
import { DAY_MS, EVENT_RETENTION_DAYS, userEventsEraser } from "@/lib/analytics/retention";
import { pseudonymousId } from "@/lib/analytics/config";
import { AuthService } from "@/lib/auth/service";
import { AuthStore } from "@/lib/auth/store";
import { authKey } from "@/lib/auth/tokens";
import { TEST_SECRET } from "@/test/auth";

// Low entropy on purpose: a test value, not a secret (CI runs gitleaks).
const SALT = "s".repeat(32);
const NOW = Date.parse("2026-11-30T12:00:00Z"); // a Monday of 2026-W49

let dir, counterFile, eventsFile;
const counts = () => JSON.parse(fs.readFileSync(counterFile, "utf8"));
const errors = () => console.error.mock.calls.map((c) => JSON.parse(c[0]));

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "exit-counter-"));
  counterFile = path.join(dir, EXIT_COUNTS_FILE);
  eventsFile = path.join(dir, "events.jsonl");
  jest.spyOn(console, "error").mockImplementation(() => {});
  jest.spyOn(console, "log").mockImplementation(() => {});
});
afterEach(() => {
  jest.restoreAllMocks();
  fs.rmSync(dir, { recursive: true, force: true });
});

/** A service with the count on (unless countExit is given), and alice: consent yes, a user. */
async function service({ countExit = exitCounter(counterFile), consent = true } = {}) {
  const clock = { t: NOW };
  const store = await AuthStore.open(":memory:");
  const auth = new AuthService({ store, key: authKey(TEST_SECRET), now: () => clock.t, deleteEvents: userEventsEraser(eventsFile, SALT), countExit });
  await auth.bootstrapAdmin({ ADMIN_USERNAME: "admin", ADMIN_PASSWORD: "admin password for tests" });
  const alice = store.createUser({ username: "alice", passwordHash: "x", role: "user" });
  store.setAnalyticsConsent(alice.id, consent);
  return { auth, store, alice, clock };
}

/** What the deletion screen's POST /api/survey stores, `ago` ms before NOW. */
function answerExit(store, user, reason, { text = null, ago = 2000 } = {}) {
  store.addSurveyAnswer(user.id, { surveyId: "exit", codes: { reason_code: reason }, text }, NOW - ago);
}

describe("the counter's pure rules", () => {
  test("ISO weeks, including the turn of a year with 53 weeks", () => {
    expect(isoWeek(NOW)).toBe("2026-W49");
    expect(isoWeek(Date.parse("2026-01-01T00:00:00Z"))).toBe("2026-W01");
    expect(isoWeek(Date.parse("2027-01-01T23:59:59Z"))).toBe("2026-W53");
    expect(isoWeek(Date.parse("2027-01-04T00:00:00Z"))).toBe("2027-W01");
    expect(weekStart("2026-W43")).toBe(Date.parse("2026-10-19T00:00:00Z"));
    expect(weekStart("2026-W49")).toBe(Date.parse("2026-11-30T00:00:00Z"));
    expect(weekStart("not a week")).toBeNaN();
  });

  test("an unknown code counts as other; the exit question's codes count as themselves", () => {
    for (const c of EXIT_REASON_CODES) expect(exitReasonCode(c)).toBe(c);
    expect(exitReasonCode("steady_income")).toBe("other");
    expect(exitReasonCode(undefined)).toBe("other");
  });

  test("addExit adds one, keeps weeks within the event retention and drops anything not a week of whole counts", () => {
    const old = isoWeek(NOW - (EVENT_RETENTION_DAYS + 14) * DAY_MS);
    const recent = isoWeek(NOW - 14 * DAY_MS);
    const next = addExit(
      { weeks: { [old]: { price: 4 }, [recent]: { trust: 2, made_up: 1, losses: -1, price: 1.5 }, "not a week": { price: 1 }, "2026-W48": "x" } },
      "made_up",
      NOW,
    );
    expect(next).toEqual({ weeks: { [recent]: { trust: 2, other: 1 }, "2026-W49": { other: 1 } } });
    expect(addExit(next, "price", NOW).weeks["2026-W49"]).toEqual({ other: 1, price: 1 });
    expect(addExit(undefined, "price", NOW)).toEqual({ weeks: { "2026-W49": { price: 1 } } });
  });

  test("off unless EXIT_REASON_COUNTS is on; the file sits beside the user database", () => {
    expect(exitCountsEnabled(undefined)).toBe(false);
    expect(exitCountsEnabled("")).toBe(false);
    expect(exitCountsEnabled("1")).toBe(false);
    expect(exitCountsEnabled("on")).toBe(true);
    expect(exitCountsPath("/data/monitor/auth.db", "")).toBe(path.join("/data/monitor", EXIT_COUNTS_FILE));
    expect(exitCountsPath(":memory:", "")).toBeNull();
    expect(exitCountsPath("/data/monitor/auth.db", "/elsewhere.json")).toBe("/elsewhere.json");
  });
});

describe("Scenario: a coded exit answer is counted and survives the deletion", () => {
  test("the week's count for the reason rises by 1; events and free text are deleted; the counter holds no id, session, name or text", async () => {
    const { auth, store, alice } = await service();
    fs.writeFileSync(counterFile, JSON.stringify({ weeks: { "2026-W49": { price: 2 } } }));
    const pid = pseudonymousId(SALT, alice.id);
    fs.writeFileSync(eventsFile, JSON.stringify({ event: "survey_answered", ts: "2026-11-30T11:59:58Z", user_id: pid, session_id: "0123456789abcdef0123456789abcdef" }) + "\n");
    answerExit(store, alice, "other", { text: "alice's own words" });

    const r = auth.deleteOwnAccount(alice);

    expect(r).toEqual({ ok: true, events_removed: 1, survey_answers_removed: 1 });
    expect(counts()).toEqual({ weeks: { "2026-W49": { price: 2, other: 1 } } });
    expect(store.userById(alice.id)).toBeNull();
    expect(store.surveyAnswers(alice.id)).toEqual([]);
    expect(fs.readFileSync(eventsFile, "utf8")).toBe("");
    const raw = fs.readFileSync(counterFile, "utf8");
    for (const s of ["alice", pid, "own words", "0123456789abcdef", "2026-11-30", "user", "session"]) expect(raw).not.toContain(s);
    // Only weeks, codes and whole counts.
    for (const [week, codes] of Object.entries(counts().weeks)) {
      expect(week).toMatch(/^\d{4}-W\d{2}$/);
      for (const [code, n] of Object.entries(codes)) {
        expect(EXIT_REASON_CODES).toContain(code);
        expect(Number.isInteger(n)).toBe(true);
      }
    }
    expect(fs.statSync(counterFile).mode & 0o777).toBe(0o600);
  });

  test("the first answer creates the file; the latest fresh exit answer is the one counted", async () => {
    const { auth, store, alice } = await service();
    answerExit(store, alice, "losses", { ago: 60_000 });
    answerExit(store, alice, "price");
    auth.deleteOwnAccount(alice);
    expect(counts()).toEqual({ weeks: { "2026-W49": { price: 1 } } });
  });

  test("a promoter code on an exit answer is counted as other", async () => {
    const { auth, store, alice } = await service();
    answerExit(store, alice, "steady_income");
    auth.deleteOwnAccount(alice);
    expect(counts()).toEqual({ weeks: { "2026-W49": { other: 1 } } });
  });
});

describe("Scenario: leaving never waits for the counter", () => {
  test("a counter that cannot be written: the account is deleted at once and no error reaches the person", async () => {
    const { auth, store, alice } = await service({
      countExit: () => {
        throw new Error("EACCES: permission denied");
      },
    });
    answerExit(store, alice, "price");
    const r = auth.deleteOwnAccount(alice);
    expect(r).toEqual({ ok: true, events_removed: 0, survey_answers_removed: 1 });
    expect(store.userById(alice.id)).toBeNull();
    const logged = errors().find((e) => e.msg === "exit reason not counted");
    expect(logged).toEqual(expect.objectContaining({ level: "ERROR", component: "analytics", error: "EACCES: permission denied" }));
    expect(JSON.stringify(logged)).not.toMatch(/alice|price/);
  });

  test("an unreadable counter file is left as it is and the deletion goes ahead", async () => {
    const { auth, store, alice } = await service();
    fs.writeFileSync(counterFile, "{broken");
    answerExit(store, alice, "price");
    expect(auth.deleteOwnAccount(alice).ok).toBe(true);
    expect(store.userById(alice.id)).toBeNull();
    expect(fs.readFileSync(counterFile, "utf8")).toBe("{broken");
    expect(errors().some((e) => e.msg === "exit reason not counted")).toBe(true);
  });
});

describe("Scenario: Skip is not counted", () => {
  test("Skip and delete (no answer stored): no counter changes", async () => {
    const { auth, alice } = await service();
    expect(auth.deleteOwnAccount(alice).ok).toBe(true);
    expect(fs.existsSync(counterFile)).toBe(false);
  });

  test("an exit answer from an earlier, abandoned attempt is not counted", async () => {
    const { auth, store, alice } = await service();
    answerExit(store, alice, "price", { ago: EXIT_ANSWER_FRESH_MS + 5000 });
    auth.deleteOwnAccount(alice);
    expect(fs.existsSync(counterFile)).toBe(false);
  });

  test("only exit answers count: an NPS reason is not an exit reason", async () => {
    const { auth, store, alice } = await service();
    store.addSurveyAnswer(alice.id, { surveyId: "nps", codes: { score: "3", reason_code: "price" } }, NOW - 1000);
    auth.deleteOwnAccount(alice);
    expect(fs.existsSync(counterFile)).toBe(false);
  });
});

describe("Must not change", () => {
  test("a person who said no to analytics gets no stored reason", async () => {
    const { auth, store, alice } = await service({ consent: false });
    answerExit(store, alice, "price"); // the route refuses this; even if a row were there it is not counted
    auth.deleteOwnAccount(alice);
    expect(fs.existsSync(counterFile)).toBe(false);
  });

  test("with the count off (the default) nothing is written", async () => {
    const { auth, store, alice } = await service({ countExit: null });
    answerExit(store, alice, "price");
    expect(auth.deleteOwnAccount(alice).ok).toBe(true);
    expect(fs.existsSync(counterFile)).toBe(false);
  });

  test("an admin deleting someone else is not a leaving: nothing is counted", async () => {
    const { auth, store, alice } = await service();
    answerExit(store, alice, "price");
    expect(auth.deleteUser(store.userByName("admin"), alice.id).ok).toBe(true);
    expect(fs.existsSync(counterFile)).toBe(false);
  });

  test("the last admin is still refused, and nothing is counted", async () => {
    const { auth, store } = await service();
    const admin = store.userByName("admin");
    store.setAnalyticsConsent(admin.id, true);
    answerExit(store, admin, "price");
    expect(auth.deleteOwnAccount(admin)).toEqual(expect.objectContaining({ ok: false, status: 409 }));
    expect(fs.existsSync(counterFile)).toBe(false);
  });
});
