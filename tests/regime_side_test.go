package tests

import (
	"strings"
	"testing"
	"time"

	"optionsbot/internal/gex"
	"optionsbot/internal/risk"
	"optionsbot/internal/strategy"
)

// 2026-10-09 00:00 UTC: the negative gamma regime was confirmed, the freeze
// lifted and ETH, in a bear trend, topped up its puts (2200-P, 2100-P). Under a
// confirmed negative regime the side the trend runs toward is no longer sold.

func TestRegimeSideBlockReason(t *testing.T) {
	neg := risk.Status{RegimeUsed: true, RegimeKnown: true, RegimeNegative: true}
	pos := risk.Status{RegimeUsed: true, RegimeKnown: true}
	cases := []struct {
		typ              string
		trend, structure int
		st               risk.Status
		blocked          bool
	}{
		{"put", -1, 0, neg, true},
		{"call", -1, 0, neg, false},
		{"call", 1, 0, neg, true},
		{"put", 1, 0, neg, false},
		{"put", 0, 0, neg, false}, // no trend, no structure: both sides
		{"call", 0, 0, neg, false},
		{"put", -1, 0, pos, false},                               // regime not negative
		{"put", -1, 0, risk.Status{RegimeNegative: true}, false}, // regime not used by the policy
		// #550: a neutral trend inside a down structure still holds puts, not calls.
		{"put", 0, -1, neg, true},
		{"call", 0, -1, neg, false},
		{"call", 0, 1, neg, true},
		{"put", 0, 1, neg, false},
		{"put", 0, -1, pos, false}, // the structure alone never blocks outside a confirmed negative regime
		{"put", 1, -1, neg, false}, // a bull trend (a breakout) wins over the structure
		{"call", -1, 1, neg, false},
	}
	for _, c := range cases {
		got := strategy.RegimeSideBlockReason(c.typ, c.trend, c.structure, c.st)
		if (got != "") != c.blocked {
			t.Errorf("%s, trend %d, structure %d, negative %v: blocked = %q, want %v", c.typ, c.trend, c.structure, c.st.RegimeNegative, got, c.blocked)
		}
	}
	if got := strategy.RegimeSideBlockReason("put", 0, -1, neg); !strings.Contains(got, "downtrend (SMA9 < SMA21, price under SMA21)") {
		t.Errorf("structure hold reason = %q, want it to name the downtrend", got)
	}
}

// TrendStructure is the slow SMA structure: down while SMA9 < SMA21 and price
// is under SMA21, up in the mirror case, else none.
func TestTrendStructure(t *testing.T) {
	cases := []struct {
		price, sma9, sma21 float64
		want               int
	}{
		{106000, 104900, 110860, -1}, // over SMA9 (the trend reads neutral) but under SMA21
		{100000, 104900, 110860, -1},
		{112000, 104900, 110860, 0}, // back over SMA21
		{95000, 110000, 104000, 0},  // SMA9 over SMA21 but price under SMA21
		{112000, 110000, 104000, 1},
		{100000, 0, 110860, 0}, // no SMA yet
		{0, 104900, 110860, 0},
	}
	for _, c := range cases {
		if got := strategy.TrendStructure(c.price, c.sma9, c.sma21); got != c.want {
			t.Errorf("TrendStructure(%v, %v, %v) = %d, want %d", c.price, c.sma9, c.sma21, got, c.want)
		}
	}
}

// withDownStructureNeutralTrend: the bear slide of withBearTrendAboveFlip
// (SMA9 ≈ 104.9k, SMA21 ≈ 110.9k) with spot bounced to 106k — over SMA9, so
// the SMA trend reads neutral, still under SMA21 (#550: 2026-10-28 stable ETH
// repaired a 558-lot put in such a 40-second neutral).
func (f *strategyFixture) withDownStructureNeutralTrend() {
	f.withBearTrendAboveFlip()
	f.market.price = 106000
	f.gex = fixedGEX{&gex.Snapshot{Regime: "NEGATIVE/ACCELERATION", Spot: 106000, GammaFlip: 90000, GammaFlipFound: true}}
}

func TestStrategy_DownStructureNeutralTrendHoldsPutRepair(t *testing.T) {
	f := newStrategyFixture(t)
	f.withLoneCall(0.1)
	f.withDownStructureNeutralTrend()
	f.startRun()

	eventually(t, 2*time.Second, "repair held by the structure and journaled", func() bool {
		return f.skips(strategy.SkipRepairHeld+": put confirmed negative gamma regime in a downtrend") > 0
	})
	time.Sleep(50 * time.Millisecond)
	if n := putSells(f); n != 0 {
		t.Errorf("a neutral trend inside a down structure must not repair the put, got %d put sells", n)
	}
}

func TestStrategy_DownStructureNeutralTrendEntersCallOnly(t *testing.T) {
	f := newStrategyFixture(t)
	f.withDownStructureNeutralTrend()
	f.startRun()

	eventually(t, 2*time.Second, "call submitted", func() bool { return len(f.exch.sells()) >= 1 })
	time.Sleep(50 * time.Millisecond)
	for _, o := range f.exch.sells() {
		if o.Instrument != f.call {
			t.Errorf("no new puts in a confirmed negative regime with a down structure, got %s", o.Instrument)
		}
	}
}

// withBearTrendAboveFlip: a confirmed negative regime and a bear trend, with
// spot above the flip — GEX sheds nothing; only the regime rule applies.
func (f *strategyFixture) withBearTrendAboveFlip() {
	f.withPutSheddingRegime() // the bear trend from the daily closes
	f.gex = fixedGEX{&gex.Snapshot{Regime: "NEGATIVE/ACCELERATION", Spot: 100000, GammaFlip: 90000, GammaFlipFound: true}}
	f.withConfirmedRegime("NEGATIVE/ACCELERATION")
}

func TestStrategy_NegativeRegimeBearTrendEntersCallOnly(t *testing.T) {
	f := newStrategyFixture(t)
	f.withBearTrendAboveFlip()
	f.startRun()

	eventually(t, 2*time.Second, "call submitted", func() bool { return len(f.exch.sells()) >= 1 })
	time.Sleep(50 * time.Millisecond)
	for _, o := range f.exch.sells() {
		if o.Instrument != f.call {
			t.Errorf("no new puts in a confirmed negative regime with a bear trend, got %s", o.Instrument)
		}
	}
}

func TestStrategy_NegativeRegimeBearTrendHoldsPutRepair(t *testing.T) {
	f := newStrategyFixture(t)
	f.withLoneCall(0.1)
	f.withBearTrendAboveFlip()
	f.startRun()

	eventually(t, 2*time.Second, "repair held and journaled", func() bool {
		return f.skips(strategy.SkipRepairHeld+": put confirmed negative gamma regime in a bear trend") > 0
	})
	time.Sleep(50 * time.Millisecond)
	if n := putSells(f); n != 0 {
		t.Errorf("the put must not be repaired, got %d sells", n)
	}
}

func TestStrategy_NegativeRegimeBearTrendHoldsTopUp(t *testing.T) {
	f := newStrategyFixture(t)
	f.withOpenStrangle(0.1, 0.02)
	f.exch.imPerLot = 0.5 // the 20 % limit fits 4 lots: a 0.3 top-up is due
	f.withBearTrendAboveFlip()
	f.startRun()

	eventually(t, 2*time.Second, "top-up held and journaled", func() bool { return f.skips(strategy.SkipRegimeSide) > 0 })
	time.Sleep(50 * time.Millisecond)
	if n := len(f.exch.sells()); n != 0 {
		t.Errorf("a top-up sells both sides or none: got %d sells", n)
	}
	for _, e := range f.journal.events("skipped") {
		if strings.HasPrefix(e.reason, strategy.SkipRegimeSide) && !strings.Contains(e.reason, "no new puts") {
			t.Errorf("reason = %q", e.reason)
		}
	}
}
