import { cloneElement } from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import BandChart from "@/components/BandChart";
import RegimeChart from "@/components/RegimeChart";
import { bandChart } from "@/lib/band";
import { breakoutView, BREAKOUT_STALE_SEC } from "@/lib/breakout";

// #1036: the breakout hedge on the Overview's price charts — its swing lines,
// side, entry, emergency flip, the distance to the line that would flip it and
// markers where the signal changed; nothing under the delta method or off.

jest.mock("recharts", () => {
  const actual = jest.requireActual("recharts");
  return { ...actual, ResponsiveContainer: ({ children }) => cloneElement(children, { width: 800, height: 400 }) };
});

/** 30 daily candles from 1 Oct 2026, rising from 90,000. */
const candles = () =>
  Array.from({ length: 30 }, (_, i) => {
    const close = 90000 + i * 300;
    return { date: new Date(Date.UTC(2026, 9, 1 + i)).toISOString().slice(0, 10), open: close - 200, high: close + 500, low: close - 600, close };
  });

const status = () => ({
  market: { spot: 98700, gex_regime: "POSITIVE", gamma_flip: 90000 },
  flip_buffer_pct: 2,
  trend: "bull",
  sma: { sma9: 97000, sma21: 95000, swing_high: 99500, swing_high_date: "2026-10-20", swing_low: 92000, swing_low_date: "2026-10-08", candles: candles() },
});

const payoff = { strangles: [] };

/** /api/hedge's `hedge` under the breakout method: long since 25 Oct, after a short opened on 10 Oct. */
const hedge = (b = {}, extra = {}) => ({
  enabled: true,
  method: "breakout",
  breakout_read_at: new Date(Date.now() - 5 * 60_000).toISOString(),
  breakout: {
    side: 1,
    entry_price: 96000,
    emergency_price: 72000,
    since: "2026-10-25T00:00:00Z",
    event: "flip",
    resistance: 101000,
    support: 94500,
    days: 500,
    signals: [
      { date: "2026-10-10T00:00:00Z", side: -1, event: "open", price: 93000 },
      { date: "2026-10-25T00:00:00Z", side: 1, event: "flip", price: 96000 },
    ],
    ...b,
  },
  ...extra,
});

const SHORT = { side: -1, entry_price: 95000, emergency_price: 118750, since: "2026-10-25T00:00:00Z", event: "flip" };

describe("Scenario: the hedge runs the breakout method and holds a side", () => {
  test("long: both lines, entry and emergency, and in words the close that flips it short and how far", () => {
    const v = breakoutView(hedge(), 98700);
    expect(v.side).toBe("long");
    expect(v.lines.map((l) => l.key)).toEqual(["resistance", "support", "entry", "emergency"]);
    expect(v.text).toContain("Hedge long since 2026-10-25 at $96,000.");
    expect(v.text).toContain("A daily close under $94,500 flips it short — 4.3 % away.");
    expect(v.text).toContain("A price at or under $72,000 (25 % under the signal's entry) flips it at once — 27.1 % away.");
    expect(v.signals.map((s) => s.label)).toEqual(["short opened $93,000", "long flipped $96,000"]);
  });

  test("short: the close above resistance flips it long, with the next day's confirmation in words", () => {
    const v = breakoutView(hedge(SHORT), 98700);
    expect(v.side).toBe("short");
    expect(v.text).toContain("A daily close above $101,000 flips it long, if the next day also closes above that day's high — 2.3 % away.");
    expect(v.text).toContain("A price at or above $118,750 (25 % over the signal's entry)");
  });

  test("an upside breakout waiting for its next-day confirmation names the high to beat", () => {
    const v = breakoutView(hedge({ ...SHORT, confirm_high: 99500 }), 98700);
    expect(v.confirmHigh).toBe(99500);
    expect(v.text).toContain("An upside breakout is waiting: a daily close above $99,500 (the breakout day's high) flips it long — 0.8 % away.");
    expect(v.text).not.toContain("A daily close above $101,000");
  });

  test("spot already past the line: today's close decides, no distance", () => {
    expect(breakoutView(hedge(), 94000).text).toContain("A daily close under $94,500 flips it short: spot is under it now, today's close decides.");
  });

  test("joined late: the bot's own stop as a line and in words", () => {
    const join = { side: -1, since: "2026-10-25T00:00:00Z", price: 80000, late: true, stop: 100000 };
    const v = breakoutView(hedge(SHORT, { breakout_join: join }), 98700);
    expect(v.lines.map((l) => l.key)).toEqual(["resistance", "support", "entry", "joinstop", "emergency"]);
    expect(v.text).toContain("It joined this side late, at $80,000: a price at or above $100,000 (25 % against that) closes it until the signal changes — 1.3 % away.");
    expect(v.stopped).toBe(false);
  });

  test("joined late and its own stop hit: nothing held until the signal changes, no entry or emergency line", () => {
    const join = { side: -1, since: "2026-10-25T00:00:00Z", price: 80000, late: true, stop: 100000, stopped: true, stopped_at: "2026-11-02T13:00:00Z" };
    const v = breakoutView(hedge(SHORT, { breakout_join: join }), 101000);
    expect(v.stopped).toBe(true);
    expect(v.lines.map((l) => l.key)).toEqual(["resistance", "support"]);
    expect(v.text).toContain("The hedge closed on 2026-11-02: it joined this side late at $80,000 and the price reached its own stop of $100,000. It holds nothing until the signal changes.");
    expect(v.text).not.toContain("flips it at once");
  });

  test("a join on time, or for an older signal, adds nothing", () => {
    const onTime = { side: -1, since: "2026-10-25T00:00:00Z", price: 95000, late: false };
    const older = { side: 1, since: "2026-10-01T00:00:00Z", price: 90000, late: true, stop: 67500 };
    for (const j of [onTime, older]) {
      const v = breakoutView(hedge(SHORT, { breakout_join: j }), 98700);
      expect(v.lines.map((l) => l.key)).not.toContain("joinstop");
      expect(v.text).not.toContain("joined this side late");
    }
  });

  test("no side yet: the closes that would open it, no entry or emergency", () => {
    const v = breakoutView(hedge({ side: 0, entry_price: 0, emergency_price: 0, signals: [] }), 98700);
    expect(v.side).toBeNull();
    expect(v.lines.map((l) => l.key)).toEqual(["resistance", "support"]);
    expect(v.text).toContain("Hedge holds no side yet: no breakout in 500 daily candles.");
    expect(v.text).toContain("A daily close under $94,500 opens it short.");
  });

  test("the desktop chart draws the lines in its range, the markers and the words; the lines are not the swing walls", () => {
    const { container } = render(<BandChart status={status()} payoff={payoff} coin="BTC" hedge={hedge()} />);
    const lines = [...container.querySelectorAll('[data-testid="breakout-line"]')].map((l) => l.getAttribute("data-kind"));
    expect(lines).toEqual(["resistance", "support", "entry"]); // the emergency flip, 27 % away, does not squash the chart
    expect(container.querySelectorAll('[data-testid="swing-wall"]')).toHaveLength(2);
    expect(container.querySelectorAll('[data-testid="breakout-marker"]')).toHaveLength(2);
    const words = [...container.querySelectorAll("text")].map((t) => t.textContent);
    expect(words).toEqual(expect.arrayContaining(["breakout high 101,000", "breakout low 94,500", "hedge entry 96,000", "swing high 10-20"]));
    expect(screen.getByTestId("breakout-note")).toHaveTextContent("flips it short — 4.3 % away");
    expect(screen.getByRole("img").getAttribute("aria-label")).toContain("Hedge long since 2026-10-25");
  });

  test("the phone chart draws the labelled lines and the markers, and its legend hides them", () => {
    const { container } = render(<RegimeChart status={status()} coin="BTC" hedge={hedge()} />);
    const text = () => [...container.querySelectorAll("text")].map((t) => t.textContent);
    expect(text()).toEqual(expect.arrayContaining(["breakout resistance $101,000", "breakout support $94,500", "hedge long entry $96,000"]));
    expect(container.querySelectorAll('[data-testid="breakout-marker"]')).toHaveLength(2);
    expect(screen.getByTestId("breakout-note")).toHaveTextContent("A daily close under $94,500 flips it short");
    const pill = within(screen.getByRole("group", { name: "BTC chart layers" })).getByRole("button", { name: "Breakout hedge" });
    fireEvent.click(pill);
    expect(text()).not.toContain("breakout support $94,500");
    expect(container.querySelectorAll('[data-testid="breakout-marker"]')).toHaveLength(0);
  });
});

describe("Scenario: the hedge is off or runs the delta method", () => {
  test.each([
    ["delta method", hedge({}, { method: "delta" })],
    ["hedge off", hedge({}, { enabled: false })],
    ["no hedge answer", null],
  ])("%s: nothing new is drawn", (_, h) => {
    expect(breakoutView(h, 98700)).toBeNull();
    const desk = render(<BandChart status={status()} payoff={payoff} coin="BTC" hedge={h} />);
    expect(desk.container.querySelector('[data-testid^="breakout-"]')).toBeNull();
    desk.unmount();
    const phone = render(<RegimeChart status={status()} coin="BTC" hedge={h} />);
    expect(phone.container.querySelector('[data-testid^="breakout-"]')).toBeNull();
    expect(screen.queryByRole("button", { name: "Breakout hedge" })).toBeNull();
  });

  test("the chart's geometry without a breakout is unchanged", () => {
    expect(bandChart(status(), payoff)).toEqual(bandChart(status(), payoff, undefined, undefined, breakoutView(hedge({}, { method: "delta" }), 98700)));
  });
});

describe("Scenario: the breakout data is missing or stale", () => {
  test.each([
    ["the bot's answer is old", hedge(), { stale: true }, /hidden: the bot's data is old/],
    ["the candles were read over an hour ago", hedge({}, { breakout_read_at: new Date(Date.now() - (BREAKOUT_STALE_SEC + 7200) * 1000).toISOString() }), {}, /hidden: the daily candles were last read/],
    ["no read time", hedge({}, { breakout_read_at: undefined }), {}, /unknown: no time for the candles read/],
    ["no candles yet", hedge({}, { breakout: undefined }), {}, /unknown: no daily candles read yet/],
  ])("%s: no old line or price is shown as current", (_, h, opts, why) => {
    const v = breakoutView(h, 98700, opts);
    expect(v.unknown).toMatch(why);
    expect(v.lines).toBeUndefined();
    const { container } = render(<BandChart status={status()} payoff={payoff} coin="BTC" hedge={h} stale={!!opts.stale} />);
    expect(container.querySelector('[data-testid="breakout-line"]')).toBeNull();
    expect(container.querySelector('[data-testid="breakout-marker"]')).toBeNull();
    expect(screen.getByTestId("breakout-note")).toHaveTextContent(why);
    expect(screen.getByTestId("breakout-note")).not.toHaveTextContent("$");
  });
});

// #1040: ETH's rule set — a stop at the opposite swing (capped, trailed), an
// exit after the 2nd new swing in favour, flat between trades.
describe("Scenario: ETH's swing-exit rule set", () => {
  const ETH_SHORT = { side: -1, entry_price: 2053.21, emergency_price: 0, stop_price: 1845.07, stop_cap_pct: 15, exit_swings: 2, swings_in_favour: 1, since: "2026-11-10T00:00:00Z", event: "open", resistance: 0, support: 0 };

  test("short: the stop line, how far it is and the swings in favour so far; no emergency flip", () => {
    const v = breakoutView(hedge(ETH_SHORT), 1413);
    expect(v.stop).toBe(1845.07);
    expect(v.emergency).toBeNull();
    expect(v.lines.map((l) => l.key)).toEqual(["entry", "stop"]);
    expect(v.text).toMatch(/A price at or above \$1,845(\.07)? \(the last swing high, at most 15 % from the entry, moved with each new swing in its favour\) closes it until the next breakout — 30\.6 % away\./);
    expect(v.text).toContain("It also closes at the close of the 2nd new swing low under its entry (1 of 2 so far).");
    expect(v.text).toContain("only its stop closes it");
  });

  test("flat after the exit: no side, why it closed and that it waits for the next breakout", () => {
    const v = breakoutView(
      hedge({ side: 0, entry_price: 0, stop_price: 0, since: "2026-12-01T00:00:00Z", event: "target", exit_swings: 2, resistance: 2400, support: 1300,
        signals: [{ date: "2026-11-10T00:00:00Z", side: -1, event: "open", price: 2053.21 }, { date: "2026-12-01T00:00:00Z", side: 0, event: "target", price: 1500 }] }),
      1413,
    );
    expect(v.side).toBeNull();
    expect(v.lines.map((l) => l.key)).toEqual(["resistance", "support"]);
    expect(v.text).toMatch(/^Hedge flat since 2026-12-01 at \$1,500(\.00)?, closed by the 2 new swings in favour: it holds nothing until the next breakout\./);
    expect(v.text).toContain("opens it short");
    expect(v.signals[1].label).toMatch(/^exit \$1,500/);
  });
});
