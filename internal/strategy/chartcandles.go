package strategy

import (
	"context"
	"sync"
	"time"

	"optionsbot/internal/marketdata"
	"optionsbot/internal/orders"
)

// ChartDays is how many completed daily candles GET /api/chart serves for
// the Overview's price chart: a year to scroll back through, beside the
// CandleDays the view publishes every cycle (the monitor merges the two).
const ChartDays = 365

// chartCache holds the chart's candles for one trading day: the exchange is read
// at most once a day per bot, on the first request.
type chartCache struct {
	mu      sync.Mutex
	day     time.Time
	candles []Candle
}

// ChartCandles is the perpetual's last ChartDays completed daily candles,
// oldest first, from the breakout signal's source (candleSource: the mainnet
// perpetual on testnet, the market the hedge's lines and signals are drawn
// from; the product owner, 2026-12-11), read once per trading day (today's live candle
// is the view's), on the trading day (marketdata.TradingDay). A failed read serves the last day's candles when there are
// any, else the error.
func (s *Strategy) ChartCandles(ctx context.Context) ([]Candle, error) {
	today := marketdata.TradingDay(time.Now())
	s.chart.mu.Lock()
	defer s.chart.mu.Unlock()
	if s.chart.candles != nil && s.chart.day.Equal(today) {
		return s.chart.candles, nil
	}
	rows, err := s.candleSource().GetDailyCloses(ctx, s.suggestedHedgeInst(), ChartDays+1)
	if err != nil {
		if s.chart.candles != nil {
			return s.chart.candles, nil
		}
		return nil, err
	}
	s.chart.candles = ChartCandlesOf(rows, today)
	s.chart.day = today
	return s.chart.candles, nil
}

// ChartCandlesOf is rows' completed days before today (a trading day's name)
// as candles, pure: at most ChartDays, oldest first (today's open candle is
// left out).
func ChartCandlesOf(rows []orders.DailyClose, today time.Time) []Candle {
	done := make([]orders.DailyClose, 0, len(rows))
	for _, r := range rows {
		if r.Date.UTC().Truncate(24 * time.Hour).Before(today) {
			done = append(done, r)
		}
	}
	out := CandlesOf(done, orders.DailyClose{}, ChartDays)
	if len(out) > ChartDays {
		out = out[len(out)-ChartDays:]
	}
	return out
}
