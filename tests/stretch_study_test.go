package tests

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/gex"
	"optionsbot/internal/marketdata"
	"optionsbot/internal/recorder"
	"optionsbot/internal/replay"
	"optionsbot/internal/strategy"
)

// The expiry-stretch study (#1003): cmd/stress -replay -stretches 1.5,2.2
// replays the same recorded books once per expiry_stretch and reports net,
// worst week, drawdown, margin used and the time slots waited for a free
// expiry (no_free_expiry). The bot's stretch stays 1.5.

// Month-ends only, as Deribit lists past the weeklies (2026-12-05's chain).
var (
	dec25 = time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	jan29 = time.Date(2027, 1, 29, 8, 0, 0, 0, time.UTC)
	feb26 = time.Date(2027, 2, 26, 8, 0, 0, 0, time.UTC)
	mar26 = time.Date(2027, 3, 26, 8, 0, 0, 0, time.UTC)
)

// monthEndBook is a BTC book with month-end expiries only, strikes ±40 % of
// spot every 2,000, IV 50 %, a ±2 % spread (as synthBook).
func monthEndBook(at time.Time, spot float64) []gex.SummaryRow {
	var rows []gex.SummaryRow
	for _, exp := range []time.Time{dec25, jan29, feb26, mar26} {
		if !exp.After(at) {
			continue
		}
		t := exp.Sub(at).Hours() / 24 / 365
		for k := math.Round(spot*0.6/2000) * 2000; k <= spot*1.4; k += 2000 {
			for _, typ := range []string{"call", "put"} {
				p := coinPrice(typ, spot, k, t, 0.5)
				bid, ask := p*0.98, p*1.02
				if p < 0.0001 {
					bid = 0
				}
				rows = append(rows, gex.SummaryRow{
					InstrumentName:  fmt.Sprintf("BTC-%s-%.0f-%s", strings.ToUpper(exp.Format("2Jan06")), k, strings.ToUpper(typ[:1])),
					UnderlyingPrice: spot, MarkIV: 50, BidPrice: bid, AskPrice: ask, MidPrice: (bid + ask) / 2, MarkPrice: p,
					OpenInterest: 100,
				})
			}
		}
	}
	return rows
}

// idleSlotBooks is the 12-06 situation: the 50-DTE slot still holds a 25DEC
// strangle (19 DTE, inside the 25-DTE slot's 16–35 window), so the 25-DTE
// slot's own expiry is taken and the next one, 29JAN, is 54 DTE away: past
// 25 × 1.5 = 37, within 25 × 2.2 = 55. Three flat days after one of warm-up,
// ending before 25DEC's 15-DTE roll (12-09 09:00).
func idleSlotBooks(t *testing.T) ([]recorder.Snapshot, replay.Settings) {
	t.Helper()
	dir := t.TempDir()
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	src := &fakeSummary{}
	rec := recorder.New(src, func() float64 { return 50 }, dir, time.Hour)
	for h := 0; h < 4*24; h++ {
		src.at = start.Add(time.Duration(h) * time.Hour)
		src.rows = monthEndBook(src.at, 100000)
		if _, err := rec.Snapshot(src.at); err != nil {
			t.Fatalf("hour %d: %v", h, err)
		}
	}
	snaps, err := recorder.ReadDir(dir, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	from := start.AddDate(0, 0, 1)
	cfg := replayConfig(t, "sma")
	slot50 := config.StrangleSlot{TargetDTE: 50, EntryDelta: 0.16}
	tt := dec25.Sub(from).Hours() / 24 / 365
	book := []replay.StartLeg{
		{Slot: slot50, Instrument: "BTC-25DEC26-112000-C", Qty: 0.1, Price: coinPrice("call", 100000, 112000, tt, 0.5)},
		{Slot: slot50, Instrument: "BTC-25DEC26-90000-P", Qty: 0.1, Price: coinPrice("put", 100000, 90000, tt, 0.5)},
	}
	closes, dvol := flatHistory(start)
	return snaps, replay.Settings{Cfg: cfg, From: from, Equity: 1, Closes: closes, DVOL: dvol, Book: book}
}

// Scenario: the study — given recorded books and the two stretch values, when
// both runs finish, then result, worst week, drawdown and utilisation are
// reported for each, with the time a slot waited for a free expiry.
func TestReplay_StretchStudyReportsBothValues(t *testing.T) {
	t.Parallel()
	snaps, set := idleSlotBooks(t)
	shipped := set.Cfg.ExpiryStretch
	rows, err := replay.StretchStudy(snaps, set, replay.StretchValues)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Stretch != 1.5 || rows[1].Stretch != 2.2 {
		t.Fatalf("rows = %+v, want 1.5 then 2.2", rows)
	}
	today, wide := rows[0].Result, rows[1].Result
	// Waits count only on decisions where entries run, as the bot journals
	// the skip (not while frozen, without fresh GEX, …), so not every hour.
	if today.NoFreeExpiryHours < 24 || today.NoFreeExpiryDays < 2 {
		t.Errorf("1.5: waited %.0f slot-hours on %d days; want the 25-DTE slot idle for days (29JAN past its 37-DTE reach)",
			today.NoFreeExpiryHours, today.NoFreeExpiryDays)
	}
	if today.EmptySlotHours < today.NoFreeExpiryHours {
		t.Errorf("1.5: empty %.0f slot-hours < waiting %.0f; a waiting slot is empty", today.EmptySlotHours, today.NoFreeExpiryHours)
	}
	if soldOn(today, "29JAN27") {
		t.Error("1.5: 29JAN sold; it is past the 25-DTE slot's reach")
	}
	if wide.NoFreeExpiryHours != 0 || wide.NoFreeExpiryDays != 0 {
		t.Errorf("2.2: waited %.0f slot-hours on %d days; want none (29JAN within 55 DTE)", wide.NoFreeExpiryHours, wide.NoFreeExpiryDays)
	}
	if !soldOn(wide, "29JAN27") || wide.Entries == 0 {
		t.Errorf("2.2: entries %d; want the 25-DTE slot to open on 29JAN", wide.Entries)
	}
	if wide.EmptySlotHours >= today.EmptySlotHours {
		t.Errorf("empty slot-hours 2.2 = %.0f, 1.5 = %.0f; want fewer with the wider reach", wide.EmptySlotHours, today.EmptySlotHours)
	}
	if wide.AvgIM <= today.AvgIM {
		t.Errorf("average IM 2.2 = %.4f, 1.5 = %.4f; the extra strangle uses margin", wide.AvgIM, today.AvgIM)
	}
	if set.Cfg.ExpiryStretch != shipped || shipped != config.FixedExpiryStretch {
		t.Errorf("the study changed the caller's stretch: %g, shipped %g", set.Cfg.ExpiryStretch, shipped)
	}

	md := replay.StretchMarkdown("BTC", rows, replay.MissingDays(snaps, set.From, set.To))
	for _, w := range []string{"### BTC — expiry_stretch, REPLAYED", "Net BTC", "Worst week (% of balance)", "Max drawdown BTC",
		"IM avg / max (% of balance)", "Slot-hours waiting (no_free_expiry)", "Days with a wait", "Empty slot-hours",
		"| 1.5 | 25→37, 50→75 |", "| 2.2 | 25→55, 50→110 |"} {
		if !strings.Contains(md, w) {
			t.Errorf("table lacks %q:\n%s", w, md)
		}
	}
	if replay.StretchMarkdown("BTC", nil, nil) != "" {
		t.Error("no rows: want no table")
	}
}

// With IM at or over the limit the bot journals margin_limit before any
// expiry is picked (open.go), so the study counts no no_free_expiry wait;
// the slot is still empty. The journal's limit (0.01 %) sits under the held
// strangle's IM all the way, MM far under its 35 %.
func TestReplay_StretchWaitNotCountedOverTheIMLimit(t *testing.T) {
	t.Parallel()
	snaps, set := idleSlotBooks(t)
	set.Limits = []replay.LimitAt{{At: set.From.Add(-time.Hour), LimitPct: 0.01}}
	rows, err := replay.StretchStudy(snaps, set, []float64{config.FixedExpiryStretch})
	if err != nil {
		t.Fatal(err)
	}
	res := rows[0].Result
	if res.MaxMMPct >= set.Cfg.MaxMMPct {
		t.Fatalf("MM %.1f%% ≥ %.0f%%: the MM limit, not the IM limit, would stop entries", res.MaxMMPct, set.Cfg.MaxMMPct)
	}
	if res.NoFreeExpiryHours != 0 || res.NoFreeExpiryDays != 0 {
		t.Errorf("IM over the limit: waited %.0f slot-hours on %d days; want 0 (the bot journals margin_limit)", res.NoFreeExpiryHours, res.NoFreeExpiryDays)
	}
	if res.EmptySlotHours < 24 {
		t.Errorf("empty %.0f slot-hours; want the 25-DTE slot empty for days", res.EmptySlotHours)
	}
	if res.Entries != 0 {
		t.Errorf("entries %d over the IM limit; want none", res.Entries)
	}
}

// soldOn reports whether the replay sold an option of the expiry (e.g. "29JAN27").
func soldOn(r replay.Result, expiry string) bool {
	for _, f := range r.Fills {
		if f.Kind == "open" && strings.Contains(f.Instrument, "-"+expiry+"-") {
			return true
		}
	}
	return false
}

// Scenario: protection stays — given a close-only exit, then that expiry is
// not re-sold by the same slot, under today's stretch or the wider one.
// The replay, the backtest and the bot share this rule (ClosedExpiries.WithHeld
// into SelectSlotExpiry).
func TestReplay_StretchKeepsTheCloseOnlyExpiry(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) // 25DEC 20 DTE, 29JAN 55 DTE
	var insts []*marketdata.Instrument
	for _, exp := range []time.Time{dec25, jan29, feb26} {
		insts = append(insts, &marketdata.Instrument{Name: "BTC-" + strings.ToUpper(exp.Format("2Jan06")) + "-100000-C", Expiry: exp, OptionType: "call", Strike: 100000})
	}
	closed := strategy.ClosedExpiries{}
	closed.Hold(25, 0.16, dec25) // the 25DEC call bought back close-only on 12-03

	cases := []struct {
		name      string
		stretch   float64
		otherSlot map[time.Time]bool // expiries other slots hold
		want      time.Time
		pick      marketdata.ExpiryPick
	}{
		{"1.5 waits (today)", 1.5, nil, time.Time{}, marketdata.PickAllHeld},
		{"2.2 takes 29JAN", 2.2, nil, jan29, marketdata.PickStretched},
		{"2.2 with 29JAN held waits", 2.2, map[time.Time]bool{jan29: true}, time.Time{}, marketdata.PickAllHeld},
	}
	for _, c := range cases {
		held := closed.WithHeld(c.otherSlot, insts, 25, 0.16)
		got, pick := strategy.SelectSlotExpiry(insts, now, 25, config.FixedMaxDTEDeviation, 15, c.stretch, held)
		if got.Equal(dec25) {
			t.Errorf("%s: re-sold the close-only 25DEC", c.name)
		}
		if !got.Equal(c.want) || pick != c.pick {
			t.Errorf("%s: %s (pick %d), want %s (pick %d)", c.name, got.Format("02Jan06"), pick, c.want.Format("02Jan06"), c.pick)
		}
	}
	// Another slot may still take that expiry: the hold is per slot.
	held := closed.WithHeld(nil, insts, 50, 0.16)
	if held[dec25] {
		t.Error("the 50-DTE slot sees 25DEC held; the close-only hold is the 25-DTE slot's alone")
	}
}

// -stretch on the modelled paths replaced a fixed target × 3/2: at the bot's
// 1.5 the reach is the same for every shipped slot.
func TestReplay_StretchReachAtTodaysValueIsUnchanged(t *testing.T) {
	t.Parallel()
	for _, dte := range []int{25, 30, 50} {
		if got := marketdata.StretchHi(dte, config.FixedMaxDTEDeviation, config.FixedExpiryStretch); got != max(dte+config.FixedMaxDTEDeviation, dte*3/2) {
			t.Errorf("slot %d: reach %d, want %d", dte, got, max(dte+config.FixedMaxDTEDeviation, dte*3/2))
		}
	}
}

func TestReplay_ParseStretches(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want []float64
		bad  bool
	}{
		{"1.5,2.2", []float64{1.5, 2.2}, false},
		{"all", replay.StretchValues, false},
		{" 1 , 4 ", []float64{1, 4}, false},
		{"0.9", nil, true},
		{"4.5", nil, true},
		{"1.5,x", nil, true},
		{"", nil, true},
	}
	for _, c := range cases {
		got, err := replay.ParseStretches(c.in)
		if (err != nil) != c.bad {
			t.Errorf("%q: err %v, want error %v", c.in, err, c.bad)
			continue
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%q = %v, want %v", c.in, got, c.want)
		}
	}
	snaps, set := idleSlotBooks(t)
	if _, err := replay.StretchStudy(snaps, set, []float64{0.5}); err == nil {
		t.Error("stretch 0.5: want a refusal")
	}
	if _, err := replay.StretchStudy(snaps, replay.Settings{}, []float64{1.5}); err == nil {
		t.Error("no settings: want an error")
	}
}
