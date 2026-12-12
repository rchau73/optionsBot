// The breakout hedge of the content state "overview-price-chart" (#1072),
// answered in the browser for the demo's BTC bot: no demo scenario runs the
// breakout method (cmd/monitor-demo's "hedged" is the delta method), and the
// Overview's price chart draws its levels, arrows and labels only for it.
// The signals sit on the demo's own daily candles (the last 60 days and
// today), counted back from the day the run opens the page. Made-up levels
// near the demo's BTC price; nothing here is a real position or account.

const DAY_MS = 86_400_000;

/** cmd/monitor-demo's BTC price at the start (linear.go demoSpots). */
export const FIXTURE_SPOT = 100_000;

/**
 * The signals, oldest first: how many UTC days before today, the side and
 * event the bot reports, its starting stop, which side of the candle its
 * marker sits on, and the label the chart draws for it (lib/priceChart.js
 * signalMarker; __tests__/phone-states.test.js keeps the two equal).
 */
export const CHART_SIGNALS = [
  { days_ago: 48, side: 1, event: "open", price: 97_400, stop: 93_000, position: "belowBar", label: "Long · stop 93.0k" },
  { days_ago: 41, side: -1, event: "flip", price: 99_100, stop: 104_000, position: "aboveBar", label: "Short · stop 104k" },
  { days_ago: 39, side: 1, event: "emergency", price: 101_600, stop: 95_000, position: "belowBar", label: "Stop · Long · stop 95.0k" },
  { days_ago: 24, side: 0, event: "stop", price: 98_200, stop: 0, position: "aboveBar", label: "Stop" },
  { days_ago: 9, side: 1, event: "open", price: 98_500, stop: 96_000, position: "belowBar", label: "Long · stop 96.0k" },
];

/** The UTC day `n` days before `now`, at 00:00, as the bot writes it. */
export function dayBefore(now, n) {
  return new Date(Math.floor(now / DAY_MS) * DAY_MS - n * DAY_MS).toISOString();
}

/** GET /api/bots/btc/hedge's answer: the breakout hedge long since the last signal, its candles read just now. */
export function breakoutHedge(now = Date.now()) {
  const at = new Date(now).toISOString();
  const last = CHART_SIGNALS[CHART_SIGNALS.length - 1];
  return {
    hedge: {
      available: true,
      enabled: true,
      method: "breakout",
      testnet: true,
      underlying: "BTC",
      instrument: "BTC-PERPETUAL",
      perp_usd: 5_000,
      perp_avg_price: last.price,
      perp_mark_price: FIXTURE_SPOT,
      perp_as_of: at,
      perp_delta_coin: 0.05,
      options_delta_coin: -0.03,
      net_delta_coin: 0.02,
      band_coin: 0.05,
      breakout_read_at: at,
      breakout: {
        days: 60,
        side: last.side,
        since: dayBefore(now, last.days_ago),
        live: false,
        entry_price: last.price,
        emergency_price: 92_000,
        resistance: 104_500,
        support: 96_200,
        signals: CHART_SIGNALS.map((s) => ({ date: dayBefore(now, s.days_ago), side: s.side, event: s.event, price: s.price, stop: s.stop })),
      },
    },
  };
}
