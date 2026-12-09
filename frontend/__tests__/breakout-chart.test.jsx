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
    expect(v.text).toContain("Any price of $72,000 (25 % against the entry) flips it at once — 27.1 % away.");
    expect(v.signals.map((s) => s.label)).toEqual(["short opened $93,000", "long flipped $96,000"]);
  });

  test("short: the close above resistance flips it long, with the next day's confirmation in words", () => {
    const v = breakoutView(hedge(SHORT), 98700);
    expect(v.side).toBe("short");
    expect(v.text).toContain("A daily close above $101,000 flips it long, if the next day also closes above that day's high — 2.3 % away.");
    expect(v.text).toContain("Any price of $118,750 (25 % against the entry)");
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
