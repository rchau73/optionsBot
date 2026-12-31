package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/api"
	"optionsbot/internal/hedge"
	"optionsbot/internal/marketdata"
	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

type chartStub struct {
	candles []strategy.Candle
	err     error
}

func (c chartStub) ChartCandles(context.Context) ([]strategy.Candle, error) { return c.candles, c.err }

func getChart(t *testing.T, h http.Handler) map[string]json.RawMessage {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/chart", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The chart's year of candles and the hedge's own perpetual trades: a line
// that moved nothing is not a trade.
func TestAPIChart_CandlesAndHedgeTrades(t *testing.T) {
	var b strings.Builder
	l := orders.NewWriterLogger(&b, 0)
	at := time.Date(2026, 12, 9, 3, 23, 0, 0, time.UTC)
	l.LogHedge(orders.HedgeRecord{Timestamp: at, Change: orders.HedgeFill, Side: "sell", AmountUSD: 11670}) // an IOC with no match
	l.LogHedge(orders.HedgeRecord{Timestamp: at, Change: orders.HedgeFill, Side: "sell", AmountUSD: 11640, FilledUSD: 11640, Price: 46939.5, Method: hedge.MethodBreakout})
	// The delta method's re-hedges are left out: the chart draws the breakout's
	// trades only — one tagged, one from before the tag (read from its detail).
	l.LogHedge(orders.HedgeRecord{Timestamp: at.Add(-time.Hour), Change: orders.HedgeFill, Side: "buy", FilledUSD: 2000, Price: 47000, Method: hedge.MethodDelta})
	l.LogHedge(orders.HedgeRecord{Timestamp: at.Add(-2 * time.Hour), Change: orders.HedgeClosed, Side: "sell", FilledUSD: 2250, Price: 59373, Detail: "futures hedge stands down: the book holds calls only"})
	candles := []strategy.Candle{{Date: "2026-12-08", Open: 1, High: 2, Low: 1, Close: 2}}
	out := getChart(t, api.New(staticView{summaryView(at)}, l, api.WithChart(chartStub{candles: candles})).Handler())

	var got []strategy.Candle
	if err := json.Unmarshal(out["candles"], &got); err != nil || len(got) != 1 || got[0] != candles[0] {
		t.Errorf("candles %s (%v)", out["candles"], err)
	}
	var trades []api.ChartHedgeTrade
	if err := json.Unmarshal(out["hedge_trades"], &trades); err != nil || len(trades) != 1 {
		t.Fatalf("trades %s (%v)", out["hedge_trades"], err)
	}
	if tr := trades[0]; tr.Side != "sell" || tr.FilledUSD != 11640 || tr.Price != 46939.5 || tr.Change != orders.HedgeFill || !tr.At.Equal(at) {
		t.Errorf("trade %+v", tr)
	}
	if string(out["days"]) != "365" {
		t.Errorf("days %s", out["days"])
	}
}

// Candles that cannot be read say so; the trades are still served.
func TestAPIChart_UnreadableCandles(t *testing.T) {
	var b strings.Builder
	l := orders.NewWriterLogger(&b, 0)
	now := time.Date(2026, 12, 9, 3, 23, 0, 0, time.UTC)
	out := getChart(t, api.New(staticView{summaryView(now)}, l, api.WithChart(chartStub{err: errors.New("timeout")})).Handler())
	if string(out["candles"]) != "[]" || out["candles_error"] == nil || string(out["hedge_trades"]) != "[]" {
		t.Errorf("out %s %s %s", out["candles"], out["candles_error"], out["hedge_trades"])
	}
}

// No chart source, no route.
func TestAPIChart_OffWithoutSource(t *testing.T) {
	var b strings.Builder
	rec := httptest.NewRecorder()
	api.New(staticView{summaryView(time.Now())}, orders.NewWriterLogger(&b, 0)).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/chart", nil))
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status %d", rec.Code)
	}
}

// The chart's candles: completed days only (today is the view's live
// candle), at most a year, oldest first.
func TestChartCandlesOf_CompletedDaysUpToAYear(t *testing.T) {
	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	var rows []orders.DailyClose
	for d := 400; d >= 0; d-- {
		day := today.AddDate(0, 0, -d)
		rows = append(rows, orders.DailyClose{Date: day, Open: 100, High: 110, Low: 90, Close: 105})
	}
	got := strategy.ChartCandlesOf(rows, today)
	if len(got) != strategy.ChartDays {
		t.Fatalf("%d candles", len(got))
	}
	if got[len(got)-1].Date != "2026-12-10" || got[0].Date != today.AddDate(0, 0, -strategy.ChartDays).Format(time.DateOnly) {
		t.Errorf("first %s last %s", got[0].Date, got[len(got)-1].Date)
	}
}

// The chart reads the exchange once per UTC day: a second request is served
// from that read, and an error with nothing read yet is passed on.
//
// The Strategy is built, not run: Run reads the same exchange's daily closes
// for the gamma history, on its own goroutine, and the count below is the
// chart's alone (counting around Run's read was flaky in CI, #1064, #1091).
func TestStrategyChartCandles_OneReadPerDay(t *testing.T) {
	f := newStrategyFixture(t)
	f.strat = strategy.New(f.cfg, strategy.Deps{
		Market: f.market, Exchange: f.exch, State: f.state, Journal: f.journal, Hedge: nopHedge{}, GEX: f.gex, OI: f.oi, Regimes: f.regimes,
	})
	if _, err := f.strat.ChartCandles(context.Background()); err == nil {
		t.Fatal("no history: want the exchange's error")
	}
	yesterday := marketdata.TradingDay(time.Now()).AddDate(0, 0, -1)
	f.exch.mu.Lock()
	f.exch.dailyCloses = []orders.DailyClose{{Date: yesterday, Open: 1, High: 2, Low: 1, Close: 2}}
	f.exch.dailyClosesFor = nil
	f.exch.mu.Unlock()
	for range 2 {
		got, err := f.strat.ChartCandles(context.Background())
		if err != nil || len(got) != 1 || got[0].Date != yesterday.Format(time.DateOnly) {
			t.Fatalf("candles %+v (%v)", got, err)
		}
	}
	f.exch.mu.Lock()
	defer f.exch.mu.Unlock()
	if len(f.exch.dailyClosesFor) != 1 {
		t.Errorf("exchange read %d times, want once", len(f.exch.dailyClosesFor))
	}
}

// With a mainnet candle reader wired (testnet), the chart draws its candles,
// the breakout signal's market, not the trading exchange's.
func TestStrategyChartCandles_FromTheSignalsSource(t *testing.T) {
	f := newStrategyFixture(t)
	yesterday := marketdata.TradingDay(time.Now()).AddDate(0, 0, -1)
	f.candles = fakeCandles{days: []orders.DailyClose{{Date: yesterday, Open: 60000, High: 60697, Low: 59000, Close: 60641.5}}}
	f.startRun()
	f.exch.mu.Lock()
	f.exch.dailyCloses = []orders.DailyClose{{Date: yesterday, Open: 60000, High: 62183.5, Low: 59000, Close: 60642.5}}
	f.exch.mu.Unlock()
	got, err := f.strat.ChartCandles(context.Background())
	if err != nil || len(got) != 1 || got[0].High != 60697 {
		t.Fatalf("want the mainnet candle (high 60,697), got %+v (%v)", got, err)
	}
}
