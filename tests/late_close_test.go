package tests

import (
	"encoding/json"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"optionsbot/internal/api"
	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

// #999: a market stop answered with part of its fill, the rest filling after
// the reply, and a position the check removes from the book.

// callCloses returns the journal's closes on instrument.
func callCloses(f *strategyFixture, instrument string) []journalEntry {
	var out []journalEntry
	for _, e := range f.journal.events(orders.EventClosed) {
		if e.instrument == instrument {
			out = append(out, e)
		}
	}
	return out
}

// positionCheckLines returns the reconciled lines the position check wrote on instrument.
func positionCheckLines(f *strategyFixture, instrument string) []journalEntry {
	var out []journalEntry
	for _, e := range f.journal.events(orders.EventReconciled) {
		if e.instrument == instrument && strings.HasPrefix(e.ctx.Detail, strategy.PositionCheckPrefix) {
			out = append(out, e)
		}
	}
	return out
}

// waitCycles waits until n more position checks (one per cycle) have run.
func waitCycles(t *testing.T, f *strategyFixture, n int) {
	t.Helper()
	f.exch.mu.Lock()
	target := f.exch.positionReads + n
	f.exch.mu.Unlock()
	eventually(t, 2*time.Second, "more cycles", func() bool {
		f.exch.mu.Lock()
		defer f.exch.mu.Unlock()
		return f.exch.positionReads >= target
	})
}

func sumQty(es []journalEntry) float64 {
	total := 0.0
	for _, e := range es {
		total += e.qty
	}
	return total
}

// Scenario: a market stop fills in two parts — the reply reports 1.9 of
// 2.56, the order has filled the other 0.66 by the read-back.
// Both parts are journaled with their prices and the closes cover 2.56.
func TestLateClose_StopFilledAfterReplyIsBooked(t *testing.T) {
	f := newStrategyFixture(t)
	f.withOpenStrangle(2.56, 0.01)
	f.market.setQuote(f.call, 0.039, 0.041) // mid 0.04 = 4× premium → stop-loss
	lateAvg := (1.9*0.04 + 0.66*0.10) / 2.56
	var mu sync.Mutex
	first := ""
	f.exch.onSubmit = func(o orders.Order, id string) orders.Fill {
		if o.Direction != orders.DirectionBuy {
			return orders.Fill{} // sells rest unfilled, as by default
		}
		if o.Instrument != f.call {
			return orders.Fill{Qty: o.Qty, FillPrice: 0.02}
		}
		mu.Lock()
		defer mu.Unlock()
		if first == "" {
			first = id
			return orders.Fill{Qty: 1.9, FillPrice: 0.04}
		}
		return orders.Fill{Qty: o.Qty, FillPrice: 0.04}
	}
	f.exch.afterSubmit = func(o orders.Order, id string) {
		mu.Lock()
		defer mu.Unlock()
		if id == first {
			f.exch.fillLocked(id, 2.56, lateAvg) // the rest fills before the read-back
		}
	}
	f.startRun()

	eventually(t, 2*time.Second, "call closed", func() bool { return f.position(f.call) == nil })
	waitCycles(t, f, 3) // a few more cycles: nothing else may happen to the call
	closes := callCloses(f, f.call)
	if len(closes) != 2 {
		t.Fatalf("want the reply's part and the late part journaled, got %+v", closes)
	}
	if math.Abs(closes[0].qty-1.9) > 1e-9 || math.Abs(closes[0].fillPrice-0.04) > 1e-9 {
		t.Errorf("first close = %+v, want 1.9 at 0.04", closes[0])
	}
	if math.Abs(closes[1].qty-0.66) > 1e-9 || math.Abs(closes[1].fillPrice-0.10) > 1e-9 {
		t.Errorf("late close = %+v, want 0.66 at 0.10", closes[1])
	}
	if closes[1].trigger != orders.TriggerStopLoss200Pct || closes[1].orderType != orders.TypeMarket {
		t.Errorf("late close must carry the stop's trigger and order type, got %+v", closes[1])
	}
	if !strings.Contains(closes[1].ctx.Detail, "filled after the reply") {
		t.Errorf("late close detail %q must say it was read back", closes[1].ctx.Detail)
	}
	if got := sumQty(closes); math.Abs(got-2.56) > 1e-9 {
		t.Errorf("closes cover %g, want 2.56 (no double booking)", got)
	}
	buys := f.exch.ordersWhere(func(o orders.Order) bool { return o.Direction == orders.DirectionBuy && o.Instrument == f.call })
	if len(buys) != 1 || buys[0].OrderType != orders.TypeMarket || buys[0].Qty != 2.56 {
		t.Errorf("the stop must be one market order for the whole leg, got %+v", buys)
	}
	if n := len(positionCheckLines(f, f.call)); n != 0 {
		t.Errorf("a booked late fill must not also be removed by the position check, got %d lines", n)
	}
}

// Scenario: the order is still open at the read-back and fills on a later
// cycle. It is followed and booked once; the position check does not remove
// the unbooked part meanwhile, and no buy can make the position long.
func TestLateClose_OpenOrderFollowedUntilFilled(t *testing.T) {
	f := newStrategyFixture(t)
	f.withOpenStrangle(2.56, 0.01)
	f.market.setQuote(f.call, 0.039, 0.041)
	var mu sync.Mutex
	first := ""
	f.exch.onSubmit = func(o orders.Order, id string) orders.Fill {
		if o.Direction != orders.DirectionBuy {
			return orders.Fill{} // sells rest unfilled, as by default
		}
		if o.Instrument != f.call {
			return orders.Fill{Qty: o.Qty, FillPrice: 0.02}
		}
		mu.Lock()
		defer mu.Unlock()
		if first == "" {
			first = id
			return orders.Fill{Qty: 1.9, FillPrice: 0.04}
		}
		// A second market buy fills for real: sent while the first still
		// has 0.66 to fill, both would fill and the call would go long.
		return orders.Fill{Qty: o.Qty, FillPrice: 0.04}
	}
	f.startRun()

	eventually(t, 2*time.Second, "reply's part booked", func() bool { return len(callCloses(f, f.call)) == 1 })
	mu.Lock()
	id := first
	mu.Unlock()
	// The stop rule still fires on every cycle (mid 0.04): wait until the
	// order has been read back on several of them while still open.
	eventually(t, 2*time.Second, "several cycles with the order open", func() bool {
		f.exch.mu.Lock()
		defer f.exch.mu.Unlock()
		return f.exch.stateReads[id] >= 5
	})
	callBuys := func() []orders.Order {
		return f.exch.ordersWhere(func(o orders.Order) bool { return o.Direction == orders.DirectionBuy && o.Instrument == f.call })
	}
	if buys := callBuys(); len(buys) != 1 {
		t.Fatalf("while the stop's order is open no second buy may go out, got %d: %+v", len(buys), buys)
	}
	if p := f.position(f.call); p == nil || math.Abs(p.Qty-0.66) > 1e-9 {
		t.Fatalf("the unfilled 0.66 must stay tracked while the order works, got %+v", p)
	}
	f.exch.fill(id, 2.56, (1.9*0.04+0.66*0.10)/2.56) // the exchange is now flat on the call

	eventually(t, 2*time.Second, "late part booked", func() bool { return f.position(f.call) == nil })
	waitCycles(t, f, 3) // nothing else may happen to the call
	if buys := callBuys(); len(buys) != 1 {
		t.Errorf("the stop must be one market buy in all, got %d: %+v", len(buys), buys)
	}
	closes := callCloses(f, f.call)
	if got := sumQty(closes); math.Abs(got-2.56) > 1e-9 {
		t.Fatalf("closes cover %g, want 2.56 booked once: %+v", got, closes)
	}
	if last := closes[len(closes)-1]; math.Abs(last.fillPrice-0.10) > 1e-9 {
		t.Errorf("late part priced %g, want 0.10", last.fillPrice)
	}
	if n := len(positionCheckLines(f, f.call)); n != 0 {
		t.Errorf("the position check must not remove a part the order is still filling, got %d lines", n)
	}
	f.exch.mu.Lock()
	defer f.exch.mu.Unlock()
	for _, p := range f.exch.positions {
		if p.InstrumentName == f.call && p.Size > 0 {
			t.Errorf("the call went long: %+v", p)
		}
	}
}

// Scenario: the exchange no longer holds a booked position (0 on the
// exchange, 0.3 in the book on two checks). The position check removes it
// and journals the instrument, the contracts and why.
func TestLateClose_PositionCheckRemovalIsJournaled(t *testing.T) {
	f := newStrategyFixture(t)
	f.withOpenStrangle(0.3, 0.02) // no exit rule fires at mid 0.02
	f.startRun()
	eventually(t, 2*time.Second, "reconciled", func() bool { return f.position(f.call) != nil })

	f.exch.mu.Lock()
	kept := f.exch.positions[:0]
	for _, p := range f.exch.positions {
		if p.InstrumentName != f.call {
			kept = append(kept, p)
		}
	}
	f.exch.positions = kept // bought back outside the bot's booked fills
	f.exch.mu.Unlock()

	eventually(t, 2*time.Second, "call removed", func() bool { return f.position(f.call) == nil })
	lines := positionCheckLines(f, f.call)
	if len(lines) != 1 {
		t.Fatalf("want one position-check line for the removal, got %+v", lines)
	}
	l := lines[0]
	if l.qty != 0 {
		t.Errorf("the line's size is the book's new size, 0; got %g", l.qty)
	}
	for _, w := range []string{"the exchange holds 0", "the book held 0.3", "0.3 contracts left the book", "price unknown"} {
		if !strings.Contains(l.ctx.Detail, w) {
			t.Errorf("detail %q lacks %q", l.ctx.Detail, w)
		}
	}
	if l.ctx.Slot == nil {
		t.Error("the removal must name the slot the position was in")
	}
	if n := len(callCloses(f, f.call)); n != 0 {
		t.Errorf("an unknown price must not be booked as a close, got %d", n)
	}
}

func TestLateClose_PositionCheckDetail(t *testing.T) {
	cases := []struct {
		exch, book float64
		want       []string
	}{
		{0, 66, []string{"position check:", "the exchange holds 0, the book held 66", "66 contracts left the book", "price unknown"}},
		{10, 66, []string{"56 contracts left the book"}},
		{70, 66, []string{"4 contracts adopted at the exchange's average price"}},
	}
	for _, c := range cases {
		got := strategy.PositionCheckDetail(c.exch, c.book)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("PositionCheckDetail(%g, %g) = %q, lacks %q", c.exch, c.book, got, w)
			}
		}
	}
}

func TestLateClose_LatePartPrice(t *testing.T) {
	cases := []struct {
		name                               string
		avg, filled, bookedQty, bookedCost float64
		want                               float64
	}{
		{"issue: 190 at 0.047237, 256 in all", (190*0.047237 + 66*0.10) / 256, 256, 190, 190 * 0.047237, 0.10},
		{"nothing booked yet", 0.05, 2, 0, 0, 0.05},
		{"no average: the booked part's", 0, 2, 1, 0.04, 0.04},
		{"no average, nothing booked", 0, 2, 0, 0, 0},
		{"nothing new", 0.05, 1, 1, 0.05, 0.05},
		{"rounding below zero: the average", 0.01, 2, 1, 0.03, 0.01},
	}
	for _, c := range cases {
		if got := strategy.LatePartPrice(c.avg, c.filled, c.bookedQty, c.bookedCost); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: LatePartPrice = %g, want %g", c.name, got, c.want)
		}
	}
}

// The monitor explains a removal in plain words, not as a startup reconcile.
func TestLateClose_RemovalExplained(t *testing.T) {
	data, _ := json.Marshal(map[string]any{
		"instrument": "ETH-29JAN27-2100-C", "option_type": "call",
		"trigger_reason": orders.TriggerReconciled, "detail": strategy.PositionCheckDetail(0, 66),
	})
	plain, unknown := api.ExplainEvent(orders.RecentEvent{Event: orders.EventReconciled, Data: data})
	if unknown != "" || !strings.Contains(plain, "no longer holds") || !strings.Contains(plain, "missing from the realised profit and loss") {
		t.Errorf("removal plain = %q (unknown %q)", plain, unknown)
	}
	data, _ = json.Marshal(map[string]any{"instrument": "ETH-29JAN27-2100-C", "option_type": "call", "qty": 1})
	if plain, _ := api.ExplainEvent(orders.RecentEvent{Event: orders.EventReconciled, Data: data}); !strings.Contains(plain, "at startup") {
		t.Errorf("a startup reconcile keeps its sentence, got %q", plain)
	}
}
