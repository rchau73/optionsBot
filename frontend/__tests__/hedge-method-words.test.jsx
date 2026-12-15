import { render, screen } from "@testing-library/react";
import { FuturesHedgeDialog, FuturesHedgeView } from "@/components/FuturesHedge";
import HedgeCard from "@/components/HedgeCard";
import HedgeRows, { HedgeFigures } from "@/components/HedgeRows";
import HedgeLine from "@/components/HedgeLine";
import HedgePicture from "@/components/HowItWorksHedge";
import HowItWorks from "@/components/HowItWorks";
import BookPayoffPanel from "@/components/BookPayoffPanel";
import { HedgeMovesTable } from "@/components/PayoffHedge";
import OverviewTiles from "@/components/OverviewTiles";
import PhoneOverview from "@/components/PhoneOverview";
import { BREAKOUT_RISK, hedgeOpenResult, methodWords, pausedWords, perpLine } from "@/lib/futuresHedge";
import { marketTurnsWords } from "@/lib/howitworksHedge";
import { hedgePassage } from "@/lib/assistant/hedgeNow";
import { openLines, usdFooter } from "@/lib/tiles";

// The monitor describes the hedge method that is running (#1046): one pure
// function (methodWords) words every hedge surface per method, and Open now
// adds the open perpetual's result and the total.

const NOW = Date.parse("2026-12-10T12:00:30Z");

const hedge = (over = {}) => ({
  available: true,
  enabled: true,
  since: "2026-12-08T10:00:00Z",
  by: "roberto",
  halted: false,
  testnet: true,
  underlying: "BTC",
  instrument: "BTC-PERPETUAL",
  contract_usd: 10,
  perp_usd: -48000,
  perp_delta_coin: -0.52,
  perp_avg_price: 92000,
  perp_mark_price: 93000,
  perp_as_of: "2026-12-10T12:00:00Z",
  unrealised_coin: -0.0056,
  realised_coin: 0,
  fees_coin: 0,
  funding_coin: 0,
  options_delta_coin: 0.1,
  net_delta_coin: -0.42,
  band_coin: 0.0578,
  band_pct: 5,
  orders_last_hour: 1,
  max_orders_per_hour: 12,
  shed_now: "",
  benchmark: { real_pnl_coin: -0.0056, advantage_coin: 0.001, legs: [], note: "An estimate." },
  ...over,
});

// BTC's rule set: an emergency flip 25 % against the entry.
const breakout = (over = {}) =>
  hedge({
    method: "breakout",
    breakout_target_usd: 48000,
    breakout_share_pct: 50,
    breakout_read_at: "2026-12-10T11:50:00Z",
    breakout: { side: -1, entry_price: 92000, emergency_price: 115000, since: "2026-12-05T00:00:00Z", event: "flip", resistance: 101000, support: 0, days: 500 },
    ...over,
  });

// ETH's rule set (#1040): a stop capped 15 % from the entry and an exit after 2 new swings.
const ethBreakout = () =>
  breakout({
    underlying: "ETH",
    instrument: "ETH-PERPETUAL",
    perp_usd: 48000,
    breakout: { side: 1, entry_price: 3100, stop_price: 2900, stop_cap_pct: 15, exit_swings: 2, swings_in_favour: 0, since: "2026-12-07T00:00:00Z", event: "open", days: 500 },
  });

// What only the delta method says: none of it may show under breakout.
const DELTA_WORDS = [/keeps its legs/i, /within ±/, /hedge band/i, /delta at zero/i, /Hedge vs GEX shed/i, /Net delta/];

const bot = (over = {}) => ({
  name: "btc",
  status: { underlying: "BTC" },
  summary: { underlying: "BTC", spot: 93000, as_of: "2026-12-10T12:00:00Z", holding: { legs: 2 }, income: { unrealised_coin: 0.004, unrealised_usd: 372 } },
  payoff: { bot_net_delta: 0.1 },
  positions: { strangles: [] },
  ...over,
});

const noDeltaWords = (el) => {
  for (const re of DELTA_WORDS) expect([re.source, re.test(el.textContent)]).toEqual([re.source, false]);
};

describe("Scenario: breakout on", () => {
  test("the hedge card says the perpetual is short and that the GEX shed still acts, with its risk and what flips it", () => {
    render(<FuturesHedgeView bot="btc" data={{ hedge: breakout(), switchable: true }} onSwitch={jest.fn()} />);
    const card = screen.getByTestId("hedge-btc");
    expect(card).toHaveTextContent("BTC-PERPETUAL holds a short of $48,000 (50 % of the margin balance) since 2026-12-05");
    expect(card).toHaveTextContent("The GEX shed still buys back the threatened side, as usual.");
    expect(card).toHaveTextContent("An opposite daily breakout flips it at the close; a price 25 % against its entry ($115,000) flips it at once.");
    expect(card).toHaveTextContent(BREAKOUT_RISK);
    expect(card).toHaveTextContent("Breakout side");
    expect(screen.queryByTestId("hedge-benchmark-btc")).toBeNull();
    noDeltaWords(card);
  });

  test("Details' row and the Positions card read the breakout side, never the delta band", () => {
    render(<HedgeRows bots={[bot({ hedge: breakout() })]} now={NOW} />);
    const row = screen.getByTestId("hedge-row-btc");
    expect(row).toHaveTextContent("breakout short · target $48,000 (50 % of the margin balance) · the GEX shed still acts");
    expect(row).not.toHaveTextContent(/delta at zero|within ±/);
    render(<HedgeCard h={breakout()} coin="BTC" />);
    expect(screen.getByTestId("hedge-card")).toHaveTextContent("breakout short");
    expect(screen.getByTestId("hedge-card")).not.toHaveTextContent(/delta at zero|within ±/);
  });

  test("How it works tells the breakout story: the side now, the shed still acting, the risk; no delta picture", () => {
    const { container } = render(<HedgePicture hedge={breakout()} at={NOW} coin="BTC" />);
    expect(screen.getByTestId("howitworks-breakout-now")).toHaveTextContent("Now: BTC-PERPETUAL holds a short of $48,000");
    const cards = screen.getByTestId("howitworks-breakout");
    expect(cards).toHaveTextContent("The perpetual holds 50 % of the margin balance long or short");
    expect(cards).toHaveTextContent("The GEX shed still buys back the threatened side");
    expect(cards).toHaveTextContent(BREAKOUT_RISK);
    expect(container.querySelector("svg")).toBeNull();
    expect(container.textContent).not.toMatch(/hedge band|replaces the GEX shed|cancels the lean/);
    expect(marketTurnsWords(breakout())).toMatch(/The breakout hedge does not replace it/);
    expect(marketTurnsWords(breakout())).not.toMatch(/keeps both legs/);
  });

  test("the switch names the breakout method and its risk before the confirm button", () => {
    render(<FuturesHedgeDialog bot="btc" enable hedge={breakout({ enabled: false })} onClose={jest.fn()} />);
    const list = screen.getByTestId("hedge-switch-on");
    expect(list).toHaveAttribute("data-method", "breakout");
    expect(list).toHaveTextContent("Method: breakout.");
    expect(list).toHaveTextContent(BREAKOUT_RISK);
    expect(list).not.toHaveTextContent(/no longer buys a side back|back to zero/);
    // The risk sits above the button.
    const button = screen.getByRole("button", { name: "Switch on" });
    expect(list.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  test("ETH's rule set comes from the data: its stop and its swing exit", () => {
    const w = methodWords(ethBreakout(), "ETH");
    expect(w.holds).toBe("ETH-PERPETUAL holds a long of $48,000 (50 % of the margin balance) since 2026-12-07: the price closed past a daily swing high");
    expect(w.rules).toBe(
      "Its stop at the last opposite swing (at most 15 % from the entry), or the close of its 2nd new swing in its favour, closes it until the next breakout; an opposite breakout flips it.",
    );
  });

  test("flat, or before the first candles, it says so; a pause says the shed acts as always", () => {
    expect(methodWords(breakout({ perp_usd: 0, breakout: { side: 0, event: "stop", since: "2026-12-01T00:00:00Z", days: 500, exit_swings: 2 } }), "BTC").holds).toBe(
      "BTC-PERPETUAL holds nothing until the next daily breakout",
    );
    expect(methodWords(breakout({ breakout: undefined }), "BTC").holds).toBe("BTC-PERPETUAL's side is unknown: no daily candles read yet");
    expect(pausedWords(breakout({ halt_reason: "locked by admin" }))).toBe("locked by admin. The GEX shed acts as always; the perpetual waits.");
  });

  test("the whole How it works page, the payoff note and the whole-book panel carry no delta-method sentence", () => {
    const { container, unmount } = render(<HowItWorks summary={null} hedge={{ hedge: breakout(), error: null, at: NOW }} />);
    expect(container).toHaveTextContent("a future held long or short by the daily price breakouts, not against the options (picture 4)");
    expect(container.textContent).not.toMatch(/offsets the options' direction|cancels the lean|Hedge band/i);
    expect(container).toHaveTextContent(/breakout hedge/i);
    noDeltaWords(container);
    unmount();
    const moves = render(<HedgeMovesTable sp={{ hedge_moves: [] }} coin="BTC" method="breakout" />);
    expect(moves.container).toHaveTextContent("keeps its size until its signal flips or closes it");
    expect(moves.container.textContent).not.toMatch(/re-hedges|its band/);
    moves.unmount();
    const book = render(<BookPayoffPanel h={breakout({ book_scenarios: [] })} coin="BTC" />);
    expect(book.container).toHaveTextContent("The breakout hedge does not offset the options");
    expect(book.container.textContent).not.toMatch(/takes out the slope/);
  });

  test("it says 'holds' only for what the perpetual really holds: a signal not yet traded, the hedge off", () => {
    // The signal is short but the perpetual has not traded yet.
    expect(methodWords(breakout({ perp_usd: 0 }), "BTC").holds).toBe(
      "The breakout signal is short since 2026-12-05: the price closed past a daily swing low; BTC-PERPETUAL holds nothing until its next trade",
    );
    expect(methodWords(breakout({ perp_usd: 0 }), "BTC").row).toMatch(/^breakout flat/);
    // Switched off: the signal and target may still be sent; the perpetual is flat.
    const off = breakout({ enabled: false, perp_usd: 0 });
    expect(methodWords(off, "BTC").holds).toBe("The hedge is off. The breakout signal is short since 2026-12-05: the price closed past a daily swing low; BTC-PERPETUAL holds nothing");
    render(<HedgePicture hedge={off} at={NOW} coin="BTC" />);
    expect(document.body.textContent).not.toMatch(/BTC-PERPETUAL holds a short/);
    expect(marketTurnsWords({ ...off, available: true })).toBe(
      "The GEX shed: in a negative regime the bot buys back the side the market moves towards. The breakout hedge can be turned on in Account; the shed keeps working with it.",
    );
  });

  test("a late join whose own stop was hit holds nothing; one not yet stopped names its own stop", () => {
    const join = { side: -1, since: "2026-12-05T00:00:00Z", price: 80000, late: true, stop: 100000 };
    const stopped = methodWords(breakout({ perp_usd: 0, breakout_join: { ...join, stopped: true } }), "BTC");
    expect(stopped.holds).toBe("BTC-PERPETUAL holds nothing: its own stop at $100,000 closed the late short; it waits for the signal to change (the signal is short since 2026-12-05)");
    expect(stopped.row).toMatch(/^breakout flat/);
    const late = methodWords(breakout({ breakout_join: join }), "BTC");
    expect(late.holds).toMatch(/^BTC-PERPETUAL holds a short of \$48,000/);
    expect(late.rules).toMatch(/Joined late, its own stop at \$100,000 closes it until the signal changes\.$/);
    // A join of another signal (another day) is not this one's.
    expect(methodWords(breakout({ breakout_join: { ...join, since: "2026-11-01T00:00:00Z", stopped: true } }), "BTC").holds).toMatch(/holds a short/);
  });

  test("after an emergency flip the reason is the emergency stop, not a daily close", () => {
    const b = { side: 1, entry_price: 115000, emergency_price: 86250, since: "2026-12-09T00:00:00Z", event: "emergency", days: 500 };
    expect(methodWords(breakout({ perp_usd: 48000, breakout: b }), "BTC").holds).toBe(
      "BTC-PERPETUAL holds a long of $48,000 (50 % of the margin balance) since 2026-12-09: the price moved 25 % against the previous side's entry and the emergency stop flipped it",
    );
    expect(methodWords(breakout({ perp_usd: 48000, breakout: b }), "BTC").holds).not.toMatch(/closed past/);
  });

  test("the assistant's hedge passage names the breakout method, not the band", () => {
    const text = hedgePassage("btc", { route: { hedge: breakout() }, nowMs: NOW }).text;
    expect(text).toMatch(/breakout method/);
    expect(text).toMatch(/GEX shed still acts/);
    expect(text).not.toMatch(/keeps its legs|inside its band|outside its/);
  });

  test("the assistant gives a breakout fill the breakout's reason, and the shed never 'takes over'", () => {
    const fill = { event: "hedge", reason: "hedge_fill", side: "sell", seq: 7, lastAt: "2026-12-10T11:00:00Z" };
    for (const journal of [[{ ...fill, method: "breakout" }], [fill]]) {
      const text = hedgePassage("btc", { route: { hedge: breakout() }, journal, nowMs: NOW }).text;
      // #1051's wording (merged from main): the fill follows the signal, the risk is a directional position.
      expect(text).toContain("A sale of the perpetual to follow the daily breakout signal: a side or nothing.");
      expect(text).not.toMatch(/inside its band|takes over/);
      expect(text).toMatch(/a directional position of 50 % of the margin balance/);
    }
    // A delta line, under delta, keeps the band's reason.
    const delta = hedgePassage("btc", { route: { hedge: hedge() }, journal: [{ ...fill, method: "delta" }], nowMs: NOW }).text;
    expect(delta).toContain("A sale of the perpetual to bring the book's coin delta back inside its band.");
    expect(delta).toContain("(the GEX shed then takes over)");
  });
});

describe("Scenario: delta on", () => {
  test("every text reads as before", () => {
    const w = methodWords(hedge(), "BTC");
    expect(w.method).toBe("delta");
    // "±+": formatCoin signs the band, as the card did before #1046.
    expect(w.short).toBe("the GEX shed keeps its legs and BTC-PERPETUAL holds the book's direction within ±+0.0578 BTC.");
    expect(w.row).toBe("holds the book's delta at zero within ±0.0578 BTC");
    expect(w.switchTip).toBe("Switch on: the GEX shed keeps its legs, a future offsets their direction");
    expect(pausedWords(hedge({ halt_reason: "locked by admin" }))).toBe("locked by admin. The GEX shed protects the book meanwhile.");
    render(<FuturesHedgeView bot="btc" data={{ hedge: hedge(), switchable: true }} onSwitch={jest.fn()} />);
    expect(screen.getByTestId("hedge-btc")).toHaveTextContent("the GEX shed keeps its legs and BTC-PERPETUAL holds the book's direction within ±+0.0578 BTC.");
    expect(screen.getByTestId("hedge-benchmark-btc")).toBeInTheDocument();
    expect(screen.queryByTestId("hedge-breakout-btc")).toBeNull();
  });

  test("How it works, the payoff note and the whole-book panel read as before", () => {
    const { container, unmount } = render(<HowItWorks summary={null} hedge={{ hedge: hedge(), error: null, at: NOW }} />);
    expect(container).toHaveTextContent("On this account it also uses a perpetual, a future that offsets the options' direction (picture 4).");
    expect(container).toHaveTextContent(/hedge band/i);
    unmount();
    const moves = render(<HedgeMovesTable sp={{ hedge_moves: [] }} coin="BTC" method="delta" />);
    expect(moves.container).toHaveTextContent("The bot re-hedges each time the book's delta leaves its band");
    moves.unmount();
    render(<BookPayoffPanel h={hedge({ book_scenarios: [] })} coin="BTC" />);
    expect(screen.getByTestId("book-payoff")).toHaveTextContent("The hedge takes out the slope (delta), not the curve (gamma)");
    expect(marketTurnsWords(hedge({ enabled: false, perp_usd: 0 }))).toMatch(/You can turn the futures hedge on in Account instead\.$/);
  });

  test("the switch reads as before, naming the delta method's band", () => {
    render(<FuturesHedgeDialog bot="btc" enable hedge={hedge({ enabled: false })} onClose={jest.fn()} />);
    const list = screen.getByTestId("hedge-switch-on");
    expect(list).toHaveAttribute("data-method", "delta");
    expect(list).toHaveTextContent("From the next cycle the GEX shed no longer buys a side back");
    expect(list).toHaveTextContent("beyond ±+0.0578 BTC, to bring it back to zero: at most 12 orders an hour");
  });

  // Deliberate change (#1046 review 4): a perpetual never read since a restart
  // said $0 under the delta method too; it now says unknown, never 0.
  test("a never-read perpetual says unknown under the delta method too, never $0", () => {
    const unread = hedge({ perp_as_of: "0001-01-01T00:00:00Z", perp_usd: 0, perp_delta_coin: 0, unrealised_coin: 0 });
    expect(perpLine(unread, "BTC")).toBe("perpetual unknown: not read yet");
    const { container } = render(<HedgeFigures h={unread} unit="BTC" />);
    expect(container).toHaveTextContent("Positionunknown: not read yet");
    expect(container).not.toHaveTextContent(/\$0 /);
    const [l] = openLines([bot({ hedge: unread })], NOW);
    expect(l.total).toMatchObject({ text: "unknown", value: null });
  });
});

describe("Scenario: open perpetual", () => {
  test("Open now shows the options, the hedge with its minus sign and unit, and the total", () => {
    const b = bot({ hedge: breakout() });
    const [l] = openLines([b], NOW);
    expect(l.text).toBe("+0.00400 BTC");
    expect(l.hedge).toMatchObject({ text: "−0.00560 BTC", tone: "loss" });
    expect(l.total).toMatchObject({ text: "−0.00160 BTC", tone: "loss" });
    expect(l.usd).toBeCloseTo(372 - 0.0056 * 93000, 6);
    render(<OverviewTiles bots={[b]} now={NOW} />);
    const tile = screen.getByRole("region", { name: "Open now" });
    expect(tile).toHaveTextContent("hedge −0.00560 BTC");
    expect(tile).toHaveTextContent("total −0.00160 BTC");
    // The loss is as large and as bold as a gain would be.
    const loss = screen.getByText("−0.00560 BTC");
    expect(loss).toHaveClass("font-semibold", "text-loss");
  });

  test("no perpetual open: Open now is the options alone, as before", () => {
    const [l] = openLines([bot({ hedge: breakout({ perp_usd: 0 }) })], NOW);
    expect(l.hedge).toBeUndefined();
    expect(l.usd).toBe(372);
  });

  test("a SOL bot's hedge result is in USDC (the coin at the mark)", () => {
    expect(hedgeOpenResult(hedge({ perp_mark_price: 150, unrealised_coin: -2 }), null, "USDC", NOW)).toEqual({ value: -300, usd: -300 });
  });

  test("nothing held in options but a perpetual open: the hedge still shows, never a 0 for the options", () => {
    const [l] = openLines([bot({ hedge: breakout(), summary: { ...bot().summary, holding: { legs: 0 } } })], NOW);
    expect(l.text).toBe("no options open");
    expect(l.total.text).toBe("−0.00560 BTC");
  });
});

// The perpetual never read since a restart (Go's zero time, size 0), or an old reading of 0 (#1046 review 2).
const NEVER_READ = { perp_as_of: "0001-01-01T00:00:00Z", perp_usd: 0, perp_delta_coin: 0, unrealised_coin: 0 };
const STALE_ZERO = { perp_as_of: "2026-12-10T11:50:00Z", perp_usd: 0, perp_delta_coin: 0, unrealised_coin: 0 };

describe("Scenario: hedge unread", () => {
  test.each([
    ["the hedge route failed", { hedge: null, hedgeError: "timeout" }, "unknown: timeout"],
    ["its reading is old", { hedge: breakout({ perp_as_of: "2026-12-10T11:50:00Z" }) }, "unknown: last read"],
    ["the perpetual was never read", { hedge: breakout(NEVER_READ) }, "unknown: the perpetual was not read yet"],
    ["an old reading says 0", { hedge: breakout(STALE_ZERO) }, "unknown: last read"],
  ])("the total says unknown when %s, never 0", (_, over, why) => {
    const [l] = openLines([bot(over)], NOW);
    expect(l.hedge.text).toContain(why);
    expect(l.total).toMatchObject({ text: "unknown", value: null });
    expect(usdFooter([l])).toContain("without BTC hedge");
  });

  // A past trade, so the phone shows its cards rather than the first-day panel.
  const LAST = { kind: "close", at: "2026-12-09T10:00:00Z", what: "Bought back the put", why: "stop-loss" };
  const noOptions = (over) => bot({ ...over, summary: { ...bot().summary, holding: { legs: 0 }, last_action: LAST } });

  test.each([
    ["the hedge route failed", { hedge: null, hedgeError: "timeout" }, "unknown: timeout"],
    ["its reading is old", { hedge: breakout({ perp_as_of: "2026-12-10T11:50:00Z" }) }, "unknown: last read"],
    ["the perpetual was never read", { hedge: breakout(NEVER_READ) }, "unknown: the perpetual was not read yet"],
    ["an old reading says 0", { hedge: breakout(STALE_ZERO) }, "unknown: last read"],
  ])("no options held and %s: no options open, hedge and total unknown, never 'nothing open'", (_, over, why) => {
    const [l] = openLines([noOptions(over)], NOW);
    expect(l.text).toBe("no options open");
    expect(l.none).toBeUndefined();
    expect(l.hedge.text).toContain(why);
    expect(l.total).toMatchObject({ text: "unknown", value: null });
    render(<OverviewTiles bots={[noOptions(over)]} now={NOW} />);
    const tile = screen.getByRole("region", { name: "Open now" });
    expect(tile).not.toHaveTextContent("nothing open");
    expect(tile).toHaveTextContent("total unknown");
  });

  test("a never-read perpetual: the card's side, the row and the sentence say unknown, never flat or nothing", () => {
    render(<FuturesHedgeView bot="btc" data={{ hedge: breakout(NEVER_READ), switchable: true }} onSwitch={jest.fn()} />);
    const card = screen.getByTestId("hedge-btc");
    expect(card).toHaveTextContent("What BTC-PERPETUAL holds is unknown: the perpetual was not read yet");
    expect(card).not.toHaveTextContent(/holds nothing|flat/);
    const w = methodWords(breakout(NEVER_READ), "BTC");
    expect(w.side).toBe("unknown");
    expect(w.row).toMatch(/^breakout side unknown/);
    // With the time, an old reading of 0 is unknown too.
    expect(methodWords(breakout(STALE_ZERO), "BTC", NOW).holds).toMatch(/^What BTC-PERPETUAL holds is unknown: last read/);
    // The hedge off reads nothing: its 0 is flat, as before.
    expect(hedgeOpenResult(breakout({ ...NEVER_READ, enabled: false }), null, "BTC", NOW)).toBeNull();
  });

  test("a never-read perpetual: the figures and the overview line say unknown, never '$0 long' (review 3)", () => {
    const { container } = render(<HedgeFigures h={breakout(NEVER_READ)} unit="BTC" />);
    expect(container).toHaveTextContent("Positionunknown: not read yet");
    expect(container).toHaveTextContent("Delta and netunknown: not read yet");
    expect(container).toHaveTextContent("Unrealisedunknown: not read yet");
    expect(container).not.toHaveTextContent(/-?\$0 |long/);
    expect(perpLine(breakout(NEVER_READ), "BTC")).toBe("perpetual unknown: not read yet");
    render(<HedgeLine bot={bot({ hedge: breakout(NEVER_READ) })} now={NOW} />);
    expect(screen.getByTestId("hedge-line-btc")).toHaveTextContent("breakout unknown");
    expect(screen.getByTestId("hedge-line-btc")).not.toHaveTextContent("$0");
    // A reading keeps its figures.
    expect(perpLine(breakout(), "BTC")).toMatch(/^−\$48,000 · /);
  });

  test("no options held and the hedge unread, on the phone: no options open, the total unknown", () => {
    render(<PhoneOverview bots={[noOptions({ hedge: null, hedgeError: "timeout" })]} selected="btc" now={NOW} />);
    expect(screen.getByTestId("phone-total-btc")).toHaveTextContent("unknown");
    expect(screen.getByText("no options open")).toBeInTheDocument();
    expect(screen.queryByText("nothing open")).toBeNull();
  });
});

describe("Scenario: phone at 360 px", () => {
  test("the phone card shows the same facts: the hedge with its sign and the total", () => {
    render(<PhoneOverview bots={[bot({ hedge: breakout() })]} selected="btc" now={NOW} />);
    expect(screen.getByTestId("phone-hedge-btc")).toHaveTextContent("−0.00560 BTC");
    expect(screen.getByTestId("phone-total-btc")).toHaveTextContent("−0.00160 BTC");
    expect(screen.getByTestId("hedge-line-btc")).toHaveTextContent("breakout short");
  });

  test("unread on the phone: the total says unknown", () => {
    render(<PhoneOverview bots={[bot({ hedge: null, hedgeError: "timeout" })]} selected="btc" now={NOW} />);
    expect(screen.getByTestId("phone-total-btc")).toHaveTextContent("unknown");
  });
});
