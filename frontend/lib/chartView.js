// The Overview price chart's view, remembered per coin in this browser
// (2026-12-29, the product owner: a reload opened it at 3 months again and
// lost the zoom). Kept only in localStorage; nothing is sent anywhere.
// The zoom is stored relative to the latest candle (bars back to the left
// edge, bars past it to the right edge), so tomorrow's candle keeps the same
// window instead of a stale date range.
import { CHART_RANGES } from "./chartSizes";
import { CHART_LAYERS } from "./priceChart";

/** localStorage keys of one coin's chart range button, layers and zoom. */
export const chartRangeKey = (coin) => `monitor.chart.${coin}.range`;
export const chartLayersKey = (coin) => `monitor.chart.${coin}.layers`;
export const chartZoomKey = (coin) => `monitor.chart.${coin}.zoom`;

/** The range buttons' keys, for the stored range. */
export const RANGE_KEYS = CHART_RANGES.map((r) => r.key);

const finite = (v) => typeof v === "number" && Number.isFinite(v);
const parse = (raw) => {
  try {
    return JSON.parse(raw ?? "null");
  } catch {
    return null;
  }
};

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

/** The stored layers (JSON) as { key: on }, every known layer present (one never stored stays on); null when nothing valid is stored. */
export function parseLayers(raw) {
  const v = parse(raw);
  if (!v || typeof v !== "object" || Array.isArray(v)) return null;
  return Object.fromEntries(CHART_LAYERS.map((l) => [l.key, typeof v[l.key] === "boolean" ? v[l.key] : true]));
}

/** The stored zoom (JSON) as { back, ahead }, or null. */
export function parseZoom(raw) {
  const v = parse(raw);
  return v && finite(v.back) && finite(v.ahead) ? { back: v.back, ahead: v.ahead } : null;
}

/** The coin's stored zoom, or null (nothing stored, private mode, blocked storage). */
export function readZoom(coin) {
  try {
    return parseZoom(window.localStorage.getItem(chartZoomKey(coin)));
  } catch {
    return null;
  }
}

/** Stores the coin's zoom; remembering is a convenience only. */
export function saveZoom(coin, view) {
  try {
    window.localStorage.setItem(chartZoomKey(coin), JSON.stringify(view));
  } catch {
    // storage unavailable: the chart still works, it just forgets
  }
}
