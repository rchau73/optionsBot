/**
 * @jest-environment node
 */
// The restore drill of the users database (#1047, docs/operations.md
// "Nightly backup and restore"): a fixture backup's auth.db is restored into
// an empty folder, checked as the restore steps say first, and the monitor's
// own store and sign-in accept its admin. The fixture was made by this store
// (tests/testdata/backup_auth/auth.db; its passwords are test values only).
import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { AuthStore } from "@/lib/auth/store";
import { AuthService } from "@/lib/auth/service";
import { authKey } from "@/lib/auth/tokens";
import { TEST_SECRET } from "@/test/auth";

jest.setTimeout(30000);

const REPO = path.join(process.cwd(), "..");
const FIXTURE = path.join(REPO, "tests", "testdata", "backup_auth", "auth.db");
const CHECK = path.join(REPO, "scripts", "agents", "authdb_check.py");
// Low entropy on purpose: the fixture's test password, not a secret.
const ADMIN = { username: "drill-admin", password: "restore drill fixture pass" };

const sha = (file) => crypto.createHash("sha256").update(fs.readFileSync(file)).digest("hex");

let dir;
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "restore-drill-"));
  for (const level of ["log", "warn", "error"]) jest.spyOn(console, level).mockImplementation(() => {});
});
afterEach(() => {
  jest.restoreAllMocks();
  fs.rmSync(dir, { recursive: true, force: true });
});

/** Restores the fixture backup's auth.db into the empty folder → the restored file. */
function restore() {
  const target = path.join(dir, "auth.db");
  fs.copyFileSync(FIXTURE, target);
  return target;
}

describe("Scenario: restore drill", () => {
  test("a fixture backup restored into an empty folder passes the check and the monitor's sign-in accepts the fixture user", async () => {
    const before = sha(FIXTURE);
    const db = restore();

    // The restore steps' first command: the copy opens, is intact and holds an admin.
    const out = execFileSync("python3", [CHECK, db], { encoding: "utf8" });
    expect(out).toMatch(/^RESULT users=3 admin=1 manager=1 user=1\b/m);
    expect(out).not.toMatch(/drill-|example\.com|\$argon2/);

    const store = await AuthStore.open(db);
    const auth = new AuthService({ store, key: authKey(TEST_SECRET), now: () => Date.UTC(2026, 11, 10) });
    expect(store.countAdmins()).toBe(1);
    const ok = await auth.login({ username: ADMIN.username, password: ADMIN.password, ip: "10.0.0.1" });
    expect(ok.ok).toBe(true);
    const wrong = await auth.login({ username: ADMIN.username, password: "not the fixture password", ip: "10.0.0.2" });
    expect(wrong.ok).toBe(false);

    // The drill worked on the restored copy: the fixture itself is unchanged.
    expect(sha(FIXTURE)).toBe(before);
  });
});
