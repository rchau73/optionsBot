import { fireEvent, render, screen, within } from "@testing-library/react";
import { BalanceCardView } from "@/components/BalanceCard";
import { balanceCard, balanceLine, changeChip, linePeriods, monthBars, periodChange, periodPoints, signedAmount, toneOf } from "@/lib/balance";

// The account balance in coin (#1082): the Overview's card from /api/balance.

const NOW = Date.parse("2026-12-15T18:00:00Z");

const growing = {
  as_of: "2026-12-15T18:00:00Z",
  unit: "BTC",
  known: true,
  now: 0.7412,
  now_at: "2026-12-15T17:59:30Z",
  source: "account",
  cash: 0.729,
  open: 0.0122,
  to_collect: 0.0063,
  spot: 92000,
  now_usd: 68190.4,
  start: "2026-10-01T12:00:00Z",
  changes: [
    { key: "today", from: "2026-12-14T23:00:00Z", base: 0.7406, change: 0.0006, pct: 0.08, transfers: 0, partial: false },
    { key: "week", from: "2026-12-08T18:00:00Z", base: 0.7383, change: 0.0029, pct: 0.39, transfers: 0, partial: false },
    { key: "month", from: "2026-11-30T23:00:00Z", base: 0.7328, change: 0.0084, pct: 1.15, transfers: 0, partial: false },
    { key: "start", from: "2026-10-01T12:00:00Z", base: 0.7, change: 0.0412, pct: 5.89, transfers: 0, partial: false },
  ],
  series: [
    { t: "2026-10-01T23:00:00Z", balance: 0.7 },
    { t: "2026-10-31T23:00:00Z", balance: 0.7215 },
    { t: "2026-11-30T23:00:00Z", balance: 0.7328 },
    { t: "2026-12-15T17:59:30Z", balance: 0.7412 },
  ],
  months: [
    { month: "2026-10", change: 0.0215, transfers: 0, partial: true },
    { month: "2026-11", change: 0.0113, transfers: 0, partial: false },
    { month: "2026-12", change: 0.0084, transfers: 0, partial: true },
  ],
  transfers: [],
  transfers_known: true,
};

describe("balance card model", () => {
  test("coin first, signed changes, USD second", () => {
    const card = balanceCard(growing, { coin: "BTC", now: NOW });
    expect(card.state).toBe("ok");
    expect(card.balance).toBe("0.7412");
    expect(card.usd).toMatch(/^≈ \$68,190 at \$92,000/);
    expect(card.changes.map((c) => [c.label, c.text, c.pct, c.tone])).toEqual([
      ["Today", "+0.0006 BTC", "+0.08 %", "up"],
      ["Last 7 days", "+0.0029 BTC", "+0.39 %", "up"],
      ["This month", "+0.0084 BTC", "+1.15 %", "up"],
      [expect.stringMatching(/^Since 2026-10-0[1]/), "+0.0412 BTC", "+5.89 %", "up"],
    ]);
    expect(card.cash).toBe("0.7290 BTC");
    expect(card.open).toBe("+0.0122 BTC");
    expect(card.toCollect).toBe("up to +0.0063 BTC more");
    expect(card.stale).toBe(false);
    expect(card.transfersNote).toBeNull();
  });

  test("a fall is signed and toned down; a change that rounds to zero is flat", () => {
    expect(signedAmount(-0.42, "ETH")).toBe("−0.420 ETH");
    expect(toneOf(-0.00004, "BTC")).toBe("flat");
    expect(signedAmount(-0.00004, "BTC")).toBe("0.0000 BTC");
    const chip = changeChip({ key: "month", from: "2026-11-30T23:00:00Z", change: -0.42, pct: -1.68, transfers: 0 }, "ETH");
    expect(chip).toMatchObject({ text: "−0.420 ETH", pct: "−1.68 %", tone: "down", arrow: "▼" });
  });

  test("a deposit is named and not counted; a partial period says from when", () => {
    const chip = changeChip({ key: "month", from: "2026-12-02T03:00:00Z", change: 0.0084, pct: 1.1, transfers: 0.2, partial: true }, "BTC");
    expect(chip.note).toMatch(/^since 2026-12-02, when the history starts · \+0\.2000 BTC deposited, not counted$/);
    const out = changeChip({ key: "week", from: "2026-12-08T00:00:00Z", change: 0, transfers: -0.1 }, "BTC");
    expect(out.note).toBe("−0.1000 BTC withdrawn, not counted");
  });

  test("a spot trade is named as money converted, not a result", () => {
    const card = balanceCard({ ...growing, transfers: [{ at: "2026-12-18T12:22:00Z", amount: 0.5, kind: "spot" }] }, { coin: "BTC", now: NOW });
    expect(card.transfers).toEqual(["2026-12-18: +0.5000 BTC spot trade (bought or sold with another currency)"]);
  });

  test("unknown transfers are said, never assumed none", () => {
    expect(balanceCard({ ...growing, transfers_known: false }, { coin: "BTC", now: NOW }).transfersNote).toMatch(/could not be read/);
  });

  test("old figures are stale with their age", () => {
    const card = balanceCard({ ...growing, now_at: "2026-12-15T17:30:00Z" }, { coin: "BTC", now: NOW });
    expect(card.stale).toBe(true);
    expect(card.staleText).toMatch(/^Balance from 30 minutes ago/);
  });

  test("a USDC-settled bot shows USDC and says why", () => {
    const card = balanceCard({ ...growing, unit: "USDC", now: 5068.8, now_usd: 5068.8 }, { coin: "SOL", now: NOW });
    expect(card.balance).toBe("5,068.80");
    expect(card.usd).toBeNull();
    expect(card.linearNote).toBe("These options settle in USDC, so this account grows in USDC, not in SOL.");
  });

  test("loading, unknown and failed reads", () => {
    expect(balanceCard(null, { coin: "BTC" }).state).toBe("loading");
    expect(balanceCard({ known: false, reason: "no balance read yet" }, { coin: "BTC" })).toMatchObject({ state: "unknown", message: "no balance read yet" });
    expect(balanceCard(null, { coin: "BTC", error: "502" })).toMatchObject({ state: "error", message: "The balance could not be read: 502." });
  });

  test("the line has one point per reading, the start line and the month starts", () => {
    const l = balanceLine(growing.series);
    expect(l.points.split(" ")).toHaveLength(4);
    expect(l.months.map((m) => m.label)).toEqual(["Nov", "Dec"]);
    expect(l.firstLabel).toBe("Oct");
    expect(balanceLine([growing.series[0]])).toBeNull();
  });

  test("the line's periods: the whole history, then each month after the first", () => {
    expect(linePeriods(growing.series).map((p) => [p.key, p.label])).toEqual([
      ["all", "Since the start"],
      ["2026-11", "From Nov 2026"],
      ["2026-12", "From Dec 2026"],
    ]);
    expect(linePeriods([growing.series[0]])).toEqual([{ key: "all", label: "Since the start" }]);
  });

  test("a period starts at the close before its month and counts its change net of transfers", () => {
    const from = periodPoints(growing.series, "2026-11");
    expect(from.map((p) => p.t)).toEqual(["2026-10-31T23:00:00Z", "2026-11-30T23:00:00Z", "2026-12-15T17:59:30Z"]);
    expect(periodPoints(growing.series, "all")).toHaveLength(4);
    expect(periodPoints(growing.series, "bogus")).toHaveLength(4);
    expect(periodChange(from, [], "BTC")).toMatchObject({ text: "+0.0197 BTC", pct: "+2.73 %", tone: "up", transfers: null });
    // A deposit inside the period is taken out of the growth, and the % is left out (not like for like).
    const withDeposit = from.map((p, i) => (i === 2 ? { ...p, balance: p.balance + 0.05 } : p));
    const deposit = [{ at: "2026-12-01T12:00:00Z", amount: 0.05, kind: "deposit" }];
    expect(periodChange(withDeposit, deposit, "BTC")).toMatchObject({ text: "+0.0197 BTC", pct: null, transfers: "+0.0500 BTC" });
    // One before the period's first reading is not.
    expect(periodChange(from, [{ at: "2026-10-15T12:00:00Z", amount: 0.05 }], "BTC").pct).toBe("+2.73 %");
  });

  test("the card's line follows the period; the chips and bars keep the whole history", () => {
    const all = balanceCard(growing, { coin: "BTC", now: NOW });
    expect(all.period).toBe("all");
    expect(all.lineChange).toBeNull();
    const nov = balanceCard(growing, { coin: "BTC", now: NOW, period: "2026-11" });
    expect(nov.line.points.split(" ")).toHaveLength(3);
    expect(nov.lineFromText).toBe("2026-10-31");
    // The close of Oct 31 sits right at Nov's mark: only "Nov" is printed there.
    expect(nov.line.firstLabel).toBeNull();
    expect(nov.line.months.map((m) => m.label)).toEqual(["Nov", "Dec"]);
    expect(nov.changes).toEqual(all.changes);
    expect(nov.months).toEqual(all.months);
    // A period no longer in the history (another bot's, an old choice) falls back to the whole history.
    expect(balanceCard(growing, { coin: "BTC", now: NOW, period: "2025-01" }).period).toBe("all");
  });

  test("month bars: a loss hangs under the zero line", () => {
    const bars = monthBars([...growing.months.slice(0, 2), { month: "2026-12", change: -0.02, partial: true }], "BTC");
    expect(bars[2]).toMatchObject({ label: "Dec", tone: "down", y: 60, text: "−0.0200" });
    expect(bars[0].y).toBeLessThan(60);
  });
});

describe("balance card view", () => {
  test("renders the balance, the four changes and the breakdown", () => {
    render(<BalanceCardView card={balanceCard(growing, { coin: "BTC", now: NOW })} />);
    const card = screen.getByRole("article", { name: "BTC account balance" });
    expect(within(card).getByTestId("balance-now")).toHaveTextContent("0.7412");
    expect(within(card).getByTestId("balance-change-month")).toHaveTextContent("+0.0084 BTC");
    expect(within(card).getByText("up to +0.0063 BTC more")).toBeInTheDocument();
    expect(within(card).getByRole("img", { name: /BTC balance since/ })).toBeInTheDocument();
    expect(within(card).getByText("How is this counted?")).toBeInTheDocument();
  });

  test("the period picker cuts the line and says the period's change", () => {
    const onPeriod = jest.fn();
    render(<BalanceCardView card={balanceCard(growing, { coin: "BTC", now: NOW, period: "2026-12" })} onPeriod={onPeriod} />);
    const picker = screen.getByLabelText("Line from");
    expect(picker).toHaveValue("2026-12");
    expect(screen.getByTestId("balance-period-change-BTC")).toHaveTextContent("In this period: ▲ +0.0084 BTC (+1.15 %) · deposits and withdrawals taken out");
    expect(screen.getByRole("img", { name: /^BTC balance from 2026-11-30: now 0\.7412 BTC, \+0\.0084 BTC in this period\.$/ })).toBeInTheDocument();
    expect(screen.getByText(/where the period began/)).toBeInTheDocument();
    fireEvent.change(picker, { target: { value: "2026-11" } });
    expect(onPeriod).toHaveBeenCalledWith("2026-11");
  });

  test("two renders of one card (phone and desktop) keep their own label", () => {
    const card = balanceCard(growing, { coin: "BTC", now: NOW });
    render(
      <>
        <BalanceCardView card={card} />
        <BalanceCardView card={card} compact />
      </>,
    );
    const pickers = screen.getAllByLabelText("Line from");
    expect(pickers).toHaveLength(2);
    expect(pickers[0].id).not.toBe(pickers[1].id);
  });

  test("a loss is as large as a gain", () => {
    const losing = { ...growing, changes: growing.changes.map((c) => ({ ...c, change: -c.change, pct: -c.pct })) };
    render(<BalanceCardView card={balanceCard(losing, { coin: "BTC", now: NOW })} />);
    const chip = screen.getByTestId("balance-change-month");
    expect(chip).toHaveTextContent("▼ −0.0084 BTC");
    expect(chip.querySelector(".text-loss")).toHaveClass("text-base", "font-semibold");
  });

  test("days from the exchange's log are named, cash only (#1085)", () => {
    expect(balanceCard(growing, { coin: "BTC", now: NOW }).exchangeLogNote).toBeNull();
    render(<BalanceCardView card={balanceCard({ ...growing, exchange_log_until: "2026-11-20T21:00:00Z" }, { coin: "BTC", now: NOW })} />);
    expect(screen.getByTestId("balance-exchange-log")).toHaveTextContent(
      /^Up to 2026-11-20, before the bot's own history, the balance comes from Deribit's transaction log: the cash after each day's last line, without the open positions at market\.$/,
    );
  });

  test("stale shows the warning first", () => {
    render(<BalanceCardView card={balanceCard({ ...growing, now_at: "2026-12-15T17:00:00Z" }, { coin: "BTC", now: NOW })} />);
    expect(screen.getByRole("status")).toHaveTextContent(/Balance from 1 hour ago/);
  });
});
