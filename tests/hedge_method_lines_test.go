package tests

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/api"
	"optionsbot/internal/hedge"
	"optionsbot/internal/orders"
)

// #1046 review 2: every hedge line records the method that ran, so the
// monitor (Activity, the assistant, the Last action) words it by method and
// never tells the delta story while the breakout method runs.

// deltaStory is what only the delta method says.
var deltaStory = []string{"near zero", "keeps its legs", "offsets their direction", "inside its band", "the GEX shed is back", "shed buys the threatened side back as usual until"}

func TestHedgeLines_RecordTheMethod(t *testing.T) {
	t.Run("breakout fill", func(t *testing.T) {
		f, _ := newBreakoutFixture(t)
		f.startRun()
		eventually(t, 2*time.Second, "a hedge fill", func() bool { return len(f.journal.hedgeChanges(orders.HedgeFill)) >= 1 })
		if got := f.journal.hedgeChanges(orders.HedgeFill)[0].Method; got != hedge.MethodBreakout {
			t.Errorf("hedge_fill method %q, want breakout", got)
		}
	})
	t.Run("a method switch is journaled under the new method", func(t *testing.T) {
		f, _ := newHedgeFixture(t, 0.06, -0.2905, true) // delta method
		f.startRun()
		if _, err := f.strat.SetFuturesHedgeMethod(context.Background(), true, hedge.MethodBreakout, orders.Actor{User: "tester", Role: "admin"}); err != nil {
			t.Fatal(err)
		}
		lines := f.journal.hedgeChanges(orders.HedgeModeChanged)
		if len(lines) == 0 || lines[len(lines)-1].Method != hedge.MethodBreakout {
			t.Errorf("hedge_mode_changed lines %+v, want the last under breakout", lines)
		}
	})
	// Review round 3: switching on with a new method journals the method that will run.
	t.Run("off to on with breakout is journaled under breakout", func(t *testing.T) {
		f, _ := newHedgeFixture(t, 0.06, -0.2905, false) // off, saved method delta
		f.startRun()
		if _, err := f.strat.SetFuturesHedgeMethod(context.Background(), true, hedge.MethodBreakout, orders.Actor{User: "tester", Role: "admin"}); err != nil {
			t.Fatal(err)
		}
		lines := f.journal.hedgeChanges(orders.HedgeModeChanged)
		if len(lines) == 0 || lines[len(lines)-1].Method != hedge.MethodBreakout || lines[len(lines)-1].Enabled == nil || !*lines[len(lines)-1].Enabled {
			t.Errorf("hedge_mode_changed lines %+v, want the switch-on under breakout", lines)
		}
		if got := f.strat.HedgeState().Method; got != hedge.MethodBreakout {
			t.Errorf("running method %q, want breakout", got)
		}
	})
}

func TestExplainHedgeBy_BreakoutLinesTellTheBreakoutStory(t *testing.T) {
	for _, change := range []string{orders.HedgeFill, orders.HedgeModeChanged, orders.HedgeHalted, orders.HedgeUnavailable, orders.HedgeResumed} {
		got, unknown := api.ExplainHedgeBy(change, hedge.MethodBreakout)
		if unknown != "" || got == "" {
			t.Fatalf("%s: no breakout sentence (%q)", change, unknown)
		}
		for _, w := range deltaStory {
			if strings.Contains(got, w) {
				t.Errorf("%s under breakout says %q: %s", change, w, got)
			}
		}
		// The delta method and an older line without a method read as before.
		for _, m := range []string{"", hedge.MethodDelta} {
			if d, _ := api.ExplainHedgeBy(change, m); d != mustExplain(t, change) {
				t.Errorf("%s with method %q changed: %s", change, m, d)
			}
		}
	}
	// A change with no breakout variant keeps its one sentence.
	if a, b := mustExplain(t, orders.HedgeClosed), first(api.ExplainHedgeBy(orders.HedgeClosed, hedge.MethodBreakout)); a != b {
		t.Errorf("hedge_closed differs by method: %q vs %q", a, b)
	}
}

func TestExplainEvent_HedgeLineReadsItsMethod(t *testing.T) {
	data, _ := json.Marshal(orders.HedgeRecord{Event: orders.EventHedge, Change: orders.HedgeFill, Method: hedge.MethodBreakout, Side: "sell", FilledUSD: 300})
	got, _ := api.ExplainEvent(orders.RecentEvent{Event: orders.EventHedge, Data: data})
	if !strings.Contains(got, "daily breakout signal") || strings.Contains(got, "near zero") {
		t.Errorf("a breakout fill's plain sentence: %s", got)
	}
}

func TestLastActionWithHedge_BreakoutFillGivesTheBreakoutReason(t *testing.T) {
	at := time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)
	la := api.LastActionWithHedge(nil, []orders.PerpFill{{At: at, Side: "sell", FilledUSD: 300, Price: 80000, Change: orders.HedgeFill, Method: hedge.MethodBreakout}})
	if la == nil || !strings.Contains(la.Reason, "daily breakout signal") {
		t.Fatalf("last action %+v, want the breakout's reason", la)
	}
	la = api.LastActionWithHedge(nil, []orders.PerpFill{{At: at, Side: "sell", FilledUSD: 300, Price: 80000, Change: orders.HedgeFill}})
	if la == nil || la.Reason != mustExplain(t, orders.HedgeFill) {
		t.Errorf("a delta fill's last action changed: %+v", la)
	}
}

func mustExplain(t *testing.T, change string) string {
	t.Helper()
	s, unknown := api.ExplainHedge(change)
	if unknown != "" {
		t.Fatalf("%s has no sentence", change)
	}
	return s
}

func first(s, _ string) string { return s }
