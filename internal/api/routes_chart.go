package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"optionsbot/internal/hedge"
	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

// GET /api/chart: what the Overview's price chart needs beyond /api/status,
// read once when the chart opens and every few minutes, never every second:
// a year of daily candles to scroll back through and the futures hedge's own
// perpetual trades, drawn as markers beside the breakout signals.

// ChartSource is the strategy's daily candles (strategy.Strategy).
type ChartSource interface {
	ChartCandles(ctx context.Context) ([]strategy.Candle, error)
}

// WithChart serves GET /api/chart.
func WithChart(c ChartSource) Option { return func(s *Server) { s.chart = c } }

// chartReadWait bounds the day's one exchange read of the candles.
const chartReadWait = 15 * time.Second

// ChartHedgeTrade is one perpetual trade of the futures hedge on the chart.
type ChartHedgeTrade struct {
	At        time.Time `json:"at"`
	Side      string    `json:"side"` // buy | sell
	FilledUSD float64   `json:"filled_usd"`
	Price     float64   `json:"price"`
	Change    string    `json:"change"` // hedge_fill | hedge_closed
}

func (s *Server) routesChart(mux *http.ServeMux) {
	if s.chart == nil {
		return
	}
	mux.HandleFunc("GET /api/chart", s.chartData)
}

func (s *Server) chartData(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), chartReadWait)
	defer cancel()
	out := map[string]any{"as_of": time.Now(), "days": strategy.ChartDays, "candles": []strategy.Candle{}, "hedge_trades": ChartHedgeTrades(s.perpFills())}
	candles, err := s.chart.ChartCandles(ctx)
	if err != nil {
		slog.Warn("monitor API: chart candles unreadable", "err", err)
		out["candles_error"] = "the daily candles cannot be read from the exchange now"
	} else {
		out["candles"] = candles
	}
	writeJSON(w, out)
}

func (s *Server) perpFills() []orders.PerpFill {
	if src, ok := s.events.(PerpFillSource); ok {
		return src.PerpFills()
	}
	return nil
}

// ChartHedgeTrades is the journal's perpetual trades as the chart draws
// them, oldest first; a line that moved nothing is left out.
func ChartHedgeTrades(fills []orders.PerpFill) []ChartHedgeTrade {
	out := make([]ChartHedgeTrade, 0, len(fills))
	for _, f := range fills {
		// Only the breakout method's trades: the chart draws its signals, and
		// the delta method's small re-hedges (Nov 2026) buried them (the product owner, 2026-12-11).
		if f.FilledUSD <= 0 || f.Price <= 0 || f.Method != hedge.MethodBreakout {
			continue
		}
		out = append(out, ChartHedgeTrade{At: f.At, Side: f.Side, FilledUSD: f.FilledUSD, Price: f.Price, Change: f.Change})
	}
	return out
}
