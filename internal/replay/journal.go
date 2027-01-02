package replay

import (
	"math"
	"sort"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/marketdata"
	"optionsbot/internal/orders"
	"optionsbot/internal/recorder"
)

// The journal (orders.log) is what the bot actually did. BookAt rebuilds its
// short book at a time, to start a replay where the bot was; Actual is the
// bot's own P&L over a window, to check a replay of the live settings
// against reality.

// BookAt is the journal's open short legs at t (opens and closes before it),
// one per slot and instrument, at their average premium.
//
// The quantity is netted per instrument: a leg moves between slots (a
// reconcile reassigns it, #1138) and its later closes are journaled under
// the new slot, so a close under one slot must cancel an open under another
// (2026-12 stable BTC: 0.9 of BTC-27NOV26-75000-P, closed live on Oct 30,
// stayed in the 50-day slot and the replay "closed" it for −0.23 BTC on
// Dec 1). What is left of an instrument is spread over the slots still
// holding it, in proportion; a leg past its expiry at t has settled and is
// left out.
func BookAt(trades []orders.Trade, t time.Time) []StartLeg {
	type k struct {
		slot config.StrangleSlot
		inst string
	}
	type acc struct {
		leg StartLeg
		net float64 // opens − closes in this slot, not clamped
	}
	open := map[k]*acc{}
	var order []k
	for _, tr := range trades {
		if !tr.At.Before(t) || tr.Qty <= 0 {
			continue
		}
		slot := config.StrangleSlot{}
		if tr.Slot != nil {
			ref := orders.SlotKey(tr.Slot)
			slot = config.StrangleSlot{TargetDTE: ref.DTE, EntryDelta: ref.Delta}
		}
		id := k{slot, tr.Instrument}
		a := open[id]
		if a == nil {
			a = &acc{leg: StartLeg{Slot: slot, Instrument: tr.Instrument}}
			open[id] = a
			order = append(order, id)
		}
		switch tr.Kind {
		case "open":
			// The average is over what the slot holds: a leg reopened after a full close starts afresh.
			held := math.Max(0, a.net)
			a.leg.Price = (a.leg.Price*held + tr.Price*tr.Qty) / (held + tr.Qty)
			a.net += tr.Qty
		case "close":
			a.net -= tr.Qty
		}
	}
	// Per instrument: what is left, and what the slots holding it hold.
	left, held := map[string]float64{}, map[string]float64{}
	for _, id := range order {
		a := open[id]
		left[id.inst] += a.net
		if a.net > 0 {
			held[id.inst] += a.net
		}
	}
	var out []StartLeg
	for _, id := range order {
		a := open[id]
		if a.net <= 0 || left[id.inst] <= 1e-9 || expiredAt(id.inst, t) {
			continue
		}
		l := a.leg
		l.Qty = a.net * math.Min(1, left[id.inst]/held[id.inst])
		if l.Qty > 1e-9 {
			out = append(out, l)
		}
	}
	return out
}

// expiredAt reports whether the option named inst expired at or before t
// (a name that does not parse is kept).
func expiredAt(inst string, t time.Time) bool {
	_, expiry, _, _, err := marketdata.ParseOptionName(inst)
	return err == nil && !expiry.After(t)
}

// Actual is the bot's P&L over [From, To] from its journal, marked with the
// recording: the realised P&L of its closes (net of fees, as journaled) plus
// the change in the unrealised P&L of its open book, each end at the mid of
// the nearest snapshot. The opening fees of legs still open at To are not in
// it (the journal books them on the close).
type Actual struct {
	Realised      float64
	Unrealised0   float64 // open book at From: premium − value at the mid
	Unrealised1   float64 // at To
	Net           float64 // Realised + Unrealised1 − Unrealised0
	Opens, Closes int
	Unmarked      int // open legs at either end without a recorded quote (valued at their premium)
}

// ActualPnL is Actual over the replayed window: from the first to the last
// of snaps (oldest first).
func ActualPnL(trades []orders.Trade, snaps []recorder.Snapshot, from, to time.Time) Actual {
	var a Actual
	if len(snaps) == 0 {
		return a
	}
	sort.SliceStable(snaps, func(i, j int) bool { return snaps[i].At.Before(snaps[j].At) })
	first, last := nearest(snaps, from), nearest(snaps, to)
	for _, tr := range trades {
		if tr.At.Before(first.At) || tr.At.After(last.At) {
			continue
		}
		switch tr.Kind {
		case "open":
			a.Opens++
		case "close":
			a.Closes++
			a.Realised += tr.PnL
		}
	}
	unrealised := func(s recorder.Snapshot) float64 {
		quotes := s.ByName()
		u := 0.0
		for _, l := range BookAt(trades, s.At) {
			mid := l.Price
			if q, ok := quotes[l.Instrument]; ok {
				mid = q.LiveMid()
			} else {
				a.Unmarked++
			}
			u += (l.Price - mid) * l.Qty
		}
		return u
	}
	a.Unrealised0, a.Unrealised1 = unrealised(first), unrealised(last)
	a.Net = a.Realised + a.Unrealised1 - a.Unrealised0
	return a
}

// nearest is the snapshot closest to t (the first or the last outside them).
func nearest(snaps []recorder.Snapshot, t time.Time) recorder.Snapshot {
	best := snaps[0]
	for _, s := range snaps {
		if math.Abs(float64(s.At.Sub(t))) < math.Abs(float64(best.At.Sub(t))) {
			best = s
		}
	}
	return best
}
