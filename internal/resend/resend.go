// Package resend measures how often a bot re-sends the same sell (#1002): an
// entry, repair or top-up leg whose limit order timed out unfilled and was
// sent again, from the journal (orders.log) alone. It measures only; it
// changes no pricing, floor or timeout.
//
// A chain is one leg's attempts: the first sell of a (strategy, slot, option
// type, trigger) and every sell of the same key sent within the gap of the
// previous attempt's order_timeout cancel that filled nothing (Gap for entries
// and repairs, TopUpGap for rebalance top-ups, whose retry backs off up to an
// hour). An attempt the journal never settles (a restart's cancel_all, an
// exchange cancel or reject write no line) counts as ended once a new sell of
// its key comes more than UnsettledAfter after it: that sell is its re-send,
// counted in Chain.Unsettled. When one leg of an entry or top-up fills and the
// other times out, the bot re-sends the missing leg as a repair: a repair sell
// with no repair chain to join joins the timed-out entry or top-up chain of
// its strategy, slot and option type (within the repair's gap), keeping that
// chain's first trigger. A chain ends at the first fill (whole or partial), at
// a cancel for another reason (a freeze, a shed, the kill switch), or when no
// re-send follows within the gap.
package resend

import (
	"fmt"
	"sort"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/orders"
)

// DefaultGap is how long after a timeout a new entry or repair sell of the
// same leg still counts as its re-send. The fill timeout is minutes; a
// re-send held longer (a skip, a freeze) is a new attempt, not the loop #1002
// is about.
const DefaultGap = 30 * time.Minute

// TopUpGap is the same for a rebalance top-up: its retry backs off to
// rebalance_retry_max_minutes (60) after unfilled passes in a row, and the
// pass runs on a later cycle, so the gap is the longest wait plus a margin.
const TopUpGap = time.Duration(config.FixedRebalanceRetryMaxMinutes)*time.Minute + 30*time.Minute

// UnsettledAfter is how long a resting sell lasts at most: twice the fill
// timeout (order_fill_timeout_sec), leaving room for the cycle that cancels
// it. A sell older than that with no cancel or fill line was settled off the
// journal.
const UnsettledAfter = 2 * time.Duration(config.FixedOrderFillTimeoutSec) * time.Second

// DefaultMinResends is the issue's threshold: a chain re-sent 5 times or more.
const DefaultMinResends = 5

// Outcomes of a chain.
const (
	OutcomeFilled    = "filled"     // an attempt filled (whole or in part)
	OutcomeCancelled = "cancelled"  // cancelled for another reason (Chain.CancelReason)
	OutcomeNotFilled = "not_filled" // timed out and was not sent again within the gap
	OutcomeWorking   = "working"    // the last attempt was still resting when the journal ends
	// OutcomeUnknown: the last attempt has no cancel or fill line and was sent
	// more than UnsettledAfter before the journal ends (a restart's cancel_all,
	// an exchange cancel or reject), so it no longer rests but its end is unknown.
	OutcomeUnknown = "unknown"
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
	Unsettled    int             `json:"unsettled"`   // attempts with no cancel or fill line, re-sent after UnsettledAfter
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
	lastSubmit time.Time
	closed     bool
}

func (c *Chain) lastInstrument() string {
	if n := len(c.Instruments); n > 0 {
		return c.Instruments[n-1]
	}
	return ""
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

// GapFor is the re-send gap of a trigger: at least TopUpGap for a rebalance
// top-up, gap otherwise; gap ≤ 0 uses DefaultGap.
func GapFor(trigger string, gap time.Duration) time.Duration {
	if gap <= 0 {
		gap = DefaultGap
	}
	if trigger == orders.TriggerRebalanceUpsize && gap < TopUpGap {
		return TopUpGap
	}
	return gap
}

// Chains groups the journal's sells into chains, ordered by start. lines may
// come in any order; gap ≤ 0 uses DefaultGap (top-ups: GapFor). end is when
// the journal ends (its last line, of any event); zero uses the latest of
// lines. An unsettled last attempt older than UnsettledAfter at end is
// OutcomeUnknown, not OutcomeWorking.
func Chains(lines []Line, gap time.Duration, end time.Time) []*Chain {
	ls := append([]Line(nil), lines...)
	sort.SliceStable(ls, func(i, j int) bool { return ls[i].At.Before(ls[j].At) })
	if n := len(ls); end.IsZero() && n > 0 {
		end = ls[n-1].At
	}

	var all []*Chain
	open := map[chainKey][]*Chain{} // a key's chains not closed yet: two strangles of one slot can each have one
	live := func(k chainKey) []*Chain {
		var out []*Chain
		for _, c := range open[k] {
			if !c.closed {
				out = append(out, c)
			}
		}
		return out
	}
	byOrder := map[string]*Chain{}
	for _, l := range ls {
		switch l.Event {
		case orders.EventSubmitted:
			if l.Direction != orders.DirectionSell || !sellTriggers[l.Trigger] || l.OrderID == "" {
				continue
			}
			k := keyOf(l)
			own := live(k)
			c := pickChain(own, l, GapFor(l.Trigger, gap))
			if c == nil && l.Trigger == orders.TriggerRepair {
				// The missing leg of an entry or top-up whose other leg filled:
				// the same loop, moved to the repair key from here on.
				if c = handOver(open, live, k, l, GapFor(l.Trigger, gap)); c != nil {
					own = append(own, c)
				}
			}
			if c == nil {
				c = &Chain{StrategyID: l.StrategyID, Slot: l.Slot, OptionType: l.OptionType, Trigger: l.Trigger,
					Qty: l.Qty, Start: l.At, FirstPrice: l.LimitPrice}
				all = append(all, c)
				own = append(own, c)
			} else if !c.waiting {
				c.Unsettled++ // its last attempt never settled in the journal
			}
			open[k] = own
			c.waiting = false
			c.Orders++
			c.End, c.lastSubmit = l.At, l.At
			c.LastPrice = l.LimitPrice
			if c.lastInstrument() != l.Instrument {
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
			switch {
			case c.waiting:
				c.Outcome = OutcomeNotFilled
			case end.Sub(c.lastSubmit) > UnsettledAfter:
				c.Outcome = OutcomeUnknown
			default:
				c.Outcome = OutcomeWorking
			}
		}
	}
	return all
}

// handOver finds, for a repair sell l of key k with no repair chain to join,
// the entry or top-up chain of the same strategy, slot and option type whose
// last attempt timed out unfilled within gap, and moves it to k's open list
// (it keeps its first trigger). nil when there is none.
func handOver(open map[chainKey][]*Chain, live func(chainKey) []*Chain, k chainKey, l Line, gap time.Duration) *Chain {
	var waiting []*Chain
	from := map[*Chain]chainKey{}
	for _, t := range []string{orders.TriggerEntry, orders.TriggerRebalanceUpsize} {
		src := k
		src.trigger = t
		for _, c := range live(src) {
			if c.waiting {
				waiting = append(waiting, c)
				from[c] = src
			}
		}
	}
	c := pickChain(waiting, l, gap)
	if c == nil {
		return nil
	}
	src := from[c]
	var rest []*Chain
	for _, o := range open[src] {
		if o != c {
			rest = append(rest, o)
		}
	}
	open[src] = rest
	return c
}

// pickChain is the open chain the new sell l re-sends, or nil for a new
// chain. A chain whose last attempt timed out within gap comes first; then
// one whose last attempt was never settled and is older than UnsettledAfter
// (by at most gap more). Among several, the one that last sent l's
// instrument wins, then the one waiting longest.
func pickChain(live []*Chain, l Line, gap time.Duration) *Chain {
	rank := func(c *Chain) (int, time.Time) { // lower is better
		r, since := 0, c.lastCancel
		if !c.waiting {
			r, since = 2, c.lastSubmit
		}
		if c.lastInstrument() != l.Instrument {
			r++
		}
		return r, since
	}
	var best *Chain
	for _, c := range live {
		if c.waiting {
			if l.At.Sub(c.lastCancel) > gap {
				continue
			}
		} else if age := l.At.Sub(c.lastSubmit); age <= UnsettledAfter || age > UnsettledAfter+gap {
			continue // still resting, or too long ago
		}
		if best == nil {
			best = c
			continue
		}
		rc, tc := rank(c)
		rb, tb := rank(best)
		if rc < rb || (rc == rb && tc.Before(tb)) {
			best = c
		}
	}
	return best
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
	From            time.Time `json:"from"`
	To              time.Time `json:"to"`
	MinResends      int       `json:"min_resends"`
	GapMinutes      float64   `json:"gap_minutes"`       // entries and repairs
	TopUpGapMinutes float64   `json:"topup_gap_minutes"` // rebalance top-ups
	Chains          int       `json:"chains"`
	Looped          int       `json:"looped"`
	Weeks           []Week    `json:"weeks"`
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
	r := Report{From: from, To: to, MinResends: minResends,
		GapMinutes:      GapFor(orders.TriggerEntry, gap).Minutes(),
		TopUpGapMinutes: GapFor(orders.TriggerRebalanceUpsize, gap).Minutes(),
		Loops:           []*Chain{}}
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
