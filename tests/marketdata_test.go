package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/exchange/deribit"
	"optionsbot/internal/gateway"
	"optionsbot/internal/marketdata"
)

// ── Fake gateway for the market-data manager ─────────────────────────────────

// feedCall is one request the fake gateway received.
type feedCall struct {
	method   string
	params   any
	priority int
}

type fakeFeedGateway struct {
	mu         sync.Mutex
	results    map[string]string // method → raw JSON result
	errs       map[string]error
	calls      []feedCall
	subscribed []string
	notify     chan gateway.JSONRPCResponse
}

func newFakeFeedGateway() *fakeFeedGateway {
	return &fakeFeedGateway{
		results: map[string]string{},
		errs:    map[string]error{},
		notify:  make(chan gateway.JSONRPCResponse, 16),
	}
}

func (g *fakeFeedGateway) Call(_ context.Context, method string, params any, priority int) (gateway.JSONRPCResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, feedCall{method, params, priority})
	if err := g.errs[method]; err != nil {
		return gateway.JSONRPCResponse{}, err
	}
	return gateway.JSONRPCResponse{Result: json.RawMessage(g.results[method])}, nil
}

func (g *fakeFeedGateway) Subscribe(_ context.Context, channels []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.subscribed = append(g.subscribed, channels...)
	return nil
}

func (g *fakeFeedGateway) Notifications() <-chan gateway.JSONRPCResponse { return g.notify }

func (g *fakeFeedGateway) push(channel, data string) {
	g.notify <- gateway.JSONRPCResponse{Method: "subscription",
		Params: &gateway.Notification{Channel: channel, Data: json.RawMessage(data)}}
}

func (g *fakeFeedGateway) subscriptions() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.subscribed...)
}

// instrumentsJSON builds a public/get_instruments result: one call and one
// put per expiry, each expiry `dte` days from now.
func instrumentsJSON(now time.Time, dtes ...int) string {
	var rows []string
	for _, d := range dtes {
		exp := now.Add(time.Duration(d) * 24 * time.Hour).UnixMilli()
		for _, typ := range []string{"call", "put"} {
			rows = append(rows, fmt.Sprintf(
				`{"instrument_name":"BTC-D%d-%s","strike":100000,"expiration_timestamp":%d,"option_type":"%s","tick_size":0.0001,"min_trade_amount":0.1,"tick_size_steps":[{"above_price":0.005,"tick_size":0.0005}]}`,
				d, strings.ToUpper(typ[:1]), exp, typ))
		}
	}
	return "[" + strings.Join(rows, ",") + "]"
}

func newMarketCfg() *config.Config {
	return &config.Config{
		Underlying:         "BTC",
		DTEDeltaMatrix:     []config.DTEDeltaEntry{{DTE: 25, Deltas: []float64{0.16}}},
		RolloutDTE:         19,
		MaxDTEDeviation:    10,
		IVPercentileWindow: 30,
	}
}

// newFeedManager wires a manager the way main does.
func newFeedManager(cfg *config.Config, gw *fakeFeedGateway) *marketdata.Manager {
	return marketdata.New(cfg, gw, deribit.NewChainSource(gw))
}

func startManager(t *testing.T, gw *fakeFeedGateway) *marketdata.Manager {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m := newFeedManager(newMarketCfg(), gw)
	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return m
}

// ── Manager ──────────────────────────────────────────────────────────────────

func TestMarketData_SubscribesOnlyToTradableExpiries(t *testing.T) {
	gw := newFakeFeedGateway()
	// 17 DTE is inside 25±10 but at/below rollout_dte 19, so the strategy
	// would never pick it; 24 is the expiry SelectExpiry chooses.
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 17, 24, 80, 110, 140, 170)
	m := startManager(t, gw)

	subs := strings.Join(gw.subscriptions(), " ")
	for _, want := range []string{"deribit_volatility_index.btc_usd", "deribit_price_index.btc_usd", "ticker.BTC-D24-C.100ms"} {
		if !strings.Contains(subs, want) {
			t.Errorf("missing subscription %s in %s", want, subs)
		}
	}
	if strings.Contains(subs, "BTC-D17-") {
		t.Error("an expiry inside the rollout window must not be subscribed")
	}
	// Three expiries beyond the largest target are kept for rollouts.
	for _, d := range []int{80, 110, 140} {
		if !strings.Contains(subs, fmt.Sprintf("BTC-D%d-C", d)) {
			t.Errorf("rollout expiry %d DTE not subscribed", d)
		}
	}
	if strings.Contains(subs, "BTC-D170-") {
		t.Error("only three rollout expiries should be subscribed")
	}

	inst, ok := m.GetInstrument("BTC-D24-C")
	if !ok || inst.MinTradeAmount != 0.1 || len(inst.TickSizeSteps) != 1 {
		t.Fatalf("instrument not loaded correctly: %+v", inst)
	}
	if got := inst.EffectiveTick(0.01); got != 0.0005 {
		t.Errorf("tick above 0.005 should be 0.0005, got %v", got)
	}
	if len(m.AllInstruments()) != 12 {
		t.Errorf("all 12 instruments should be tracked, got %d", len(m.AllInstruments()))
	}
}

func TestMarketData_AppliesTickerIndexAndDVOLPushes(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 24)
	m := startManager(t, gw)

	gw.push("deribit_price_index.btc_usd", `{"index_name":"btc_usd","price":101234.5}`)
	gw.push("ticker.BTC-D24-C.100ms", `{"instrument_name":"BTC-D24-C","best_bid_price":0.019,"best_ask_price":0.021,"mark_price":0.02,"underlying_price":101000,"mark_iv":55,"greeks":{"delta":0.16,"gamma":0.00001,"theta":-12,"vega":40,"rho":1}}`)
	gw.push("deribit_volatility_index.btc_usd", `{"volatility":55.5,"index_name":"btc_usd"}`)

	eventually(t, time.Second, "pushes applied", func() bool {
		inst, _ := m.GetInstrument("BTC-D24-C")
		return m.UnderlyingPrice() == 101234.5 && inst.Mid == 0.02 && m.DVOL() == 55.5
	})
	inst, _ := m.GetInstrument("BTC-D24-C")
	if inst.Greeks.Delta != 0.16 || inst.Greeks.IV != 0.55 || inst.UpdatedAt.IsZero() {
		t.Errorf("ticker fields not applied: %+v", inst)
	}

	// A snapshot is a copy: changing it must not touch the manager.
	inst.Mid = 99
	if again, _ := m.GetInstrument("BTC-D24-C"); again.Mid != 0.02 {
		t.Error("GetInstrument must return a copy")
	}
}

func TestMarketData_MidFallsBackToMarkWithoutQuotes(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 24)
	m := startManager(t, gw)

	gw.push("ticker.BTC-D24-P.100ms", `{"instrument_name":"BTC-D24-P","best_bid_price":0,"best_ask_price":0,"mark_price":0.013}`)
	eventually(t, time.Second, "mark fallback", func() bool {
		inst, _ := m.GetInstrument("BTC-D24-P")
		return inst.Mid == 0.013
	})
}

// Scenario: a one-sided book (no bid, a stale ask far above the mark) reads
// the mark as the mid, not half the ask: half a stale ask made a held short
// look lost several times over and fired its stop (2026-10-30 SOL book).
func TestMarketData_OneSidedBookReadsTheMark(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 24)
	m := startManager(t, gw)

	gw.push("ticker.BTC-D24-P.100ms", `{"instrument_name":"BTC-D24-P","best_bid_price":0,"best_ask_price":0.16,"mark_price":0.0195}`)
	eventually(t, time.Second, "one-sided book reads the mark", func() bool {
		inst, _ := m.GetInstrument("BTC-D24-P")
		return inst.Mid == 0.0195 && inst.Ask == 0.16 && inst.Bid == 0
	})
}

func TestQuoteMid(t *testing.T) {
	t.Parallel()
	cases := []struct{ bid, ask, mark, want float64 }{
		{0.010, 0.012, 0.0111, 0.011}, // both sides: the half-sum
		{0, 0, 0.02, 0.02},            // empty book: the mark
		{0, 16, 1.95, 1.95},           // no bid: the mark, not half the ask
		{1.2, 0, 1.95, 1.95},          // no ask: the mark
		{0, 16, 0, 8},                 // no mark either: the half-sum stays
	}
	for _, c := range cases {
		if got := marketdata.QuoteMid(c.bid, c.ask, c.mark); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("QuoteMid(%v, %v, %v) = %v, want %v", c.bid, c.ask, c.mark, got, c.want)
		}
	}
}

func TestMarketData_IgnoresUnknownAndMalformedPushes(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 24)
	m := startManager(t, gw)

	gw.push("ticker.BTC-UNKNOWN.100ms", `{"instrument_name":"BTC-UNKNOWN","best_bid_price":1,"best_ask_price":1}`)
	gw.push("ticker.BTC-D24-C.100ms", `not json`)
	gw.push("deribit_price_index.btc_usd", `{"price":0}`) // zero is not a price
	gw.notify <- gateway.JSONRPCResponse{Method: "subscription"}
	gw.push("deribit_price_index.btc_usd", `{"price":5}`) // marker: processed after the rest

	eventually(t, time.Second, "marker processed", func() bool { return m.UnderlyingPrice() == 5 })
	if _, ok := m.GetInstrument("BTC-UNKNOWN"); ok {
		t.Error("pushes for unknown instruments must not create instruments")
	}
}

func TestMarketData_SeedsDVOLHistory(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 24)
	day := time.Now().UTC().Truncate(24 * time.Hour)
	var candles []string
	for i := 10; i >= 0; i-- { // DVOL rising every day: today is the highest
		ts := day.AddDate(0, 0, -i).UnixMilli()
		candles = append(candles, fmt.Sprintf("[%d,0,0,0,%d]", ts, 50+10-i))
	}
	gw.results["public/get_volatility_index_data"] = `{"data":[` + strings.Join(candles, ",") + `]}`
	m := startManager(t, gw)

	if p := m.IVPercentile(); p != 100 {
		t.Errorf("today's DVOL is above every previous day: percentile = %v, want 100", p)
	}
}

func TestMarketData_StartFailsWhenChainUnavailable(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.errs["public/get_instruments"] = errors.New("boom")
	if err := newFeedManager(newMarketCfg(), gw).Start(context.Background()); err == nil {
		t.Fatal("Start must fail without an option chain")
	}
}

func TestMarketData_DVOLSeedFailureIsNotFatal(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 24)
	gw.errs["public/get_volatility_index_data"] = errors.New("unavailable")
	m := startManager(t, gw)
	if m.IVPercentile() != 50 {
		t.Errorf("without history the percentile is neutral 50, got %v", m.IVPercentile())
	}
}

// ── DVOL tracker ─────────────────────────────────────────────────────────────

func TestDVOLTracker_OneValuePerDay(t *testing.T) {
	d := marketdata.NewDVOLTracker(30)
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	d.Record(day, 40)
	d.Record(day.Add(time.Hour), 60) // same day: replaces
	d.Record(day.AddDate(0, 0, 1), 50)

	// Previous days: [60]. Today 50 is below it → 0th percentile.
	if p := d.Percentile(); p != 0 {
		t.Errorf("percentile = %v, want 0", p)
	}
	if d.Current() != 50 {
		t.Errorf("current = %v, want 50", d.Current())
	}

	// Many intraday readings must not flood the window.
	for i := 0; i < 1000; i++ {
		d.Record(day.AddDate(0, 0, 1).Add(time.Duration(i)*time.Second), 70)
	}
	if p := d.Percentile(); p != 100 {
		t.Errorf("intraday updates should only replace today's value, percentile = %v", p)
	}
}

func TestDVOLTracker_WindowAndOrdering(t *testing.T) {
	d := marketdata.NewDVOLTracker(2)
	if d.Percentile() != 50 || d.Current() != 0 {
		t.Error("empty tracker: percentile 50, current 0")
	}
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, v := range []float64{10, 90, 80, 85} {
		d.Record(day.AddDate(0, 0, i), v)
	}
	// Window of 2 previous days: [90, 80]; today 85 beats one of two.
	if p := d.Percentile(); p != 50 {
		t.Errorf("percentile = %v, want 50 (oldest day dropped)", p)
	}
	d.Record(day, 1) // a reading for an older day is ignored
	if d.Current() != 85 {
		t.Errorf("older readings must not change today's value, current = %v", d.Current())
	}
}

// ── Expiry selection ─────────────────────────────────────────────────────────

func TestExpiryWindow(t *testing.T) {
	tests := []struct{ target, dev, rollout, lo, hi int }{
		{45, 10, 19, 35, 55},
		{25, 10, 19, 20, 35}, // rollout floor raises the low end
		{30, 0, 10, 30, 30},
	}
	for _, tc := range tests {
		lo, hi := marketdata.ExpiryWindow(tc.target, tc.dev, tc.rollout)
		if lo != tc.lo || hi != tc.hi {
			t.Errorf("ExpiryWindow(%d,%d,%d) = [%d,%d], want [%d,%d]", tc.target, tc.dev, tc.rollout, lo, hi, tc.lo, tc.hi)
		}
	}
}

func TestNearestExpiry_SkipsAndBounds(t *testing.T) {
	now := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	at := func(d int) time.Time { return now.AddDate(0, 0, d) }
	insts := []*marketdata.Instrument{{Expiry: at(30)}, {Expiry: at(30)}, {Expiry: at(37)}, {Expiry: at(60)}}

	if got, ok := marketdata.NearestExpiry(insts, now, 20, 40, nil); !ok || !got.Equal(at(30)) {
		t.Errorf("nearest = %v, want 30 DTE", got)
	}
	if got, ok := marketdata.NearestExpiry(insts, now, 20, 40, map[time.Time]bool{at(30): true}); !ok || !got.Equal(at(37)) {
		t.Errorf("with 30 DTE skipped want 37 DTE, got %v", got)
	}
	if _, ok := marketdata.NearestExpiry(insts, now, 41, 59, nil); ok {
		t.Error("no expiry in [41,59]")
	}
}

// ── Chain refresh (#1001) ────────────────────────────────────────────────────

// instrumentRow is one public/get_instruments row: a put at strike in the
// expiry `dte` days after now.
func instrumentRow(now time.Time, dte, strike int) string {
	return fmt.Sprintf(
		`{"instrument_name":"BTC-D%d-%d-P","strike":%d,"expiration_timestamp":%d,"option_type":"put","tick_size":0.0001,"min_trade_amount":0.1}`,
		dte, strike, strike, now.Add(time.Duration(dte)*24*time.Hour).UnixMilli())
}

// withRows appends rows to an instrumentsJSON result.
func withRows(base string, rows ...string) string {
	return strings.TrimSuffix(base, "]") + "," + strings.Join(rows, ",") + "]"
}

func countSub(subs []string, channel string) int {
	n := 0
	for _, s := range subs {
		if s == channel {
			n++
		}
	}
	return n
}

// Scenario: a new strike is listed while the bot runs.
func TestMarketData_ChainRefresh_NewStrikeIsSubscribedAndPickable(t *testing.T) {
	now := time.Now()
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(now, 24, 80)
	m := startManager(t, gw)

	// A quote on a known instrument before the refresh must survive it.
	gw.push("ticker.BTC-D24-P.100ms", `{"instrument_name":"BTC-D24-P","best_bid_price":0.01,"best_ask_price":0.012,"mark_price":0.011,"greeks":{"delta":-0.16}}`)
	eventually(t, time.Second, "quote applied", func() bool {
		inst, _ := m.GetInstrument("BTC-D24-P")
		return inst.HasQuote()
	})

	// The exchange lists a lower put in the slot's expiry, a new tradable
	// expiry (30 DTE) and one outside every window (17 DTE, rollout zone).
	gw.mu.Lock()
	gw.results["public/get_instruments"] = withRows(instrumentsJSON(now, 24, 80),
		instrumentRow(now, 24, 80000), instrumentRow(now, 30, 90000), instrumentRow(now, 17, 85000))
	gw.mu.Unlock()

	res, err := m.RefreshChain(context.Background(), now)
	if err != nil {
		t.Fatalf("RefreshChain: %v", err)
	}
	wantAdded := []string{"BTC-D17-85000-P", "BTC-D24-80000-P", "BTC-D30-90000-P"}
	if strings.Join(res.Added, ",") != strings.Join(wantAdded, ",") {
		t.Errorf("added = %v, want %v", res.Added, wantAdded)
	}
	if strings.Join(res.Subscribed, ",") != "BTC-D24-80000-P,BTC-D30-90000-P" {
		t.Errorf("subscribed = %v, want the new strike and the new tradable expiry only", res.Subscribed)
	}
	subs := gw.subscriptions()
	if countSub(subs, "ticker.BTC-D24-80000-P.100ms") != 1 || countSub(subs, "ticker.BTC-D30-90000-P.100ms") != 1 {
		t.Errorf("new tradable instruments must be subscribed once: %v", subs)
	}
	if countSub(subs, "ticker.BTC-D17-85000-P.100ms") != 0 {
		t.Error("an instrument outside the tradable expiries must not be subscribed (subscription scope)")
	}
	if countSub(subs, "ticker.BTC-D24-P.100ms") != 1 {
		t.Error("an instrument already subscribed must not be subscribed again")
	}

	// The new strike can be picked: it is in the chain the strategy reads and takes quotes.
	if _, ok := m.GetInstrument("BTC-D24-80000-P"); !ok {
		t.Fatal("the new strike must be in the chain")
	}
	gw.push("ticker.BTC-D24-80000-P.100ms", `{"instrument_name":"BTC-D24-80000-P","best_bid_price":0.004,"best_ask_price":0.005,"mark_price":0.0045,"greeks":{"delta":-0.15}}`)
	eventually(t, time.Second, "new strike quoted", func() bool {
		inst, _ := m.GetInstrument("BTC-D24-80000-P")
		return inst.HasQuote() && inst.Greeks.Delta == -0.15
	})
	if inst, _ := m.GetInstrument("BTC-D24-P"); !inst.HasQuote() || inst.Bid != 0.01 {
		t.Errorf("a known instrument must keep its quote through a refresh: %+v", inst)
	}

	// A second refresh with nothing new adds and subscribes nothing.
	res, err = m.RefreshChain(context.Background(), now)
	if err != nil || len(res.Added) != 0 || len(res.Subscribed) != 0 {
		t.Errorf("an unchanged chain must add nothing: %+v, %v", res, err)
	}
}

// Scenario: a failed refresh.
func TestMarketData_ChainRefresh_FailureKeepsChainAndQuotes(t *testing.T) {
	now := time.Now()
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(now, 24)
	m := startManager(t, gw)
	gw.push("ticker.BTC-D24-C.100ms", `{"instrument_name":"BTC-D24-C","best_bid_price":0.02,"best_ask_price":0.022,"mark_price":0.021}`)
	eventually(t, time.Second, "quote applied", func() bool {
		inst, _ := m.GetInstrument("BTC-D24-C")
		return inst.HasQuote()
	})
	subsBefore := len(gw.subscriptions())

	gw.mu.Lock()
	gw.errs["public/get_instruments"] = errors.New("timeout")
	gw.mu.Unlock()
	res, err := m.RefreshChain(context.Background(), now)
	if err == nil {
		t.Fatal("a failed instrument request must be reported")
	}
	if len(res.Added) != 0 || len(res.Subscribed) != 0 {
		t.Errorf("a failed refresh changes nothing: %+v", res)
	}
	if n := len(m.AllInstruments()); n != 2 {
		t.Errorf("the previous chain must be kept: %d instruments, want 2", n)
	}
	if inst, _ := m.GetInstrument("BTC-D24-C"); !inst.HasQuote() || inst.Bid != 0.02 {
		t.Errorf("the previous quotes must be kept: %+v", inst)
	}
	if len(gw.subscriptions()) != subsBefore {
		t.Error("a failed refresh must not subscribe anything")
	}
}

func TestChainRefreshDue(t *testing.T) {
	at := time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC)
	tests := []struct {
		name           string
		after          time.Duration
		lastSpot, spot float64
		want           bool
	}{
		{"just refreshed", time.Minute, 44000, 44100, false},
		{"interval reached", marketdata.ChainRefreshEvery, 44000, 44000, true},
		{"just under the interval", marketdata.ChainRefreshEvery - time.Second, 44000, 44000, false},
		{"fall over 3 %", time.Minute, 45000, 43600, true},
		{"rise over 3 %", time.Minute, 45000, 46400, true},
		{"move under 3 %", time.Minute, 45000, 45000 * 0.98, false},
		{"no index yet", time.Minute, 0, 44000, false},
		{"index lost", time.Minute, 44000, 0, false},
	}
	for _, tc := range tests {
		if got := marketdata.ChainRefreshDue(at.Add(tc.after), at, tc.lastSpot, tc.spot); got != tc.want {
			t.Errorf("%s: ChainRefreshDue = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A held position in an expiry the bot would not open today (here 17 DTE,
// inside the rollout window) still needs a ticker, or it has no mark.
func TestMarketData_TrackSubscribesHeldInstrumentsOnce(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 17, 24, 80, 110, 140, 170)
	m := startManager(t, gw)
	ctx := context.Background()
	if strings.Contains(strings.Join(gw.subscriptions(), " "), "BTC-D17-P") {
		t.Fatal("precondition: 17 DTE is not subscribed at start")
	}

	if err := m.Track(ctx, []string{"BTC-D17-P", "BTC-D24-C", "BTC-UNKNOWN"}); err != nil {
		t.Fatal(err)
	}
	subs := gw.subscriptions()
	n := 0
	for _, ch := range subs {
		switch ch {
		case "ticker.BTC-D17-P.100ms":
			n++
		case "ticker.BTC-UNKNOWN.100ms":
			t.Error("unknown instruments must be skipped")
		}
	}
	if n != 1 {
		t.Errorf("the held instrument must be subscribed once, got %d", n)
	}
	before := len(subs)
	if err := m.Track(ctx, []string{"BTC-D17-P", "BTC-D24-C"}); err != nil {
		t.Fatal(err)
	}
	if len(gw.subscriptions()) != before {
		t.Error("already-tracked instruments (from start or Track) must not be subscribed again")
	}
}
