// How the Overview's price chart lays itself out: the size it draws its text
// and signals at, the room right of the last candle, and its range buttons
// (#1072). Its own module, with no imports, so the phone check (e2e/, plain
// Node ESM) reads the very numbers the chart uses instead of a copy.
// lib/priceChart.js re-exports them; components import them from there.

/**
 * The font size of everything the chart library draws on its canvas: the axis
 * prices and dates, the price lines' names and the signal markers' labels
 * (Lightweight Charts draws marker text at the layout's fontSize).
 */
export const CHART_FONT_PX = 11;

/** The signal arrows' size (the library's default is 1). */
export const SIGNAL_SIZE = 1.6;

/** Empty bars right of the last candle (the time scale's rightOffset). */
export const RIGHT_OFFSET_BARS = 5;

/** The range buttons: days shown (0 = every candle). */
export const CHART_RANGES = [
  { key: "1M", days: 30 },
  { key: "3M", days: 90 },
  { key: "6M", days: 180 },
  { key: "1Y", days: 365 },
  { key: "All", days: 0 },
];

/** The range the chart opens on. */
export const DEFAULT_RANGE = "3M";
