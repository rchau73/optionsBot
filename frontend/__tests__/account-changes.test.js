/**
 * @jest-environment node
 */
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { GET as getSummary } from "@/app/api/auth/security-summary/route";
import { GET as getNotifications, POST as postNotifications } from "@/app/api/notifications/route";
import { ACCOUNT_CHANGE_ACTIONS, accountChangeItem, accountChangesSince, isAccountChangeFor, MAX_ACCOUNT_CHANGES, NOT_EXPECTED } from "@/lib/accountChanges";
import { EVENTS, PROPERTIES, validateEvent } from "@/lib/analytics/plan";
import { getAuth } from "@/lib/auth/server";
import { hashPassword } from "@/lib/auth/password";
import { ACCESS_COOKIE } from "@/lib/auth/tokens";
import { formatDateTime } from "@/lib/format";
import { ITEM_ID, KINDS } from "@/lib/notifications";
import { useTestAuth } from "@/test/auth";
import { longSentences, undefinedJargon } from "@/test/plainWords";

// #1077: when someone else resets a person's password, changes their role or
// signs out every session of theirs, the bell tells that person (Needs you)
// until they open Active sessions. The audit trail is the source.

jest.setTimeout(60000);

const HOUR = 3600 * 1000;
const START = Date.UTC(2026, 11, 12, 12);
// Test values, not secrets (CI runs gitleaks): low entropy on purpose.
const PASSWORD = "bea password for tests";
const NEW_PASSWORD = "a brand new long password";
const IP = "203.0.113.7";

let auth, dir, ana;

const signIn = async (username = "bea", password = PASSWORD) => auth.login({ username, password, ip: IP, userAgent: "curl/8.4.0" });
const cookieOf = (r) => `${ACCESS_COOKIE}=${r.access}`;
const bell = async (r) => (await getNotifications(new Request("http://monitor/api/notifications", { headers: { cookie: cookieOf(r) } }))).json();
const summaryOf = async (r) => (await getSummary(new Request("http://monitor/api/auth/security-summary", { headers: { cookie: cookieOf(r) } }))).json();
const changes = (view) => view.items.filter((i) => i.kind === "account_change");
const idOf = (name) => auth.store.userByName(name).id;
const at = (ms) => jest.setSystemTime(ms);

/** bea signs in once (her previous sign-in), then `act` runs an hour later, then she signs in again with `password`. */
async function changedThenBack(act, password = PASSWORD) {
  await signIn();
  at(START + HOUR);
  await act();
  at(START + 2 * HOUR);
  const back = await signIn("bea", password);
  expect(back.ok).toBe(true);
  return back;
}

beforeEach(async () => {
  jest.useFakeTimers({ now: START, doNotFake: ["nextTick", "setImmediate", "queueMicrotask"] });
  jest.spyOn(console, "log").mockImplementation(() => {});
  jest.spyOn(console, "error").mockImplementation(() => {});
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "account-changes-"));
  process.env.BOT_APIS = "";
  process.env.RELEASE_NOTES_DIR = path.join(dir, "releases");
  process.env.AUDIT_PATH = path.join(dir, "audit.jsonl");
  useTestAuth();
  auth = await getAuth();
  auth.store.createUser({ username: "ana", passwordHash: await hashPassword(PASSWORD), role: "admin" }, START);
  auth.store.createUser({ username: "bea", passwordHash: await hashPassword(PASSWORD), role: "user" }, START);
  ana = auth.store.userByName("ana");
});
afterEach(() => {
  jest.useRealTimers();
  jest.restoreAllMocks();
  delete process.env.BOT_APIS;
  delete process.env.RELEASE_NOTES_DIR;
  delete process.env.AUDIT_PATH;
  fs.rmSync(dir, { recursive: true, force: true });
});

describe("Scenario: an admin resets a person's password", () => {
  test("Needs you holds one item naming ana, her role and the time, and the badge counts it", async () => {
    const back = await changedThenBack(() => auth.resetPassword(ana, idOf("bea"), NEW_PASSWORD), NEW_PASSWORD);
    const view = await bell(back);
    const when = formatDateTime(new Date(START + HOUR).toISOString());
    expect(changes(view)).toEqual([
      expect.objectContaining({
        kind: "account_change",
        group: "needs_you",
        read: false,
        title: "Your password was reset",
        text: `An admin (ana) reset your password on ${when}. ${NOT_EXPECTED}`,
      }),
    ]);
    expect(view.needs_you).toBe(1);
  });
});

describe("Scenario: a role change", () => {
  test("the item says the role changed from manager to user and by whom", async () => {
    auth.changeRole(ana, idOf("bea"), "manager");
    at(START + HOUR / 2);
    const back = await changedThenBack(() => auth.changeRole(ana, idOf("bea"), "user"));
    const [newest, older] = changes(await bell(back));
    expect(newest.text).toContain("Your role changed from manager to user on");
    expect(newest.text).toContain("It was done by an admin (ana).");
    // The promotion before her previous sign-in is not news.
    expect(older).toBeUndefined();
  });
});

describe("Scenario: sessions signed out by an admin", () => {
  test("the item says all her sessions were signed out by an admin", async () => {
    const back = await changedThenBack(() => auth.signOutEverywhere(ana, idOf("bea")));
    expect(changes(await bell(back))).toEqual([
      expect.objectContaining({ title: "All your sessions were signed out", text: expect.stringMatching(/^An admin \(ana\) signed out all your sessions on /) }),
    ]);
  });
});

describe("Scenario: acknowledged", () => {
  test("opening Active sessions marks the items read: they leave Needs you, the badge drops, and a reload keeps it so", async () => {
    const back = await changedThenBack(() => auth.signOutEverywhere(ana, idOf("bea")));
    const summary = await summaryOf(back);
    expect(summary.account_changes).toEqual([expect.objectContaining({ change: "signed_out_everywhere", read: false })]);
    expect((await bell(back)).needs_you).toBe(1);

    // What ActiveSessions sends when it opens.
    const read = await postNotifications(
      new Request("http://monitor/api/notifications", {
        method: "POST",
        headers: { origin: "http://monitor", host: "monitor", "content-type": "application/json", cookie: cookieOf(back) },
        body: JSON.stringify({ action: "read", ids: summary.account_changes.map((c) => c.id) }),
      }),
    );
    expect(read.status).toBe(200);
    const reloaded = await bell(back);
    expect(reloaded.needs_you).toBe(0);
    expect(changes(reloaded)).toEqual([expect.objectContaining({ read: true })]);
    expect((await summaryOf(back)).account_changes).toEqual([expect.objectContaining({ read: true })]);
  });
});

describe("Scenario: own actions are not news", () => {
  test("changing her own password lists nothing; an admin signing herself out lists nothing", async () => {
    const here = await signIn();
    at(START + 60 * 1000);
    const changed = await auth.changePassword({ accessToken: here.access, current: PASSWORD, next: NEW_PASSWORD });
    expect(changed.ok).toBe(true);
    expect(changes(await bell(changed))).toEqual([]);

    await signIn("ana");
    auth.signOutEverywhere(ana, ana.id);
    at(START + 2 * HOUR);
    expect(changes(await bell(await signIn("ana")))).toEqual([]);
  });
});

describe("Scenario: no leak", () => {
  test("a reset by link names the link and its creator, never the token, the link, a password or an IP", async () => {
    let token;
    const back = await changedThenBack(async () => {
      token = auth.issueResetLink(ana, idOf("bea")).token;
      expect((await auth.resetWithLink({ token, next: NEW_PASSWORD, ip: IP })).ok).toBe(true);
    }, NEW_PASSWORD);
    const items = changes(await bell(back));
    expect(items).toEqual([expect.objectContaining({ title: "Your password was reset with a link", text: expect.stringContaining("A reset link from an admin (ana) was used") })]);
    const text = JSON.stringify([items, await summaryOf(back)]);
    for (const secret of [token, IP, NEW_PASSWORD, PASSWORD, "/reset"]) expect(text).not.toContain(secret);
  });

  test("a person never sees an item about another person's account", async () => {
    auth.store.createUser({ username: "cyd", passwordHash: await hashPassword(PASSWORD), role: "user" }, START);
    await signIn("cyd");
    await changedThenBack(() => auth.resetPassword(ana, idOf("bea"), NEW_PASSWORD), NEW_PASSWORD);
    at(START + 3 * HOUR);
    const cy = await signIn("cyd");
    expect(changes(await bell(cy))).toEqual([]);
    expect((await summaryOf(cy)).account_changes).toEqual([]);
  });

  test("a username used again after its person was deleted shows nothing of theirs", async () => {
    await changedThenBack(() => auth.resetPassword(ana, idOf("bea"), NEW_PASSWORD), NEW_PASSWORD);
    at(START + 3 * HOUR);
    auth.deleteUser(ana, idOf("bea"));
    auth.store.createUser({ username: "bea", passwordHash: await hashPassword(PASSWORD), role: "user" }, START + 3 * HOUR);
    const newBea = await signIn();
    expect(changes(await bell(newBea))).toEqual([]);
  });
});

describe("the list", () => {
  test("at most the last 5, newest first", async () => {
    await signIn();
    for (let i = 1; i <= MAX_ACCOUNT_CHANGES + 2; i++) {
      at(START + i * 60 * 1000);
      auth.signOutEverywhere(ana, idOf("bea"));
    }
    at(START + HOUR);
    const items = changes(await bell(await signIn()));
    expect(items).toHaveLength(MAX_ACCOUNT_CHANGES);
    expect(items.map((i) => Date.parse(i.ts))).toEqual([7, 6, 5, 4, 3].map((m) => START + m * 60 * 1000));
  });

  test("no audit trail: no item and no error", async () => {
    delete process.env.AUDIT_PATH;
    useTestAuth();
    auth = await getAuth();
    auth.store.createUser({ username: "bea", passwordHash: await hashPassword(PASSWORD), role: "user" }, START);
    const view = await bell(await signIn());
    expect(changes(view)).toEqual([]);
    expect(view.errors.account_changes).toBeUndefined();
  });

  test("a trail that cannot be read: the rest of the bell is listed, with the reason; the summary's account_changes is null", async () => {
    const back = await changedThenBack(() => auth.signOutEverywhere(ana, idOf("bea")));
    jest.spyOn(fs.promises, "open").mockRejectedValue(Object.assign(new Error("permission denied"), { code: "EACCES" }));
    const view = await bell(back);
    expect(changes(view)).toEqual([]);
    expect(view.errors.account_changes).toBe("the changes to your account could not be read");
    expect((await summaryOf(back)).account_changes).toBeNull();
    const lines = [...console.log.mock.calls, ...console.error.mock.calls].map((c) => c.join(" "));
    expect(lines.some((l) => l.includes("account changes unreadable"))).toBe(true);
    expect(lines.some((l) => l.includes("account changes unavailable"))).toBe(true);
  });
});

describe("the words and the rules (pure)", () => {
  const line = (fields) => ({ time: "2026-12-12T14:03:00.000Z", role: "admin", username: "ana", target: "bea", ...fields });

  test("every action is worded in plain words, with a valid bell id and no jargon", () => {
    const entries = [
      line({ action: "password_reset" }),
      { time: "2026-12-12T14:03:00.000Z", action: "password_reset_by_link", username: "bea", role: "user", by: "ana", ip: IP },
      line({ action: "role_changed", from: "manager", to: "user" }),
      line({ action: "signed_out_everywhere" }),
    ];
    expect(entries.map((e) => e.action)).toEqual(ACCOUNT_CHANGE_ACTIONS);
    for (const e of entries) {
      expect(isAccountChangeFor(e, "bea")).toBe(true);
      const item = accountChangeItem(e);
      expect(item.id).toMatch(ITEM_ID);
      expect(item.change).toBe(e.action);
      const all = `${item.title}. ${item.text}`;
      expect([all, longSentences(all)]).toEqual([all, []]);
      expect([all, undefinedJargon(all, "account change")]).toEqual([all, []]);
      expect(all).not.toContain(IP);
    }
  });

  test("not a change for bea: another target, her own action, another action, no time", () => {
    expect(isAccountChangeFor(line({ action: "password_reset", target: "cy" }), "bea")).toBe(false);
    expect(isAccountChangeFor(line({ action: "signed_out_everywhere", username: "bea" }), "bea")).toBe(false);
    expect(isAccountChangeFor(line({ action: "password_changed", username: "bea", target: undefined }), "bea")).toBe(false);
    expect(isAccountChangeFor(line({ action: "password_reset_by_link", username: "cy" }), "bea")).toBe(false);
    expect(isAccountChangeFor(line({ action: "password_reset", time: "never" }), "bea")).toBe(false);
    expect(isAccountChangeFor(null, "bea")).toBe(false);
    expect(isAccountChangeFor(line({ action: "password_reset" }), "")).toBe(false);
  });

  test("an unknown role or a malformed name reads someone; an unknown role value reads another role", () => {
    expect(accountChangeItem(line({ action: "password_reset", role: "root" })).text).toMatch(/^Someone reset your password/);
    expect(accountChangeItem(line({ action: "password_reset", username: "<b>x</b>" })).text).toMatch(/^An admin reset your password/);
    expect(accountChangeItem(line({ action: "role_changed", from: "boss", to: "user" })).text).toContain("from another role to user");
  });

  test("the list starts at the previous sign-in, never before the account was made", () => {
    expect(accountChangesSince({ previousSignInSec: 200, createdAtSec: 100 })).toBe(200000);
    expect(accountChangesSince({ previousSignInSec: 50, createdAtSec: 100 })).toBe(100000);
    expect(accountChangesSince({ previousSignInSec: null, createdAtSec: 100 })).toBe(100000);
    expect(accountChangesSince({})).toBe(0);
  });

  test("the kind is Needs you, labelled Changes to your account; the event carries the change only", () => {
    expect(KINDS.account_change).toEqual({ group: "needs_you", label: "Changes to your account" });
    expect(EVENTS.account_change_notice_seen).toEqual(["change"]);
    expect(PROPERTIES.change.values).toEqual(ACCOUNT_CHANGE_ACTIONS);
    const session = "0".repeat(32);
    expect(validateEvent({ event: "account_change_notice_seen", session_id: session, props: { change: "role_changed" } }).ok).toBe(true);
    expect(validateEvent({ event: "account_change_notice_seen", session_id: session, props: { change: "ana" } }).ok).toBe(false);
    expect(validateEvent({ event: "account_change_notice_seen", session_id: session, props: { username: "bea" } }).ok).toBe(false);
  });
});
