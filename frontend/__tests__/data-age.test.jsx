import { render, screen, within } from "@testing-library/react";
import { DataAgeLines } from "@/components/DataAge";
import InvestorSummary from "@/components/InvestorSummary";
import OverviewTiles from "@/components/OverviewTiles";
import PhoneOverview from "@/components/PhoneOverview";
import { WorstCaseScreen } from "@/components/WorstCaseView";
import { DO_NOT_USE, STALE_AFTER_SEC, ageWords, asOfTime, dataAge, staleBotNames } from "@/lib/dataAge";
import { clockHM } from "@/lib/overview";
import DEMO from "@/test/demoScenarios.json";
import { longSentences, undefinedJargon } from "@/test/plainWords";

// #961 (epic E3): every figure on the investor summary, the phone overview, the
// overview's tiles and the Worst case page says how old it is; past
// STALE_AFTER_SEC, or with no as_of, a plain-words warning naming the bot, the
// figures still shown but dimmed. Demo scenario data only (no live amounts).

jest.mock("@/components/RegimeChart", () => () => null);

// 2026-11-10 01:00 BRT: the demo scenarios' day.
const NOW = Date.parse("2026-11-10T04:00:00Z");
const ago = (sec) => new Date(NOW - sec * 1000).toISOString();

const SCENARIOS = { baseline: "default", mixed: "mixed", drawdown: "drawdown", hedged: "hedged" };

/** A demo bot whose summary was written `asOf` (undefined: no as_of at all). */
function botAt(asOf, { scenario = "baseline", name = "btc" } = {}) {
  const served = DEMO[SCENARIOS[scenario]];
  const summary = { ...served["/api/summary"] };
  delete summary.as_of;
  if (asOf !== undefined) summary.as_of = asOf;
  return { name, stale: false, status: served["/api/status"], summary, positions: served["/api/positions"] };
}

const LAYOUTS = {
  "investor summary": (bot) => render(<InvestorSummary bots={[bot]} now={NOW} />).container,
  "phone overview": (bot) => render(<PhoneOverview bots={[bot]} selected="btc" now={NOW} />).container,
  "Worst case page": (bot) => render(<WorstCaseScreen bot="btc" names={["btc"]} summary={bot.summary} now={NOW} />).container,
};
// The element holding each layout's figures, and a figure that must stay on screen.
const FIGURES = {
  "investor summary": ["summary-figures", /Worst case now \(one day\)/],
  "phone overview": ["phone-figures", /This month:/],
  "Worst case page": ["worst-case-figures", /If BTC had a very bad day today/],
};

afterEach(() => {
  document.body.innerHTML = "";
});

describe("lib/dataAge", () => {
  test("STALE_AFTER_SEC is 10 minutes", () => {
    expect(STALE_AFTER_SEC).toBe(600);
  });

  test("the limit itself is fresh, one second past it is stale", () => {
    expect(dataAge(ago(STALE_AFTER_SEC), NOW).stale).toBe(false);
    expect(dataAge(ago(STALE_AFTER_SEC + 1), NOW).stale).toBe(true);
  });

  test("fresh: the time, no warning", () => {
    const a = dataAge(ago(120), NOW, "BTC");
    expect(a).toMatchObject({ known: true, stale: false, line: `as of ${clockHM(ago(120))} BRT`, warning: null });
    expect(Math.round(a.ageSec)).toBe(120);
  });

  test("stale: minutes old, the bot named, not to be relied on", () => {
    expect(dataAge(ago(25 * 60), NOW, "ETH").warning).toBe(
      `These figures are 25 minutes old, from ${clockHM(ago(25 * 60))} BRT. The ETH bot may not be reachable. ${DO_NOT_USE}`,
    );
    expect(dataAge(ago(25 * 60), NOW).warning).toContain("The bot may not be reachable.");
  });

  test.each([
    ["missing", undefined],
    ["null", null],
    ["empty", ""],
    ["Go's zero time", "0001-01-01T00:00:00Z"],
    ["not a time", "yesterday"],
    ["not a string", 12345],
  ])("as_of %s → time unknown, treated as stale", (_, asOf) => {
    expect(dataAge(asOf, NOW, "BTC")).toEqual({
      known: false,
      ageSec: null,
      stale: true,
      time: null,
      line: "time unknown",
      warning: `Time unknown: the BTC bot did not say when these figures are from. ${DO_NOT_USE}`,
    });
  });

  test("a time from the future reads as fresh, not as a negative age", () => {
    expect(dataAge(ago(-300), NOW)).toMatchObject({ stale: false, ageSec: 0 });
  });

  test("the time carries the date when it is not today's", () => {
    expect(asOfTime(ago(120), NOW)).toMatch(/^\d\d:\d\d BRT$/);
    expect(asOfTime(ago(3 * 86400), NOW)).toMatch(/^2026-11-07 \d\d:\d\d BRT$/);
    expect(asOfTime(null, NOW)).toBeNull();
    // Without a now (before the first poll) the day cannot be compared: the clock alone.
    expect(asOfTime(ago(3 * 86400), undefined)).toMatch(/^\d\d:\d\d BRT$/);
  });

  test.each([
    [30, "1 minute"],
    [60, "1 minute"],
    [25 * 60 + 59, "25 minutes"],
    [3600, "1 hour"],
    [5 * 3600, "5 hours"],
    [86400, "1 day"],
    [3 * 86400, "3 days"],
  ])("ageWords(%i) → %s", (sec, words) => {
    expect(ageWords(sec)).toBe(words);
  });

  test("staleBotNames: an old or undated summary counts, an unreachable bot and a loading one do not", () => {
    const bots = [
      botAt(ago(60), { name: "fresh" }),
      botAt(ago(3600), { name: "old" }),
      botAt(undefined, { name: "undated" }),
      { ...botAt(ago(3600), { name: "down" }), error: "timeout" },
      { name: "loading" },
    ];
    expect([...staleBotNames(bots, NOW)]).toEqual(["old", "undated"]);
    expect([...staleBotNames(null, NOW)]).toEqual([]);
  });
});

describe("Scenario: Fresh data shows its time", () => {
  test.each(Object.keys(LAYOUTS))("%s: the figures are not dimmed and carry no warning", (layout) => {
    const c = LAYOUTS[layout](botAt(ago(120)));
    expect(screen.queryByTestId("data-age-warning")).toBeNull();
    expect(c).not.toHaveTextContent(DO_NOT_USE);
    expect(screen.getByTestId(FIGURES[layout][0])).not.toHaveClass("opacity-60");
  });

  test("investor summary: 'as of' with the time under the cards", () => {
    LAYOUTS["investor summary"](botAt(ago(120)));
    const line = screen.getByTestId("data-age");
    expect(line).toHaveTextContent(`as of ${clockHM(ago(120))} BRT`);
    // Under the cards, never smaller than their captions (text-xs).
    expect(screen.getByTestId("summary-figures").compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(line).toHaveClass("text-sm");
  });

  test("phone overview: 'as of' with the time under the cards", () => {
    LAYOUTS["phone overview"](botAt(ago(120)));
    const line = screen.getByTestId("data-age");
    expect(line).toHaveTextContent(`as of ${clockHM(ago(120))} BRT`);
    expect(screen.getByTestId("phone-figures").compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  test("Worst case page: the headline keeps its 'Estimated at' time", () => {
    LAYOUTS["Worst case page"](botAt(ago(120)));
    expect(screen.getByText(new RegExp(`Estimated at ${clockHM(ago(120))} from today's option prices`))).toBeInTheDocument();
  });
});

describe("Scenario: Stale data is flagged in plain words", () => {
  test.each(Object.keys(LAYOUTS))("%s: how many minutes old, not to rely on them, the figures still shown and dimmed", (layout) => {
    LAYOUTS[layout](botAt(ago(25 * 60)));
    const warning = screen.getByTestId("data-age-warning");
    expect(warning).toHaveTextContent("These figures are 25 minutes old");
    expect(warning).toHaveTextContent("The BTC bot may not be reachable.");
    expect(warning).toHaveTextContent(DO_NOT_USE);
    const [id, figure] = FIGURES[layout];
    expect(screen.getByTestId(id)).toHaveClass("opacity-60");
    expect(screen.getByTestId(id)).toHaveTextContent(figure);
    // The warning comes before the figures, where it is seen first.
    expect(warning.compareDocumentPosition(screen.getByTestId(id)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByTestId("data-age")).toBeNull();
  });

  test("the overview's tiles dim only the old bot's lines and the line under them names it", () => {
    const bots = [botAt(ago(25 * 60)), botAt(ago(60), { name: "eth" })];
    render(
      <>
        <OverviewTiles bots={bots} now={NOW} />
        <DataAgeLines bots={bots} now={NOW} />
      </>,
    );
    const tile = screen.getByRole("region", { name: /Worst case/ });
    expect(within(tile).getByTestId("tile-line-btc")).toHaveClass("opacity-60");
    expect(within(tile).getByTestId("tile-line-eth")).not.toHaveClass("opacity-60");
    expect(screen.getByTestId("data-age-warning-btc")).toHaveTextContent("These figures are 25 minutes old");
    expect(screen.queryByTestId("data-age-warning-eth")).toBeNull();
    expect(screen.getByTestId("data-age")).toHaveTextContent(`BTC as of`);
  });
});

describe("Scenario: Unreachable bot", () => {
  test("the overview names the bot that errs; the other bot's figures stay normal", () => {
    const bots = [{ ...botAt(ago(60)), error: "bot btc is unreachable" }, botAt(ago(60), { name: "eth" })];
    render(
      <>
        <OverviewTiles bots={bots} now={NOW} />
        <DataAgeLines bots={bots} now={NOW} />
      </>,
    );
    expect(screen.getByTestId("data-age-warning-btc")).toHaveTextContent("The BTC bot is not answering: bot btc is unreachable. Its figures are not shown.");
    expect(screen.queryByTestId("data-age-warning-eth")).toBeNull();
    // The demo's summary names its own coin; the second bot is told apart by its name.
    expect(screen.getByTestId("data-age")).toHaveTextContent(`as of ${clockHM(ago(60))} BRT`);
    for (const el of screen.getAllByTestId("tile-line-eth")) expect(el).not.toHaveClass("opacity-60");
  });

  test.each([
    ["investor summary", (bot) => render(<InvestorSummary bots={[bot]} now={NOW} />)],
    ["phone overview", (bot) => render(<PhoneOverview bots={[bot]} selected="btc" now={NOW} />)],
  ])("%s: the alert names the bot", (_, draw) => {
    draw({ ...botAt(ago(60)), error: "timeout" });
    expect(screen.getByRole("alert")).toHaveTextContent("Summary unavailable: timeout. The BTC bot is not answering.");
  });

  test("Worst case page: the alert names the bot, with or without its last figures", () => {
    const { rerender } = render(<WorstCaseScreen bot="btc" summary={null} error="timeout" now={NOW} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Unknown: timeout. The BTC bot is not answering.");
    rerender(<WorstCaseScreen bot="btc" summary={botAt(ago(60)).summary} error="timeout" now={NOW} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Not updating: timeout. The BTC bot is not answering.");
  });
});

describe("Scenario: Missing as_of", () => {
  test.each(Object.keys(LAYOUTS))("%s: 'time unknown', treated as stale", (layout) => {
    LAYOUTS[layout](botAt(undefined));
    expect(screen.getByTestId("data-age-warning")).toHaveTextContent(`Time unknown: the BTC bot did not say when these figures are from. ${DO_NOT_USE}`);
    expect(screen.getByTestId(FIGURES[layout][0])).toHaveClass("opacity-60");
  });
});

describe("Scenario: Guards", () => {
  const CASES = Object.keys(SCENARIOS).flatMap((scenario) =>
    Object.keys(LAYOUTS).flatMap((layout) => [ago(120), ago(25 * 60), ago(5 * 3600), undefined].map((asOf) => [scenario, layout, asOf])),
  );

  test.each(CASES)("%s · %s · as_of %s: the age line passes the plain-words guard (#844)", (scenario, layout, asOf) => {
    LAYOUTS[layout](botAt(asOf, { scenario }));
    const el = screen.queryByTestId("data-age-warning") ?? screen.queryByTestId("data-age");
    // The Worst case page has no fresh line: its headline says "Estimated at".
    if (!el) return expect([layout, asOf]).toEqual(["Worst case page", ago(120)]);
    const text = el.textContent;
    expect(longSentences(text)).toEqual([]);
    expect(undefinedJargon(text, "data age")).toEqual([]);
  });
});
