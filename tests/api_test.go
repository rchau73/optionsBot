package tests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"optionsbot/internal/api"
	"optionsbot/internal/gateway"
	"optionsbot/internal/orders"
	"optionsbot/internal/risk"
	"optionsbot/internal/strategy"
)

type staticView struct{ v strategy.View }

func (s staticView) View() strategy.View { return s.v }

func getJSON(t *testing.T, h http.Handler, path string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]any
	if rec.Code == http.StatusOK {
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s: content type %q", path, ct)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: invalid JSON: %v", path, err)
		}
	}
	return rec.Code, body
}

func sampleView() strategy.View {
	return strategy.View{
		AsOf: time.Now(), StrategyID: "short-strangle", Underlying: "BTC", Environment: "testnet",
		Market:        orders.MarketSnapshot{Spot: 100000, DVOL: 55},
		FlipBufferPct: 2.88,
		Risk: strategy.RiskView{Status: risk.Status{LimitIMPct: 35, MaxMMPct: 35, Frozen: true, Pending: []risk.Pending{{Rule: "dvol_band", Days: 1, Need: 2}}},
			IMPct: 12, MMPct: 8, Unit: "USD"},
		Strangles: []strategy.StrangleView{{
			ID: "st-1", Slot: orders.SlotRef{DTE: 45, Delta: 0.16},
			Legs: []strategy.LegView{
				{Instrument: "BTC-X-110000-C", OptionType: "call", Strike: 110000, Qty: 0.1},
				{Instrument: "BTC-X-90000-P", OptionType: "put", Strike: 90000, Qty: 0.1},
			},
		}},
		Pending:  []strategy.PendingView{{ID: "ps-1"}},
		HeldLegs: []strategy.HeldLegView{{StrangleID: "st-2", Missing: "put", Rule: strategy.HoldRegimeSide, LiveFlip: 98000}},
		PnL:      []strategy.PnLView{{Realised: 0.001, Total: 0.001}},
	}
}

func TestAPI_StatusNamesItsDeployment(t *testing.T) {
	logger := orders.NewWriterLogger(io.Discard, 0)
	h := api.New(staticView{sampleView()}, logger, api.WithDeployment("stable", "v0.1.0")).Handler()
	if _, body := getJSON(t, h, "/api/status"); body["deployment"] != "stable" || body["version"] != "v0.1.0" {
		t.Errorf("deployment = %v, version = %v", body["deployment"], body["version"])
	}
	// Run by hand (no envctl.sh): both empty, never missing.
	h = api.New(staticView{sampleView()}, logger).Handler()
	if _, body := getJSON(t, h, "/api/status"); body["deployment"] != "" || body["version"] != "" {
		t.Errorf("by hand: deployment = %v, version = %v", body["deployment"], body["version"])
	}
}

// Scenario: no DVOL for SOL (#1027) — /api/status names the volatility
// reading behind market.dvol: DVOL for BTC and ETH, the chain's 30-day ATM IV
// for SOL and XRP (marketdata.VolSource), so the assistant calls it by name.
func TestAPI_StatusNamesItsVolSource(t *testing.T) {
	for coin, want := range map[string]string{"BTC": "DVOL", "ETH": "DVOL", "SOL": "chain ATM IV 30d", "XRP": "chain ATM IV 30d"} {
		v := sampleView()
		v.Underlying = coin
		_, body := getJSON(t, api.New(staticView{v}, orders.NewWriterLogger(io.Discard, 0)).Handler(), "/api/status")
		if body["vol_source"] != want {
			t.Errorf("%s: vol_source = %v, want %q", coin, body["vol_source"], want)
		}
	}
}

func TestAPI_StatusSummarisesTheBot(t *testing.T) {
	logger := orders.NewWriterLogger(io.Discard, 0)
	logger.LogSkipped("no_expiry", orders.EventContext{})
	h := api.New(staticView{sampleView()}, logger).Handler()

	code, body := getJSON(t, h, "/api/status")
	if code != http.StatusOK {
		t.Fatalf("status code %d", code)
	}
	if body["strategy_id"] != "short-strangle" || body["environment"] != "testnet" ||
		body["open_strangles"].(float64) != 1 || body["open_legs"].(float64) != 2 || body["pending"].(float64) != 1 {
		t.Errorf("status = %v", body)
	}
	if body["event_counts"].(map[string]any)["skipped"].(float64) != 1 {
		t.Errorf("event counts = %v", body["event_counts"])
	}
	if body["market"].(map[string]any)["dvol"].(float64) != 55 {
		t.Errorf("market = %v", body["market"])
	}
	if b, ok := body["flip_buffer_pct"].(float64); !ok || b != 2.88 { // the monitor's flip ±1σ band
		t.Errorf("flip_buffer_pct = %v", body["flip_buffer_pct"])
	}
	if h, ok := body["held_legs"].([]any); !ok || len(h) != 1 || h[0].(map[string]any)["rule"] != "regime_side" { // the Missing legs panel
		t.Errorf("held_legs = %v", body["held_legs"])
	}
	rk := body["risk"].(map[string]any)
	st := rk["status"].(map[string]any)
	if st["limit_im_pct"].(float64) != 35 || st["frozen"] != true || len(st["pending"].([]any)) != 1 || rk["im_pct"].(float64) != 12 {
		t.Errorf("risk = %v", rk)
	}
}

type fixedConn struct{ s gateway.ConnStats }

func (f fixedConn) ConnStats() gateway.ConnStats { return f.s }

// Scenario: a drop is visible — /api/status shows reconnects_today and
// last_drop_at per gateway (#87).
func TestAPI_StatusShowsConnectionDrops(t *testing.T) {
	drop := time.Date(2026, 10, 14, 11, 53, 0, 0, time.UTC)
	var tr gateway.ConnTracker
	tr.Drop(drop, "websocket: close 1006 (abnormal closure)")
	tr.Reconnect(drop.Add(2 * time.Second))
	h := api.New(staticView{sampleView()}, orders.NewWriterLogger(io.Discard, 0),
		api.WithConnection("trading", fixedConn{tr.Stats(drop.Add(time.Minute))}),
		api.WithConnection("mainnet-public", fixedConn{gateway.ConnStats{Day: "2026-10-14"}}),
	).Handler()

	_, body := getJSON(t, h, "/api/status")
	conns, ok := body["connections"].(map[string]any)
	if !ok || len(conns) != 2 {
		t.Fatalf("connections = %v", body["connections"])
	}
	tc := conns["trading"].(map[string]any)
	if tc["reconnects_today"].(float64) != 1 || tc["drops_today"].(float64) != 1 {
		t.Errorf("trading counts = %v", tc)
	}
	if tc["last_drop_at"] != "2026-10-14T11:53:00Z" || tc["last_drop_reason"] == "" {
		t.Errorf("trading last drop = %v (%v)", tc["last_drop_at"], tc["last_drop_reason"])
	}
	// The window the counts cover (#966): a tracker never started covers the UTC day.
	if tc["counting_since"] != "2026-10-14T00:00:00Z" {
		t.Errorf("trading counting_since = %v, want the UTC midnight", tc["counting_since"])
	}
	if pc := conns["mainnet-public"].(map[string]any); pc["last_drop_at"] != nil || pc["reconnects_today"].(float64) != 0 {
		t.Errorf("a gateway that never dropped shows null and 0: %v", pc)
	}

	// Without gateways wired (monitor demo, tests) the field is {} not null.
	_, body = getJSON(t, api.New(staticView{sampleView()}, orders.NewWriterLogger(io.Discard, 0)).Handler(), "/api/status")
	if c, ok := body["connections"].(map[string]any); !ok || len(c) != 0 {
		t.Errorf("no gateways: connections = %v", body["connections"])
	}
}

func TestAPI_PositionsOrdersPnL(t *testing.T) {
	h := api.New(staticView{sampleView()}, orders.NewWriterLogger(io.Discard, 0)).Handler()

	_, pos := getJSON(t, h, "/api/positions")
	legs := pos["strangles"].([]any)[0].(map[string]any)["legs"].([]any)
	if len(legs) != 2 || legs[0].(map[string]any)["strike"].(float64) != 110000 {
		t.Errorf("positions = %v", pos)
	}
	_, ord := getJSON(t, h, "/api/orders")
	if len(ord["pending"].([]any)) != 1 {
		t.Errorf("orders = %v", ord)
	}
	_, pnl := getJSON(t, h, "/api/pnl")
	if pnl["spot"].(float64) != 100000 || len(pnl["pnl"].([]any)) != 1 {
		t.Errorf("pnl = %v", pnl)
	}
	if code, _ := getJSON(t, h, "/api/health"); code != http.StatusOK {
		t.Error("health should be OK")
	}
}

func TestAPI_EmptyBotReturnsEmptyLists(t *testing.T) {
	h := api.New(staticView{strategy.View{Strangles: []strategy.StrangleView{}, Pending: []strategy.PendingView{}}},
		orders.NewWriterLogger(io.Discard, 0)).Handler()

	_, pos := getJSON(t, h, "/api/positions")
	if l, ok := pos["strangles"].([]any); !ok || len(l) != 0 {
		t.Errorf("empty positions must be [] not null: %v", pos["strangles"])
	}
	_, ev := getJSON(t, h, "/api/events")
	if l, ok := ev["events"].([]any); !ok || len(l) != 0 {
		t.Errorf("no events must be []: %v", ev["events"])
	}
}

func TestAPI_EventsSinceAndLimit(t *testing.T) {
	logger := orders.NewWriterLogger(io.Discard, 0)
	for i := 0; i < 5; i++ {
		logger.LogSkipped("no_expiry", orders.EventContext{})
	}
	h := api.New(staticView{sampleView()}, logger).Handler()

	_, all := getJSON(t, h, "/api/events")
	events := all["events"].([]any)
	if len(events) != 5 {
		t.Fatalf("want 5 events, got %d", len(events))
	}
	last := events[4].(map[string]any)
	if last["seq"].(float64) != 5 || last["event"] != "skipped" || last["data"].(map[string]any)["skip_reason"] != "no_expiry" {
		t.Errorf("event = %v", last)
	}

	_, newer := getJSON(t, h, "/api/events?since=3")
	if n := len(newer["events"].([]any)); n != 2 {
		t.Errorf("since=3 → %d events, want 2", n)
	}
	_, limited := getJSON(t, h, "/api/events?limit=2")
	first := limited["events"].([]any)[0].(map[string]any)
	if len(limited["events"].([]any)) != 2 || first["seq"].(float64) != 4 {
		t.Errorf("limit keeps the newest events, got %v", limited["events"])
	}

	for _, bad := range []string{"/api/events?since=-1", "/api/events?since=x", "/api/events?limit=0"} {
		if code, _ := getJSON(t, h, bad); code != http.StatusBadRequest {
			t.Errorf("%s → %d, want 400", bad, code)
		}
	}
}

func TestAPI_IsReadOnly(t *testing.T) {
	h := api.New(staticView{sampleView()}, orders.NewWriterLogger(io.Discard, 0)).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/status", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST → %d, want 405", rec.Code)
	}
}

func TestRecentEvents_RingKeepsTheNewest(t *testing.T) {
	logger := orders.NewWriterLogger(io.Discard, 0)
	for i := 0; i < 600; i++ { // ring holds 500
		logger.LogSkipped("x", orders.EventContext{})
	}
	events := logger.Recent(0, 1000)
	if len(events) != 500 || events[0].Seq != 101 || events[499].Seq != 600 {
		t.Errorf("ring: %d events, first %d last %d", len(events), events[0].Seq, events[len(events)-1].Seq)
	}
	if logger.EventCounts()["skipped"] != 600 {
		t.Errorf("counts must cover all events since start: %v", logger.EventCounts())
	}
}

// The API reads live strategy state while the decision loop trades; under
// -race this proves the view is built without data races.
func TestAPI_LiveStrategyUnderConcurrentPolling(t *testing.T) {
	f := newStrategyFixture(t)
	f.withOpenInterest()
	f.withOpenStrangle(0.1, 0.02)
	f.logger = orders.NewWriterLogger(io.Discard, 0.05)
	f.startRun()
	h := api.New(f.strat, f.logger).Handler()

	eventually(t, 2*time.Second, "positions visible", func() bool {
		_, body := getJSON(t, h, "/api/positions")
		st, _ := body["strangles"].([]any)
		return len(st) == 1
	})

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				for _, p := range []string{"/api/status", "/api/positions", "/api/orders", "/api/pnl", "/api/events"} {
					rec := httptest.NewRecorder()
					h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
					if rec.Code != http.StatusOK {
						t.Errorf("%s → %d", p, rec.Code)
						return
					}
				}
			}
		}()
	}
	f.market.setQuote(f.call, 0.004, 0.006) // trigger a take-profit roll while polling
	wg.Wait()

	_, status := getJSON(t, h, "/api/status")
	if status["loop_at"] == "0001-01-01T00:00:00Z" {
		t.Error("loop_at should advance as the loop publishes")
	}
	_, pos := getJSON(t, h, "/api/positions")
	leg := pos["strangles"].([]any)[0].(map[string]any)["legs"].([]any)[0].(map[string]any)
	for _, k := range []string{"strike", "dte", "qty", "mark", "unrealised_pnl", "stop_loss_mark", "moneyness", "greeks"} {
		if _, ok := leg[k]; !ok {
			t.Errorf("leg missing %s: %v", k, leg)
		}
	}
	_, ev := getJSON(t, h, "/api/events")
	if len(ev["events"].([]any)) == 0 {
		t.Error("journal events should be visible")
	}
}

// The monitor prices legs from the latest ticker, not from the copy the
// decision loop stores once per cycle, so marks, greeks and unrealised P&L
// move every poll even with a long eval_interval_ms.
func TestView_LegsFollowTheMarketBetweenCycles(t *testing.T) {
	f := newStrategyFixture(t)
	f.cfg.EvalIntervalMS = 10_000 // no decision cycle during this test
	f.withOpenStrangle(0.1, 0.02)
	f.startRun()
	eventually(t, 2*time.Second, "positions loaded", func() bool { return len(f.strat.View().Strangles) == 1 })

	f.market.setQuote(f.call, 0.029, 0.031) // call mid 0.02 → 0.03, between cycles
	f.market.mu.Lock()
	f.market.instruments[f.call].Greeks.Delta = 0.25
	f.market.instruments[f.call].UpdatedAt = time.Now()
	f.market.mu.Unlock()

	v := f.strat.View()
	var call strategy.LegView
	for _, l := range v.Strangles[0].Legs {
		if l.Instrument == f.call {
			call = l
		}
	}
	if call.Mark != 0.03 || call.Bid != 0.029 || call.Ask != 0.031 || call.MarkSource != "live" {
		t.Fatalf("call should show the live quote: %+v", call)
	}
	if call.Greeks.Delta != 0.25 {
		t.Errorf("greeks should be live, delta = %v", call.Greeks.Delta)
	}
	// premium 0.02 × 0.1 = 0.002; mark 0.03 × 0.1 = 0.003 → unrealised −0.001.
	if !near(call.UnrealisedPnL, -0.001, 1e-12) || !near(call.ROIPct, -50, 1e-9) {
		t.Errorf("unrealised = %v, roi = %v", call.UnrealisedPnL, call.ROIPct)
	}
	total := v.PnL[len(v.PnL)-1]
	if !near(total.Unrealised, -0.001, 1e-12) { // the put is flat at 0.02
		t.Errorf("total unrealised should use live marks: %v", total.Unrealised)
	}
	if !near(v.Greeks.NetDelta, -(0.25*0.1)+(-0.16*-0.1), 1e-12) {
		t.Errorf("net delta should use live greeks: %v", v.Greeks.NetDelta)
	}
}

func TestView_LegWithoutLiveTickerIsMarkedLastCycle(t *testing.T) {
	f := newStrategyFixture(t)
	f.withOpenStrangle(0.1, 0.02)
	f.startRun()
	eventually(t, 2*time.Second, "positions loaded", func() bool { return len(f.strat.View().Strangles) == 1 })

	f.market.mu.Lock()
	delete(f.market.instruments, f.put) // e.g. an expiry the bot is not subscribed to
	f.market.mu.Unlock()

	for _, l := range f.strat.View().Strangles[0].Legs {
		if l.Instrument == f.put && (l.MarkSource != "last_cycle" || l.Mark == 0) {
			t.Errorf("a leg without live data must say so and keep its last mark: %+v", l)
		}
	}
}

// Each leg carries its side, so long legs (future iron-condor wings) are
// told apart from shorts in the monitor.
func TestView_LegsCarryTheirSide(t *testing.T) {
	f := newStrategyFixture(t)
	f.withOpenStrangle(0.1, 0.02)
	f.startRun()
	eventually(t, 2*time.Second, "positions loaded", func() bool { return len(f.strat.View().Strangles) == 1 })
	for _, l := range f.strat.View().Strangles[0].Legs {
		if l.Side != orders.DirectionSell {
			t.Errorf("%s side = %q, want sell (reconciled from the exchange's direction)", l.Instrument, l.Side)
		}
	}
	if p := f.position(f.call); p == nil || p.Side != orders.DirectionSell {
		t.Errorf("reconcile must keep the exchange's direction: %+v", p)
	}
}

// The monitor shows when a working order times out (cancelled, fills booked):
// the view carries submitted_at + order_fill_timeout_sec.
func TestView_PendingOrderCarriesItsTimeout(t *testing.T) {
	f := newStrategyFixture(t)
	f.startRun()
	eventually(t, 2*time.Second, "entry pending", func() bool { return len(f.strat.View().Pending) == 1 })
	p := f.strat.View().Pending[0]
	if want := p.SubmittedAt.Add(60 * time.Second); !p.TimeoutAt.Equal(want) {
		t.Errorf("timeout_at = %v, want submitted_at + 60 s = %v", p.TimeoutAt, want)
	}
}
