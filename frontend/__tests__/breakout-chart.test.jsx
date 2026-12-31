import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import PriceChart from "@/components/PriceChart";
import { breakoutView, BREAKOUT_STALE_SEC } from "@/lib/breakout";
import { LINE, chartModel, stopSegments } from "@/lib/priceChart";
import { drawn, reset } from "@/test/lightweightChartsMock";

// #1036: the breakout hedge on the Overview's price charts — its swing lines,
// side, entry, emergency flip, the distance to the line that would flip it and
// markers where the signal changed; nothing under the delta method or off.

beforeEach(() => {
  reset();
  window.localStorage.clear(); // the chart remembers its layers and zoom (lib/chartView.js)
});

/** What the chart drew once the library loaded: its price lines' titles and its markers' words. */
async function chartDrawn() {
  await waitFor(() => expect(drawn()?.candles.length).toBeGreaterThan(0));
  const d = drawn();
  return { titles: d.lines.map((l) => l.title), markers: d.markers.map((m) => m.text) };
}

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
      { date: "2026-10-10T00:00:00Z", side: -1, event: "open", price: 93000, stop: 116250 },
      { date: "2026-10-25T00:00:00Z", side: 1, event: "flip", price: 96000, stop: 72000 },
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

  test("the chart draws the breakout levels and the hedge's stop apart from the swing walls, a marker per signal, and the words", async () => {
    render(<PriceChart status={status()} payoff={payoff} coin="BTC" hedge={hedge()} />);
    const { titles, markers } = await chartDrawn();
    expect(titles).toEqual(expect.arrayContaining(["breakout high (hedge)", "breakout low (hedge)", "emergency flip", "swing high 10-20 (options)", "swing low 10-08 (options)"]));
    expect(markers).toEqual(["Short · stop 116k", "Long · stop 72.0k"]);
    expect(screen.getByTestId("breakout-note")).toHaveTextContent("A daily close under $94,500 flips it short — 4.3 % away");
    expect(screen.getByRole("img").getAttribute("aria-label")).toContain("Hedge long since 2026-10-25");
  });

  test("breakout levels, hedge position and signals each hide from their own pill", async () => {
    render(<PriceChart status={status()} payoff={payoff} coin="BTC" hedge={hedge()} />);
    await chartDrawn();
    const layers = screen.getByRole("group", { name: "BTC chart layers" });
    fireEvent.click(within(layers).getByRole("button", { name: "Breakout levels (hedge)" }));
    await waitFor(() => expect(drawn().lines.map((l) => l.title)).not.toContain("breakout low (hedge)"));
    expect(drawn().lines.map((l) => l.title)).toContain("emergency flip");
    fireEvent.click(within(layers).getByRole("button", { name: "Hedge position" }));
    await waitFor(() => expect(drawn().lines.map((l) => l.title)).not.toContain("emergency flip"));
    expect(drawn().markers).toHaveLength(2);
    expect(drawn().stops).toHaveLength(2);
    fireEvent.click(within(layers).getByRole("button", { name: "Signals" }));
    await waitFor(() => expect(drawn().markers).toHaveLength(0));
    expect(drawn().stops).toHaveLength(0);
  });

  test("each signal's starting stop: a light dotted line over its first 4 days, outside the price scale's fit", async () => {
    render(<PriceChart status={status()} payoff={payoff} coin="BTC" hedge={hedge()} />);
    await chartDrawn();
    const [short, long] = drawn().stops;
    expect(short.points.map((p) => p.value)).toEqual([116250, 116250, 116250, 116250]);
    expect(short.points[0].time).toBe(Date.UTC(2026, 9, 10) / 1000);
    expect(long.points.map((p) => p.time)).toEqual([25, 26, 27, 28].map((d) => Date.UTC(2026, 9, d) / 1000));
    expect(short.options).toEqual(expect.objectContaining({ lineStyle: LINE.dotted, lineWidth: 1, lastValueVisible: false, priceLineVisible: false }));
    expect(short.options.autoscaleInfoProvider()).toBeNull();
  });

  test("stopSegments: cut before the next signal, none for a flat signal or a one-day line, the last day kept", () => {
    const days = Array.from({ length: 10 }, (_, i) => ({ date: `2026-11-${String(i + 1).padStart(2, "0")}` }));
    const segs = stopSegments(
      [
        { date: "2026-11-01", stop: 100 },
        { date: "2026-11-03", stop: 0 }, // flat: no stop
        { date: "2026-11-05", stop: 200 },
        { date: "2026-11-06", stop: 300 }, // cut to one day by the next: not drawn
        { date: "2026-11-07", stop: 400 },
        { date: "2026-11-09", stop: 500 },
      ],
      days,
    );
    expect(segs.map((s) => [s.price, s.points.length])).toEqual([[100, 2], [400, 2], [500, 2]]);
  });
});

describe("Scenario: the hedge is off or runs the delta method", () => {
  test.each([
    ["delta method", hedge({}, { method: "delta" })],
    ["hedge off", hedge({}, { enabled: false })],
    ["no hedge answer", null],
  ])("%s: nothing new is drawn", async (_, h) => {
    expect(breakoutView(h, 98700)).toBeNull();
    render(<PriceChart status={status()} payoff={payoff} coin="BTC" hedge={h} />);
    const { titles, markers } = await chartDrawn();
    expect(titles.filter((t) => /breakout|hedge|emergency/.test(t))).toEqual([]);
    expect(markers).toEqual([]);
    expect(screen.queryByTestId("breakout-note")).toBeNull();
    for (const name of ["Breakout levels (hedge)", "Hedge position", "Signals"]) expect(screen.queryByRole("button", { name })).toBeNull();
  });

  test("the chart without a breakout is the same as under the delta method", () => {
    const off = chartModel({ status: status(), payoff });
    const delta = chartModel({ status: status(), payoff, hedge: hedge({}, { method: "delta" }), view: breakoutView(hedge({}, { method: "delta" }), 98700) });
    expect(delta).toEqual(off);
  });
});

describe("Scenario: the breakout data is missing or stale", () => {
  test.each([
    ["the bot's answer is old", hedge(), { stale: true }, /hidden: the bot's data is old/],
    ["the candles were read over an hour ago", hedge({}, { breakout_read_at: new Date(Date.now() - (BREAKOUT_STALE_SEC + 7200) * 1000).toISOString() }), {}, /hidden: the daily candles were last read/],
    ["no read time", hedge({}, { breakout_read_at: undefined }), {}, /unknown: no time for the candles read/],
    ["no candles yet", hedge({}, { breakout: undefined }), {}, /unknown: no daily candles read yet/],
  ])("%s: no old line or price is shown as current", async (_, h, opts, why) => {
    const v = breakoutView(h, 98700, opts);
    expect(v.unknown).toMatch(why);
    expect(v.lines).toBeUndefined();
    render(<PriceChart status={status()} payoff={payoff} coin="BTC" hedge={h} stale={!!opts.stale} />);
    const { titles, markers } = await chartDrawn();
    expect(titles.filter((t) => /breakout|hedge|emergency/.test(t))).toEqual([]);
    expect(markers).toEqual([]);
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
