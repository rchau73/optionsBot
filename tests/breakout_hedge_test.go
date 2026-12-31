package tests

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/hedge"
	"optionsbot/internal/marketdata"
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
	if n := len(st.Signals); n == 0 || st.Signals[n-1].Stop != 93.75 {
		t.Errorf("the open's signal carries its stop 93.75 (the chart's dotted line), got %+v", st.Signals)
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
	return newBreakoutFixtureAfter(t, nil, nil)
}

// newBreakoutFixtureAfter is newBreakoutFixture with more closes after the
// short breakout (on s1's scale: 75 = the fixture's 100,000) and a saved
// breakout_join record (nil = none).
func newBreakoutFixtureAfter(t *testing.T, after []float64, join func(since time.Time) *hedge.BreakoutJoin) (*strategyFixture, *fakeFutures) {
	t.Helper()
	f, ff := newHedgeFixture(t, 0.06, -0.2905, false)
	f.hedgeAt = filepath.Join(t.TempDir(), "hedge_mode.json")
	closes := append(append([]float64(nil), s1...), after...)
	today := marketdata.TradingDay(time.Now())
	start := today.AddDate(0, 0, -len(closes))
	mode := hedge.ModeState{Enabled: true, Method: hedge.MethodBreakout, Since: time.Now(), By: hedge.Actor{User: "tester", Role: "admin"}}
	if join != nil {
		mode.BreakoutJoin = join(start.AddDate(0, 0, len(s1)-1)) // the breakout's day
	}
	if err := hedge.SaveMode(f.hedgeAt, mode); err != nil {
		t.Fatal(err)
	}
	scaled := make([]float64, len(closes))
	for i, c := range closes {
		scaled[i] = c * 100000 / 75
	}
	f.candles = fakeCandles{days: breakoutDays(start, scaled)}
	return f, ff
}

// A bot that takes a side days after its breakout (a start or a switch
// mid-trade) gets its own stop 25 % against its join price; one on time does
// not (the signal's own emergency covers it).
func TestBreakout_JoinLateGetsItsOwnStop(t *testing.T) {
	since := time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC)
	st := strategy.BreakoutState{Side: -1, EntryPx: 75000, EmergencyPx: 93750, Since: since}
	onTime := strategy.BreakoutJoinFor(nil, st, 74000, since.Add(25*time.Hour), 25)
	if onTime == nil || onTime.Late || onTime.Stop != 0 || strategy.BreakoutJoinHit(onTime, 200000) {
		t.Errorf("seen the day after the breakout: on time, no own stop; got %+v", onTime)
	}
	late := strategy.BreakoutJoinFor(nil, st, 48000, since.AddDate(0, 0, 85), 25)
	if late == nil || !late.Late || late.Price != 48000 || late.Stop != 60000 {
		t.Fatalf("85 days late at 48,000: want a late join with its stop at 60,000, got %+v", late)
	}
	if strategy.BreakoutJoinFor(late, st, 50000, since.AddDate(0, 0, 90), 25) != late {
		t.Errorf("the same signal keeps its join (price and stop unchanged)")
	}
	if strategy.BreakoutJoinHit(late, 59999) || !strategy.BreakoutJoinHit(late, 60000) {
		t.Errorf("a short's own stop is hit at or above 60,000")
	}
	long := strategy.BreakoutJoinFor(nil, strategy.BreakoutState{Side: 1, EntryPx: 50000, Since: since}, 80000, since.AddDate(0, 0, 10), 25)
	if long.Stop != 60000 || !strategy.BreakoutJoinHit(long, 60000) || strategy.BreakoutJoinHit(long, 60001) {
		t.Errorf("a long joined at 80,000: stop at 60,000, hit at or under it; got %+v", long)
	}
	late.Stopped = true
	if strategy.BreakoutJoinHit(late, 70000) {
		t.Errorf("a stop already hit does not fire again")
	}
	flipped := strategy.BreakoutJoinFor(late, strategy.BreakoutState{Side: 1, EntryPx: 81000, Since: since.AddDate(0, 0, 88)}, 81000, since.AddDate(0, 0, 89), 25)
	if flipped == late || flipped.Side != 1 || flipped.Late || flipped.Stopped {
		t.Errorf("a new signal starts a new join, on time and not stopped; got %+v", flipped)
	}
	if strategy.BreakoutJoinFor(late, strategy.BreakoutState{}, 50000, since, 25) != nil {
		t.Errorf("no side, no join")
	}
}

// Scenario: the bot starts four days into a short signal — it sells, says it
// joined late and keeps its own stop in the mode file and the view.
func TestBreakoutHedge_LateStartKeepsItsOwnStop(t *testing.T) {
	f, _ := newBreakoutFixtureAfter(t, []float64{74, 73, 75}, nil)
	f.startRun()
	eventually(t, 2*time.Second, "perpetual sold", func() bool { return len(f.exch.perpOrders()) >= 1 })
	if o := f.exch.perpOrders()[0]; o.Direction != orders.DirectionSell || o.Qty != 57850 {
		t.Fatalf("late start still holds the signal's side: got %+v", o)
	}
	eventually(t, 2*time.Second, "join saved", func() bool {
		st, _ := hedge.LoadMode(f.hedgeAt)
		return st.BreakoutJoin != nil
	})
	st, _ := hedge.LoadMode(f.hedgeAt)
	if j := st.BreakoutJoin; !j.Late || j.Side != -1 || j.Price != 100000 || j.Stop != 125000 || j.Stopped {
		t.Errorf("the mode file keeps a late short join at 100,000 with its stop at 125,000, got %+v", j)
	}
	var joined bool
	for _, r := range f.journal.hedgeChanges(orders.HedgeSignal) {
		joined = joined || strings.Contains(r.Detail, "joined the short side late at 100000.00")
	}
	if !joined {
		t.Errorf("a hedge_signal line says the bot joined late, got %+v", f.journal.hedgeChanges(orders.HedgeSignal))
	}
	eventually(t, 2*time.Second, "view with the join", func() bool { return f.strat.HedgeState().BreakoutJoin != nil })
	if v := f.strat.HedgeState().BreakoutJoin; v.Stop != 125000 {
		t.Errorf("GET /api/hedge shows the join's stop, got %+v", v)
	}
}

// Scenario: after a restart the saved late join's stop is already reached
// (spot 100,000 ≥ its 90,000): the bot holds nothing and says why, until the
// signal changes.
func TestBreakoutHedge_LateJoinStopClosesUntilTheSignalChanges(t *testing.T) {
	f, _ := newBreakoutFixtureAfter(t, []float64{74, 73, 75}, func(since time.Time) *hedge.BreakoutJoin {
		return &hedge.BreakoutJoin{Side: -1, Since: since, Price: 72000, At: since.AddDate(0, 0, 2), Late: true, Stop: 90000}
	})
	f.startRun()
	eventually(t, 2*time.Second, "stop noted", func() bool {
		for _, r := range f.journal.hedgeChanges(orders.HedgeSignal) {
			if strings.Contains(r.Detail, "reached the late join's own stop 90000.00") {
				return true
			}
		}
		return false
	})
	time.Sleep(150 * time.Millisecond) // several cycles
	if n := len(f.exch.perpOrders()); n != 0 {
		t.Errorf("a stopped late join holds nothing: %d perpetual orders", n)
	}
	if st, _ := hedge.LoadMode(f.hedgeAt); st.BreakoutJoin == nil || !st.BreakoutJoin.Stopped {
		t.Errorf("the stop is kept across restarts, got %+v", st.BreakoutJoin)
	}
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

// The switch-off preview (#1046 review): under delta a shed held back by the
// hedge is warned about; under breakout the shed already acts, so no warning.
func TestHedgePreview_ShedWarningOnlyUnderDelta(t *testing.T) {
	shedWarned := func(p strategy.HedgePreview) bool {
		for _, w := range p.Warnings {
			if strings.Contains(w, "The GEX shed is active") {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct {
		name string
		f    func() *strategyFixture
		want bool
	}{
		{"delta", func() *strategyFixture { f, _ := newHedgeFixture(t, 0.16, -0.16, true); return f }, true},
		{"breakout", func() *strategyFixture { f, _ := newBreakoutFixture(t); return f }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.f()
			f.withPutSheddingRegime()
			f.startRun()
			eventually(t, 2*time.Second, "the shed seen", func() bool { return f.strat.HedgeState().ShedNow == "puts" })
			p, err := f.strat.HedgePreview(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got := shedWarned(p); got != tc.want || p.ShedNext != "puts" {
				t.Errorf("shed warning %v (want %v), shed_next %q; warnings %q", got, tc.want, p.ShedNext, p.Warnings)
			}
		})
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

// ETH's rule set (#1040): both breakouts confirmed, a stop at the opposite
// swing capped 15 % from the entry and trailed, an exit at the 2nd new swing
// in favour, flat between trades. Expected values from the study's Python
// port (docs/studies/breakout_hedge_sim.py, mode base, 5/5, cap 15, exit 2).
func TestBreakout_ETHRuleSet(t *testing.T) {
	eth := strategy.BreakoutParamsFor("ETH")
	flip := strategy.DefaultBreakoutParams()
	flip.HighRight, flip.LowRight, flip.TrendRight = 3, 3, 3
	if btc := strategy.BreakoutParamsFor("BTC"); btc != flip || btc.JoinStopPct() != 25 || eth.JoinStopPct() != 15 {
		t.Fatalf("BTC keeps the flip rule set with 5:3 swings (late join 25 %%), ETH's late join stops at its 15 %% cap; got %+v / %+v", btc, eth)
	}
	if eth.HighLeft != 5 || eth.HighRight != 5 || eth.LowRight != 5 || eth.TrendRight != 5 {
		t.Fatalf("ETH's swings stay 5 days each side, got %+v", eth)
	}
	day := func(i int) time.Time { return breakoutStart.AddDate(0, 0, i) }
	run := func(after ...float64) strategy.BreakoutState {
		closes := append(append([]float64(nil), s1...), after...)
		return strategy.BreakoutHedgeState(breakoutDays(breakoutStart, closes), orders.DailyClose{}, eth)
	}
	// The downside breakout (day 21, close 75) waits for a close under that day's low (74).
	if st := run(); st.Side != 0 || len(st.Signals) != 0 {
		t.Fatalf("an unconfirmed downside breakout opens nothing, got %+v", st)
	}
	st := run(73)
	if st.Side != -1 || st.EntryPx != 73 || !st.Since.Equal(day(22)) || math.Abs(st.StopPx-83.95) > 1e-9 || st.EmergencyPx != 0 ||
		st.ExitSwings != 2 || st.StopCapPct != 15 || st.InFavour != 0 {
		t.Fatalf("want short at 73 on day 22, stop at the swing high capped 15 %% (83.95), no emergency; got %+v", st)
	}
	if !strings.Contains(st.Detail(), "stop at 83.95") || !strings.Contains(st.Detail(), "0 of 2 new swings in favour") {
		t.Errorf("the journal names the stop and the swing count, got %q", st.Detail())
	}
	// A day reaching the stop closes the hedge at it: flat until the next breakout.
	st = run(73, 72, 85)
	if st.Side != 0 || st.Event != strategy.BreakoutStop || !st.Since.Equal(day(24)) || math.Abs(st.Signals[len(st.Signals)-1].Price-83.95) > 1e-9 {
		t.Fatalf("want flat on day 24 at the stop 83.95, got %+v", st)
	}
	if !strings.Contains(st.Detail(), "flat since") {
		t.Errorf("a flat state says so, got %q", st.Detail())
	}
	// Two new swing lows under the entry (60 on day 27, 50 on day 34): the
	// second, confirmed on day 39, exits at that close (67).
	st = run(73, 72, 71, 70, 69, 60, 68, 67, 66, 65, 64, 62, 50, 63, 64, 65, 66, 67)
	if st.Side != 0 || st.Event != strategy.BreakoutTarget || !st.Since.Equal(day(39)) {
		t.Fatalf("want flat on day 39 after the 2nd swing in favour, got %+v", st)
	}
	// The open carries the stop it started with (the chart's dotted line): the opposite swing capped 15 % over 73.
	if len(st.Signals) == 2 && math.Abs(st.Signals[0].Stop-83.95) > 1e-9 {
		t.Errorf("the open's stop: want 83.95, got %v", st.Signals[0].Stop)
	}
	want := []strategy.BreakoutSignal{{Date: day(22), Side: -1, Event: strategy.BreakoutOpen, Price: 73, Stop: 73 * 1.15}, {Date: day(39), Event: strategy.BreakoutTarget, Price: 67}}
	if len(st.Signals) == 2 {
		want[0].Stop = st.Signals[0].Stop // checked above within 1e-9
	}
	if len(st.Signals) != 2 || st.Signals[0] != want[0] || st.Signals[1] != want[1] {
		t.Errorf("want signals %+v, got %+v", want, st.Signals)
	}
	// One day before: one swing in favour, still short.
	if st = run(73, 72, 71, 70, 69, 60, 68, 67, 66, 65, 64, 62, 50, 63, 64, 65, 66); st.Side != -1 || st.InFavour != 1 {
		t.Errorf("want still short with 1 swing in favour, got %+v", st)
	}
	// Today's candle reaching the stop closes it before the close.
	live := orders.DailyClose{Date: day(24), Open: 72, High: 90, Low: 71, Close: 80}
	st = strategy.BreakoutHedgeState(breakoutDays(breakoutStart, append(append([]float64(nil), s1...), 73, 72)), live, eth)
	if st.Side != 0 || !st.Live || st.Event != strategy.BreakoutStop || math.Abs(st.Signals[len(st.Signals)-1].Price-83.95) > 1e-9 {
		t.Errorf("today's high past the stop: flat (live) at 83.95, got %+v", st)
	}
}

// BTC's swings are 5:3 (2026-12-29): a high is a swing once 3 lower days
// follow it, where the 5:5 reference still waits for 5 — on 29 Dec BTC's
// line fell from 81,103.5 (4 Nov) to 25 Dec's 50,706.5.
func TestBreakout_BTCSwingConfirmedAfterThreeDays(t *testing.T) {
	closes := []float64{100, 99, 98, 97, 96, 95, 94, 93, 92, 91, 90, 89, 88, 87, 86, 85, 84, 83, 82, 81, 80, 79, 78, 77, 76, 75, 74, 73, 72, 71,
		70, 69, 68, 67, 66, 65, 64, 63, 62, 61, 60, 59, 58, 57, 56, 55, 60, 59, 58, 57} // a bounce to 60 on day 46, three lower days after
	days := breakoutDays(breakoutStart, closes)
	btc := strategy.BreakoutHedgeState(days, orders.DailyClose{}, strategy.BreakoutParamsFor("BTC"))
	ref := strategy.BreakoutHedgeState(days, orders.DailyClose{}, strategy.DefaultBreakoutParams())
	if btc.Resistance != 61 {
		t.Errorf("BTC (5:3): resistance %v, want 61 (day 46's high, 3 lower days after it)", btc.Resistance)
	}
	if ref.Resistance == 61 {
		t.Errorf("5:5 reference: resistance %v already, want it to wait for a 5th day", ref.Resistance)
	}
	days = breakoutDays(breakoutStart, append(append([]float64{}, closes...), 56, 55))
	if ref = strategy.BreakoutHedgeState(days, orders.DailyClose{}, strategy.DefaultBreakoutParams()); ref.Resistance != 61 {
		t.Errorf("5:5 reference after 5 lower days: resistance %v, want 61", ref.Resistance)
	}
}
