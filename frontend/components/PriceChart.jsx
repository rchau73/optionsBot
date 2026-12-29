"use client";

import clsx from "clsx";
import { useEffect, useMemo, useRef, useState } from "react";
import BreakoutNote from "./BreakoutNote";
import { breakoutView } from "@/lib/breakout";
import { formatUSD } from "@/lib/format";
import { pollWhileVisible } from "@/lib/poll";
import {
  ALL_CHART_LAYERS,
  CHART_COLORS,
  CHART_FONT_PX,
  CHART_LAYERS,
  CHART_POLL_MS,
  CHART_RANGES,
  DEFAULT_RANGE,
  LINE,
  RIGHT_OFFSET_BARS,
  chartModel,
  chartText,
  ohlcWords,
  visibleRange,
} from "@/lib/priceChart";
import { absoluteView, readChartView, relativeView, saveChartView } from "@/lib/chartView";
import { regimeLevels } from "@/lib/regime";
import { track } from "@/lib/track";

// The Overview's price chart, desktop and phone: TradingView's Lightweight
// Charts (zoom with the wheel or a pinch, drag to pan, drag the price axis to
// stretch it, double-click an axis to fit), daily candles with a year to
// scroll back through, SMA9 (green) and SMA21 (yellow), the swing walls, the
// flip and its shed band, the sold strikes, the breakout hedge's levels, its
// position and its signals. Line names sit on the price axis, never over the
// candles. Every layer toggles from a pill; Expand fills the window.
// The range, the zoom and the layers are remembered per coin in this browser
// (lib/chartView.js), so a reload opens the chart as it was left.

const pill =
  "inline-flex min-h-11 min-w-11 items-center justify-center gap-2 rounded-full border px-3 text-xs focus-visible:outline focus-visible:outline-2 focus-visible:outline-testnet";

/**
 * bot: the bot's name (its /api/chart); status, payoff, positions, hedge: its
 * answers; coin: BTC, ETH…; stale: the bot's answer is old.
 */
export default function PriceChart({ bot, status, payoff = null, positions = null, coin, hedge = null, stale = false }) {
  const [on, setOn] = useState(ALL_CHART_LAYERS);
  const [range, setRange] = useState(DEFAULT_RANGE);
  const [expanded, setExpanded] = useState(false);
  const [chart, setChart] = useState(null);
  const [hover, setHover] = useState(null);
  const box = useRef(null);
  const api = useRef(null); // { lib, chart, candles, sma9, sma21, lines }
  const [ready, setReady] = useState(false);
  const shown = useRef({ count: 0, coin: null });
  const expandButton = useRef(null);
  const saved = useRef(null); // this coin's stored { range, layers, view }, read once in the browser
  const coinRef = useRef(coin);
  coinRef.current = coin;

  // The stored view: read after the first render (the server has no storage, so both render the defaults first).
  useEffect(() => {
    const v = readChartView(coin);
    saved.current = v;
    if (v.range) setRange(v.range);
    if (v.layers) setOn(v.layers);
  }, [coin]);

  const spot = regimeLevels(status).spot;
  const view = breakoutView(hedge, spot, { stale });
  const model = useMemo(() => chartModel({ status, chart, payoff, positions, hedge, view, on }), [status, chart, payoff, positions, hedge, view?.text, view?.unknown, on]); // eslint-disable-line react-hooks/exhaustive-deps
  const text = chartText(coin, status, payoff, positions, view, model.candles.length);
  const last = model.candles.length ? model.candles[model.candles.length - 1] : null;
  const legend = hover ?? last;

  // A year of candles and the hedge's trades, read now and every few minutes while the page is shown.
  useEffect(() => {
    if (!bot) return undefined;
    let ctl = null;
    const stop = pollWhileVisible(async () => {
      ctl = new AbortController();
      try {
        const res = await fetch(`/api/bots/${encodeURIComponent(bot)}/chart`, { signal: ctl.signal, cache: "no-store" });
        if (res.ok) setChart(await res.json());
      } catch {
        // The status's 60 days stay drawn; the next read tries again.
      }
    }, CHART_POLL_MS);
    return () => {
      ctl?.abort();
      stop();
    };
  }, [bot]);

  // The library draws on a canvas: created once, removed with the component.
  useEffect(() => {
    let gone = false;
    import("lightweight-charts").then((lib) => {
      if (gone || !box.current) return;
      const c = lib.createChart(box.current, {
        autoSize: true,
        // The library's corner logo is a 35 × 19 px link explained only on hover: the attribution
        // its licence asks for is the full-size link under the chart instead.
        layout: { background: { type: "solid", color: CHART_COLORS.panel }, textColor: CHART_COLORS.text, fontSize: CHART_FONT_PX, attributionLogo: false },
        grid: { vertLines: { color: CHART_COLORS.grid }, horzLines: { color: CHART_COLORS.grid } },
        crosshair: { mode: lib.CrosshairMode.Normal },
        rightPriceScale: { borderColor: CHART_COLORS.border, scaleMargins: { top: 0.08, bottom: 0.06 } },
        timeScale: { borderColor: CHART_COLORS.border, rightOffset: RIGHT_OFFSET_BARS, barSpacing: 8 },
        localization: { priceFormatter: (p) => formatUSD(p) },
        handleScale: { axisPressedMouseMove: { time: true, price: true }, mouseWheel: true, pinch: true },
        handleScroll: { mouseWheel: true, pressedMouseMove: true, horzTouchDrag: true, vertTouchDrag: false },
      });
      const line = (color) => ({ color, lineWidth: 2, priceLineVisible: false, lastValueVisible: false, crosshairMarkerVisible: false });
      api.current = {
        chart: c,
        candles: c.addCandlestickSeries({ upColor: CHART_COLORS.up, downColor: CHART_COLORS.down, borderVisible: false, wickUpColor: CHART_COLORS.up, wickDownColor: CHART_COLORS.down }),
        sma9: c.addLineSeries(line(CHART_COLORS.sma9)),
        sma21: c.addLineSeries(line(CHART_COLORS.sma21)),
        lines: [],
        stops: [],
      };
      c.subscribeCrosshairMove((p) => setHover(p?.time && p.seriesData ? (p.seriesData.get(api.current.candles) ?? null) : null));
      // Every zoom or pan, a range button and Reset view: remembered once the person stops moving it.
      let timer = null;
      c.timeScale().subscribeVisibleLogicalRangeChange((r) => {
        const count = shown.current.count;
        if (!count) return; // the library's own first view, before the candles
        clearTimeout(timer);
        timer = setTimeout(() => {
          const view = relativeView(r, count);
          if (!view) return;
          if (saved.current) saved.current.view = view;
          saveChartView(coinRef.current, { view });
        }, 400);
      });
      setReady(true);
    });
    return () => {
      gone = true;
      api.current?.chart.remove();
      api.current = null;
    };
  }, []);

  // The data, the lines and the markers; the view moves only on the first candles, a new coin or a range button.
  useEffect(() => {
    const a = api.current;
    if (!ready || !a) return;
    a.candles.setData(model.candles.map(({ time, open, high, low, close }) => ({ time, open, high, low, close })));
    a.sma9.setData(model.sma9);
    a.sma21.setData(model.sma21);
    for (const p of a.lines) a.candles.removePriceLine(p);
    a.lines = model.lines.map((l) => a.candles.createPriceLine({ price: l.price, color: l.color, lineWidth: 1, lineStyle: l.style, axisLabelVisible: true, title: l.title }));
    a.candles.setMarkers(model.markers);
    // Each signal's starting stop: a short light dotted line, kept out of the price scale's fit (a 25 % stop would squash the candles).
    for (const s of a.stops) a.chart.removeSeries(s);
    a.stops = model.stops.map((seg) => {
      const s = a.chart.addLineSeries({ color: CHART_COLORS.stop, lineWidth: 1, lineStyle: LINE.dotted, priceLineVisible: false, lastValueVisible: false, crosshairMarkerVisible: false, autoscaleInfoProvider: () => null });
      s.setData(seg.points);
      return s;
    });
    const count = model.candles.length;
    if (count && (shown.current.coin !== coin || shown.current.count === 0 || Math.abs(count - shown.current.count) > 2)) {
      const restored = absoluteView(saved.current?.view, count);
      if (restored) a.chart.timeScale().setVisibleLogicalRange(restored);
      else fit(saved.current?.range ?? range);
    }
    shown.current = { count, coin };
  }, [ready, model, coin]); // eslint-disable-line react-hooks/exhaustive-deps

  function fit(key) {
    const a = api.current;
    if (!a) return;
    const days = CHART_RANGES.find((r) => r.key === key)?.days ?? 0;
    const r = visibleRange(model.candles.length, days);
    if (r) a.chart.timeScale().setVisibleLogicalRange(r);
    else a.chart.timeScale().fitContent();
    a.chart.priceScale("right").applyOptions({ autoScale: true });
  }

  useEffect(() => {
    if (!expanded) return undefined;
    const close = (e) => {
      if (e.key === "Escape") setExpanded(false);
    };
    document.addEventListener("keydown", close);
    return () => document.removeEventListener("keydown", close);
  }, [expanded]);

  const toggle = (key) => {
    track("overview_layer_toggle", { layer: key });
    setOn((o) => {
      const next = { ...o, [key]: !o[key] };
      saveChartView(coin, { layers: next });
      return next;
    });
  };
  const pick = (key) => {
    setRange(key);
    saveChartView(coin, { range: key });
    if (saved.current) saved.current.range = key;
    fit(key);
  };
  const setOpen = (open) => {
    setExpanded(open);
    if (!open) expandButton.current?.focus();
  };
  const offered = CHART_LAYERS.filter((l) => model.available.includes(l.key));

  return (
    <figure className="min-w-0 space-y-2" data-testid={`price-chart-${coin}`} data-candles={model.candles.length}>
      {model.candles.length < 2 ? (
        <p className="py-6 text-center text-sm text-muted">
          Candles unknown: {model.candles.length ? "only today's candle so far" : "the bot has not reported its daily price history (an older bot, or history still loading)"}.
        </p>
      ) : null}
      <div className={clsx("flex flex-wrap items-center justify-between gap-2", model.candles.length < 2 && "hidden")}>
        <div role="group" aria-label={`${coin} chart range`} className="flex flex-wrap gap-1">
          {CHART_RANGES.map((r) => (
            <button key={r.key} type="button" aria-pressed={range === r.key} onClick={() => pick(r.key)} className={clsx(pill, range === r.key ? "border-slate-500 bg-slate-800 text-slate-100" : "border-line text-muted")}>
              {r.key}
            </button>
          ))}
        </div>
        <div className="flex gap-1">
          <button type="button" onClick={() => fit(range)} className={clsx(pill, "border-line text-slate-200")}>
            Reset view
          </button>
          <button ref={expandButton} type="button" aria-pressed={expanded} onClick={() => setOpen(!expanded)} className={clsx(pill, "border-line text-slate-200")}>
            Expand
          </button>
        </div>
      </div>
      <div
        className={clsx(
          "relative overflow-hidden rounded-md border border-line bg-panel",
          expanded ? "fixed inset-0 z-50 rounded-none border-0 pb-[env(safe-area-inset-bottom)] pt-[env(safe-area-inset-top)]" : "h-[clamp(22rem,calc(100dvh-13rem),60rem)]",
          model.candles.length < 2 && "hidden",
        )}
        data-testid="price-chart-frame"
      >
        <div ref={box} role="img" aria-label={text} className="absolute inset-0" />
        {legend ? (
          <div aria-hidden="true" className="pointer-events-none absolute left-2 top-1.5 z-10 font-mono text-[11px] leading-5 text-muted tabular-nums">
            <div className="font-sans text-xs font-semibold text-slate-200">
              {coin} · 1D · {new Date(legend.time * 1000).toISOString().slice(0, 10)}
              {!hover && spot ? ` · now ${formatUSD(spot)}` : ""}
            </div>
            <div>{ohlcWords(legend)}</div>
          </div>
        ) : null}
        {expanded ? (
          <button type="button" onClick={() => setOpen(false)} className={clsx(pill, "absolute right-20 top-2 z-10 border-line bg-panel text-slate-200")}>
            Close (Esc)
          </button>
        ) : null}
      </div>
      <figcaption className="sr-only">{text}</figcaption>
      <BreakoutNote view={view} />
      <div role="group" aria-label={`${coin} chart layers`} className="flex flex-wrap gap-1">
        {offered.map((l) => (
          <button key={l.key} type="button" aria-pressed={!!on[l.key]} onClick={() => toggle(l.key)} className={clsx(pill, on[l.key] ? "border-slate-500 text-slate-200" : "border-line text-muted line-through")}>
            {l.mark ? (
              <span aria-hidden="true" className="text-[10px] leading-none" style={{ color: l.color }}>
                {l.mark}
              </span>
            ) : (
              <span aria-hidden="true" className="inline-block w-4 border-t-2" style={{ borderColor: l.color, borderTopStyle: l.dashed ? "dashed" : "solid" }} />
            )}
            {l.label}
          </button>
        ))}
        <a href="https://www.tradingview.com/" target="_blank" rel="noopener noreferrer" className="ml-auto inline-flex min-h-11 items-center px-1 text-xs text-muted underline underline-offset-2">
          Chart by TradingView
        </a>
      </div>
    </figure>
  );
}
