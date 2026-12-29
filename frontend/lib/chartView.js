// The Overview price chart's view, remembered per coin in this browser
// (2026-12-29, the product owner: a reload opened it at 3 months again and
// lost the zoom). Kept only in localStorage; nothing is sent anywhere.
// The zoom is stored relative to the latest candle (bars back to the left
// edge, bars past it to the right edge), so tomorrow's candle keeps the same
// window instead of a stale date range.
import { CHART_RANGES } from "./chartSizes";
import { CHART_LAYERS } from "./priceChart";

/** localStorage key of one coin's chart view. */
export const chartViewKey = (coin) => `monitor.chartView.${coin}`;

const finite = (v) => typeof v === "number" && Number.isFinite(v);

/** A visible logical range as bars from the latest candle: { back, ahead }; null when it cannot be. */
export function relativeView(range, count) {
  if (!range || !finite(range.from) || !finite(range.to) || count < 1 || range.to <= range.from) return null;
  const last = count - 1;
  return { back: last - range.from, ahead: range.to - last };
}

/** The stored { back, ahead } as a visible logical range on count candles; null when it cannot be drawn. */
export function absoluteView(view, count) {
  if (!view || !finite(view.back) || !finite(view.ahead) || count < 2 || view.back <= 0 || view.back + view.ahead <= 1) return null;
  const last = count - 1;
  return { from: last - view.back, to: last + view.ahead };
}

/**
 * The stored view, checked: { range, layers, view }, each null when absent or
 * no longer valid (a range button that went away, a layer renamed).
 */
export function parseChartView(raw) {
  let v;
  try {
    v = JSON.parse(raw ?? "null");
  } catch {
    return { range: null, layers: null, view: null };
  }
  if (!v || typeof v !== "object") return { range: null, layers: null, view: null };
  const range = CHART_RANGES.some((r) => r.key === v.range) ? v.range : null;
  let layers = null;
  if (v.layers && typeof v.layers === "object") {
    // Only known layers; one added since stays on (its default).
    layers = Object.fromEntries(CHART_LAYERS.map((l) => [l.key, typeof v.layers[l.key] === "boolean" ? v.layers[l.key] : true]));
  }
  const view = finite(v.view?.back) && finite(v.view?.ahead) ? { back: v.view.back, ahead: v.view.ahead } : null;
  return { range, layers, view };
}

/** The coin's stored view, or nulls (private mode, blocked storage). */
export function readChartView(coin) {
  try {
    return parseChartView(window.localStorage.getItem(chartViewKey(coin)));
  } catch {
    return parseChartView(null);
  }
}

/** Merges patch into the coin's stored view; remembering is a convenience only. */
export function saveChartView(coin, patch) {
  try {
    const now = readChartView(coin);
    window.localStorage.setItem(chartViewKey(coin), JSON.stringify({ ...now, ...patch }));
  } catch {
    // storage unavailable: the chart still works, it just forgets
  }
}
