package tests

import (
	"math/rand"
	"testing"
	"time"

	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

// Two strangles in one slot kept swapping on the Details page: the book is a
// map and the order looked at the slot only (2026-12-29, stable BTC held two
// 25-day 0.16 strangles). The order is now total: slot, opened, id.
func TestView_StrangleOrderIsStableWithinASlot(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	slot := func(dte int) orders.SlotRef { return orders.SlotRef{DTE: dte, Delta: 0.16} }
	want := []string{"b", "c", "a", "d"}
	views := []strategy.StrangleView{
		{ID: "a", Slot: slot(25), OpenedAt: t0.Add(time.Hour)},
		{ID: "b", Slot: slot(25), OpenedAt: t0},
		{ID: "c", Slot: slot(25), OpenedAt: t0}, // same time: by id
		{ID: "d", Slot: slot(50), OpenedAt: t0.Add(-time.Hour)},
	}
	for i := 0; i < 50; i++ {
		rand.Shuffle(len(views), func(a, b int) { views[a], views[b] = views[b], views[a] })
		strategy.SortStrangleViews(views)
		for k, v := range views {
			if v.ID != want[k] {
				t.Fatalf("order %v, want %v", ids(views), want)
			}
		}
	}
}

func ids(v []strategy.StrangleView) []string {
	out := make([]string, len(v))
	for i, s := range v {
		out[i] = s.ID
	}
	return out
}
