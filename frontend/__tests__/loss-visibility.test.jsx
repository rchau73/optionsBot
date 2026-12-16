import { render, screen, within } from "@testing-library/react";
import DetailsPage from "@/components/DetailsPage";
import { IncomeView } from "@/components/IncomePage";
import InvestorSummary from "@/components/InvestorSummary";
import PhoneOverview from "@/components/PhoneOverview";
import { PositionsScreen } from "@/components/PositionsPage";
import { WorstCaseScreen } from "@/components/WorstCaseView";
import { useMonitor } from "@/hooks/useMonitor";
import { formatCoin } from "@/lib/format";
import { monthLabel } from "@/lib/summary";
import DEMO from "@/test/demoScenarios.json";
import { shownResult, sizeAndWeight } from "@/test/lossVisibility";
import { botFor, hedgeCloseFor, incomeFor, payoffFor, summaryFor, tradesFor, withLastAction } from "@/test/resultFixtures";

// #582 (epic E3): losses as visible as gains on every page that shows a
// result, beyond the Overview (overview-four-answers.test.jsx, #489). On the
// loss fixture each page's result carries a minus sign and its unit (colour is
// never the only cue), is no smaller or lighter than the same figure on the
// profit fixture, and is not folded away; nothing held shows no invented 0.

jest.mock("@/hooks/useMonitor", () => ({ useMonitor: jest.fn() }));
jest.mock("@/lib/track", () => ({ track: jest.fn(() => true) }));
jest.mock("@/components/PnlChart", () => () => null);

const incomeRow = (c, month) => within(within(c).getByRole("region", { name: "Each month, where the money came from" })).getByText(month).closest("tr");
const holdRow = (c, month) => within(within(c).getByRole("region", { name: "Each month, the bot beside holding the coin" })).getByText(month).closest("tr");
const exact = (s) => (_, el) => el?.textContent === s && [...el.children].every((c) => c.textContent !== s);
const containing = (re) => (_, el) => re.test(el?.textContent ?? "") && [...el.children].every((c) => !re.test(c.textContent));

function renderDetails(kind) {
  const bot = botFor(kind);
  useMonitor.mockReturnValue({ names: [bot.name], bots: [bot], feed: [], history: [], trades: { btc: tradesFor(kind) }, error: null, pollMs: 1000, polledAt: Date.now() });
  return render(<DetailsPage />).container;
}

// Each page: how to render it on a fixture, and its result in coin and in USD
// (on the profit fixture the gain, on the loss fixture the loss). Worst case
// shows the same estimate on both: its gain is the calm day, its loss the
// 3σ fall, in one table.
const PAGES = [
  {
    page: "Income",
    render: (kind, unit = "coin") => render(<IncomeView bot="btc" income={incomeFor(kind)} unit={unit} />).container,
    results: (kind, s) => [
      ["coin", (c) => within(incomeRow(c, "Oct 2026")).getByText(`${s}0.00400 BTC`)],
      ["usd", (c) => within(incomeRow(c, "Oct 2026")).getByText(`${s}$410`)],
      ["bot beside holding (#923)", (c) => within(holdRow(c, "Oct 2026")).getByText(`${s}0.40 %`)],
    ],
  },
  {
    page: "Details (pro)",
    render: (kind) => renderDetails(kind),
    results: (kind, s) => [
      ["coin", (c) => within(within(c).getByTestId("trades-summary")).getByText(`${s}0.00400 BTC`)],
      ["usd", (c) => within(within(c).getByTestId("trades-summary")).getByText(`≈ ${s}$410`)],
    ],
  },
  {
    page: "Phone overview",
    render: (kind) => render(<PhoneOverview bots={[botFor(kind)]} selected="btc" />).container,
    results: (kind, s) => [
      ["coin", (c) => within(within(c).getByRole("heading", { level: 1 })).getByText(`${s}0.00400 BTC`)],
      ["usd", (c) => within(c).getByText(containing(new RegExp(`^About \\${s}\\$410 ·`)))],
      ["this month", (c) => within(within(c).getByRole("region", { name: "Making or losing" })).getByText(`${s}0.00400 BTC`)],
    ],
  },
  {
    page: "Worst case",
    render: (kind) => render(<WorstCaseScreen bot="btc" names={["btc"]} summary={summaryFor(kind)} />).container,
    results: (kind) => [["coin and USD", (c) => within(c).getByText(kind === "loss" ? "−0.05000 BTC · −$4,935" : "+0.00030 BTC · +$29")]],
  },
  {
    page: "Positions",
    render: (kind) => render(<PositionsScreen names={["btc"]} bot="btc" payoff={payoffFor(kind)} />).container,
    results: (kind, s) => [["coin", (c) => within(c).getByText(containing(new RegExp(`^${s === "−" ? "−" : ""}62 % of the premium earned · \\${s}0\\.0062 of \\+0\\.0100 BTC$`)))]],
  },
];

beforeEach(() => window.localStorage.clear());

describe("Scenario: a losing month on each page", () => {
  describe.each(PAGES)("$page", ({ page, render: show, results }) => {
    test("the result shows a minus sign and its unit, as large and as bold as the gain, not folded away", () => {
      const styles = {};
      for (const kind of ["profit", "loss"]) {
        const s = kind === "loss" ? "−" : "+";
        for (const [label, find] of results(kind, s)) {
          const container = label === "usd" && page === "Income" ? show(kind, "usd") : show(kind);
          const el = find(container);
          shownResult(page, container, exact(el.textContent));
          if (kind === "loss") {
            expect(el.textContent).toMatch(/−/); // the sign: colour is never the only cue
            expect(el.textContent).toMatch(/BTC|\$|%/); // the unit
          }
          (styles[label] ??= {})[kind] = sizeAndWeight(el);
          document.body.innerHTML = "";
        }
      }
      for (const [label, { profit, loss }] of Object.entries(styles)) {
        expect([page, label, loss]).toEqual([page, label, profit]);
      }
    });
  });

  test("Income names the losing month in words, not colour alone", () => {
    render(<IncomeView bot="btc" income={incomeFor("loss")} />);
    expect(incomeRow(document.body, "Oct 2026")).toHaveTextContent("· loss");
  });

  // #923: the loss fixture is also the month holding the coin beat the bot.
  test("Income: a month holding won is as visible as a month the bot won", () => {
    const shown = (kind) => {
      const container = render(<IncomeView bot="btc" income={incomeFor(kind)} />).container;
      const row = holdRow(container, "Oct 2026");
      const [bot, hold] = within(row).getAllByText(/^[+−]\d+\.\d\d %$/);
      shownResult("Income", container, exact(hold.textContent));
      const out = { bot: bot.textContent, hold: hold.textContent, botStyle: sizeAndWeight(bot), holdStyle: sizeAndWeight(hold) };
      document.body.innerHTML = "";
      return out;
    };
    const botWon = shown("profit");
    const holdWon = shown("loss");
    expect([botWon.bot, botWon.hold]).toEqual(["+0.40 %", "−1.50 %"]);
    expect([holdWon.bot, holdWon.hold]).toEqual(["−0.40 %", "+1.50 %"]);
    // same size and weight whichever side won, and for both figures of a month
    expect(holdWon.holdStyle).toEqual(botWon.holdStyle);
    expect(holdWon.botStyle).toEqual(botWon.botStyle);
    expect(holdWon.botStyle).toEqual(holdWon.holdStyle);
  });

  test("Worst case marks a losing day with the word loss", () => {
    render(<WorstCaseScreen bot="btc" names={["btc"]} summary={summaryFor("loss")} />);
    const fall = screen.getByText("−0.05000 BTC · −$4,935").parentElement;
    expect(within(fall).getByLabelText("loss")).toHaveTextContent("▼ loss");
  });
});

// #794: the futures hedge's close as the last action, desktop and phone.
describe("Scenario: a hedge close with a loss", () => {
  const LAYOUTS = {
    "Overview (desktop)": (bot) => render(<InvestorSummary bots={[bot]} />).container,
    "Phone overview": (bot) => render(<PhoneOverview bots={[bot]} selected="btc" />).container,
  };
  test.each(Object.keys(LAYOUTS))("%s: the result shows its minus sign and unit, as large and as bold as a gain", (page) => {
    const styles = {};
    for (const kind of ["profit", "loss"]) {
      const container = LAYOUTS[page](withLastAction(botFor("profit"), hedgeCloseFor(kind)));
      const want = `${kind === "loss" ? "−" : "+"}0.00004 BTC`;
      const card = page === "Phone overview" ? screen.getByRole("region", { name: /^Last action/ }) : container;
      const el = within(card).getByText(exact(want));
      shownResult(page, container, want);
      expect(el.textContent).toMatch(/BTC/);
      styles[kind] = sizeAndWeight(el);
      document.body.innerHTML = "";
    }
    expect([page, styles.loss]).toEqual([page, styles.profit]);
  });
});

// Nothing held: words instead of figures. A real result (a close earlier in
// the month) may still be shown; a figure that only stands for "nothing" (a
// 0.00000 BTC or a $0) may not.
const ZERO = /(^|[^\d.])0\.0{4,}\b|\$0(?![\d,.])/;

describe("Scenario: nothing held", () => {
  test.each([
    ["Income", () => render(<IncomeView bot="btc" income={incomeFor("none")} unit="usd" />).container, /no closes/],
    ["Details (pro)", () => renderDetails("none"), /No open positions[\s\S]*No opens or closes in the journal yet/],
    ["Phone overview", () => render(<PhoneOverview bots={[botFor("none")]} selected="btc" />).container, /Nothing open right now/],
    ["Worst case", () => render(<WorstCaseScreen bot="btc" names={["btc"]} summary={summaryFor("none")} />).container, /holds nothing right now/],
    ["Positions", () => render(<PositionsScreen names={["btc"]} bot="btc" payoff={payoffFor("none")} />).container, /Nothing open right now/],
  ])("%s says nothing is held and shows no invented figure", (page, show, words) => {
    const container = show();
    expect([page, container.textContent]).toEqual([page, expect.stringMatching(words)]);
    expect([page, container.textContent.match(ZERO)?.[0] ?? null]).toEqual([page, null]);
  });

  // #923: no spot recorded and nothing closed: words in both cells, never 0 %.
  test("Income's bot beside holding says not enough data, never 0", () => {
    for (const unit of ["coin", "usd"]) {
      const { container } = render(<IncomeView bot="btc" income={incomeFor("none")} unit={unit} />);
      const row = holdRow(container, "Oct 2026");
      expect([unit, row.cells[1].textContent, row.cells[2].textContent]).toEqual([unit, "no closes", "not enough data"]);
      expect([unit, row.textContent.match(/\d+\.\d+ %/)?.[0] ?? null]).toEqual([unit, null]);
      document.body.innerHTML = "";
    }
  });

  test("the phone overview's cards say nothing open instead of a zero", () => {
    render(<PhoneOverview bots={[botFor("none")]} selected="btc" />);
    expect(screen.getByRole("region", { name: "Making or losing" })).toHaveTextContent("Open nownothing open");
    expect(screen.getByRole("region", { name: "Worst case right now" })).toHaveTextContent("Nothing held: a bad day costs nothing.");
  });

  // #781: a pause reads as plainly as what is held: not folded away, no
  // smaller than the holdings sentence it stands in for, named in words.
  test("a frozen bot's reason is shown in the open, as large as the holdings line", () => {
    const bot = botFor("none");
    const idle = { reason: "risk_frozen", blocked: true, held: false, seq: 3, at: "2026-10-28T09:00:00Z", plain: "No new strangle.", detail: "regime NEGATIVE (1/2 closes)" };
    const { container } = render(<PhoneOverview bots={[{ ...bot, summary: { ...bot.summary, idle } }]} selected="btc" />);
    const card = screen.getByRole("region", { name: "What it holds" });
    const sentence = within(card).getByText(/^Not opening new positions\. New risk is paused/);
    shownResult("Phone overview", container, sentence.textContent);
    const held = within(card).getByText(/^Nothing open right now/);
    expect(sizeAndWeight(sentence).filter((c) => c.startsWith("text-"))).toEqual(sizeAndWeight(held).filter((c) => c.startsWith("text-")));
  });
});

// #975: the frozen demo (test/demoScenarios.json) — a bot that opens nothing
// new, with an idle note on its first screen, a losing month and a losing
// month so far. Each loss keeps its minus sign and unit, is not folded away,
// and is as large and bold as the same figure's gain on the baseline demo.
describe("Scenario: a loss is still as visible as a gain while idle", () => {
  const demoBot = (name) => {
    const served = DEMO[name];
    return { name: "btc", stale: false, status: served["/api/status"], summary: served["/api/summary"], positions: served["/api/positions"] };
  };
  const frozen = demoBot("frozen").summary;
  // Months by their place in the table: the fixtures were recorded in different months.
  const lossMonths = frozen.income.months.flatMap((m, i) => (m.closes > 0 && m.realised_coin < 0 ? [i] : []));
  const monthRow = (c, month) =>
    within(within(c).getByRole("region", { name: "BTC · investor summary" }))
      .getAllByRole("row")
      .find((r) => r.querySelector("th")?.textContent.startsWith(monthLabel(month)));
  // Where each figure sits on a layout: the same place on the frozen and the baseline demo.
  const FIGURES = {
    "Overview (desktop)": {
      render: (bot) => render(<InvestorSummary bots={[bot]} />).container,
      figures: (s) =>
        lossMonths.map((i) => ({
          what: `month ${i + 1} of ${s.income.months.length} in coin`,
          value: s.income.months[i].realised_coin,
          find: (c, x) => within(monthRow(c, x.income.months[i].month)).getByText(formatCoin(x.income.months[i].realised_coin, "BTC")),
        })),
    },
    "Phone overview": {
      render: (bot) => render(<PhoneOverview bots={[bot]} selected="btc" />).container,
      figures: (s) => [
        { what: "the headline month", value: s.income.this_month.realised_coin, find: (c, x) => within(within(c).getByRole("heading", { level: 1 })).getByText(formatCoin(x.income.this_month.realised_coin, "BTC")) },
      ],
    },
  };

  test("the frozen demo is idle and holds a loss to show", () => {
    expect(frozen.idle).toMatchObject({ reason: "risk_frozen", blocked: true });
    expect(lossMonths.length).toBeGreaterThan(0);
    expect(frozen.income.this_month.realised_coin).toBeLessThan(0);
  });

  test.each(Object.keys(FIGURES))("%s: each loss has its minus sign and unit, shown, and is not smaller than a gain", (page) => {
    const { render: show, figures } = FIGURES[page];
    const losses = figures(frozen).filter((f) => f.value < 0);
    expect(losses.length).toBeGreaterThan(0);
    for (const f of losses) {
      const where = `frozen · ${page} · ${f.what}`;
      const lossPage = show(demoBot("frozen"));
      expect([where, within(lossPage).getByTestId("idle-note-btc").textContent]).toEqual([where, expect.stringMatching(/^Not opening new positions\./)]);
      const loss = f.find(lossPage, frozen);
      shownResult(where, lossPage, exact(loss.textContent));
      expect([where, loss.textContent]).toEqual([where, expect.stringMatching(/^−[\d.]+ BTC$/)]);
      const lossSize = sizeAndWeight(loss);
      document.body.innerHTML = "";

      const baseline = demoBot("default");
      const gain = f.find(show(baseline), baseline.summary);
      expect([where, lossSize]).toEqual([where, sizeAndWeight(gain)]);
      document.body.innerHTML = "";
    }
  });
});

describe("Scenario: a redesign hides a loss", () => {
  test.each([
    ["a closed details", <details key="d"><summary>Result</summary><span>−0.00400 BTC</span></details>],
    ["a hidden block", <div key="h" hidden><span>−0.00400 BTC</span></div>],
    ["screen-reader text only", <span key="s" className="sr-only">−0.00400 BTC</span>],
  ])("the check fails and names the page when the result is in %s", (_, folded) => {
    const { container } = render(<main>{folded}</main>);
    expect(() => shownResult("Income", container, "−0.00400 BTC")).toThrow(/^Income: the result −0\.00400 BTC is folded away by default/);
  });

  test("a result dropped from the page fails naming the page", () => {
    const { container } = render(<main>Nothing here</main>);
    expect(() => shownResult("Positions", container, "−0.0062")).toThrow(/^Positions: the result −0\.0062 is not shown/);
  });

  test("an open details shows its result", () => {
    const { container } = render(
      <details open>
        <summary>Result</summary>
        <span>−0.00400 BTC</span>
      </details>,
    );
    expect(shownResult("Income", container, "−0.00400 BTC")).toHaveTextContent("−0.00400 BTC");
  });

  test("size and weight: a smaller or lighter loss is caught", () => {
    const { container } = render(
      <p className="text-base">
        <span className="font-semibold text-profit">+1</span>
        <span className="text-xs text-loss">−1</span>
      </p>,
    );
    const [gain, loss] = container.querySelectorAll("span");
    expect(sizeAndWeight(gain)).toEqual(["font-semibold", "text-base"]);
    expect(sizeAndWeight(loss)).toEqual(["text-xs"]);
  });
});
