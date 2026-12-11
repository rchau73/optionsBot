package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/evidence"
	"optionsbot/internal/orders"
	"optionsbot/internal/perf"
)

// Hedge only in the weekly evidence (#1061): the weeks a bot sold no options
// are marked, kept out of the replay gap, its trend and the twelve-week
// scoreboard (listed with the reason), and the mvp vs stable A/B is put side
// by side, percentages only.

func hoAt(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, time.UTC) }

func hoInputs(switches ...evidence.HedgeOnlySwitch) evidence.HedgeOnlyInputs {
	return evidence.HedgeOnlyInputs{Switches: switches, Read: true, Source: "data/btc/orders.log (hedge_mode_changed lines)"}
}

// hoWeek is the evidence fixture's comparable week (books cover it) with the
// given hedge-only journal.
func hoWeek(t *testing.T, ho evidence.HedgeOnlyInputs) (evidence.Inputs, evidence.Report) {
	t.Helper()
	snaps := evRecord(t)
	in := evInputs(t, snaps)
	in.Recorded = covSets(snaps)
	in.HedgeOnly = ho
	return in, evidence.Build(in)
}

func hoMarkdown(t *testing.T, r evidence.Report) string {
	t.Helper()
	var b bytes.Buffer
	if err := evidence.WriteMarkdown(&b, r); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The intervals: a stretch before the week carries in, one never switched off
// runs to the week's end, the hedge switched off ends hedge only.
func TestEvidenceHedgeOnly_Intervals(t *testing.T) {
	t.Parallel()
	on := func(at time.Time) evidence.HedgeOnlySwitch { return evidence.HedgeOnlySwitch{At: at, On: true} }
	off := func(at time.Time) evidence.HedgeOnlySwitch { return evidence.HedgeOnlySwitch{At: at, On: false} }
	cases := []struct {
		name   string
		in     evidence.HedgeOnlyInputs
		status string
		hours  float64
		text   string
	}{
		{"on before the week, never off", hoInputs(on(hoAt(8, 9))), evidence.HedgeOnlyWhole, 168, "whole week"},
		{"on in the middle of the week", hoInputs(on(hoAt(15, 12))), evidence.HedgeOnlyPart, 84, "part (84.0 h)"},
		{"on and off inside the week", hoInputs(on(hoAt(13, 0)), off(hoAt(13, 6)), on(hoAt(17, 0)), off(hoAt(17, 6))), evidence.HedgeOnlyPart, 12, "part (12.0 h)"},
		{"on and off before the week", hoInputs(on(hoAt(5, 0)), off(hoAt(9, 0))), evidence.HedgeOnlyNo, 0, "no"},
		{"on after the week", hoInputs(on(hoAt(20, 0))), evidence.HedgeOnlyNo, 0, "no"},
		{"an off without an on, a repeated on", hoInputs(off(hoAt(13, 0)), on(hoAt(16, 0)), on(hoAt(17, 0))), evidence.HedgeOnlyPart, 72, "part (72.0 h)"},
		{"no switch in the journal", hoInputs(), evidence.HedgeOnlyNo, 0, "no"},
		{"journal not read", evidence.HedgeOnlyInputs{Note: "journal not read"}, evidence.HedgeOnlyNotRecorded, 0, "not recorded"},
	}
	for _, c := range cases {
		h := evidence.BuildHedgeOnlyWeek(c.in, evWeek.From, evWeek.To)
		if h.Status != c.status || math.Abs(h.Hours-c.hours) > 1e-9 || h.Text() != c.text || h.Line() != "hedge only: "+c.text {
			t.Errorf("%s: %+v (%q), want %s %.0f h %q", c.name, h, h.Line(), c.status, c.hours, c.text)
		}
	}
	if (evidence.HedgeOnlyWeek{}).Text() != evidence.NotMeasured {
		t.Error("a report written before the field reads not measured")
	}
}

// Scenario: the futures hedge was switched off while hedge only was on → hedge
// only ends at that line. Old lines are read from their detail, new ones from
// options_off; a method switch or a plain hedge-on line is no hedge-only switch.
func TestEvidenceHedgeOnly_HedgeSwitchedOffEndsIt(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	line := func(at time.Time, enabled *bool, optionsOff *bool, detail string) orders.HedgeRecord {
		return orders.HedgeRecord{Timestamp: at, Event: orders.EventHedge, Change: orders.HedgeModeChanged, Enabled: enabled, OptionsOff: optionsOff, Detail: detail}
	}
	cases := []struct {
		name   string
		r      orders.HedgeRecord
		on, ok bool
	}{
		{"options_off true", line(hoAt(13, 0), &yes, &yes, "anything"), true, true},
		{"options_off false", line(hoAt(13, 0), &yes, &no, "anything"), false, true},
		{"old line: hedge only ON", line(hoAt(13, 0), &yes, nil, "hedge only ON by bob (admin): 2 option legs bought back at market"), true, true},
		{"old line: hedge only OFF", line(hoAt(13, 0), &yes, nil, "hedge only OFF by bob (admin): the bot sells options again beside the hedge"), false, true},
		{"old line: the hedge switched off ends it", line(hoAt(13, 0), &no, nil, "futures hedge OFF by bob (admin); hedge only ends: the bot sells options again"), false, true},
		{"the hedge switched off, hedge only never on", line(hoAt(13, 0), &no, nil, "futures hedge OFF by bob (admin)"), false, true},
		{"the hedge switched on", line(hoAt(13, 0), &yes, nil, "futures hedge ON by bob (admin)"), false, false},
		{"a method switch", line(hoAt(13, 0), &yes, nil, orders.MethodSwitchDetailPrefix+"delta → breakout by bob (the mode stays ON)"), false, false},
		{"another hedge line", orders.HedgeRecord{Event: orders.EventHedge, Change: orders.HedgeFill, Detail: "hedge only ON by"}, false, false},
	}
	for _, c := range cases {
		if on, ok := evidence.HedgeOnlySwitchOf(c.r); on != c.on || ok != c.ok {
			t.Errorf("%s: on %v ok %v, want %v %v", c.name, on, ok, c.on, c.ok)
		}
	}

	// From a journal: on before the week, the hedge switched off on Thursday noon.
	dir := t.TempDir()
	journal := filepath.Join(dir, "orders.log")
	var b bytes.Buffer
	for _, r := range []orders.HedgeRecord{
		line(hoAt(10, 0), &yes, nil, "futures hedge ON by bob (admin)"),
		line(hoAt(11, 0), &yes, nil, "hedge only ON by bob (admin): 2 option legs bought back at market, the breakout hedge keeps running"),
		line(hoAt(15, 12), &no, &no, "futures hedge OFF by bob (admin); hedge only ends: the bot sells options again"),
	} {
		data, _ := json.Marshal(r)
		b.Write(append(data, '\n'))
	}
	b.WriteString(`{"event":"submitted","detail":"not a hedge line"}` + "\n")
	b.WriteString(`{"event":"hedge","change":"hedge_mode_changed","timestamp":` + "\n") // a torn line
	if err := os.WriteFile(journal, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	var notes []string
	in := evidence.LoadHedgeOnly(journal, func(f string, a ...any) { notes = append(notes, f) })
	if !in.Read || len(in.Switches) != 2 || len(notes) != 1 {
		t.Fatalf("switches %+v notes %v: want on and off, the torn line noted", in.Switches, notes)
	}
	h := evidence.BuildHedgeOnlyWeek(in, evWeek.From, evWeek.To)
	if h.Status != evidence.HedgeOnlyPart || len(h.Intervals) != 1 || !h.Intervals[0].To.Equal(hoAt(15, 12)) || math.Abs(h.Hours-84) > 1e-9 {
		t.Errorf("week %+v: hedge only ends at the hedge-off line, 84 h", h)
	}
}

// Scenario: hedge only switched on before the week and never off → "hedge
// only: whole week"; replay vs live not comparable with that reason and no
// gap; the scoreboard does not count the week and lists it with the reason.
func TestEvidenceHedgeOnly_WholeWeek(t *testing.T) {
	t.Parallel()
	_, baseR := hoWeek(t, hoInputs())
	_, r := hoWeek(t, hoInputs(evidence.HedgeOnlySwitch{At: hoAt(8, 9), On: true}))
	if !baseR.RVL.Comparable || baseR.RVL.GapEquityPP == nil || !baseR.Split.Known {
		t.Fatalf("the fixture's week must be comparable without hedge only: %+v", baseR.RVL)
	}

	if r.HedgeOnly.Status != evidence.HedgeOnlyWhole || r.HedgeOnly.Line() != "hedge only: whole week" {
		t.Errorf("hedge only %+v", r.HedgeOnly)
	}
	if s := r.RVL; s.Comparable || !strings.Contains(s.Note, "hedge only ran this week (whole week)") || s.GapCoin != nil || s.GapEquityPP != nil || s.GapPct != nil {
		t.Errorf("replay vs live %+v: not comparable, no gap", s)
	}
	if r.Gap.Known || !strings.Contains(r.Gap.Note, "hedge only") || r.Gap.Gap != 0 {
		t.Errorf("gap %+v: no gap", r.Gap)
	}
	if r.Split.Known || !strings.Contains(r.Split.Note, "hedge only") || len(r.Split.Parts) != 0 {
		t.Errorf("gap split %+v: no split", r.Split)
	}
	if !r.Replay.Ran || r.Replay.Net != baseR.Replay.Net {
		t.Errorf("the replay section still runs and reads the same: %+v", r.Replay)
	}
	// Live results are still shown in full, losses included.
	if !reflect.DeepEqual(r.Live, baseR.Live) || r.Live.ByReason["stop_loss"].PnL >= 0 {
		t.Errorf("live changed: %+v vs %+v", r.Live, baseR.Live)
	}
	sc := r.Score
	if sc.WeeksCounted != 0 || len(sc.ExcludedWeeks) != 1 || sc.ExcludedWeeks[0].Week != "2026-W42" ||
		!strings.Contains(sc.ExcludedWeeks[0].Reason, "hedge only (whole week)") || len(sc.MissingWeeks) != 0 {
		t.Errorf("scoreboard %+v: the week not counted, listed with the reason", sc)
	}
	if baseR.Score.WeeksCounted != 1 {
		t.Errorf("without hedge only the week counts: %+v", baseR.Score)
	}
	if w := r.GapTrend.Weeks; len(w) != 1 || w[0].Counted || w[0].Status != evidence.GapWeekNotComparable || !strings.Contains(w[0].Reason, "hedge only") {
		t.Errorf("gap trend weeks %+v", w)
	}

	md := hoMarkdown(t, r)
	for _, want := range []string{"**hedge only: whole week**", "2026-10-12 00:00 → 2026-10-19 00:00 UTC",
		"## Gap (replay − live)\n\n**Not comparable**: hedge only ran this week (whole week)",
		"- **Not available**: hedge only ran this week", "- **Not comparable**: hedge only ran this week (whole week)",
		"- Weeks not counted: 2026-W42 — hedge only (whole week)"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q", want)
		}
	}
	if i, j := strings.Index(md, "hedge only: whole week"), strings.Index(md, "## Missing inputs"); i < 0 || i > j {
		t.Error("the hedge-only line stands near the headline, before the missing inputs")
	}
}

// Scenario: hedge only switched on in the middle of the week → the hours
// hedge only shown; the week is out of the gap trend and the scoreboard.
func TestEvidenceHedgeOnly_PartOfTheWeek(t *testing.T) {
	t.Parallel()
	snaps := evRecord(t)
	in := evInputs(t, snaps)
	in.Recorded = covSets(snaps)
	in.HedgeOnly = hoInputs(evidence.HedgeOnlySwitch{At: hoAt(15, 12), On: true})
	// Earlier reports: one with hedge-only time, one before the field (counted as before).
	earlierHO := gapReport(weekBefore(1), 0.4)
	earlierHO.HedgeOnly = evidence.HedgeOnlyWeek{Status: evidence.HedgeOnlyPart, Hours: 10}
	earlierHO.Hold = evidence.Hold{Known: true, StrategyKnown: true, ReturnUSDPct: 1, HoldReturnUSDPct: 2}
	older := gapReport(weekBefore(2), 0.3)
	older.Hold = evidence.Hold{Known: true, StrategyKnown: true, ReturnUSDPct: 1, HoldReturnUSDPct: 2}
	in.Earlier = []evidence.Report{older, earlierHO}
	r := evidence.Build(in)

	if r.HedgeOnly.Status != evidence.HedgeOnlyPart || r.HedgeOnly.Text() != "part (84.0 h)" {
		t.Errorf("hedge only %+v", r.HedgeOnly)
	}
	if r.RVL.Comparable || !strings.Contains(r.RVL.Note, "part (84.0 h)") {
		t.Errorf("replay vs live %+v", r.RVL)
	}
	counted := map[string]bool{}
	for _, w := range r.GapTrend.Weeks {
		counted[w.Week] = w.Counted
	}
	if !counted[weekBefore(2)] || counted[weekBefore(1)] || counted["2026-W42"] || r.GapTrend.Summary.Weeks != 1 {
		t.Errorf("gap trend %+v: only the week before the field counts", r.GapTrend.Weeks)
	}
	sc := r.Score
	var ex []string
	for _, e := range sc.ExcludedWeeks {
		ex = append(ex, e.Week)
	}
	if sc.WeeksCounted != 1 || sc.FirstWeek != weekBefore(2) || strings.Join(ex, ",") != weekBefore(1)+",2026-W42" || len(sc.MissingWeeks) != 0 {
		t.Errorf("scoreboard %+v", sc)
	}
	md := hoMarkdown(t, r)
	if !strings.Contains(md, "**hedge only: part (84.0 h)** — 2026-10-15 12:00 → 2026-10-19 00:00 UTC") {
		t.Errorf("markdown lacks the hours:\n%s", md[:600])
	}
}

// Scenario: a week with no hedge-only time → replay vs live, the gap split and
// the scoreboard are the same as before this change (the journal read or not).
func TestEvidenceHedgeOnly_NoHedgeOnlyTimeChangesNothing(t *testing.T) {
	t.Parallel()
	_, read := hoWeek(t, hoInputs(evidence.HedgeOnlySwitch{At: hoAt(5, 0), On: true}, evidence.HedgeOnlySwitch{At: hoAt(9, 0), On: false}))
	_, unread := hoWeek(t, evidence.HedgeOnlyInputs{Note: "journal not read"})
	if read.HedgeOnly.Status != evidence.HedgeOnlyNo || unread.HedgeOnly.Status != evidence.HedgeOnlyNotRecorded {
		t.Fatalf("statuses %q and %q", read.HedgeOnly.Status, unread.HedgeOnly.Status)
	}
	if !reflect.DeepEqual(read.RVL, unread.RVL) || !reflect.DeepEqual(read.Split, unread.Split) || !reflect.DeepEqual(read.Gap, unread.Gap) ||
		!reflect.DeepEqual(read.Score, unread.Score) || !reflect.DeepEqual(read.GapTrend, unread.GapTrend) {
		t.Error("a week without hedge-only time must read as before")
	}
	if !read.RVL.Comparable || read.Gap.Note != "" || !read.Split.Known || read.Score.WeeksCounted != 1 || len(read.Score.ExcludedWeeks) != 0 {
		t.Errorf("rvl %+v score %+v", read.RVL, read.Score)
	}
	if md := hoMarkdown(t, read); !strings.Contains(md, "**hedge only: no** Source: data/btc/orders.log (hedge_mode_changed lines).") ||
		strings.Contains(md, "Weeks not counted") {
		t.Error("the line reads no, and nothing is left out")
	}
}

// Scenario: the journal cannot be read → "not recorded", never "no".
func TestEvidenceHedgeOnly_JournalNotRead(t *testing.T) {
	t.Parallel()
	var notes []string
	in := evidence.LoadHedgeOnly(filepath.Join(t.TempDir(), "missing.log"), func(f string, a ...any) { notes = append(notes, f) })
	if in.Read || in.Note != "journal not read" || len(notes) != 1 {
		t.Fatalf("inputs %+v notes %v", in, notes)
	}
	_, r := hoWeek(t, in)
	if r.HedgeOnly.Line() != "hedge only: not recorded" || r.HedgeOnly.Any() {
		t.Errorf("hedge only %+v", r.HedgeOnly)
	}
	if md := hoMarkdown(t, r); !strings.Contains(md, "**hedge only: not recorded** (journal not read) — whether the bot ran hedge only is unknown.") {
		t.Error("the markdown says why it is not recorded")
	}
}

// The headline's new figures: the week's fees and worst day, % of equity.
func TestEvidenceHedgeOnly_FeesAndWorstDay(t *testing.T) {
	t.Parallel()
	_, r := hoWeek(t, hoInputs())
	// The stop's 0.0006 fee on an equity of 1; the history rises 0.0001 an hour, its first day 23 h.
	if r.Live.FeesPct == nil || math.Abs(*r.Live.FeesPct-0.06) > 1e-9 {
		t.Errorf("fees %% %v", r.Live.FeesPct)
	}
	if d := r.Live.WorstDay; d == nil || d.Date != "2026-10-12" || math.Abs(d.Pct-0.23) > 1e-9 {
		t.Errorf("worst day %+v", d)
	}
	in, _ := hoWeek(t, hoInputs())
	in.Equity = 0
	if r := evidence.Build(in); r.Live.FeesPct != nil || r.Live.WorstDay != nil {
		t.Error("equity unknown: no percentage")
	}
}

// The track record and the trend carry each week's mark; an older report
// reads not measured.
func TestEvidenceHedgeOnly_TrackAndTrend(t *testing.T) {
	t.Parallel()
	mk := func(week string, from time.Time, h evidence.HedgeOnlyWeek) evidence.Report {
		return evidence.Report{Week: week, From: from, HedgeOnly: h}
	}
	reports := []evidence.Report{
		mk("2026-W40", evWeek.From.AddDate(0, 0, -14), evidence.HedgeOnlyWeek{}),
		mk("2026-W41", evWeek.From.AddDate(0, 0, -7), evidence.HedgeOnlyWeek{Status: evidence.HedgeOnlyPart, Hours: 30}),
		mk("2026-W42", evWeek.From, evidence.HedgeOnlyWeek{Status: evidence.HedgeOnlyWhole, Hours: 168}),
	}
	tr := evidence.BuildTrend("mvp", "btc", "data/evidence/<week>/btc.json", reports, nil)
	want := []string{"", "part (30.0 h)", "whole week"}
	for i, row := range tr.Weeks {
		if row.HedgeOnly != want[i] {
			t.Errorf("%s: %q, want %q", row.Week, row.HedgeOnly, want[i])
		}
	}
	if strings.Join(tr.Counts.HedgeOnlyWeeks, ",") != "2026-W41,2026-W42" {
		t.Errorf("counts %+v", tr.Counts)
	}
	var b bytes.Buffer
	if err := evidence.WriteTrendMarkdown(&b, tr); err != nil {
		t.Fatal(err)
	}
	md := b.String()
	for _, w := range []string{"| Settings | Hedge only |", "| not measured |\n", "| part (30.0 h) |\n", "| whole week |\n",
		"the scoreboard does not count them: 2026-W41, 2026-W42."} {
		if !strings.Contains(md, w) {
			t.Errorf("trend markdown lacks %q:\n%s", w, md)
		}
	}
}

// abReport is one clone's weekly report with distinctive amounts, so a
// test can tell none of them leaks into the A/B.
func abReport(week, status, method string, ret float64) evidence.Report {
	ptr := func(v float64) *float64 { return &v }
	mode, futures := "", evidence.FuturesNone
	if method != "" { // the hedge on, its perpetual rebuilt
		mode, futures = evidence.HedgeModeHedge, evidence.FuturesCounted
	}
	return evidence.Report{Week: week, Equity: 1.23457, Futures: evidence.FuturesHedge{Status: futures},
		HedgeOnly: evidence.HedgeOnlyWeek{Status: status, Hours: map[string]float64{evidence.HedgeOnlyWhole: 168}[status]},
		Live: evidence.Live{Realised: -0.0456789, Fees: 0.00321987, FeesPct: ptr(0.26),
			Perf:     perf.Summary{Points: 168, EquityKnown: true, NetPnL: 0.0198765, ReturnPct: ret, MaxDrawdownPct: -1.7, MaxDrawdown: -0.0209876},
			WorstDay: &evidence.DayChange{Date: "2026-12-16", Pct: -0.9}},
		Hold:  evidence.Hold{Known: true, StrategyKnown: true, SpotStart: 98765, SpotEnd: 97531, ReturnUSDPct: ret - 1, HoldReturnUSDPct: -1.25},
		Hedge: evidence.HedgeTrial{Method: method, Mode: mode}}
}

// Scenario: both clones have a report for a week where only mvp ran hedge
// only, same method → BTC and ETH show both arms in percentages with the
// sample size, and no coin or USD amount appears.
func TestHedgeOnlyAB_BothArmsSideBySide(t *testing.T) {
	t.Parallel()
	in := evidence.HedgeOnlyABInputs{Week: "2026-W51", Bots: []string{"btc", "eth"},
		Mvp: map[string][]evidence.Report{
			"btc": {abReport("2026-W50", evidence.HedgeOnlyPart, "breakout", 0.5), abReport("2026-W51", evidence.HedgeOnlyWhole, "breakout", 1.5)},
			"eth": {abReport("2026-W51", evidence.HedgeOnlyWhole, "breakout", -2.5)}},
		Stable: map[string][]evidence.Report{
			"btc": {abReport("2026-W50", evidence.HedgeOnlyNo, "breakout", 0.2), abReport("2026-W51", evidence.HedgeOnlyNo, "breakout", 0.75)},
			"eth": {abReport("2026-W51", evidence.HedgeOnlyNo, "breakout", 0.25)}},
		MvpSource: "mvp/data/evidence/<week>/<bot>.json", StableSrc: "stable/data/evidence/<week>/<bot>.json"}
	ab := evidence.BuildHedgeOnlyAB(in)
	if len(ab.Coins) != 2 || ab.Coins[0].Bot != "btc" || ab.Coins[1].Bot != "eth" {
		t.Fatalf("coins %+v", ab.Coins)
	}
	btc := ab.Coins[0]
	if !btc.This.Counted || btc.This.Mvp == nil || btc.This.Stable == nil || *btc.This.Mvp.ReturnPct != 1.5 || *btc.This.Stable.ReturnPct != 0.75 ||
		*btc.This.Mvp.HoldPct != -1.25 || *btc.This.Mvp.MaxDrawdownPct != -1.7 || *btc.This.Mvp.WorstDayPct != -0.9 || *btc.This.Mvp.FeesPct != 0.26 ||
		btc.This.Mvp.Method != "breakout" || btc.This.Mvp.HedgeOnlyHours != 168 {
		t.Errorf("btc week %+v / %+v", btc.This.Mvp, btc.This.Stable)
	}
	// W50 was hedge only for part of the week on mvp: shown, not counted, the reason named.
	if len(btc.Weeks) != 2 || btc.Weeks[0].Counted || !strings.Contains(btc.Weeks[0].Reason, "mvp was not hedge only all week (hedge only: part") {
		t.Errorf("btc weeks %+v", btc.Weeks)
	}
	if btc.Counted != 1 || *btc.Mvp.ReturnPct != 1.5 || btc.Line != "too few to conclude (1 week)" || !btc.Sample.Thin {
		t.Errorf("btc total %+v line %q sample %+v", btc.Mvp, btc.Line, btc.Sample)
	}
	if eth := ab.Coins[1]; !eth.This.Counted || *eth.This.Mvp.ReturnPct != -2.5 || !strings.Contains(eth.Weeks[0].Reason, "no weekly report on either clone") {
		t.Errorf("eth %+v", eth)
	}

	var md bytes.Buffer
	if err := evidence.WriteHedgeOnlyABMarkdown(&md, ab); err != nil {
		t.Fatal(err)
	}
	js, err := json.Marshal(ab)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## BTC", "## ETH", "| mvp: hedge only | +1.50 | +0.50 | -1.25 | -1.70 | -0.90 (2026-12-16) | 0.26 | breakout | whole week |",
		"| stable: strangles + hedge | +0.75 |", "**too few to conclude (1 week)**", "not a controlled test", "No verdict here"} {
		if !strings.Contains(md.String(), want) {
			t.Errorf("markdown lacks %q:\n%s", want, md.String())
		}
	}
	for _, amount := range []string{"1.23457", "0.0456789", "0.00321987", "0.0198765", "0.0209876", "98765", "97531", "$"} {
		if strings.Contains(md.String(), amount) || strings.Contains(string(js), amount) {
			t.Errorf("amount %q in the A/B", amount)
		}
	}
}

// Scenario: one report missing or the hedge methods differ → the week is
// excluded from the running total and the reason named.
func TestHedgeOnlyAB_ExcludedWeeksNamed(t *testing.T) {
	t.Parallel()
	in := evidence.HedgeOnlyABInputs{Week: "2026-W52", Bots: []string{"btc", "eth"},
		Mvp: map[string][]evidence.Report{
			"btc": {abReport("2026-W51", evidence.HedgeOnlyWhole, "breakout", 1), abReport("2026-W52", evidence.HedgeOnlyWhole, "breakout", 1)},
			"eth": {abReport("2026-W51", evidence.HedgeOnlyWhole, "breakout", 1), abReport("2026-W52", evidence.HedgeOnlyWhole, "", 1)}},
		Stable: map[string][]evidence.Report{
			"btc": {abReport("2026-W51", evidence.HedgeOnlyNo, "delta", 1)},
			"eth": {abReport("2026-W51", evidence.HedgeOnlyPart, "breakout", 1), abReport("2026-W52", evidence.HedgeOnlyNo, "", 1)}}}
	ab := evidence.BuildHedgeOnlyAB(in)
	want := map[string][]string{
		"btc": {"before the A/B", "the hedge methods differ (mvp breakout, stable delta)", "stable's weekly report is missing"},
		"eth": {"before the A/B", "stable was not on strangles all week (hedge only: part", "neither clone ran the futures hedge"},
	}
	for _, c := range ab.Coins {
		if c.Counted != 0 || c.Mvp.ReturnPct != nil || c.Line != "too few to conclude (0 weeks)" {
			t.Errorf("%s: counted %d total %+v line %q", c.Bot, c.Counted, c.Mvp, c.Line)
		}
		for i, w := range c.Weeks {
			reason := w.Reason
			if w.Week == "2026-W50" {
				reason = "before the A/B: no weekly report on either clone"
			}
			if w.Counted || !strings.Contains(reason, want[c.Bot][i]) {
				t.Errorf("%s %s: counted %v reason %q, want %q", c.Bot, w.Week, w.Counted, w.Reason, want[c.Bot][i])
			}
		}
	}
	// Twelve counted weeks: the line says the decision is the product owner's.
	var mvp, stable []evidence.Report
	for i := 0; i < 16; i++ { // 2026-W51 on
		y, n := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 7*i).ISOWeek()
		label := fmt.Sprintf("%d-W%02d", y, n)
		mvp = append(mvp, abReport(label, evidence.HedgeOnlyWhole, "breakout", 1))
		stable = append(stable, abReport(label, evidence.HedgeOnlyNo, "breakout", 0.5))
	}
	full := evidence.BuildHedgeOnlyAB(evidence.HedgeOnlyABInputs{Week: mvp[11].Week, Bots: []string{"btc"},
		Mvp: map[string][]evidence.Report{"btc": mvp}, Stable: map[string][]evidence.Report{"btc": stable}})
	if c := full.Coins[0]; c.Counted != 12 || c.Sample.Thin || !strings.HasPrefix(c.Line, "12 of the 12 weeks") || math.Abs(*c.Mvp.ReturnPct-12) > 1e-9 {
		t.Errorf("twelve weeks: %d %q %+v", c.Counted, c.Line, c.Mvp)
	}
}

// Review of #1064: a clone whose futures hedge was switched off (the method
// still set) is not the strangles + hedge arm, and a perpetual that was not
// rebuilt leaves the hedge out of the returns — neither week counts, each
// names the clone and why.
func TestHedgeOnlyAB_HedgeOffOrNotRebuiltExcluded(t *testing.T) {
	t.Parallel()
	notRebuilt := abReport("2026-W51", evidence.HedgeOnlyWhole, "breakout", 1)
	notRebuilt.Futures = evidence.FuturesHedge{Status: evidence.FuturesNotRebuilt, Note: "a perpetual fill without a price"}
	stableOff := abReport("2026-W52", evidence.HedgeOnlyNo, "breakout", 1)
	stableOff.Hedge.Mode = evidence.HedgeModeShed
	stableNotRebuilt := abReport("2026-W53", evidence.HedgeOnlyNo, "breakout", 1)
	stableNotRebuilt.Futures = evidence.FuturesHedge{Status: evidence.FuturesNotRebuilt}
	mvpNever := abReport("2027-W01", evidence.HedgeOnlyWhole, "breakout", 1)
	mvpNever.Hedge.Mode = ""
	in := evidence.HedgeOnlyABInputs{Week: "2027-W01", Bots: []string{"btc"},
		Mvp: map[string][]evidence.Report{"btc": {notRebuilt, abReport("2026-W52", evidence.HedgeOnlyWhole, "breakout", 1),
			abReport("2026-W53", evidence.HedgeOnlyWhole, "breakout", 1), mvpNever}},
		Stable: map[string][]evidence.Report{"btc": {abReport("2026-W51", evidence.HedgeOnlyNo, "breakout", 1), stableOff, stableNotRebuilt,
			abReport("2027-W01", evidence.HedgeOnlyNo, "breakout", 1)}}}
	c := evidence.BuildHedgeOnlyAB(in).Coins[0]
	want := map[string]string{
		"2026-W51": "mvp's futures hedge was not rebuilt, so its figures leave the perpetual out (a perpetual fill without a price)",
		"2026-W52": "stable's futures hedge was switched off when its report ran",
		"2026-W53": "stable's futures hedge was not rebuilt, so its figures leave the perpetual out",
		"2027-W01": "mvp's futures hedge was never switched on",
	}
	if c.Counted != 0 || c.Mvp.ReturnPct != nil {
		t.Errorf("counted %d total %+v", c.Counted, c.Mvp)
	}
	for _, w := range c.Weeks {
		if r, ok := want[w.Week]; ok && (w.Counted || w.Reason != r) {
			t.Errorf("%s: counted %v reason %q, want %q", w.Week, w.Counted, w.Reason, r)
		}
	}
	var md bytes.Buffer
	if err := evidence.WriteHedgeOnlyABMarkdown(&md, evidence.BuildHedgeOnlyAB(in)); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Fees at close + hedge %", "**Not counted**: mvp's futures hedge was never switched on."} {
		if !strings.Contains(md.String(), s) {
			t.Errorf("markdown lacks %q:\n%s", s, md.String())
		}
	}
}

// cmd/evidence's path: both clones' weekly files read, the two outputs
// written under stable's data/evidence/hedge-only/.
func TestHedgeOnlyAB_LoadAndWrite(t *testing.T) {
	t.Parallel()
	mvpRoot, stableRoot := t.TempDir(), t.TempDir()
	put := func(root string, r evidence.Report, bot string) { // the JSON the weekly report writes
		_, js := evidence.OutPaths(root, r.Week, bot)
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(js), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(js, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(mvpRoot, abReport("2026-W51", evidence.HedgeOnlyWhole, "breakout", 1.5), "btc")
	put(stableRoot, abReport("2026-W51", evidence.HedgeOnlyNo, "breakout", 0.5), "btc")
	var notes bytes.Buffer
	in := evidence.LoadHedgeOnlyAB("2026-W51", []string{"btc", "eth"}, mvpRoot, stableRoot, &notes)
	md, js := evidence.HedgeOnlyABOutPaths(stableRoot, "2026-W51")
	if err := evidence.WriteHedgeOnlyAB(evidence.BuildHedgeOnlyAB(in), md, js); err != nil {
		t.Fatal(err)
	}
	if md != filepath.Join(stableRoot, "data", "evidence", "hedge-only", "2026-W51.md") {
		t.Errorf("path %s", md)
	}
	data, err := os.ReadFile(js)
	if err != nil {
		t.Fatal(err)
	}
	var ab evidence.HedgeOnlyAB
	if err := json.Unmarshal(data, &ab); err != nil {
		t.Fatal(err)
	}
	if len(ab.Coins) != 2 || !ab.Coins[0].This.Counted || ab.Coins[1].This.Counted || !strings.Contains(ab.Coins[1].This.Reason, "no weekly report") {
		t.Errorf("A/B %+v", ab.Coins)
	}
}
