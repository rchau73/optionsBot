import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import PriceChart from "@/components/PriceChart";
import { absoluteView, chartLayersKey, chartRangeKey, chartZoomKey, parseLayers, parseZoom, readZoom, relativeView } from "@/lib/chartView";
import { drawn, reset } from "@/test/lightweightChartsMock";

// 2026-12-29 (the product owner): a reload opened the price chart at 3 months
// with every layer on again; the range, the zoom and the layers are now kept
// per coin in this browser.

beforeEach(() => {
  reset();
  window.localStorage.clear();
});

const candles = (n = 120) =>
  Array.from({ length: n }, (_, i) => {
    const close = 90000 + i * 100;
    return { date: new Date(Date.UTC(2026, 5, 1 + i)).toISOString().slice(0, 10), open: close - 50, high: close + 200, low: close - 200, close };
  });
const status = () => ({ market: { spot: 99000, gex_regime: "POSITIVE", gamma_flip: 90000 }, trend: "bull", sma: { sma9: 98000, sma21: 97000, candles: candles() } });

describe("the stored view", () => {
  test("a zoom is kept as bars from the latest candle", () => {
    expect(relativeView({ from: 79, to: 124 }, 120)).toEqual({ back: 40, ahead: 5 });
    expect(absoluteView({ back: 40, ahead: 5 }, 121)).toEqual({ from: 80, to: 125 }); // tomorrow: the same window, a day on
    expect(relativeView(null, 120)).toBeNull();
    expect(absoluteView({ back: 0, ahead: 0 }, 120)).toBeNull();
  });

  test("a stored value that is no longer valid is dropped", () => {
    expect(parseLayers("{oops")).toBeNull();
    expect(parseZoom(JSON.stringify({ back: "x", ahead: 5 }))).toBeNull();
    const layers = parseLayers(JSON.stringify({ sma9: false, gone: false }));
    expect(layers.sma9).toBe(false);
    expect(layers.sma21).toBe(true); // a layer never stored stays on
    expect("gone" in layers).toBe(false);
  });
});

describe("the chart opens as it was left", () => {
  test("a stored zoom is restored instead of the default range", async () => {
    window.localStorage.setItem(chartRangeKey("BTC"), "1M");
    window.localStorage.setItem(chartZoomKey("BTC"), JSON.stringify({ back: 20, ahead: 5 }));
    render(<PriceChart bot="btc" status={status()} coin="BTC" />);
    await waitFor(() => expect(drawn()?.candles.length).toBe(120));
    expect(drawn().range).toEqual({ from: 99, to: 124 });
    expect(screen.getByRole("button", { name: "1M" })).toHaveAttribute("aria-pressed", "true");
  });

  test("a range button, a zoom and a layer are remembered", async () => {
    jest.useFakeTimers();
    try {
      render(<PriceChart bot="btc" status={status()} coin="BTC" />);
      await waitFor(() => expect(drawn()?.candles.length).toBe(120));
      fireEvent.click(screen.getByRole("button", { name: "6M" }));
      expect(window.localStorage.getItem(chartRangeKey("BTC"))).toBe("6M");
      act(() => {
        drawn().onRange({ from: 59.5, to: 124 });
        jest.advanceTimersByTime(500);
      });
      expect(readZoom("BTC")).toEqual({ back: 59.5, ahead: 5 });
      fireEvent.click(screen.getByRole("button", { name: /SMA9/ }));
      expect(parseLayers(window.localStorage.getItem(chartLayersKey("BTC"))).sma9).toBe(false);
      expect(window.localStorage.getItem(chartRangeKey("ETH"))).toBeNull(); // per coin
    } finally {
      jest.useRealTimers();
    }
  });
});
