package tests

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/evidence"
	"optionsbot/internal/hedge"
	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

// Hedge only (#1059): the futures hedge runs without options — every option
// leg is bought back once, no option is sold afterwards, the perpetual stays.

func (f *fakeExchange) optionSellsAfter(n int) int {
	sells := f.ordersWhere(func(o orders.Order) bool { return o.Direction == orders.DirectionSell && o.Instrument != testPerp })
	return len(sells) - n
}

// Scenario: switching hedge only on buys both legs back at market, keeps the
// short perpetual, saves the mode and sells no option on later cycles.
func TestHedgeOnly_BuysEveryLegBackAndKeepsThePerpetual(t *testing.T) {
	f, _ := newBreakoutFixture(t)
	f.startRun()
	eventually(t, 3*time.Second, "the breakout short sold", func() bool { return f.exch.perpSize() < 0 })
	perp := f.exch.perpSize()
	sellsBefore := len(f.exch.ordersWhere(func(o orders.Order) bool { return o.Direction == orders.DirectionSell && o.Instrument != testPerp }))

	by := orders.Actor{User: "tester", Role: "admin"}
	res, err := f.strat.SetHedgeOptions(context.Background(), true, by)
	if err != nil || !strings.Contains(res.Detail, "hedge only ON") || !strings.Contains(res.Detail, "2 option legs bought back") {
		t.Fatalf("switch: %+v, %v", res, err)
	}
	closes := f.exch.ordersWhere(func(o orders.Order) bool { return o.TriggerReason == orders.TriggerHedgeOnly })
	if len(closes) != 2 {
		t.Fatalf("want both legs bought back with trigger %q, got %d orders", orders.TriggerHedgeOnly, len(closes))
	}
	for _, o := range closes {
		if o.Direction != orders.DirectionBuy || o.Instrument == testPerp {
			t.Errorf("a hedge-only close buys an option back, got %+v", o)
		}
	}
	if st, _ := hedge.LoadMode(f.hedgeAt); !st.Enabled || !st.OptionsOff || st.OptionsOffSince.IsZero() {
		t.Errorf("the mode file keeps the hedge on with options off, got %+v", st)
	}
	if got := f.exch.perpSize(); got != perp {
		t.Errorf("the perpetual stays: want %v, got %v", perp, got)
	}
	eventually(t, 3*time.Second, "entries skipped as options_off", func() bool { return f.skips(strategy.SkipOptionsOff) > 0 })
	if n := f.exch.optionSellsAfter(sellsBefore); n != 0 {
		t.Errorf("hedge only sells no option, got %d sells", n)
	}
	if v := f.strat.HedgeState(); !v.OptionsOff || v.OptionsOffSince == nil {
		t.Errorf("the view shows hedge only, got options_off=%v since=%v", v.OptionsOff, v.OptionsOffSince)
	}

	// Switching the hedge off ends hedge only: options again.
	res, err = f.strat.SetFuturesHedge(context.Background(), false, by)
	if err != nil || !strings.Contains(res.Detail, "sells options again") {
		t.Fatalf("hedge off: %+v, %v", res, err)
	}
	if st, _ := hedge.LoadMode(f.hedgeAt); st.Enabled || st.OptionsOff {
		t.Errorf("switched off, hedge only ends too, got %+v", st)
	}

	// The journal says both switches in a field the weekly evidence reads (#1061).
	var got []string
	for _, r := range f.journal.hedgeChanges(orders.HedgeModeChanged) {
		r.Event = orders.EventHedge // orders.Logger.LogHedge sets it on the line
		if on, ok := evidence.HedgeOnlySwitchOf(r); ok && r.OptionsOff != nil {
			got = append(got, fmt.Sprintf("%v", on))
		}
	}
	if strings.Join(got, ",") != "true,false" {
		t.Errorf("hedge-only switches with options_off: want on then off, got %v", got)
	}
}

// Scenario: hedge only needs the hedge on; asking twice changes nothing.
func TestHedgeOnly_NeedsTheHedgeOnAndIsIdempotent(t *testing.T) {
	by := orders.Actor{User: "tester", Role: "admin"}
	off, _ := newHedgeFixture(t, 0.06, -0.2905, false)
	off.startRun()
	if _, err := off.strat.SetHedgeOptions(context.Background(), true, by); err == nil || !strings.Contains(err.Error(), "switch the futures hedge on first") {
		t.Errorf("hedge only with the hedge off: want a refusal, got %v", err)
	}

	on, _ := newBreakoutFixture(t)
	on.startRun()
	if _, err := on.strat.SetHedgeOptions(context.Background(), true, by); err != nil {
		t.Fatal(err)
	}
	res, err := on.strat.SetHedgeOptions(context.Background(), true, by)
	if err != nil || !strings.HasPrefix(res.Detail, "unchanged") {
		t.Errorf("a second switch: want unchanged, got %+v, %v", res, err)
	}
	res, err = on.strat.SetHedgeOptions(context.Background(), false, by)
	if err != nil || !strings.Contains(res.Detail, "hedge only OFF") {
		t.Errorf("options on again: %+v, %v", res, err)
	}
	if st, _ := hedge.LoadMode(on.hedgeAt); !st.Enabled || st.OptionsOff {
		t.Errorf("options on: the hedge stays on, got %+v", st)
	}
}

// Scenario: a restart keeps hedge only (the mode file) and sells nothing.
func TestHedgeOnly_SurvivesARestart(t *testing.T) {
	f, _ := newBreakoutFixture(t)
	st, err := hedge.LoadMode(f.hedgeAt)
	if err != nil {
		t.Fatal(err)
	}
	st.OptionsOff, st.OptionsOffSince = true, time.Now()
	if err := hedge.SaveMode(f.hedgeAt, st); err != nil {
		t.Fatal(err)
	}
	f.exch.positions = nil // the legs were bought back before the restart
	f.startRun()
	eventually(t, 3*time.Second, "entries skipped as options_off", func() bool { return f.skips(strategy.SkipOptionsOff) > 0 })
	if n := f.exch.optionSellsAfter(0); n != 0 {
		t.Errorf("after a restart hedge only sells no option, got %d sells", n)
	}
}
