package tests

import (
	"math"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/orders"
	"optionsbot/internal/recorder"
	"optionsbot/internal/replay"
)

// The stop-loss study (#1000): cmd/stress -replay -stopvariants all replays
// the same recorded books once per stop rule — today's 2× stop, no premium
// stop while |Δ| stays under the entry delta plus a margin, a higher multiple
// for calls in a fall — and prints net, worst week, drawdown and peak margin
// for each. The bot's stop is unchanged.

// spikeBooks is three calm days, then spot eases 2 % over a day and, at one
// hour, every call's price is eight times its own with its delta unchanged — the 12-04
// shape (an implied-volatility jump, price moving away from the calls) —
// and is back to normal the hour after. A day later the calls trade where
// they did before the spike.
func spikeBooks(t *testing.T) ([]recorder.Snapshot, replay.Settings, time.Time) {
	return spikeBooksOn(t, -0.02, 0)
}

// spikeBooksOn is spikeBooks with spot moving by move over the day before
// the spike, and every expiry but the nearest (whose future is the replay's
// spot) quoting its future basis above spot — a contango.
func spikeBooksOn(t *testing.T, move, basis float64) ([]recorder.Snapshot, replay.Settings, time.Time) {
	t.Helper()
	dir := t.TempDir()
	start := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)
	record(t, dir, start, 7*24, func(h int) float64 {
		if h < 4*24 {
			return 100000
		}
		return 100000 * (1 + move*min(1, float64(h-4*24)/24))
	})
	snaps, err := recorder.ReadDir(dir, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	spike := start.Add(5*24*time.Hour + 2*time.Hour)
	for i := range snaps {
		nearest := time.Time{}
		for _, q := range snaps[i].Quotes {
			if nearest.IsZero() || q.Expiry.Before(nearest) {
				nearest = q.Expiry
			}
		}
		for j, q := range snaps[i].Quotes {
			if !q.Expiry.Equal(nearest) {
				q.UnderlyingPrice *= 1 + basis
			}
			if q.OptionType == "call" && snaps[i].At.Equal(spike) {
				q.Bid, q.Ask, q.Mid, q.Mark = 8*q.Bid, 8*q.Ask, 8*q.Mid, 8*q.Mark
			}
			snaps[i].Quotes[j] = q
		}
	}
	closes, dvol := flatHistory(start)
	return snaps, replay.Settings{Cfg: replayConfig(t, "sma"), From: start.AddDate(0, 0, 3), Equity: 1, Closes: closes, DVOL: dvol}, spike
}

// Scenario: the study compares the variants — given recorded books with the
// spike, when the replays finish, then each rule reports net, worst week,
// drawdown and peak margin against today's, and the rules that hold a far
// call's stop hold it.
func TestReplay_StopStudyComparesTheVariants(t *testing.T) {
	t.Parallel()
	snaps, set, spike := spikeBooks(t)
	shipped := set.Cfg.StopLossMultiplier
	variants, err := replay.ParseStopVariants("today,deltagate:0.1,fallcall:8")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := replay.StopStudy(snaps, set, variants)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	today, gate, fall := rows[0], rows[1], rows[2]
	if today.Result.Stops == 0 || len(today.Result.StopLog) != today.Result.Stops || today.Result.StopsHeld != 0 {
		t.Fatalf("today: stops %d, logged %d, held %d; want the spike to stop the calls", today.Result.Stops, len(today.Result.StopLog), today.Result.StopsHeld)
	}
	for _, s := range today.Result.StopLog {
		if !s.At.Equal(spike) || !strings.HasSuffix(s.Instrument, "-C") || s.Price <= 0 || s.Premium <= 0 {
			t.Errorf("today's stop %+v: want a call bought back at the spike, with its price and premium", s)
		}
	}
	pct, ok := today.DayLater.OverpaidPct()
	if today.DayLater.Known == 0 || !ok || pct <= 100 {
		t.Errorf("today: day-later %+v (%.0f %%); want the stop paid well over the mid a day later", today.DayLater, pct)
	}
	for _, r := range []replay.StopRow{gate, fall} {
		if r.Result.StopsHeld == 0 || r.Result.Stops >= today.Result.Stops {
			t.Errorf("%s: stops %d (today %d), held %d; want the far calls' stops held", r.Variant, r.Result.Stops, today.Result.Stops, r.Result.StopsHeld)
		}
		if r.Result.Net <= today.Result.Net {
			t.Errorf("%s: net %.5f, today %.5f; holding through a spike that reverts should not lose more", r.Variant, r.Result.Net, today.Result.Net)
		}
	}
	if set.Cfg.StopLossMultiplier != shipped || shipped != 2 {
		t.Errorf("the study changed the caller's stop: %.2f, shipped %.2f", set.Cfg.StopLossMultiplier, shipped)
	}

	md := replay.StopStudyMarkdown("BTC", rows, replay.MissingDays(snaps, set.From, set.To))
	for _, w := range []string{"### BTC — stop-loss rules", "Net (% of balance)", "Worst week (% of balance)", "Max drawdown (% of balance)",
		"Peak IM (% of balance)", "Paid over the mid a day later (% of premium)", "Stops held", "| today |", "| deltagate:0.1 |", "| fallcall:8 |"} {
		if !strings.Contains(md, w) {
			t.Errorf("table lacks %q:\n%s", w, md)
		}
	}
	if replay.StopStudyMarkdown("BTC", nil, nil) != "" {
		t.Error("no rows: want no table")
	}
	if _, err := replay.StopStudy(snaps, replay.Settings{}, variants); err == nil {
		t.Error("no settings: want an error")
	}
}

// Scenario: protection is unchanged meanwhile — a leg that loses 2× its
// premium is bought back at market as today: the replay's default rule (the
// zero value, cmd/stress's default "today") is the bot's stop, with the
// same result as the explicit rule.
func TestReplay_StopStudyTodayIsTheBotsStop(t *testing.T) {
	t.Parallel()
	snaps, set, spike := spikeBooks(t)
	def, err := replay.Run(snaps, set)
	if err != nil {
		t.Fatal(err)
	}
	v, err := replay.ParseStopVariant("today")
	if err != nil || v != (replay.StopVariant{}) {
		t.Fatalf("today = %+v (%v); want the zero value", v, err)
	}
	set.Stop = v
	explicit, err := replay.Run(snaps, set)
	if err != nil {
		t.Fatal(err)
	}
	if def.Stops == 0 || def.Stops != explicit.Stops || def.Net != explicit.Net {
		t.Errorf("default: stops %d net %.6f; today: stops %d net %.6f — want the same stop", def.Stops, def.Net, explicit.Stops, explicit.Net)
	}
	stopped := false
	for _, f := range def.Fills {
		if f.Why == "STOP" && f.At.Equal(spike) && f.Kind == "close" {
			stopped = true
		}
	}
	if !stopped {
		t.Error("the default rule did not buy the calls back at the spike")
	}
}

// fallcall measures the fall from the spot at the sale, not from the sold
// expiry's future: with far futures 1 % over spot and spot up 0.5 % at the
// spike, price moved towards the calls, so they are stopped at 2× as today
// (#1000 review: the sale's future made it count as a fall and held them).
func TestReplay_StopStudyFallMeasuredFromSpot(t *testing.T) {
	t.Parallel()
	snaps, set, spike := spikeBooksOn(t, 0.005, 0.01)
	rows, err := replay.StopStudy(snaps, set, []replay.StopVariant{{}, {Kind: replay.StopFallCall, Multiple: 8}})
	if err != nil {
		t.Fatal(err)
	}
	today, fall := rows[0].Result, rows[1].Result
	if today.Stops == 0 {
		t.Fatal("today: want the spike to stop the calls")
	}
	var nearest time.Time
	byName := map[string]recorder.Quote{}
	for _, s := range snaps {
		if s.At.Equal(spike) {
			byName = s.ByName()
			for _, q := range s.Quotes {
				if nearest.IsZero() || q.Expiry.Before(nearest) {
					nearest = q.Expiry
				}
			}
		}
	}
	far := 0
	for _, s := range today.StopLog {
		if q, ok := byName[s.Instrument]; ok && !q.Expiry.Equal(nearest) {
			far++
		}
	}
	if far == 0 {
		t.Fatalf("no stopped call on a far expiry (stops %+v): the test needs one whose future is over spot", today.StopLog)
	}
	if fall.Stops != today.Stops || fall.StopsHeld != 0 || fall.Net != today.Net {
		t.Errorf("fallcall:8: stops %d held %d net %.6f; today stops %d net %.6f — spot rose since the sale, want the 2× stop as today",
			fall.Stops, fall.StopsHeld, fall.Net, today.Stops, today.Net)
	}
}

func TestStopMultiple(t *testing.T) {
	t.Parallel()
	call := func(delta float64, live bool, soldAt float64) *orders.Position {
		return &orders.Position{OptionType: "call", MarkLive: live, UnderlyingPrice: soldAt, CurrentGreeks: orders.Greeks{Delta: delta}}
	}
	put := &orders.Position{OptionType: "put", MarkLive: true, UnderlyingPrice: 100, CurrentGreeks: orders.Greeks{Delta: -0.18}}
	gate := replay.StopVariant{Kind: replay.StopDeltaGate, Margin: 0.10}
	fall := replay.StopVariant{Kind: replay.StopFallCall, Multiple: 3}
	inf := math.Inf(1)
	cases := []struct {
		name string
		v    replay.StopVariant
		p    *orders.Position
		spot float64
		want float64
	}{
		{"today, any leg", replay.StopVariant{}, call(0.24, true, 100), 90, 2},
		{"gate, under entry + margin", gate, call(0.24, true, 100), 90, inf},
		{"gate, put under it too", gate, put, 90, inf},
		{"gate, at entry + margin", gate, call(0.26, true, 100), 90, 2},
		{"gate, past it", gate, call(0.29, true, 100), 90, 2},
		{"gate, stale mark: as today", gate, call(0.10, false, 100), 90, 2},
		{"fall, call with spot under its sale", fall, call(0.24, true, 100), 90, 3},
		{"fall, call with spot over its sale", fall, call(0.24, true, 100), 110, 2},
		{"fall, spot at its sale", fall, call(0.24, true, 100), 100, 2},
		{"fall, sale's spot unknown", fall, call(0.24, true, 0), 90, 2},
		{"fall, a put", fall, put, 90, 2},
	}
	for _, c := range cases {
		if got := replay.StopMultiple(c.v, c.p, 0.16, 2, c.spot); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParseStopVariants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want []string
		bad  bool
	}{
		{"all", []string{"today", "deltagate:0.05", "deltagate:0.1", "deltagate:0.14", "fallcall:3", "fallcall:4"}, false},
		{"today, deltagate:0.1 ,fallcall:2.5", []string{"today", "deltagate:0.1", "fallcall:2.5"}, false},
		{"", nil, true},
		{"today,", nil, true},
		{"deltagate", nil, true},
		{"deltagate:0", nil, true},
		{"deltagate:1", nil, true},
		{"fallcall:0", nil, true},
		{"fallcall:-2", nil, true},
		{"widen:3", nil, true},
	}
	for _, c := range cases {
		got, err := replay.ParseStopVariants(c.in)
		if (err != nil) != c.bad {
			t.Errorf("%q: err %v, want error %v", c.in, err, c.bad)
			continue
		}
		var names []string
		for _, v := range got {
			names = append(names, v.String())
		}
		if strings.Join(names, ",") != strings.Join(c.want, ",") {
			t.Errorf("%q = %v, want %v", c.in, names, c.want)
		}
	}
}

// fallcall:K is a higher multiple: K at or under the stop multiple is
// refused, every other rule passes.
func TestStopVariantCheck(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in  string
		bad bool
	}{{"today", false}, {"deltagate:0.1", false}, {"fallcall:3", false}, {"fallcall:2.01", false}, {"fallcall:2", true}, {"fallcall:1", true}} {
		v, err := replay.ParseStopVariant(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if err := v.Check(2); (err != nil) != c.bad {
			t.Errorf("%s: Check(2) = %v, want error %v", c.in, err, c.bad)
		}
	}
}

// The day-later cost prices only stops under the delta exit, against the
// first snapshot at least 24 h on; a stop with no such snapshot, or whose
// instrument is not in it, is counted but not priced.
func TestStopsDayLater(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC)
	q := func(name string, bid, ask float64) recorder.Quote {
		return recorder.Quote{Instrument: name, Bid: bid, Ask: ask}
	}
	snaps := []recorder.Snapshot{
		{At: t0, Quotes: []recorder.Quote{q("A", 0.04, 0.05), q("B", 0.04, 0.05)}},
		{At: t0.Add(23 * time.Hour), Quotes: []recorder.Quote{q("A", 0.001, 0.003)}},
		{At: t0.Add(24*time.Hour + time.Minute), Quotes: []recorder.Quote{q("A", 0.009, 0.011)}},
	}
	stops := []replay.StopFill{
		{At: t0, Instrument: "A", Qty: 2, Price: 0.05, Premium: 0.03, Delta: 0.24},  // priced: (0.05 − 0.01) × 2
		{At: t0, Instrument: "B", Qty: 1, Price: 0.05, Premium: 0.015, Delta: 0.22}, // not in the later book
		{At: t0, Instrument: "A", Qty: 1, Price: 0.05, Premium: 0.015, Delta: 0.31}, // at the delta exit: not counted
		{At: t0.Add(time.Hour), Instrument: "A", Qty: 1, Price: 0.05, Premium: 0.015, Delta: 0.2},
	}
	got := replay.StopsDayLater(snaps, stops, 0.30)
	if got.Stops != 4 || got.UnderExit != 3 || got.Known != 1 || math.Abs(got.Overpaid-0.08) > 1e-12 || math.Abs(got.Premium-0.03) > 1e-12 {
		t.Errorf("day later = %+v; want 4 stops, 3 under the exit, 1 priced: overpaid 0.08 on premium 0.03", got)
	}
	if pct, ok := got.OverpaidPct(); !ok || math.Abs(pct-0.08/0.03*100) > 1e-9 {
		t.Errorf("overpaid %% = %.2f (%v)", pct, ok)
	}
	if _, ok := (replay.DayLater{}).OverpaidPct(); ok {
		t.Error("nothing priced: want no percentage")
	}
}
