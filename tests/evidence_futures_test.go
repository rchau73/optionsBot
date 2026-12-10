package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/api"
	"optionsbot/internal/evidence"
	"optionsbot/internal/hedge"
	"optionsbot/internal/history"
	"optionsbot/internal/orders"
	"optionsbot/internal/perf"
)

// The futures hedge in the weekly evidence (#1045): the perpetual rebuilt
// from the journal's hedge lines with the monitor's walk, marked at each P&L
// history point's spot, and counted with the options in the headline.

// futFills: a 10,000 USD short at 100,000, 4,000 USD of it bought back at
// 105,000 with a funding reading; 6,000 USD stays open to the week's end.
func futFills() []orders.PerpFill {
	return []orders.PerpFill{
		{At: evWeek.From.Add(6 * time.Hour), Side: hedge.SideSell, FilledUSD: 10000, Price: 100000, FeeCoin: 0.00005, Change: orders.HedgeFill},
		{At: evWeek.From.Add(60 * time.Hour), Side: hedge.SideBuy, FilledUSD: 4000, Price: 105000, FeeCoin: 0.00002, FundingCoin: -0.00001, Change: orders.HedgeFill},
	}
}

// futSpot rises to 110,000 by mid-week and falls back to 104,000.
func futSpot(h int) float64 {
	switch {
	case h <= 84:
		return 100000 + 10000*float64(h)/84
	default:
		return 110000 - 6000*float64(h-84)/(167-84)
	}
}

// futPoints are hourly points over the week (futPointsN: n hours from its start); the options earn optPerHour
// each hour and the balance is 1 coin + the options + hedge (the account's
// truth), so the reconciliation can be checked.
func futPoints(optPerHour float64, withHedge bool) []history.Point {
	return futPointsN(168, optPerHour, withHedge)
}

func futPointsN(n int, optPerHour float64, withHedge bool) []history.Point {
	flows, _ := orders.PerpFlows(futFills())
	var pts []history.Point
	for h := 0; h < n; h++ {
		t := evWeek.From.Add(time.Duration(h) * time.Hour)
		spot := futSpot(h)
		opt := optPerHour * float64(h)
		bal := 1 + opt
		if withHedge {
			bal += hedgeAt(flows, t, spot)
		}
		pts = append(pts, history.Point{T: t, Spot: spot, Realised: opt, Total: opt, MarginBalance: ptrF(bal), Unit: "BTC"})
	}
	return pts
}

func ptrF(v float64) *float64 { return &v }

// hedgeAt is the test's own reading of the hedge at t: the flows' net up to
// t plus the perpetual left open, marked at spot.
func hedgeAt(flows []orders.PerpFlow, t time.Time, spot float64) float64 {
	v := 0.0
	var last *orders.PerpFlow
	for i := range flows {
		if !flows[i].At.After(t) {
			v += flows[i].NetCoin()
			last = &flows[i]
		}
	}
	if last != nil {
		v += hedge.PerpPnL(last.SizeUSD, last.AvgPrice, spot)
	}
	return v
}

func futInputs(account string, fills []orders.PerpFill, read bool, optPerHour float64) evidence.Inputs {
	return evidence.Inputs{Env: "mvp", Bot: "btc", Account: account, Window: evWeek, Journal: "data/btc/orders.log", History: "data/btc/pnl_history.jsonl",
		Points: futPoints(optPerHour, len(fills) > 0), Equity: 1, PerpFills: fills, PerpRead: read, Hedge: futHedge(-6000)}
}

// futHedge is the hedge mode file whose ledger holds sizeUSD of the real
// perpetual: futFills leave -6000 open, so that ledger agrees with them.
func futHedge(sizeUSD float64) evidence.HedgeInputs {
	l := hedge.Ledger{Since: evWeek.From}
	l.Real.SizeUSD = sizeUSD
	return evidence.HedgeInputs{Path: "data/btc/data/hedge_mode.json", State: hedge.ModeState{Enabled: true, Since: evWeek.From, Ledger: l}}
}

// Scenario: a week with hedge fills.
func TestEvidenceFutures_WeekWithHedgeFills(t *testing.T) {
	t.Parallel()
	r := evidence.Build(futInputs("testnet", futFills(), true, 0.00001))
	f, l := r.Futures, r.Live
	if f.Status != evidence.FuturesCounted || l.OptionsPerf == nil || f.Net == nil || f.Fills != 2 || !f.OpenAtEnd {
		t.Fatalf("section %+v, options %v", f, l.OptionsPerf)
	}
	// Together equals options plus the futures hedge.
	if !near(l.Perf.NetPnL, l.OptionsPerf.NetPnL+*f.Net, 1e-12) {
		t.Errorf("together %v ≠ options %v + hedge %v", l.Perf.NetPnL, l.OptionsPerf.NetPnL, *f.Net)
	}
	if !near(*f.Net, *f.Realised-*f.Fees+*f.Funding+*f.Unrealised, 1e-15) {
		t.Errorf("the hedge's parts do not add up: %+v", f)
	}
	// The realised, fees and funding are what /api/income books from the same lines.
	var realised, fees, funding float64
	for _, fl := range (api.FuturesHedge{Fills: futFills()}).Flows(0, evWeek.To) {
		realised += fl.RealisedCoin
		fees += fl.FeesCoin
		funding += fl.FundingCoin
	}
	if !near(*f.Realised, realised, 1e-15) || !near(*f.Fees, fees, 1e-15) || !near(*f.Funding, funding, 1e-15) {
		t.Errorf("hedge %+v, income realised %v fees %v funding %v", f, realised, fees, funding)
	}
	if realised >= 0 {
		t.Fatalf("the fixture's buy-back loses: %v", realised)
	}
	// The headline's return and hold comparison use together.
	if !near(r.Hold.ReturnUSDPct, l.Perf.ReturnUSDPct, 1e-12) || near(l.Perf.ReturnPct, l.OptionsPerf.ReturnPct, 1e-9) {
		t.Errorf("hold %+v, together %v, options %v", r.Hold, l.Perf.ReturnPct, l.OptionsPerf.ReturnPct)
	}
	md := covMarkdown(t, r)
	wantIn(t, md, "### Options, futures hedge and together", "| Options |", "| Futures hedge: realised", "| **Together** |",
		evidence.FuturesPricing("testnet"), "P&L history, options + futures hedge", "a perpetual open at its end")
}

// Scenario: an open perpetual — the worst week and the drawdown include its
// unrealised result at each recorded spot.
func TestEvidenceFutures_OpenPerpetualInDrawdownAndWorstWeek(t *testing.T) {
	t.Parallel()
	in := futInputs("testnet", futFills(), true, 0.00001)
	r := evidence.Build(in)
	flows, _ := orders.PerpFlows(futFills())
	want := make([]history.Point, len(in.Points))
	for i, p := range in.Points {
		p.Total += hedgeAt(flows, p.T, p.Spot)
		want[i] = p
	}
	s := perf.Summarize(want, 1, evWeek.From, evWeek.Last())
	got := r.Live.Perf
	if !near(got.MaxDrawdown, s.MaxDrawdown, 1e-12) {
		t.Errorf("drawdown %v, want %v", got.MaxDrawdown, s.MaxDrawdown)
	}
	// The worst 7 days need a history over 7 days: the track record's span.
	long := futPointsN(240, 0.00001, true)
	tr := evidence.BuildTrackRecord(evidence.TrackInputs{Env: "mvp", Bot: "btc", Points: long, PerpFills: futFills(), PerpRead: true, Hedge: futHedge(-6000)})
	for i, p := range long {
		long[i].Total += hedgeAt(flows, p.T, p.Spot)
	}
	ws := perf.Summarize(long, 0, long[0].T, long[len(long)-1].T)
	if !tr.Perf.WorstWeekKnown || !near(tr.Perf.WorstWeek, ws.WorstWeek, 1e-12) || near(tr.Perf.WorstWeek, tr.OptionsPerf.WorstWeek, 1e-9) {
		t.Errorf("worst week %v, want %v (options alone %v)", tr.Perf.WorstWeek, ws.WorstWeek, tr.OptionsPerf.WorstWeek)
	}
	if r.Live.OptionsPerf.MaxDrawdown != 0 || got.MaxDrawdown >= 0 {
		t.Errorf("the options alone never fall (%v); the short perpetual does on the rise (%v)", r.Live.OptionsPerf.MaxDrawdown, got.MaxDrawdown)
	}
	// The counted points are built in memory: the history is not changed.
	if in.Points[100].Total != 0.00001*100 {
		t.Errorf("the input points changed: %+v", in.Points[100])
	}
}

// Scenario: no hedge ever — every figure equals today's output.
func TestEvidenceFutures_NoHedgeLeavesEveryFigure(t *testing.T) {
	t.Parallel()
	in := futInputs("testnet", nil, true, 0.00001)
	r := evidence.Build(in)
	if r.Futures.Status != evidence.FuturesNone || r.Live.OptionsPerf != nil || r.Recon.HedgeCounted {
		t.Fatalf("futures %+v", r.Futures)
	}
	same := func(name string, a, b any) {
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		if !bytes.Equal(ja, jb) {
			t.Errorf("%s changed:\n got %s\nwant %s", name, ja, jb)
		}
	}
	same("perf", r.Live.Perf, perf.Summarize(in.Points, 1, evWeek.From, evWeek.Last()))
	same("bridge", r.Bridge, evidence.BuildBridge(in.Points, evWeek.From, evWeek.To, in.History))
	same("reconciliation", r.Recon, evidence.BuildReconciliation(in.Points, nil, evWeek, "testnet", in.History, in.Journal))
	same("return on margin", r.ROM.Live, perf.ReturnOnMargin(in.Points, 1, evWeek.From, evWeek.Last()))
	notRead := evidence.Build(futInputs("testnet", nil, false, 0.00001))
	same("hold", r.Hold, notRead.Hold)
	same("scoreboard", r.Score, notRead.Score)
	md := covMarkdown(t, r)
	wantIn(t, md, "Futures hedge: no hedge line in the journal")
	wantNotIn(t, md, "Options, futures hedge and together", "not rebuilt")
}

// A week whose hedge cannot be rebuilt says so and is never filled with 0.
func TestEvidenceFutures_NotRebuiltSaysSo(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]evidence.Inputs{
		"journal not read": futInputs("testnet", nil, false, 0.00001),
		"a fill without a price": futInputs("testnet", []orders.PerpFill{
			{At: evWeek.From.Add(time.Hour), Side: hedge.SideSell, FilledUSD: 1000}}, true, 0.00001),
	} {
		in.Points = futPoints(0.00001, false)
		r := evidence.Build(in)
		if r.Futures.Status != evidence.FuturesNotRebuilt || r.Futures.Note == "" || r.Futures.Net != nil || r.Futures.NetPct != nil || r.Live.OptionsPerf != nil {
			t.Errorf("%s: %+v", name, r.Futures)
		}
		if !near(r.Live.Perf.NetPnL, 0.00001*167, 1e-12) {
			t.Errorf("%s: the headline is the options' %v", name, r.Live.Perf.NetPnL)
		}
		wantIn(t, covMarkdown(t, r), "**Futures hedge not rebuilt**", "unknown, not 0")
	}
}

// The account reconciliation counts the perpetual as booked.
func TestEvidenceFutures_ReconciliationBooksThePerpetual(t *testing.T) {
	t.Parallel()
	in := futInputs("testnet", futFills(), true, 0)
	r := evidence.Build(in)
	rc := r.Recon
	if !rc.Known || !rc.HedgeCounted || rc.HedgeFills != 2 || rc.Hedge == nil || math.Abs(rc.GapPct) > 1e-9 || rc.Flagged {
		t.Fatalf("reconciliation %+v", rc)
	}
	before := evidence.BuildReconciliation(in.Points, nil, evWeek, "testnet", in.History, in.Journal)
	if !near(before.GapPct, rc.HedgePct, 1e-9) || before.GapPct == 0 {
		t.Errorf("without the hedge the gap %v is the hedge's %v", before.GapPct, rc.HedgePct)
	}
	wantIn(t, covMarkdown(t, r), "of which the futures hedge's perpetual (2 fill(s)")
}

// Scenario: live account — only percentages and counts are shown.
func TestEvidenceFutures_LiveAccountPercentagesOnly(t *testing.T) {
	t.Parallel()
	r := evidence.Build(futInputs("live", futFills(), true, 0.00001))
	f := r.Futures
	if f.AmountsShown || f.Net != nil || f.Realised != nil || f.Fees != nil || f.Funding != nil || f.Unrealised != nil || f.NetPct == nil || f.Fills != 2 {
		t.Fatalf("live section %+v", f)
	}
	if r.Recon.Hedge != nil {
		t.Errorf("live reconciliation hedge amount %v", *r.Recon.Hedge)
	}
	md := covMarkdown(t, r)
	i := strings.Index(md, "### Options, futures hedge and together")
	if i < 0 {
		t.Fatalf("no section:\n%s", md)
	}
	sec := md[i:strings.Index(md, "## Equity bridge")]
	wantIn(t, sec, "percentages of the starting equity only", "| Options |", "| **Together** |", evidence.FuturesPricing("live"))
	wantNotIn(t, sec, "Net, BTC", "0.000", "testnet")
	if strings.Contains(f.Pricing, "testnet") || strings.Contains(strings.Join(r.Recon.Causes, ";"), "testnet") {
		t.Errorf("a live account's pricing or causes say testnet: %q %v", f.Pricing, r.Recon.Causes)
	}
	// The track record and the pack of a live account say the same.
	tr := evidence.BuildTrackRecord(evidence.TrackInputs{Env: "stable", Bot: "btc", Account: "live", Points: futPointsN(240, 0.00001, true),
		PerpFills: futFills(), PerpRead: true, Hedge: futHedge(-6000)})
	var b bytes.Buffer
	if err := evidence.WriteTrackMarkdown(&b, tr); err != nil {
		t.Fatal(err)
	}
	wantIn(t, b.String(), "Options + the futures hedge's perpetual", evidence.FuturesPricing("live"))
	wantNotIn(t, b.String(), "testnet fills")
	pmd, pjs := packOutputs(t, evidence.BuildPack(evidence.PackInputs{Env: "stable", Bot: "btc", Account: "live", Track: &tr}))
	wantIn(t, pmd, "The figures count the futures hedge's perpetual with the options (the exchange's fills")
	wantNotIn(t, pmd+pjs, "testnet fills")
	// On testnet the note names the testnet perpetual's gap to the index.
	wantIn(t, evidence.FuturesPricing("testnet"), "testnet fills", "3.5 % from the index", "hedge trial section")
}

// A perpetual closed or changed without a journaled fill (adoptPerpDrift
// after a close whose answer was lost, a hand close) leaves the journal's
// fills disagreeing with the mode file's ledger: not rebuilt, never a
// phantom perpetual in the headline.
func TestEvidenceFutures_CloseWithoutJournalLineIsNotRebuilt(t *testing.T) {
	t.Parallel()
	notRead := futHedge(-6000)
	notRead.Err = "permission denied"
	for name, h := range map[string]evidence.HedgeInputs{
		"closed without a fill line":  futHedge(0),
		"resized without a fill line": futHedge(-2000),
		"mode file not read":          notRead,
		"no ledger":                   {Path: "data/btc/data/hedge_mode.json"},
	} {
		in := futInputs("testnet", futFills(), true, 0.00001)
		in.Hedge = h
		r := evidence.Build(in)
		if r.Futures.Status != evidence.FuturesNotRebuilt || r.Futures.Note == "" || r.Live.OptionsPerf != nil || r.Recon.HedgeCounted {
			t.Errorf("%s: %+v", name, r.Futures)
		}
		if !near(r.Live.Perf.NetPnL, 0.00001*167, 1e-12) {
			t.Errorf("%s: the headline is the options' %v", name, r.Live.Perf.NetPnL)
		}
		wantIn(t, covMarkdown(t, r), "**Futures hedge not rebuilt**", "unknown, not 0")
		tr := evidence.BuildTrackRecord(evidence.TrackInputs{Env: "mvp", Bot: "btc", Points: futPointsN(240, 0.00001, true),
			PerpFills: futFills(), PerpRead: true, Hedge: h})
		if tr.FuturesHedge != evidence.FuturesNotRebuilt || tr.OptionsPerf != nil {
			t.Errorf("%s: track %q %q", name, tr.FuturesHedge, tr.FuturesNote)
		}
	}
	if why := evidence.PerpLedgerGap(futFills(), futHedge(0)); !strings.Contains(why, "without a journaled fill") || strings.Contains(why, "6000") {
		t.Errorf("the reason %q: names the cause, no amount (a live report shows none)", why)
	}
	// Under the flat threshold the two agree; no fill needs no ledger.
	if why := evidence.PerpLedgerGap(futFills(), futHedge(-6000.3)); why != "" {
		t.Errorf("within %v USD: %q", orders.PerpFlatUSD, why)
	}
	if why := evidence.PerpLedgerGap(nil, evidence.HedgeInputs{}); why != "" {
		t.Errorf("no fill: %q", why)
	}
}

// The ledger is cumulative: when the journal shows that another method ran
// since it began, the delta method's verdict is withheld and the section says so.
func TestEvidenceFutures_MixedMethodsHaveNoVerdict(t *testing.T) {
	t.Parallel()
	l := trialLedger(1)
	build := func(method string, ev evidence.HedgeEvents) evidence.Report {
		st := trialState(l, true)
		st.Method = method
		return evidence.Build(evidence.Inputs{Env: "mvp", Bot: "btc", Account: "testnet", Window: evWeek, Points: trialPoints(),
			Hedge: evidence.HedgeInputs{Path: "data/btc/data/hedge_mode.json", State: st, Now: trialStart.AddDate(0, 0, 10), Events: &ev}})
	}
	for name, ev := range map[string]evidence.HedgeEvents{
		"a method switch":          {MethodSwitches: 1},
		"breakout signals earlier": {BreakoutSignals: 2},
	} {
		r := build(hedge.MethodDelta, ev)
		if !r.Hedge.MethodsMixed || r.Hedge.Verdict != nil || r.Hedge.VerdictNote != evidence.HedgeMixedNoVerdict {
			t.Errorf("%s: %+v", name, r.Hedge)
		}
		md := trialSection(t, r)
		wantIn(t, md, "another method also ran since the ledger began", "No verdict: "+evidence.HedgeMixedNoVerdict)
		wantNotIn(t, md, "Verdict (")
	}
	// Breakout's own signals are no mix; a plain delta ledger keeps its verdict.
	if r := build(hedge.MethodBreakout, evidence.HedgeEvents{BreakoutSignals: 3}); r.Hedge.MethodsMixed {
		t.Errorf("breakout with its signals: %+v", r.Hedge)
	}
	if r := build(hedge.MethodDelta, evidence.HedgeEvents{}); r.Hedge.MethodsMixed || r.Hedge.Verdict == nil {
		t.Errorf("delta alone: %+v", r.Hedge)
	}
}

// ReadHedgeEvents counts the method switches (not an on/off switch, not a
// switch to the same method) and the breakout signals since the ledger began.
func TestEvidenceFutures_ReadHedgeEventsMethods(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "orders.log")
	line := func(at time.Time, change, detail string) string {
		return fmt.Sprintf(`{"timestamp":%q,"event":"hedge","change":%q,"detail":%q}`, at.Format(time.RFC3339), change, detail)
	}
	lines := []string{
		line(trialStart.Add(-time.Hour), orders.HedgeModeChanged, orders.MethodSwitchDetailPrefix+"delta → breakout by a (the mode stays ON)"), // before the ledger
		line(trialStart.Add(time.Hour), orders.HedgeModeChanged, "futures hedge ON by a"),
		line(trialStart.Add(2*time.Hour), orders.HedgeModeChanged, orders.MethodSwitchDetailPrefix+"delta → delta by a (the mode stays ON)"),
		line(trialStart.Add(3*time.Hour), orders.HedgeModeChanged, orders.MethodSwitchDetailPrefix+"breakout → delta by a (the mode stays OFF)"),
		line(trialStart.Add(4*time.Hour), orders.HedgeSignal, "breakout: long"),
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, err := evidence.ReadHedgeEvents(path, trialStart)
	if err != nil || ev.MethodSwitches != 1 || ev.BreakoutSignals != 1 {
		t.Errorf("events %+v, err %v", ev, err)
	}
}

// Scenario: breakout method — the section names it and gives no
// hedge-versus-shed verdict.
func TestEvidenceFutures_BreakoutTrialHasNoVerdict(t *testing.T) {
	t.Parallel()
	l := trialLedger(1)
	st := trialState(l, true)
	st.Method = hedge.MethodBreakout
	for _, days := range []float64{3, 10} {
		r := trialReport(st, days, "testnet")
		if r.Hedge.Method != hedge.MethodBreakout || r.Hedge.Verdict != nil || r.Hedge.VerdictNote != evidence.HedgeBreakoutNoVerdict {
			t.Fatalf("%v days: %+v", days, r.Hedge)
		}
		h := r.Hedge
		if h.Advantage != nil || h.LegsValue != nil || h.WorstDay != nil || h.HedgePnL != nil || h.PaperPnL != nil || h.Legs != nil {
			t.Errorf("%v days: the hedge-versus-shed figures are set under breakout: %+v", days, h)
		}
		md := trialSection(t, r)
		wantIn(t, md, "method: **breakout**", "No verdict: "+evidence.HedgeBreakoutNoVerdict)
		wantNotIn(t, md, "Verdict (", "Advantage", "Counterfactual legs")
		// The whole report: the sample table names no advantage either.
		whole := covMarkdown(t, r)
		wantIn(t, whole, "| "+evidence.FigureHedge+" | "+evidence.HedgeBreakoutNoComparison+" |")
		wantNotIn(t, whole, "Worst day of shed decisions", "Paper hedge", "Counterfactual legs")
		// The pack names the method and why there is no verdict, and gives no comparison.
		pack := evidence.BuildPack(evidence.PackInputs{Env: "mvp", Bot: "btc", Account: "testnet", Latest: &r, LatestPath: "data/evidence/2026-W42/btc.json"})
		sec := packSection(t, pack, "Futures hedge trial")
		if packFigure(t, sec, "Method when read").Display != hedge.MethodBreakout || packFigure(t, sec, "Why no verdict").Display != evidence.HedgeBreakoutNoVerdict {
			t.Errorf("%v days: pack section %+v", days, sec)
		}
		pmd, pjs := packOutputs(t, pack)
		wantNotIn(t, pmd+pjs, "Advantage of the hedge over the shed", "Worst day of shed decisions", "Counterfactual legs")
		if days == 10 {
			wantIn(t, md, "The perpetual's result, net of fees", "| 10 |")
			wantIn(t, pmd, "The perpetual's result, net of fees")
		}
	}
	delta := trialReport(trialState(l, true), 10, "testnet")
	if delta.Hedge.Method != hedge.MethodDelta || delta.Hedge.Verdict == nil {
		t.Errorf("the delta method keeps its verdict: %+v", delta.Hedge)
	}
	wantIn(t, trialSection(t, delta), "method: **delta**")
}

// The track record takes the together figure and names the weeks produced
// before the hedge was counted.
func TestEvidenceFutures_TrackRecordCountsTheHedge(t *testing.T) {
	t.Parallel()
	in := futInputs("testnet", futFills(), true, 0.00001)
	week := evidence.Build(in)
	old := week
	old.Week, old.Futures = "2026-W43", evidence.FuturesHedge{} // a report written before #1045
	tr := evidence.BuildTrackRecord(evidence.TrackInputs{Env: "mvp", Bot: "btc", Account: "testnet", Points: futPointsN(240, 0.00001, true),
		Weekly: []evidence.Report{old, week}, PerpFills: futFills(), PerpRead: true, Hedge: futHedge(-6000)})
	if tr.FuturesHedge != evidence.FuturesCounted || tr.OptionsPerf == nil {
		t.Fatalf("track %q %v", tr.FuturesHedge, tr.OptionsPerf)
	}
	if near(tr.Perf.NetPnL, tr.OptionsPerf.NetPnL, 1e-9) {
		t.Errorf("track net %v, options %v", tr.Perf.NetPnL, tr.OptionsPerf.NetPnL)
	}
	if strings.Join(tr.Counts.HedgeBefore, ",") != "2026-W43" || len(tr.Counts.HedgeNotRebuilt) != 0 {
		t.Errorf("counts %+v", tr.Counts)
	}
	var row evidence.WeekRow
	for _, w := range tr.Weeks {
		if w.Week == "2026-W42" {
			row = w
		}
	}
	if row.FuturesHedge != evidence.FuturesCounted || row.HedgeNetPct == nil || !near(*row.NetPct, week.Live.Perf.ReturnPct, 1e-12) {
		t.Errorf("week row %+v", row)
	}
	var b bytes.Buffer
	if err := evidence.WriteTrackMarkdown(&b, tr); err != nil {
		t.Fatal(err)
	}
	wantIn(t, b.String(), "Options + the futures hedge's perpetual", "Reports produced before the hedge was counted (options only): 2026-W43")
	tr = evidence.BuildTrackRecord(evidence.TrackInputs{Env: "mvp", Bot: "btc", Points: in.Points, PerpNote: "no such file"})
	if tr.FuturesHedge != evidence.FuturesNotRebuilt || tr.OptionsPerf != nil || !strings.Contains(tr.FuturesNote, "no such file") {
		t.Errorf("journal not read: %q %q", tr.FuturesHedge, tr.FuturesNote)
	}
}

// The monitor and the evidence share one walk: the income's flows are
// orders.PerpFlows' plus the open position's funding.
func TestPerpFlows_SharedWithTheIncome(t *testing.T) {
	t.Parallel()
	flows, reading := orders.PerpFlows(futFills())
	income := (api.FuturesHedge{Fills: futFills(), SizeUSD: -6000, FundingCoin: -0.00003}).Flows(104000, evWeek.To)
	if len(income) != len(flows)+1 || reading != -0.00001 {
		t.Fatalf("flows %d, income %d, reading %v", len(flows), len(income), reading)
	}
	for i, f := range flows {
		if income[i] != f {
			t.Errorf("flow %d: %+v ≠ %+v", i, income[i], f)
		}
	}
	if last := flows[len(flows)-1]; last.SizeUSD != -6000 || !near(last.AvgPrice, 100000, 1e-6) {
		t.Errorf("open after the flows: %+v", last)
	}
	if !near(income[len(income)-1].FundingCoin, -0.00002, 1e-15) {
		t.Errorf("open funding %+v", income[len(income)-1])
	}
}
