import { render, screen, within } from "@testing-library/react";
import { IncomeView } from "@/components/IncomePage";
import { holdComparisonRows } from "@/lib/income";
import { incomeFor } from "@/test/resultFixtures";

// #923 (epic E3): each month the bot's result net of fees beside holding the
// coin, both as a % of the month's start balance, so a holder can say whether
// the bot beat holding. Losses: loss-visibility.test.jsx.

const card = () => screen.getByRole("region", { name: "Each month, the bot beside holding the coin" });
const cardRow = (label) => within(card()).getByText(label).closest("tr");

describe("Scenario: a month shows both results", () => {
  test.each(["coin", "usd"])("the profit fixture in %s: the bot and holding the coin, each a signed %", (unit) => {
    render(<IncomeView bot="btc" income={incomeFor("profit")} unit={unit} />);
    expect(within(card()).getByRole("columnheader", { name: "Bot, net of fees" })).toBeInTheDocument();
    expect(within(card()).getByRole("columnheader", { name: "Holding the coin" })).toBeInTheDocument();
    const row = cardRow("Oct 2026");
    expect(row.cells[1]).toHaveTextContent(/^\+0\.40 %$/);
    expect(row.cells[2]).toHaveTextContent(/^−1\.50 %$/);
    // percentages only: no amount in this card
    expect(card().textContent).not.toMatch(/\d\s?BTC|\$\d/);
  });

  test("the card says the figures are past, testnet and realised", () => {
    render(<IncomeView bot="btc" income={incomeFor("profit")} />);
    expect(card()).toHaveTextContent("Testnet: past months, realised on a practice account.");
    expect(card()).toHaveTextContent("Past results say nothing about later months.");
  });

  test("a live account's card says realised on this account", () => {
    const income = incomeFor("profit");
    render(<IncomeView bot="btc" income={{ ...income, summary: { ...income.summary, label: "live" } }} />);
    expect(card()).toHaveTextContent("Past months, realised on this account.");
    expect(card()).not.toHaveTextContent("Testnet");
  });

  test("a USDC bot names the coin it would have held instead", () => {
    render(<IncomeView bot="sol" income={{ ...incomeFor("profit"), coin: "SOL", unit: "USDC" }} />);
    expect(card()).toHaveTextContent("what you would have had by keeping SOL instead of USDC");
  });

  test("the % view keeps its own table, not this card", () => {
    render(<IncomeView bot="btc" income={incomeFor("profit")} unit="pct" />);
    expect(screen.queryByRole("region", { name: "Each month, the bot beside holding the coin" })).toBeNull();
  });
});

describe("Scenario: nothing held or no price history", () => {
  test("a month with no spot data says not enough data for holding, never 0", () => {
    const income = incomeFor("profit");
    income.start.months[0].hold_pct = null;
    render(<IncomeView bot="btc" income={income} />);
    expect(cardRow("Oct 2026").cells[2]).toHaveTextContent(/^not enough data$/);
  });

  test("no start balance at all: both cells say not enough data", () => {
    const { start, ...income } = incomeFor("profit");
    expect(start.known).toBe(true);
    render(<IncomeView bot="btc" income={income} />);
    const row = cardRow("Oct 2026");
    expect([row.cells[1].textContent, row.cells[2].textContent]).toEqual(["not enough data", "not enough data"]);
  });
});

describe("holdComparisonRows", () => {
  const months = [
    { month: "2026-09", closes: 0 },
    { month: "2026-10", closes: 0, hedge_fills: 1, hedge_coin: 0.0001 },
    { month: "2026-11", closes: 1 },
  ];
  const start = {
    months: [
      { month: "2026-09", closes: 0, result_pct: 0, hold_pct: 2.5 },
      { month: "2026-10", closes: 0, result_pct: 0.01, hold_pct: -0.5 },
      { month: "2026-11", reason: "no margin balance recorded in the P&L history this month", result_pct: null, hold_pct: null },
    ],
  };

  test("newest first, the current month marked, each month's own figures", () => {
    const rows = holdComparisonRows({ months, start });
    expect(rows.map((r) => [r.month, r.current, r.bot, r.botNote, r.hold, r.loss])).toEqual([
      ["2026-11", true, null, "not enough data", null, false],
      ["2026-10", false, 0.01, null, -0.5, false], // a hedge-only month has a result
      ["2026-09", false, null, "no closes", 2.5, false],
    ]);
  });

  test("a negative bot result is a loss month", () => {
    const [row] = holdComparisonRows({ months: [{ month: "2026-11", closes: 2 }], start: { months: [{ month: "2026-11", closes: 2, result_pct: -0.3, hold_pct: 1 }] } });
    expect(row).toMatchObject({ bot: -0.3, loss: true });
  });

  test("empty and missing input give no rows", () => {
    expect(holdComparisonRows(null)).toEqual([]);
    expect(holdComparisonRows({ months: [] })).toEqual([]);
  });
});
