package tests

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"optionsbot/internal/orders"
	"optionsbot/internal/resend"
	"optionsbot/internal/strategy"
)

// #1002: the journal measure of sells re-sent after their fill timeout.

var (
	rsSlot  = orders.SlotRef{DTE: 45, Delta: 0.1}
	rsStart = time.Date(2026, 12, 5, 4, 35, 0, 0, time.UTC) // 01:35 UTC-3, a Saturday of 2026-W49
)

const rsCall = "ETH-29JAN27-2000-C"

// rsJournal builds journal lines as the bot writes them (orders.OrderLog).
type rsJournal struct {
	lines []orders.OrderLog
	n     int
}

func (j *rsJournal) submit(at time.Time, typ, trigger, inst string, price float64) string {
	j.n++
	id := "o" + strings.Repeat("x", j.n)
	slot := rsSlot
	j.lines = append(j.lines, orders.OrderLog{Timestamp: at, Event: orders.EventSubmitted, StrategyID: "eth", Slot: &slot,
		OrderID: id, Instrument: inst, OptionType: typ, Direction: orders.DirectionSell, OrderType: orders.TypeLimit,
		TriggerReason: trigger, Qty: 116, LimitPrice: price})
	return id
}

func (j *rsJournal) cancel(at time.Time, id, trigger string, filled float64) {
	slot := rsSlot
	j.lines = append(j.lines, orders.OrderLog{Timestamp: at, Event: orders.EventCancelled, StrategyID: "eth", Slot: &slot,
		OrderID: id, Direction: orders.DirectionSell, TriggerReason: trigger, Qty: 116, FilledQty: filled})
}

func (j *rsJournal) fill(at time.Time, id, trigger string, price float64) {
	slot := rsSlot
	j.lines = append(j.lines, orders.OrderLog{Timestamp: at, Event: orders.EventFilled, StrategyID: "eth", Slot: &slot,
		OrderID: id, Direction: orders.DirectionSell, TriggerReason: trigger, Qty: 116, FillPrice: price})
}

func (j *rsJournal) bytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, l := range j.lines {
		raw, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func rsChains(t *testing.T, j *rsJournal) []*resend.Chain {
	t.Helper()
	lines, bad, err := resend.ReadJournal(bytes.NewReader(j.bytes(t)))
	if err != nil || bad != 0 {
		t.Fatalf("ReadJournal: %v, %d bad lines", err, bad)
	}
	return resend.Chains(lines, 0)
}

func rsMin(m int) time.Time { return rsStart.Add(time.Duration(m) * time.Minute) }

// The 2026-12-05 ETH call: sent 11 times two minutes apart, filled at 26 min.
func rsLoop(j *rsJournal) {
	var id string
	for i := 0; i < 11; i++ {
		id = j.submit(rsMin(2*i), "call", orders.TriggerEntry, rsCall, 0.019)
		if i < 10 {
			j.cancel(rsMin(2*i+2), id, orders.TriggerTimeout, 0)
		}
	}
	j.fill(rsMin(26), id, orders.TriggerEntry, 0.0175)
}

// Scenario: the loop is measured — a week of journal lines gives the number
// of entries re-sent 5 times or more and their time to fill.
func TestResends_TheLoopIsMeasured(t *testing.T) {
	j := &rsJournal{}
	rsLoop(j)
	// A put of the same slot filled at once: its own chain, not looped.
	p := j.submit(rsMin(0), "put", orders.TriggerEntry, "ETH-29JAN27-1500-P", 0.02)
	j.fill(rsMin(1), p, orders.TriggerEntry, 0.02)
	// A repair re-sent twice, then filled: under the threshold.
	day := rsStart.AddDate(0, 0, -2)
	r1 := j.submit(day, "put", orders.TriggerRepair, "ETH-29JAN27-1500-P", 0.02)
	j.cancel(day.Add(2*time.Minute), r1, orders.TriggerTimeout, 0)
	r2 := j.submit(day.Add(3*time.Minute), "put", orders.TriggerRepair, "ETH-29JAN27-1500-P", 0.02)
	j.cancel(day.Add(5*time.Minute), r2, orders.TriggerTimeout, 0)
	r3 := j.submit(day.Add(6*time.Minute), "put", orders.TriggerRepair, "ETH-29JAN27-1500-P", 0.02)
	j.fill(day.Add(7*time.Minute), r3, orders.TriggerRepair, 0.02)

	from := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	r := resend.Build(rsChains(t, j), from, from.AddDate(0, 0, 7), 0, 0)

	if r.Chains != 3 || r.Looped != 1 {
		t.Fatalf("chains %d looped %d, want 3 and 1", r.Chains, r.Looped)
	}
	if len(r.Weeks) != 1 || r.Weeks[0].Week != "2026-W49" {
		t.Fatalf("weeks = %+v, want one row 2026-W49", r.Weeks)
	}
	w := r.Weeks[0]
	if w.Looped != 1 || w.Filled != 1 || w.MaxResends != 10 || w.MedianToFill != 26 || w.MaxToFill != 26 {
		t.Errorf("week = %+v, want 1 looped, filled, 10 re-sends, 26 min to fill", w)
	}
	c := r.Loops[0]
	if c.Resends != 10 || c.Timeouts != 10 || c.Outcome != resend.OutcomeFilled || c.FillPrice != 0.0175 ||
		c.MinutesToFill != 26 || c.Instruments[0] != rsCall || len(c.Instruments) != 1 {
		t.Errorf("loop = %+v", c)
	}
	md := r.Markdown("eth")
	for _, want := range []string{"Looped: 1 of 3 sells.", "| 2026-W49 | 3 | 1 | 33.3 | 1 | 26 | 26 | 10 |", rsCall, "| 10 | filled | 26 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown misses %q:\n%s", want, md)
		}
	}
	// The threshold is a parameter: at 2 the repair counts too.
	if r2 := resend.Build(rsChains(t, j), from, from.AddDate(0, 0, 7), 2, 0); r2.Looped != 2 {
		t.Errorf("-min 2: looped %d, want 2", r2.Looped)
	}
}

func TestResends_ChainEnds(t *testing.T) {
	cases := []struct {
		name    string
		build   func(j *rsJournal)
		outcome []string // per chain, by start
		resends []int
	}{
		{"another cancel reason ends the chain", func(j *rsJournal) {
			a := j.submit(rsMin(0), "call", orders.TriggerEntry, rsCall, 0.02)
			j.cancel(rsMin(2), a, orders.TriggerTimeout, 0)
			b := j.submit(rsMin(3), "call", orders.TriggerEntry, rsCall, 0.02)
			j.cancel(rsMin(4), b, orders.TriggerRiskFrozen, 0)
			c := j.submit(rsMin(5), "call", orders.TriggerEntry, rsCall, 0.02)
			j.fill(rsMin(6), c, orders.TriggerEntry, 0.02)
		}, []string{"cancelled", "filled"}, []int{1, 0}},
		{"a re-send after the gap is a new chain", func(j *rsJournal) {
			a := j.submit(rsMin(0), "call", orders.TriggerEntry, rsCall, 0.02)
			j.cancel(rsMin(2), a, orders.TriggerTimeout, 0)
			j.submit(rsMin(40), "call", orders.TriggerEntry, rsCall, 0.02)
		}, []string{"not_filled", "working"}, []int{0, 0}},
		{"a partial fill at the cancel is a fill", func(j *rsJournal) {
			a := j.submit(rsMin(0), "call", orders.TriggerEntry, rsCall, 0.02)
			j.cancel(rsMin(2), a, orders.TriggerTimeout, 0)
			b := j.submit(rsMin(3), "call", orders.TriggerEntry, rsCall, 0.02)
			j.cancel(rsMin(5), b, orders.TriggerTimeout, 40)
			j.fill(rsMin(6), b, orders.TriggerEntry, 0.0195)
			j.submit(rsMin(7), "call", orders.TriggerEntry, rsCall, 0.02) // after a fill: a new chain
		}, []string{"filled", "working"}, []int{1, 0}},
		{"the strike can move between attempts", func(j *rsJournal) {
			a := j.submit(rsMin(0), "call", orders.TriggerEntry, rsCall, 0.02)
			j.cancel(rsMin(2), a, orders.TriggerTimeout, 0)
			j.submit(rsMin(3), "call", orders.TriggerEntry, "ETH-29JAN27-2100-C", 0.02)
		}, []string{"working"}, []int{1}},
		{"call, put and trigger are separate legs", func(j *rsJournal) {
			a := j.submit(rsMin(0), "call", orders.TriggerEntry, rsCall, 0.02)
			j.cancel(rsMin(2), a, orders.TriggerTimeout, 0)
			j.submit(rsMin(3), "put", orders.TriggerEntry, "ETH-29JAN27-1500-P", 0.02)
			j.submit(rsMin(4), "call", orders.TriggerRepair, rsCall, 0.02)
		}, []string{"not_filled", "working", "working"}, []int{0, 0, 0}},
		{"a top-up re-sent after its back-off is one chain", func(j *rsJournal) {
			// rearmRebalance waits 15, 15, 15, then 30 and 60 min after each unfilled pass.
			at := rsStart
			for _, wait := range []int{15, 15, 15, 30, 60, 60, 0} {
				id := j.submit(at, "put", orders.TriggerRebalanceUpsize, "ETH-29JAN27-1500-P", 0.02)
				j.cancel(at.Add(90*time.Second), id, orders.TriggerTimeout, 0)
				at = at.Add(90*time.Second + time.Duration(wait)*time.Minute + time.Minute) // the next pass runs a cycle later
			}
		}, []string{"not_filled"}, []int{6}},
		{"two strangles of one slot re-sending one side keep their chains", func(j *rsJournal) {
			at := rsStart
			for round := 0; round < 6; round++ {
				a := j.submit(at, "put", orders.TriggerRepair, "ETH-29JAN27-1500-P", 0.02)
				b := j.submit(at.Add(10*time.Second), "put", orders.TriggerRepair, "ETH-26FEB27-1500-P", 0.02)
				j.cancel(at.Add(100*time.Second), a, orders.TriggerTimeout, 0)
				j.cancel(at.Add(110*time.Second), b, orders.TriggerTimeout, 0)
				at = at.Add(3 * time.Minute)
			}
		}, []string{"not_filled", "not_filled"}, []int{5, 5}},
		{"a sell the journal never settles is re-sent, not a new chain", func(j *rsJournal) {
			for i := 0; i < 3; i++ {
				id := j.submit(rsMin(2*i), "call", orders.TriggerEntry, rsCall, 0.02)
				j.cancel(rsMin(2*i+2), id, orders.TriggerTimeout, 0)
			}
			j.submit(rsMin(6), "call", orders.TriggerEntry, rsCall, 0.02) // a deploy's cancel_all writes no line
			last := j.submit(rsMin(10), "call", orders.TriggerEntry, rsCall, 0.02)
			j.fill(rsMin(11), last, orders.TriggerEntry, 0.02)
		}, []string{"filled"}, []int{4}},
		{"a sell still resting is not re-sent by a new one", func(j *rsJournal) {
			j.submit(rsMin(0), "call", orders.TriggerEntry, rsCall, 0.02)
			j.submit(rsMin(1), "call", orders.TriggerEntry, rsCall, 0.02) // within UnsettledAfter
		}, []string{"working", "working"}, []int{0, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			j := &rsJournal{}
			tc.build(j)
			cs := rsChains(t, j)
			if len(cs) != len(tc.outcome) {
				t.Fatalf("%d chains, want %d: %+v", len(cs), len(tc.outcome), cs)
			}
			for i, c := range cs {
				if c.Outcome != tc.outcome[i] || c.Resends != tc.resends[i] {
					t.Errorf("chain %d: %s with %d re-sends, want %s with %d", i, c.Outcome, c.Resends, tc.outcome[i], tc.resends[i])
				}
			}
		})
	}
}

// The unsettled attempt is counted, and the report names both gaps; a -gap
// above TopUpGap applies to top-ups too.
func TestResends_UnsettledAndGaps(t *testing.T) {
	j := &rsJournal{}
	a := j.submit(rsMin(0), "call", orders.TriggerEntry, rsCall, 0.02)
	j.cancel(rsMin(2), a, orders.TriggerTimeout, 0)
	j.submit(rsMin(3), "call", orders.TriggerEntry, rsCall, 0.02) // cut off by a restart
	j.submit(rsMin(8), "call", orders.TriggerEntry, rsCall, 0.02)
	cs := rsChains(t, j)
	if len(cs) != 1 || cs[0].Unsettled != 1 || cs[0].Timeouts != 1 || cs[0].Resends != 2 {
		t.Fatalf("chains %+v, want one with 2 re-sends, 1 timeout, 1 unsettled", cs)
	}
	from := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	r := resend.Build(cs, from, from.AddDate(0, 0, 7), 0, 0)
	if r.GapMinutes != 30 || r.TopUpGapMinutes != 90 {
		t.Errorf("gaps %g / %g, want 30 / 90", r.GapMinutes, r.TopUpGapMinutes)
	}
	if md := r.Markdown(""); !strings.Contains(md, "within 30 min of the timeout (90 min for a rebalance top-up") {
		t.Errorf("Markdown header:\n%s", md)
	}
	if g := resend.GapFor(orders.TriggerRebalanceUpsize, 2*time.Hour); g != 2*time.Hour {
		t.Errorf("top-up gap with -gap 2h = %s, want 2h", g)
	}
	if g := resend.GapFor(orders.TriggerRepair, 0); g != resend.DefaultGap {
		t.Errorf("repair gap = %s, want the default", g)
	}
}

// Buys, closes and unparseable lines are not sells: skipped or counted.
func TestResends_ReadsOnlySells(t *testing.T) {
	j := &rsJournal{}
	rsLoop(j)
	raw := string(j.bytes(t))
	raw += `{"timestamp":"2026-12-05T05:00:00Z","event":"submitted","direction":"buy","order_id":"b1","trigger_reason":"stop_loss_200pct"}` + "\n"
	raw += `{"timestamp":"2026-12-05T05:00:00Z","event":"pnl","total":1}` + "\n"
	raw += `{"timestamp":"2026-12-05T05:01:00Z","event":"submitted","dire` + "\n" // torn write
	lines, bad, err := resend.ReadJournal(strings.NewReader(raw))
	if err != nil || bad != 1 {
		t.Fatalf("err %v, bad %d, want one unreadable line", err, bad)
	}
	if cs := resend.Chains(lines, 0); len(cs) != 1 {
		t.Errorf("a buy is not a sell chain: got %d chains", len(cs))
	}
}

// An empty week still has its row; a chain outside the window is not counted.
func TestResends_EmptyWeeksAndWindow(t *testing.T) {
	j := &rsJournal{}
	rsLoop(j)
	from := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	r := resend.Build(rsChains(t, j), from, from.AddDate(0, 0, 14), 0, 0)
	if r.Chains != 0 || len(r.Weeks) != 2 || r.Weeks[0].Week != "2026-W50" || r.Weeks[1].Week != "2026-W51" {
		t.Errorf("report = %+v, want two empty weeks", r)
	}
	if md := r.Markdown(""); !strings.Contains(md, "| 2026-W50 | 0 | 0 | – |") || !strings.Contains(md, "None.") {
		t.Errorf("Markdown:\n%s", md)
	}
}

// lockedBuffer is a journal sink the strategy writes while the test reads.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) snapshot() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]byte(nil), l.b.Bytes()...)
}

// Scenario: price protection stays — an entry resting and re-sent is never
// priced below the configured floor (mid) or the minimum premium, and the
// measure reads the bot's own journal of those re-sends.
func TestResends_PriceProtectionStays(t *testing.T) {
	f := newStrategyFixture(t)
	buf := &lockedBuffer{}
	f.logger = orders.NewWriterLogger(buf, 0.05)
	f.cfg.OrderFillTimeoutSec = 1
	f.cfg.EntryPriceFloor = strategy.PriceFloorMid
	f.cfg.MinPremiumBTC = 0.02 // the mid of bid 0.019 / ask 0.021
	f.startRun()

	// Wait on the journal itself: a sell is journaled only after Submit returns,
	// so the exchange can hold a sell the journal does not have yet.
	var data []byte
	var cs []*resend.Chain
	eventually(t, 5*time.Second, "the entry re-sent twice in the journal", func() bool {
		data = buf.snapshot()
		lines, _, err := resend.ReadJournal(bytes.NewReader(data))
		if err != nil {
			return false
		}
		cs = resend.Chains(lines, 0)
		if len(cs) != 2 {
			return false
		}
		for _, c := range cs {
			if c.Resends < 2 || c.Timeouts < 2 {
				return false
			}
		}
		return true
	})
	for _, o := range f.exch.sells() {
		if o.LimitPrice < 0.02-1e-12 {
			t.Errorf("sell sent at %g, under the mid floor and min premium 0.02", o.LimitPrice)
		}
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	amends := 0
	for sc.Scan() {
		var l orders.OrderLog
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Event != orders.EventAmended {
			continue
		}
		amends++
		if l.LimitPrice < 0.02-1e-12 {
			t.Errorf("amended to %g, under the mid floor and min premium 0.02", l.LimitPrice)
		}
	}
	if amends == 0 {
		t.Error("the entry must step down while resting")
	}

	for _, c := range cs {
		if c.Trigger != orders.TriggerEntry || c.Resends < 2 || c.Timeouts < 2 || c.Outcome == resend.OutcomeFilled {
			t.Errorf("chain %+v: want an entry re-sent at least twice after timeouts, unfilled", c)
		}
	}
}
