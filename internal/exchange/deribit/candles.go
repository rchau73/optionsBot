package deribit

import (
	"context"

	"optionsbot/internal/gateway"
	"optionsbot/internal/orders"
)

// CandleSource reads a perpetual's daily candles over any connection: the
// futures hedge's breakout signal reads the mainnet perpetual's, on testnet
// over the public-only connection the GEX manager uses. Read-only, the
// executor's own request (public/get_tradingview_chart_data, low priority).
type CandleSource struct{ ex *orders.Executor }

// NewCandleSource reads candles over gw (connected and closed by the caller).
func NewCandleSource(gw *gateway.Gateway) *CandleSource {
	return &CandleSource{ex: orders.NewExecutor(gw)}
}

// GetDailyCloses is orders.Executor.GetDailyCloses.
func (s *CandleSource) GetDailyCloses(ctx context.Context, instrument string, days int) ([]orders.DailyClose, error) {
	return s.ex.GetDailyCloses(ctx, instrument, days)
}
