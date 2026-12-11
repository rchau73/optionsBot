// Lightweight Charts draws on a canvas, which jsdom has not: the tests use
// this stand-in (jest.config.mjs moduleNameMapper), which records what the
// chart was given. `drawn()` is the last chart's state.
const charts = [];

function series(kind) {
  const s = { kind, data: [], lines: [], markers: [] };
  return {
    _s: s,
    setData: (d) => {
      s.data = d;
    },
    createPriceLine: (o) => {
      const l = { ...o };
      s.lines.push(l);
      return l;
    },
    removePriceLine: (l) => {
      s.lines = s.lines.filter((x) => x !== l);
    },
    setMarkers: (m) => {
      s.markers = m;
    },
  };
}

export const CrosshairMode = { Normal: 0, Magnet: 1 };
export const LineStyle = { Solid: 0, Dotted: 1, Dashed: 2 };

export function createChart(el, options) {
  const state = { el, options, series: [], range: null, fitted: 0, removed: false, crosshair: null };
  charts.push(state);
  const add = (kind) => {
    const s = series(kind);
    state.series.push(s._s);
    return s;
  };
  return {
    addCandlestickSeries: () => add("candles"),
    addLineSeries: () => add("line"),
    subscribeCrosshairMove: (fn) => {
      state.crosshair = fn;
    },
    timeScale: () => ({
      setVisibleLogicalRange: (r) => {
        state.range = r;
      },
      fitContent: () => {
        state.fitted += 1;
        state.range = null;
      },
    }),
    priceScale: () => ({ applyOptions: () => {} }),
    remove: () => {
      state.removed = true;
    },
  };
}

/** The last chart created: its candles, SMA lines, price lines, markers and range. */
export function drawn() {
  const c = charts[charts.length - 1];
  if (!c) return null;
  const [candles, sma9, sma21] = c.series;
  return { candles: candles.data, sma9: sma9.data, sma21: sma21.data, lines: candles.lines, markers: candles.markers, range: c.range, fitted: c.fitted, removed: c.removed, crosshair: c.crosshair };
}

export function reset() {
  charts.length = 0;
}
