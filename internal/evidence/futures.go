package evidence

import (
	"fmt"
	"math"
	"sort"
	"time"

	"optionsbot/internal/hedge"
	"optionsbot/internal/history"
	"optionsbot/internal/orders"
	"optionsbot/internal/perf"
)

// The futures hedge in the weekly evidence (#1045). The hedge's perpetual
// moves the margin balance, so the account's result is the options plus the
// perpetual. Its flows are rebuilt from the journal's hedge_fill and
// hedge_closed lines with the monitor's own walk (orders.PerpFlows, what
// /api/income books), and the perpetual open at each P&L history point is
// marked at that point's spot. The recorded history file is not changed: the
// counted points are built in memory. Headline figures (return, worst week,
// drawdown, hold comparison) use options + hedge; options alone stand beside.

// FuturesHedgeLabel names the section.
const FuturesHedgeLabel = "futures hedge: the perpetual rebuilt from the journal's hedge_fill / hedge_closed lines, as /api/income books it"

// FuturesTestnetGapPct is how far testnet's perpetual trades from the index
// (hedge.PricingIndex: about 3.5 %, a gap mainnet does not have).
const FuturesTestnetGapPct = 3.5

// FuturesPricing is the pricing behind the hedge's figures on account
// (testnet | live): a live account's fills are the exchange's own, never
// called testnet's.
func FuturesPricing(account string) string {
	if accountOf(account) == AccountLive {
		return "the exchange's fills as journaled, the open perpetual marked at the P&L history's spot (the index); " +
			"funding up to the last journal line"
	}
	return fmt.Sprintf("testnet fills as journaled, the open perpetual marked at the P&L history's spot (the index); "+
		"funding up to the last journal line. Testnet's perpetual trades about %.1f %% from the index, so the open part's mark "+
		"can differ from the account's by that gap times its size; the hedge trial section books the same perpetual at the index, "+
		"so its figure differs too", FuturesTestnetGapPct)
}

// futuresGapCause is the reconciliation's extra cause on testnet when the
// perpetual is counted.
var futuresGapCause = fmt.Sprintf("testnet's perpetual trades about %.1f %% from the index the open perpetual is marked at", FuturesTestnetGapPct)

// The section's states.
const (
	FuturesNone       = "none"        // no hedge line in the journal: options only, as before
	FuturesCounted    = "counted"     // rebuilt and counted in the headline figures
	FuturesNotRebuilt = "not rebuilt" // hedge lines that cannot be rebuilt: the headline is options only, and says so
)

// FuturesHedge is the section. Amounts are coin and nil on a live account
// (percentages and counts only) or unless Status is counted.
type FuturesHedge struct {
	Label        string     `json:"label"`
	Source       string     `json:"source"`
	Account      string     `json:"account"`
	AmountsShown bool       `json:"amounts_shown"`
	Status       string     `json:"status"`
	Note         string     `json:"note,omitempty"` // why not rebuilt
	Pricing      string     `json:"pricing,omitempty"`
	Start        *time.Time `json:"start,omitempty"` // the week's first and last P&L history point: the span of every figure
	End          *time.Time `json:"end,omitempty"`
	Fills        int        `json:"fills"`       // fills in (Start, End]
	FillsTotal   int        `json:"fills_total"` // fills in the journal
	OpenAtEnd    bool       `json:"open_at_end"` // a perpetual open at End
	Realised     *float64   `json:"realised,omitempty"`
	Fees         *float64   `json:"fees,omitempty"`
	Funding      *float64   `json:"funding,omitempty"`
	Unrealised   *float64   `json:"unrealised,omitempty"` // the open perpetual's mark at End − at Start
	Net          *float64   `json:"net,omitempty"`        // realised − fees + funding + unrealised
	RealisedPct  *float64   `json:"realised_pct,omitempty"`
	FeesPct      *float64   `json:"fees_pct,omitempty"`
	FundingPct   *float64   `json:"funding_pct,omitempty"`
	UnrealPct    *float64   `json:"unrealised_pct,omitempty"`
	NetPct       *float64   `json:"net_pct,omitempty"` // of the starting equity
}

// perpTrack is the perpetual's flows, oldest first, read at any time.
type perpTrack []orders.PerpFlow

// upTo is the number of flows at or before t.
func (pt perpTrack) upTo(t time.Time) int {
	return sort.Search(len(pt), func(i int) bool { return pt[i].At.After(t) })
}

// at is the hedge's booked result up to t (realised − fees + funding) and
// the perpetual open then, marked at spot.
func (pt perpTrack) at(t time.Time, spot float64) (booked, open float64, isOpen bool) {
	n := pt.upTo(t)
	for _, f := range pt[:n] {
		booked += f.NetCoin()
	}
	if n > 0 {
		last := pt[n-1]
		if math.Abs(last.SizeUSD) >= orders.PerpFlatUSD {
			isOpen = true
			open = hedge.PerpPnL(last.SizeUSD, last.AvgPrice, spot)
		}
	}
	return booked, open, isOpen
}

// rebuildPerp is the perpetual's flows, or why they cannot be rebuilt for a
// bot whose P&L is in pnlUnit. No fill is an empty track and no reason.
func rebuildPerp(fills []orders.PerpFill, pnlUnit string) (perpTrack, string) {
	if len(fills) == 0 {
		return nil, ""
	}
	if pnlUnit == history.LinearPnLUnit {
		return nil, "the P&L is in USDC and the journal's perpetual book is the inverse (coin) one"
	}
	for _, f := range fills {
		if f.FillPrice() <= 0 {
			return nil, fmt.Sprintf("the fill at %s UTC has no price and no spot", f.At.UTC().Format("2006-01-02 15:04"))
		}
	}
	return perpTrack(sortedFlows(fills)), ""
}

func sortedFlows(fills []orders.PerpFill) []orders.PerpFlow {
	sorted := append([]orders.PerpFill(nil), fills...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At.Before(sorted[j].At) })
	flows, _ := orders.PerpFlows(sorted)
	return flows
}

// PerpLedgerGap is why the journal's fills cannot be the whole perpetual, or
// "": the size they leave open must equal the mode file's ledger
// (Ledger.Real.SizeUSD), which also books a change the strategy never
// journaled as a fill (adoptPerpDrift: a close whose answer was lost, a hand
// close). Otherwise the rebuilt book would carry a phantom perpetual. No
// fill needs no ledger. Load reads both twice when they differ, so a fill
// journaled between the two reads does not count as a gap.
func PerpLedgerGap(fills []orders.PerpFill, h HedgeInputs) string {
	if len(fills) == 0 {
		return ""
	}
	switch {
	case h.Err != "":
		return "the hedge mode file was not read (" + h.Err + "), so the journal's fills cannot be checked against its ledger"
	case h.State.Ledger.Since.IsZero():
		return "the journal has hedge fills but the hedge mode file has no ledger to check them against"
	}
	flows := sortedFlows(fills)
	rebuilt, ledger := flows[len(flows)-1].SizeUSD, h.State.Ledger.Real.SizeUSD
	if math.Abs(rebuilt-ledger) < orders.PerpFlatUSD {
		return ""
	}
	// No size in the note: a live report shows no amount.
	return "the perpetual the journal's fills leave open differs from the one the hedge ledger holds: " +
		"a change was booked without a journaled fill (a close whose answer was lost, or a hand close)"
}

// PointsWithHedge is points with the perpetual counted: each point's
// Realised and Total gain the hedge's booked result up to it, its
// Unrealised and Total the perpetual open then, marked at the point's spot
// (the last spot before it when the point has none). The coin fields only:
// the USD fields are left as recorded. ok is false when an open perpetual
// meets a point with no spot yet: it cannot be marked, and nothing is filled.
func PointsWithHedge(points []history.Point, flows []orders.PerpFlow) (out []history.Point, ok bool) {
	pt := perpTrack(flows)
	sorted := append([]history.Point(nil), points...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].T.Before(sorted[j].T) })
	spot := 0.0
	for i, p := range sorted {
		if p.Spot > 0 {
			spot = p.Spot
		}
		booked, open, isOpen := pt.at(p.T, spot)
		if isOpen && spot <= 0 {
			return nil, false
		}
		p.Realised += booked
		p.Unrealised += open
		p.Total += booked + open
		sorted[i] = p
	}
	return sorted, true
}

// countHedge is the hedge's status over points: counted (with the counted
// points and the flows), none (no fill: the points as they are) or not
// rebuilt with why (read false: the journal was not read, journalNote says
// why; or the fills disagree with the mode file's ledger, PerpLedgerGap).
func countHedge(points []history.Point, fills []orders.PerpFill, read bool, journalNote string, h HedgeInputs) (status, note string, counted []history.Point, track perpTrack) {
	if !read {
		note = "the journal was not read"
		if journalNote != "" {
			note += ": " + journalNote
		}
		return FuturesNotRebuilt, note, nil, nil
	}
	if len(fills) == 0 {
		return FuturesNone, "", nil, nil
	}
	unit := ""
	for _, p := range points {
		if p.PnLUnit != "" {
			unit = p.PnLUnit
		}
	}
	track, why := rebuildPerp(fills, unit)
	if why != "" {
		return FuturesNotRebuilt, why, nil, nil
	}
	if why := PerpLedgerGap(fills, h); why != "" {
		return FuturesNotRebuilt, why, nil, nil
	}
	counted, ok := PointsWithHedge(points, track)
	if !ok {
		return FuturesNotRebuilt, "a perpetual is open at a P&L history point with no spot to mark it at", nil, nil
	}
	return FuturesCounted, "", counted, track
}

// buildFuturesHedge is the section, the counted points (nil = options only)
// and the perpetual's flows when counted.
func buildFuturesHedge(in Inputs) (FuturesHedge, []history.Point, perpTrack) {
	f := FuturesHedge{Label: FuturesHedgeLabel, Account: accountOf(in.Account),
		Source: in.Journal + " (hedge_fill, hedge_closed) marked at " + in.History + " spots"}
	f.AmountsShown = f.Account != AccountLive
	f.FillsTotal = len(in.PerpFills)
	var counted []history.Point
	var track perpTrack
	f.Status, f.Note, counted, track = countHedge(in.Points, in.PerpFills, in.PerpRead, in.JournalNote, in.Hedge)
	if f.Status != FuturesCounted {
		return f, nil, nil
	}
	f.Pricing = FuturesPricing(f.Account)
	w := in.Window
	var first, last *history.Point
	for i := range counted {
		if p := &counted[i]; !p.T.Before(w.From) && !p.T.After(w.Last()) {
			if first == nil {
				first = p
			}
			last = p
		}
	}
	if first == nil {
		return f, counted, track // no point in the week: no figure, the headline has none either
	}
	a, z := first.T, last.T
	f.Start, f.End = &a, &z
	var realised, fees, funding float64
	for _, fl := range track[track.upTo(a):track.upTo(z)] {
		f.Fills += fl.Fills
		realised += fl.RealisedCoin
		fees += fl.FeesCoin
		funding += fl.FundingCoin
	}
	_, open0, _ := track.at(a, spotAt(in.Points, a))
	_, open1, isOpen := track.at(z, spotAt(in.Points, z))
	f.OpenAtEnd = isOpen
	unreal := open1 - open0
	net := realised - fees + funding + unreal
	f.RealisedPct, f.FeesPct, f.FundingPct = pct(realised, in.Equity), pct(fees, in.Equity), pct(funding, in.Equity)
	f.UnrealPct, f.NetPct = pct(unreal, in.Equity), pct(net, in.Equity)
	if f.AmountsShown {
		f.Realised, f.Fees, f.Funding, f.Unrealised, f.Net = ptr(realised), ptr(fees), ptr(funding), ptr(unreal), ptr(net)
	}
	return f, counted, track
}

// hedgeBooked is the perpetual's result over (a, z] in the balance's unit
// (coin, or USD: each flow at its own price, the open part at the spot of
// each end), for the account reconciliation.
func hedgeBooked(track perpTrack, points []history.Point, a, z time.Time, usd bool) (booked float64, fills int) {
	for _, fl := range track[track.upTo(a):track.upTo(z)] {
		fills += fl.Fills
		if usd {
			booked += fl.NetCoin() * fl.Spot
		} else {
			booked += fl.NetCoin()
		}
	}
	s0, s1 := spotAt(points, a), spotAt(points, z)
	_, open0, _ := track.at(a, s0)
	_, open1, _ := track.at(z, s1)
	if usd {
		return booked + open1*s1 - open0*s0, fills
	}
	return booked + open1 - open0, fills
}

// writeFutures writes the hedge's lines of the Live section: nothing more
// than one line without a hedge, why it was not rebuilt, or the three rows
// (options, futures hedge, together). A live account shows percentages only.
func writeFutures(p func(string, ...any), f FuturesHedge, l Live, unit string) {
	switch f.Status {
	case "":
		return // a report built before #1045 (read back): nothing to say
	case FuturesNone:
		p("- Futures hedge: no hedge line in the journal — the figures above are the options'\n")
		return
	case FuturesNotRebuilt:
		p("- **Futures hedge not rebuilt**: %s. The figures above are the options alone; the hedge's result is unknown, not 0.\n", f.Note)
		return
	}
	if l.OptionsPerf == nil || f.Start == nil {
		p("- Futures hedge: %d fill(s) in the journal, no P&L history point in the week — no figure\n", f.FillsTotal)
		return
	}
	o, t := *l.OptionsPerf, l.Perf
	p("\n### Options, futures hedge and together\n\n")
	p("Source: %s. Pricing: %s. Span: the week's first to last P&L history point (%s → %s UTC); %d hedge fill(s) in it, a perpetual %s at its end. "+
		"Return, drawdown, worst 7 days and the hold comparison use **together**.\n\n",
		f.Source, f.Pricing, f.Start.UTC().Format("Jan 02 15:04"), f.End.UTC().Format("Jan 02 15:04"), f.Fills, openWord(f.OpenAtEnd))
	pc := func(v *float64) string {
		if v == nil {
			return "unknown"
		}
		return fmt.Sprintf("%+.2f %%", *v)
	}
	sumPct := func(s perf.Summary, v float64) *float64 {
		if !s.EquityKnown {
			return nil
		}
		return ptr(v)
	}
	worst := func(s perf.Summary, amounts bool) string {
		switch {
		case !s.WorstWeekKnown:
			return "history under 7 days"
		case amounts:
			return fmt.Sprintf("%+.4f (%s)", s.WorstWeek, pc(sumPct(s, s.WorstWeekPct)))
		}
		return pc(sumPct(s, s.WorstWeekPct))
	}
	if f.AmountsShown {
		p("| | Net, %s | %% of equity | Max drawdown | Worst 7 days |\n|---|---|---|---|---|\n", unit)
		p("| Options | %+.4f | %s | %.4f (%s) | %s |\n", o.NetPnL, pc(sumPct(o, o.ReturnPct)), o.MaxDrawdown, pc(sumPct(o, o.MaxDrawdownPct)), worst(o, true))
		p("| Futures hedge: realised %+.4f, fees %.4f, funding %+.4f, unrealised %+.4f | %+.4f | %s | — | — |\n",
			*f.Realised, *f.Fees, *f.Funding, *f.Unrealised, *f.Net, pc(f.NetPct))
		p("| **Together** | **%+.4f** | %s | %.4f (%s) | %s |\n\n", t.NetPnL, pc(sumPct(t, t.ReturnPct)), t.MaxDrawdown, pc(sumPct(t, t.MaxDrawdownPct)), worst(t, true))
		return
	}
	p("Live account: percentages of the starting equity only.\n\n")
	p("| | %% of equity | Max drawdown | Worst 7 days |\n|---|---|---|---|\n")
	p("| Options | %s | %s | %s |\n", pc(sumPct(o, o.ReturnPct)), pc(sumPct(o, o.MaxDrawdownPct)), worst(o, false))
	p("| Futures hedge: realised %s, fees %s, funding %s, unrealised %s | %s | — | — |\n",
		pc(f.RealisedPct), pc(f.FeesPct), pc(f.FundingPct), pc(f.UnrealPct), pc(f.NetPct))
	p("| **Together** | %s | %s | %s |\n\n", pc(sumPct(t, t.ReturnPct)), pc(sumPct(t, t.MaxDrawdownPct)), worst(t, false))
}

func openWord(open bool) string {
	if open {
		return "open"
	}
	return "flat"
}

// optionsOnly is the options' own summary beside the counted one, or nil
// when the hedge was not counted (the headline is then options only).
func optionsOnly(f FuturesHedge, s perf.Summary) *perf.Summary {
	if f.Status != FuturesCounted {
		return nil
	}
	return &s
}
