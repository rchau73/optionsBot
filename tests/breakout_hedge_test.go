package tests

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/hedge"
	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

// The breakout method of the futures hedge: the pure signal
// (BreakoutHedgeState), its order (BreakoutOrder, BreakoutTargetUSD), and the
// method in the decision loop. The expected sides and prices come from the
// Python port the study used (it matches the TradingView script's trades).

// s1 is a swing high (day 5), a swing low (day 15) and a close under it on
// day 21: the downside breakout opens the hedge short at 75.
var s1 = []float64{100, 102, 104, 106, 108, 130, 108, 106, 104, 102, 100, 98, 96, 94, 92, 80, 92, 94, 96, 98, 100, 75}

// breakoutDays turns closes into daily candles from start: open at the
// previous close, high and low one away from the close.
func breakoutDays(start time.Time, closes []float64) []orders.DailyClose {
	out := make([]orders.DailyClose, len(closes))
	prev := closes[0]
	for i, c := range closes {
		out[i] = orders.DailyClose{Date: start.AddDate(0, 0, i), Open: prev, High: c + 1, Low: c - 1, Close: c}
		prev = c
	}
	return out
}

var breakoutStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestBreakout_DownsideBreakoutOpensShort(t *testing.T) {
	st := strategy.BreakoutHedgeState(breakoutDays(breakoutStart, s1), orders.DailyClose{}, strategy.DefaultBreakoutParams())
	if st.Side != -1 || st.EntryPx != 75 || st.Event != strategy.BreakoutOpen || !st.Since.Equal(breakoutStart.AddDate(0, 0, 21)) {
		t.Fatalf("want short at 75 on day 21 (open), got %+v", st)
	}
	if st.EmergencyPx != 93.75 {
		t.Errorf("emergency stop 25 %% above 75 = 93.75, got %v", st.EmergencyPx)
	}
}

func TestBreakout_NoBreakoutNoSide(t *testing.T) {
	st := strategy.BreakoutHedgeState(breakoutDays(breakoutStart, s1[:21]), orders.DailyClose{}, strategy.DefaultBreakoutParams())
	if st.Side != 0 || !strings.Contains(st.Detail(), "no breakout yet") {
		t.Fatalf("no close beyond a swing line: no side, got %+v (%s)", st, st.Detail())
	}
}

// An upside breakout needs the next close above the breakout day's high: then
// the short flips long at that close.
func TestBreakout_ConfirmedUpsideBreakoutFlips(t *testing.T) {
	closes := append(append([]float64(nil), s1...), 74, 73, 72, 71, 85, 71, 70, 69, 68, 67, 90, 92)
	st := strategy.BreakoutHedgeState(breakoutDays(breakoutStart, closes), orders.DailyClose{}, strategy.DefaultBreakoutParams())
	if st.Side != 1 || st.EntryPx != 92 || st.Event != strategy.BreakoutFlip || !st.Since.Equal(breakoutStart.AddDate(0, 0, 33)) {
		t.Fatalf("want long at 92 on day 33 (flip), got %+v", st)
	}
	// Not confirmed: the next day closes under the breakout day's high (91).
	closes[len(closes)-1] = 89
	st = strategy.BreakoutHedgeState(breakoutDays(breakoutStart, closes), orders.DailyClose{}, strategy.DefaultBreakoutParams())
	if st.Side != -1 || st.EntryPx != 75 {
		t.Fatalf("an unconfirmed upside breakout keeps the short, got %+v", st)
	}
}

// The chart's data (#1036): every change of side in the replay, and an upside
// breakout still waiting for its next-day confirmation.
func TestBreakout_SignalsAndPendingConfirmation(t *testing.T) {
	closes := append(append([]float64(nil), s1...), 74, 73, 72, 71, 85, 71, 70, 69, 68, 67, 90, 92)
	st := strategy.BreakoutHedgeState(breakoutDays(breakoutStart, closes), orders.DailyClose{}, strategy.DefaultBreakoutParams())
	want := []strategy.BreakoutSignal{
		{Date: breakoutStart.AddDate(0, 0, 21), Side: -1, Event: strategy.BreakoutOpen, Price: 75},
		{Date: breakoutStart.AddDate(0, 0, 33), Side: 1, Event: strategy.BreakoutFlip, Price: 92},
	}
	if len(st.Signals) != len(want) {
		t.Fatalf("want signals %+v, got %+v", want, st.Signals)
	}
	for i, w := range want {
		if g := st.Signals[i]; !g.Date.Equal(w.Date) || g.Side != w.Side || g.Event != w.Event || g.Price != w.Price {
			t.Errorf("signal %d: want %+v, got %+v", i, w, g)
		}
	}
	if st.ConfirmHigh != 0 {
		t.Errorf("the confirmed breakout waits for nothing, got confirm_high %v", st.ConfirmHigh)
	}
	// One day earlier: the close of 90 broke out and waits for a close above that day's high (91).
	st = strategy.BreakoutHedgeState(breakoutDays(breakoutStart, closes[:len(closes)-1]), orders.DailyClose{}, strategy.DefaultBreakoutParams())
	if st.Side != -1 || st.ConfirmHigh != 91 || len(st.Signals) != 1 {
		t.Fatalf("want still short, waiting for a close above 91, one signal; got %+v", st)
	}
	// No breakout: no signal, nothing waiting.
	st = strategy.BreakoutHedgeState(breakoutDays(breakoutStart, s1[:21]), orders.DailyClose{}, strategy.DefaultBreakoutParams())
	if len(st.Signals) != 0 || st.ConfirmHigh != 0 {
		t.Errorf("no breakout: want no signal, got %+v", st)
	}
}

// The emergency stop flips at the stop, or at the open when the day gaps past it.
func TestBreakout_EmergencyStopFlips(t *testing.T) {
	for _, tc := range []struct {
		name            string
		open, high, low float64
		want            float64
	}{
		{"touched", 76, 100, 75, 93.75},
		{"gap", 95, 100, 94, 95},
	} {
		days := breakoutDays(breakoutStart, s1)
		days = append(days, orders.DailyClose{Date: breakoutStart.AddDate(0, 0, 22), Open: tc.open, High: tc.high, Low: tc.low, Close: 90})
		st := strategy.BreakoutHedgeState(days, orders.DailyClose{}, strategy.DefaultBreakoutParams())
		if st.Side != 1 || st.EntryPx != tc.want || st.Event != strategy.BreakoutEmergency || st.Live {
			t.Errorf("%s: want long at %v (emergency), got %+v", tc.name, tc.want, st)
		}
		if math.Abs(st.EmergencyPx-tc.want*0.75) > 1e-9 {
			t.Errorf("%s: the new long's emergency stop is 25 %% under its entry, got %v", tc.name, st.EmergencyPx)
		}
		// The same day as today's live candle: it flips before the close.
		live := days[len(days)-1]
		st = strategy.BreakoutHedgeState(days[:len(days)-1], live, strategy.DefaultBreakoutParams())
		if st.Side != 1 || st.EntryPx != tc.want || !st.Live {
			t.Errorf("%s live: want long at %v from today's candle, got %+v", tc.name, tc.want, st)
		}
	}
}

// A breakout is judged at a daily close only: today's candle past a swing
// line changes nothing.
func TestBreakout_LiveCandleBreakoutWaitsForTheClose(t *testing.T) {
	days := breakoutDays(breakoutStart, s1[:21])
	live := orders.DailyClose{Date: breakoutStart.AddDate(0, 0, 21), Open: 100, High: 101, Low: 60, Close: 70}
	if st := strategy.BreakoutHedgeState(days, live, strategy.DefaultBreakoutParams()); st.Side != 0 {
		t.Fatalf("no side before the close, got %+v", st)
	}
}

func TestBreakout_OrderAndTarget(t *testing.T) {
	if got := strategy.BreakoutTargetUSD(-1, 1.157, false, 100000, 50); got != -57850 {
		t.Errorf("short half of 1.157 BTC at 100,000 = −57,850 USD, got %v", got)
	}
	if got := strategy.BreakoutTargetUSD(1, 80000, true, 100000, 50); got != 40000 {
		t.Errorf("long half of an 80,000 USD balance = 40,000 USD, got %v", got)
	}
	if got := strategy.BreakoutTargetUSD(0, 1, false, 100000, 50); got != 0 {
		t.Errorf("no side, no target: got %v", got)
	}
	for _, tc := range []struct {
		target, perp, band float64
		side               string
		usd                float64
	}{
		{-57850, 0, 5785, "sell", 57850},
		{-57850, -55000, 5785, "", 0},        // inside the band
		{57850, -57850, 5785, "buy", 115700}, // a flip is one order
		{12345, 0, 1000, "buy", 12340},       // whole 10 USD contracts
	} {
		side, usd := strategy.BreakoutOrder(tc.target, tc.perp, tc.band, 10)
		if side != tc.side || usd != tc.usd {
			t.Errorf("target %v held %v: want %q %v, got %q %v", tc.target, tc.perp, tc.side, tc.usd, side, usd)
		}
	}
}

// fakeCandles is the mainnet candle source.
type fakeCandles struct{ days []orders.DailyClose }

func (fc fakeCandles) GetDailyCloses(context.Context, string, int) ([]orders.DailyClose, error) {
	return fc.days, nil
}

// newBreakoutFixture is the hedge fixture with the mode ON under the breakout
// method and s1 (scaled so its last close is the fixture's 100,000) as the
// mainnet candles up to yesterday: a short signal.
func newBreakoutFixture(t *testing.T) (*strategyFixture, *fakeFutures) {
	t.Helper()
	f, ff := newHedgeFixture(t, 0.06, -0.2905, false)
	f.hedgeAt = filepath.Join(t.TempDir(), "hedge_mode.json")
	if err := hedge.SaveMode(f.hedgeAt, hedge.ModeState{Enabled: true, Method: hedge.MethodBreakout, Since: time.Now(),
		By: hedge.Actor{User: "tester", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	scaled := make([]float64, len(s1))
	for i, c := range s1 {
		scaled[i] = c * 100000 / 75
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	f.candles = fakeCandles{days: breakoutDays(today.AddDate(0, 0, -len(s1)), scaled)}
	return f, ff
}

// Scenario: under the breakout method the perpetual is sold to half the
// balance (the short signal), whatever the book's delta, and the signal is
// journaled.
func TestBreakoutHedge_ShortSignalSellsHalfTheBalance(t *testing.T) {
	f, _ := newBreakoutFixture(t)
	f.startRun()

	eventually(t, 2*time.Second, "perpetual sold", func() bool { return len(f.exch.perpOrders()) >= 1 })
	o := f.exch.perpOrders()[0]
	if o.Direction != orders.DirectionSell || o.Qty != 57850 || o.TimeInForce != orders.TimeInForceIOC || o.TriggerReason != orders.TriggerFuturesHedge {
		t.Fatalf("breakout hedge order %+v, want sell 57,850 USD IOC (half of 1.157 BTC at 100,000)", o)
	}
	time.Sleep(150 * time.Millisecond) // several cycles
	if n := len(f.exch.perpOrders()); n != 1 {
		t.Errorf("the target is held: %d perpetual orders, want 1", n)
	}
	sig := f.journal.hedgeChanges(orders.HedgeSignal)
	if len(sig) != 1 || !strings.Contains(sig[0].Detail, "short since") {
		t.Errorf("one hedge_signal line saying short, got %+v", sig)
	}
	fills := f.journal.hedgeChanges(orders.HedgeFill)
	if len(fills) != 1 || !strings.Contains(fills[0].Detail, "breakout signal: short") {
		t.Errorf("one hedge_fill naming the breakout signal, got %+v", fills)
	}
	// GET /api/hedge's view (#1036): the lines, the signal history and when the candles were read.
	eventually(t, 2*time.Second, "hedge view with the breakout", func() bool {
		v := f.strat.HedgeState()
		return v.Breakout != nil && v.BreakoutReadAt != nil
	})
	v := f.strat.HedgeState()
	if v.Method != hedge.MethodBreakout || v.Breakout.Side != -1 || len(v.Breakout.Signals) != 1 || v.Breakout.Signals[0].Event != strategy.BreakoutOpen ||
		v.Breakout.Support != 0 || v.Breakout.Resistance <= 0 {
		t.Errorf("view: want breakout short with one open signal, a resistance and no support (broken), got %+v", v.Breakout)
	}
}

// Scenario: the method switch while ON keeps the mode on and is saved.
func TestBreakoutHedge_MethodSwitchKeepsTheModeOn(t *testing.T) {
	f, _ := newHedgeFixture(t, 0.06, -0.2905, true) // delta method
	f.startRun()
	res, err := f.strat.SetFuturesHedgeMethod(context.Background(), true, hedge.MethodBreakout, orders.Actor{User: "tester", Role: "admin"})
	if err != nil || !res.Enabled || !strings.Contains(res.Detail, "delta → breakout") {
		t.Fatalf("method switch: %+v, %v", res, err)
	}
	if st, _ := hedge.LoadMode(f.hedgeAt); !st.Enabled || st.MethodOf() != hedge.MethodBreakout {
		t.Errorf("the mode file keeps ON + breakout, got %+v", st)
	}
	if _, err := f.strat.SetFuturesHedgeMethod(context.Background(), true, "gamma", orders.Actor{User: "tester", Role: "admin"}); err == nil {
		t.Errorf("an unknown method is refused")
	}
}
