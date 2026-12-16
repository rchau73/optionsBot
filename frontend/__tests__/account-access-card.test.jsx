import fs from "node:fs";
import path from "node:path";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import AccountAccessCard, { AccountAccessView } from "@/components/AccountAccessCard";
import {
  ACCESS_ALL,
  ACCESS_ERROR,
  ACCESS_LINKED_NOTE,
  ACCESS_NO_LINKS,
  ACCESS_TITLE,
  ACCESS_USER,
  accessWords,
} from "@/lib/accountAccess";
import { longSentences } from "@/test/plainWords";

// #968: the Account page's "Accounts you can act on" card, read from the
// person's own GET /api/auth/security-summary (`access`).

const SUMMARY = { previous_sign_in: null, first_sign_in: false, failed_since: 0, notice_id: null };
const reply = (body, status = 200) => ({ ok: status < 400, status, headers: new Headers(), json: async () => body });
const card = () => screen.getByRole("region", { name: ACCESS_TITLE });

describe("accessWords", () => {
  test.each([
    ["admin", { role: "admin", accounts: [] }, { accounts: [], lines: [ACCESS_ALL] }],
    ["linked manager", { role: "manager", accounts: [{ account_id: "acct-btc", name: "Main (acct-btc)" }] }, { accounts: ["Main (acct-btc)"], lines: [ACCESS_LINKED_NOTE] }],
    ["manager, a name missing", { role: "manager", accounts: [{ account_id: "acct-btc" }] }, { accounts: ["acct-btc"], lines: [ACCESS_LINKED_NOTE] }],
    ["manager without links", { role: "manager", accounts: [] }, { accounts: [], lines: [ACCESS_NO_LINKS] }],
    ["user", { role: "user", accounts: [] }, { accounts: [], lines: [ACCESS_USER] }],
  ])("%s", (_, access, want) => {
    expect(accessWords(access)).toEqual(want);
  });

  test.each([
    ["null (the read failed)", null],
    ["missing", undefined],
    ["no accounts list", { role: "manager" }],
    ["an unknown role", { role: "viewer", accounts: [] }],
    ["an account with no id or name", { role: "manager", accounts: [{}] }],
  ])("%s → null: the card shows the error, never a guess", (_, access) => {
    expect(accessWords(access)).toBeNull();
  });

  test("every sentence is plain: at most 25 words", () => {
    expect(longSentences([ACCESS_ALL, ACCESS_NO_LINKS, ACCESS_LINKED_NOTE, ACCESS_USER, ACCESS_ERROR].join(" "))).toEqual([]);
  });
});

describe("AccountAccessCard", () => {
  const realFetch = global.fetch;
  afterEach(() => {
    global.fetch = realFetch;
  });
  const serve = (...replies) => {
    global.fetch = jest.fn();
    for (const r of replies) global.fetch.mockResolvedValueOnce(r);
  };

  test("Scenario: a linked manager — lists that account and says actions on any other are refused", async () => {
    serve(reply({ ...SUMMARY, access: { role: "manager", accounts: [{ account_id: "acct-btc", name: "Main (acct-btc)" }] } }));
    render(<AccountAccessCard />);
    const list = await screen.findByRole("list", { name: "Your accounts" });
    expect(list).toHaveTextContent("Main (acct-btc)");
    expect(card()).toHaveTextContent(ACCESS_LINKED_NOTE);
    expect(global.fetch).toHaveBeenCalledWith("/api/auth/security-summary", expect.objectContaining({ cache: "no-store" }));
  });

  test("Scenario: a manager without links", async () => {
    serve(reply({ ...SUMMARY, access: { role: "manager", accounts: [] } }));
    render(<AccountAccessCard />);
    expect(await screen.findByText(ACCESS_NO_LINKS)).toBeInTheDocument();
    expect(screen.queryByRole("list")).toBeNull();
  });

  test("Scenario: a user — they can look, not change", async () => {
    serve(reply({ ...SUMMARY, access: { role: "user", accounts: [] } }));
    render(<AccountAccessCard />);
    expect(await screen.findByText(ACCESS_USER)).toBeInTheDocument();
  });

  test("an admin — all accounts", async () => {
    serve(reply({ ...SUMMARY, access: { role: "admin", accounts: [] } }));
    render(<AccountAccessCard />);
    expect(await screen.findByText(ACCESS_ALL)).toBeInTheDocument();
  });

  test.each([
    ["access null", reply({ ...SUMMARY, access: null })],
    ["a 500", reply({ error: "boom" }, 500)],
  ])("Scenario: the read fails (%s) — the plain error, no account; Try again reads once more", async (_, failed) => {
    serve(failed, reply({ ...SUMMARY, access: { role: "admin", accounts: [] } }));
    render(<AccountAccessCard />);
    expect(await screen.findByRole("alert")).toHaveTextContent(ACCESS_ERROR);
    expect(screen.queryByRole("list")).toBeNull();
    expect(card()).not.toHaveTextContent(ACCESS_ALL);
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText(ACCESS_ALL)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });

  test("the loading state says what it reads", () => {
    render(<AccountAccessView state={{ status: "loading" }} onRetry={() => {}} />);
    expect(card()).toHaveTextContent("Reading your accounts…");
  });

  test("Scenario: phone — long account names wrap instead of widening the card", () => {
    const long = `A very long account label ${"x".repeat(80)} (acct-${"y".repeat(50)})`;
    render(<AccountAccessView state={{ status: "ok", words: { accounts: [long], lines: [ACCESS_LINKED_NOTE] } }} onRetry={() => {}} />);
    expect(card()).toHaveClass("min-w-0");
    expect(screen.getByText(long)).toHaveClass("break-words");
    // No fixed width that would overflow 360 px (the phone check measures the page in CI).
    const src = fs.readFileSync(path.join(__dirname, "../components/AccountAccessCard.jsx"), "utf8");
    expect(src).not.toMatch(/\b(min-)?w-\[\d+px\]|whitespace-nowrap/);
  });
});
