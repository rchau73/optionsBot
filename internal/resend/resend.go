// Package resend measures how often a bot re-sends the same sell (#1002): an
// entry, repair or top-up leg whose limit order timed out unfilled and was
// sent again, from the journal (orders.log) alone. It measures only; it
// changes no pricing, floor or timeout.
//
// A chain is one leg's attempts: the first sell of a (strategy, slot, option
// type, trigger) and every sell of the same key sent within Gap of the
// previous attempt's order_timeout cancel that filled nothing. It ends at the
// first fill (whole or partial), at a cancel for another reason (a freeze, a
// shed, the kill switch), or when no re-send follows within Gap.
package resend

import (
	"fmt"
	"sort"
	"time"

	"optionsbot/internal/orders"
)

// DefaultGap is how long after a timeout a new sell of the same leg still
// counts as its re-send. The fill timeout is minutes; a re-send held longer
// (a skip, a freeze) is a new attempt, not the loop #1002 is about.
const DefaultGap = 30 * time.Minute

// DefaultMinResends is the issue's threshold: a chain re-sent 5 times or more.
const DefaultMinResends = 5

// Outcomes of a chain.
const (
	OutcomeFilled    = "filled"     // an attempt filled (whole or in part)
	OutcomeCancelled = "cancelled"  // cancelled for another reason (Chain.CancelReason)
	OutcomeNotFilled = "not_filled" // timed out and was not sent again within Gap
	OutcomeWorking   = "working"    // the last attempt was still resting when the journal ends
)

// Line is one journal line the measure reads: a submitted, cancelled or
// filled sell.
type Line struct {
	At         time.Time
	Event      string // orders.EventSubmitted | EventCancelled | EventFilled
	StrategyID string
	Slot       *orders.SlotRef
	OrderID    string
	Instrument string
	OptionType string
	Direction  string
	Trigger    string // the sell's reason on submit/fill, the cancel's on a cancel
	Qty        float64
	FilledQty  float64 // cancels: what filled before the cancel
	LimitPrice float64
	FillPrice  float64
}

// Chain is one leg's attempts until it filled or stopped.
type Chain struct {
	StrategyID   string          `json:"strategy_id,omitempty"`
	Slot         *orders.SlotRef `json:"slot,omitempty"`
	OptionType   string          `json:"option_type"`
	Trigger      string          `json:"trigger"`
	Instruments  []string        `json:"instruments"` // every instrument sent, in order (a strike can move between attempts)
	Qty          float64         `json:"qty"`         // the first attempt's size
	Start        time.Time       `json:"start"`       // first submit
	End          time.Time       `json:"end"`         // fill, last cancel, or last submit when still working
	Orders       int             `json:"orders"`      // attempts sent
	Resends      int             `json:"resends"`     // Orders − 1
	Timeouts     int             `json:"timeouts"`    // attempts cancelled by order_timeout with no fill
	Outcome      string          `json:"outcome"`
	CancelReason string          `json:"cancel_reason,omitempty"`
	FillPrice    float64         `json:"fill_price,omitempty"`
	// MinutesToFill is first submit → first fill; set only when filled.
	MinutesToFill float64 `json:"minutes_to_fill,omitempty"`
	// FirstPrice and LastPrice are the first and last attempt's limit at submit.
	FirstPrice float64 `json:"first_price,omitempty"`
	LastPrice  float64 `json:"last_price,omitempty"`

	waiting    bool      // the last attempt timed out unfilled: a re-send may follow
	lastCancel time.Time // when it did
	closed     bool
}

type chainKey struct {
	strategy string
	slot     orders.SlotRef
	optType  string
	trigger  string
}

// sellTriggers are the reasons of the resting sells the bot re-sends.
var sellTriggers = map[string]bool{
	orders.TriggerEntry: true, orders.TriggerRepair: true, orders.TriggerRebalanceUpsize: true,
}

// Chains groups the journal's sells into chains, ordered by start. lines may
// come in any order; gap ≤ 0 uses DefaultGap.
func Chains(lines []Line, gap time.Duration) []*Chain {
	if gap <= 0 {
		gap = DefaultGap
	}
	ls := append([]Line(nil), lines...)
	sort.SliceStable(ls, func(i, j int) bool { return ls[i].At.Before(ls[j].At) })

	var all []*Chain
	open := map[chainKey]*Chain{}
	byOrder := map[string]*Chain{}
	for _, l := range ls {
		switch l.Event {
		case orders.EventSubmitted:
			if l.Direction != orders.DirectionSell || !sellTriggers[l.Trigger] || l.OrderID == "" {
				continue
			}
			k := keyOf(l)
			c := open[k]
			if c == nil || c.closed || !c.waiting || l.At.Sub(c.lastCancel) > gap {
				c = &Chain{StrategyID: l.StrategyID, Slot: l.Slot, OptionType: l.OptionType, Trigger: l.Trigger,
					Qty: l.Qty, Start: l.At, FirstPrice: l.LimitPrice}
				all = append(all, c)
				open[k] = c
			}
			c.waiting = false
			c.Orders++
			c.End = l.At
			c.LastPrice = l.LimitPrice
			if n := len(c.Instruments); n == 0 || c.Instruments[n-1] != l.Instrument {
				c.Instruments = append(c.Instruments, l.Instrument)
			}
			byOrder[l.OrderID] = c
		case orders.EventCancelled:
			c := byOrder[l.OrderID]
			if c == nil || c.closed {
				continue
			}
			c.End = l.At
			switch {
			case l.FilledQty > 0:
				c.fill(l.At, 0)
			case l.Trigger == orders.TriggerTimeout:
				c.Timeouts++
				c.waiting, c.lastCancel = true, l.At
			default:
				c.Outcome, c.CancelReason, c.closed = OutcomeCancelled, l.Trigger, true
			}
		case orders.EventFilled:
			c := byOrder[l.OrderID]
			if c == nil {
				continue
			}
			if c.Outcome == OutcomeFilled { // the cancel booked the fill first; keep its time, take the price
				if c.FillPrice == 0 {
					c.FillPrice = l.FillPrice
				}
				continue
			}
			if !c.closed {
				c.End = l.At
				c.fill(l.At, l.FillPrice)
			}
		}
	}
	for _, c := range all {
		c.Resends = c.Orders - 1
		if c.Outcome == "" {
			if c.waiting {
				c.Outcome = OutcomeNotFilled
			} else {
				c.Outcome = OutcomeWorking
			}
		}
	}
	return all
}

func (c *Chain) fill(at time.Time, price float64) {
	c.Outcome, c.closed = OutcomeFilled, true
	c.MinutesToFill = at.Sub(c.Start).Minutes()
	if price > 0 {
		c.FillPrice = price
	}
}

func keyOf(l Line) chainKey {
	k := chainKey{strategy: l.StrategyID, optType: l.OptionType, trigger: l.Trigger}
	if l.Slot != nil {
		k.slot = *l.Slot
	}
	return k
}

// Week is one ISO week's count.
type Week struct {
	Week         string  `json:"week"`                             // e.g. 2026-W49
	Chains       int     `json:"chains"`                           // every chain started in the week
	Looped       int     `json:"looped"`                           // chains re-sent MinResends times or more
	LoopedPct    float64 `json:"looped_pct"`                       // Looped ÷ Chains × 100
	Filled       int     `json:"filled"`                           // looped chains that filled
	MedianToFill float64 `json:"median_minutes_to_fill,omitempty"` // of the looped chains that filled
	MaxToFill    float64 `json:"max_minutes_to_fill,omitempty"`
	MaxResends   int     `json:"max_resends"`
}

// Report is the measure over a window.
type Report struct {
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	MinResends int       `json:"min_resends"`
	GapMinutes float64   `json:"gap_minutes"`
	Chains     int       `json:"chains"`
	Looped     int       `json:"looped"`
	Weeks      []Week    `json:"weeks"`
	// Loops lists every looped chain, oldest first.
	Loops []*Chain `json:"loops"`
}

// Build counts the chains that started in [from, to); minResends ≤ 0 uses
// DefaultMinResends. Every ISO week the window touches has a row, empty
// weeks included, so "none" and "not measured" are not confused.
func Build(chains []*Chain, from, to time.Time, minResends int, gap time.Duration) Report {
	if minResends <= 0 {
		minResends = DefaultMinResends
	}
	if gap <= 0 {
		gap = DefaultGap
	}
	r := Report{From: from, To: to, MinResends: minResends, GapMinutes: gap.Minutes(), Loops: []*Chain{}}
	idx := map[string]int{}
	for d := weekStart(from); d.Before(to); d = d.AddDate(0, 0, 7) {
		idx[weekName(d)] = len(r.Weeks)
		r.Weeks = append(r.Weeks, Week{Week: weekName(d)})
	}
	toFill := make([][]float64, len(r.Weeks))
	for _, c := range chains {
		if c.Start.Before(from) || !c.Start.Before(to) {
			continue
		}
		i, ok := idx[weekName(c.Start)]
		if !ok {
			continue
		}
		w := &r.Weeks[i]
		w.Chains++
		r.Chains++
		if c.Resends < minResends {
			continue
		}
		w.Looped++
		r.Looped++
		r.Loops = append(r.Loops, c)
		if c.Resends > w.MaxResends {
			w.MaxResends = c.Resends
		}
		if c.Outcome == OutcomeFilled {
			w.Filled++
			toFill[i] = append(toFill[i], c.MinutesToFill)
		}
	}
	for i := range r.Weeks {
		w := &r.Weeks[i]
		if w.Chains > 0 {
			w.LoopedPct = float64(w.Looped) / float64(w.Chains) * 100
		}
		if m := toFill[i]; len(m) > 0 {
			sort.Float64s(m)
			w.MedianToFill = median(m)
			w.MaxToFill = m[len(m)-1]
		}
	}
	return r
}

func median(sorted []float64) float64 {
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

// weekStart is the Monday 00:00 UTC of t's ISO week.
func weekStart(t time.Time) time.Time {
	t = t.UTC()
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	off := (int(d.Weekday()) + 6) % 7 // Monday = 0
	return d.AddDate(0, 0, -off)
}

func weekName(t time.Time) string {
	y, w := t.UTC().ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w)
}
