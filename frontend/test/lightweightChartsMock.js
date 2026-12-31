// Lightweight Charts draws on a canvas, which jsdom has not: the tests use
// this stand-in (jest.config.mjs moduleNameMapper), which records what the
// chart was given. `drawn()` is the last chart's state.
const charts = [];

function series(kind, options = {}) {
  const s = { kind, options, data: [], lines: [], markers: [], removed: false };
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
  const add = (kind, o) => {
    const s = series(kind, o);
    state.series.push(s._s);
    return s;
  };
  return {
    addCandlestickSeries: () => add("candles"),
    addLineSeries: (o) => add("line", o),
    removeSeries: (x) => {
      x._s.removed = true;
    },
    subscribeCrosshairMove: (fn) => {
      state.crosshair = fn;
    },
    timeScale: () => ({
      setVisibleLogicalRange: (r) => {
        state.range = r;
      },
      subscribeVisibleLogicalRangeChange: (fn) => {
        state.onRange = fn;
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

/** The last chart created: its candles, SMA lines, price lines, markers, stop segments and range. */
export function drawn() {
  const c = charts[charts.length - 1];
  if (!c) return null;
  const [candles, sma9, sma21, ...rest] = c.series;
  // The signals' stop segments: the other line series still drawn.
  const stops = rest.filter((s) => !s.removed).map((s) => ({ options: s.options, points: s.data }));
  return { candles: candles.data, sma9: sma9.data, sma21: sma21.data, lines: candles.lines, markers: candles.markers, stops, range: c.range, fitted: c.fitted, removed: c.removed, crosshair: c.crosshair, onRange: c.onRange };
}

export function reset() {
  charts.length = 0;
}
