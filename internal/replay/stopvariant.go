package replay

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"optionsbot/internal/orders"
	"optionsbot/internal/recorder"
)

// The stop-loss study (#1000): on 2026-12-04 both stable bots' 2× stop bought
// back ~50 % out-of-the-money calls at |Δ| 0.22–0.24 while price fell away
// from the strike — implied volatility had doubled, not the move against the
// leg. The study replays the same recorded books (and cmd/stress's scripted
// shocks) once per stop rule: today's, no premium stop while |Δ| stays under
// the entry delta plus a margin (the delta exit still acting), and a higher
// multiple for calls while spot is below where they were sold. Study only:
// the bot's stop is unchanged; an exit change is the product owner's call.

// Stop rule kinds (StopVariant.Kind).
const (
	StopToday     = "today"     // the bot: stop_loss_multiplier for every leg
	StopDeltaGate = "deltagate" // no premium stop while |Δ| < entry delta + Margin (a live mark only)
	StopFallCall  = "fallcall"  // a call's multiple is Multiple while spot is below its sale's spot
)

// StopVariant is one stop rule; the zero value is today's.
type StopVariant struct {
	Kind     string
	Margin   float64 // deltagate: |Δ| over the entry delta at which the premium stop acts again
	Multiple float64 // fallcall: the call's stop multiple in a fall
}

// String is the variant as the flag and the table name it.
func (v StopVariant) String() string {
	switch v.Kind {
	case StopDeltaGate:
		return fmt.Sprintf("%s:%g", StopDeltaGate, v.Margin)
	case StopFallCall:
		return fmt.Sprintf("%s:%g", StopFallCall, v.Multiple)
	}
	return StopToday
}

// StopVariants are the issue's variants (-stopvariants all): at entry delta
// 0.16, a margin of 0.05 still stops the 12-04 calls (|Δ| 0.22–0.24), 0.10
// holds them, 0.14 leaves only the delta exit at 0.30.
var StopVariants = []StopVariant{{}, {Kind: StopDeltaGate, Margin: 0.05}, {Kind: StopDeltaGate, Margin: 0.10},
	{Kind: StopDeltaGate, Margin: 0.14}, {Kind: StopFallCall, Multiple: 3}, {Kind: StopFallCall, Multiple: 4}}

// ParseStopVariant reads "today", "deltagate:M" (0 < M < 1) or
// "fallcall:K" (K > 0).
func ParseStopVariant(v string) (StopVariant, error) {
	v = strings.TrimSpace(v)
	if v == "" || v == StopToday {
		return StopVariant{}, nil
	}
	kind, arg, ok := strings.Cut(v, ":")
	x, err := strconv.ParseFloat(arg, 64)
	switch {
	case !ok || err != nil:
	case kind == StopDeltaGate && x > 0 && x < 1:
		return StopVariant{Kind: StopDeltaGate, Margin: x}, nil
	case kind == StopFallCall && x > 0:
		return StopVariant{Kind: StopFallCall, Multiple: x}, nil
	}
	return StopVariant{}, fmt.Errorf("stop rule %q: want today, deltagate:M (|Δ| margin over the entry delta, 0–1) or fallcall:K (the call's multiple in a fall)", v)
}

// Check refuses a fallcall multiple at or under base (stop_loss_multiplier):
// the variant is a higher multiple, and K ≤ base would tighten the stop or
// change nothing while its row read as a looser rule (#1000 review).
func (v StopVariant) Check(base float64) error {
	if v.Kind == StopFallCall && v.Multiple <= base {
		return fmt.Errorf("stop rule %s: K must be above the stop multiple %g× (a higher multiple for calls in a fall)", v, base)
	}
	return nil
}

// ParseStopVariants reads a comma-separated list, or "all".
func ParseStopVariants(v string) ([]StopVariant, error) {
	if strings.TrimSpace(v) == "all" {
		return StopVariants, nil
	}
	var out []StopVariant
	for _, f := range strings.Split(v, ",") {
		sv, err := ParseStopVariant(f)
		if err != nil || strings.TrimSpace(f) == "" {
			return nil, fmt.Errorf("-stopvariants %q: want today, deltagate:M, fallcall:K, comma-separated (or all)", v)
		}
		out = append(out, sv)
	}
	return out, nil
}

// StopMultiple is the stop-loss multiple the leg p is judged on under v
// (pure; strategy.EvaluateLeg takes it): base (stop_loss_multiplier) for
// today's rule; +Inf (no premium stop) under deltagate while p has a live
// mark and |Δ| < entryDelta + Margin — without a live mark the delta is
// stale, so the stop acts as today; Multiple under fallcall for a call while
// spot is below the spot it was sold at (unknown → base).
func StopMultiple(v StopVariant, p *orders.Position, entryDelta, base, spot float64) float64 {
	switch v.Kind {
	case StopDeltaGate:
		if p.MarkLive && math.Abs(p.CurrentGreeks.Delta) < entryDelta+v.Margin {
			return math.Inf(1)
		}
	case StopFallCall:
		if p.OptionType == "call" && p.UnderlyingPrice > 0 && spot > 0 && spot < p.UnderlyingPrice {
			return v.Multiple
		}
	}
	return base
}

// StopFill is one stop-loss buy-back, for the cost against a day later.
type StopFill struct {
	At         time.Time
	Instrument string
	Qty, Price float64 // price per option paid
	Premium    float64 // premium the leg received for Qty
	Delta      float64 // |Δ| at the stop
}

// DayLater is the stops' cost against the option's mid a day later: what
// was paid above it (negative = the option was dearer a day later).
type DayLater struct {
	Stops, UnderExit int     // stops; of them, |Δ| under the delta exit
	Known            int     // stops under the delta exit with a mid recorded a day later
	Overpaid         float64 // Σ (price − mid a day later) × qty over the Known ones, coin
	Premium          float64 // the premium those Known legs received, coin
}

// OverpaidPct is Overpaid as % of the premium the Known legs received; ok
// false without one.
func (d DayLater) OverpaidPct() (float64, bool) {
	if d.Known == 0 || d.Premium <= 0 {
		return 0, false
	}
	return d.Overpaid / d.Premium * 100, true
}

// StopsDayLater looks each stop's instrument up in the first snapshot at
// least 24 h after it. Only stops at |Δ| under deltaExit are priced: those
// are the ones the variants would hold.
func StopsDayLater(snaps []recorder.Snapshot, stops []StopFill, deltaExit float64) DayLater {
	out := DayLater{Stops: len(stops)}
	for _, s := range stops {
		if deltaExit > 0 && s.Delta >= deltaExit {
			continue
		}
		out.UnderExit++
		at := s.At.Add(24 * time.Hour)
		i := sort.Search(len(snaps), func(i int) bool { return !snaps[i].At.Before(at) })
		if i == len(snaps) {
			continue
		}
		q, ok := snaps[i].ByName()[s.Instrument]
		if !ok {
			continue
		}
		out.Known++
		out.Overpaid += (s.Price - q.LiveMid()) * s.Qty
		out.Premium += s.Premium
	}
	return out
}

// StopRow is one stop rule's replay.
type StopRow struct {
	Variant  StopVariant
	Result   Result
	DayLater DayLater
}

// StopStudy replays snaps once per stop rule, everything else as set.
func StopStudy(snaps []recorder.Snapshot, set Settings, variants []StopVariant) ([]StopRow, error) {
	if set.Cfg == nil {
		return nil, fmt.Errorf("replay: no settings")
	}
	var rows []StopRow
	for _, v := range variants {
		s := set
		s.Stop = v
		s.Trace = nil
		res, err := Run(snaps, s)
		if err != nil {
			return nil, fmt.Errorf("stop %s: %w", v, err)
		}
		rows = append(rows, StopRow{Variant: v, Result: res, DayLater: StopsDayLater(snaps, res.StopLog, set.Cfg.DeltaExitThreshold)})
	}
	return rows, nil
}

// StopStudyMarkdown is one coin's table of the study, marked indicative on
// a short or gapped recording.
func StopStudyMarkdown(coin string, rows []StopRow, missing []time.Time) string {
	if len(rows) == 0 {
		return ""
	}
	b := studyHeader(coin, "stop-loss rules", rows[0].Result, missing)
	b.WriteString("| Stop rule | Net " + coin + " | Net (% of balance) | Worst week (% of balance) | Max drawdown (% of balance) | Peak IM (% of balance) | Max MM (% of balance) | Stops | Stop P&L (% of premium) | Stops under the delta exit | Paid over the mid a day later (% of premium) | Stops held | Delta exits | Delta exit P&L (% of premium) | MM cuts | Re-entries |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range rows {
		res := r.Result
		ww, _ := WorstWeek(res.Days, res.Equity0)
		net, dd := 0.0, 0.0
		if res.Equity0 > 0 {
			net, dd = res.Net/res.Equity0*100, res.MaxDrawdown/res.Equity0*100
		}
		later := "—"
		if pct, ok := r.DayLater.OverpaidPct(); ok {
			later = fmt.Sprintf("%+.0f (%d of %d)", pct, r.DayLater.Known, r.DayLater.UnderExit)
		}
		fmt.Fprintf(b, "| %s | %+.4f | %+.2f | %+.2f | %.2f | %.1f | %.1f | %d | %s | %d | %s | %d | %d | %s | %d | %d |\n",
			r.Variant, res.Net, net, ww, dd, res.MaxIMPct, res.MaxMMPct, res.Stops, lossOfPremium(res.StopPnL, res.StopPremium),
			r.DayLater.UnderExit, later, res.StopsHeld, res.DeltaExits, lossOfPremium(res.DeltaExitPnL, res.DeltaExitPremium), res.MMCuts, res.ReEntries)
	}
	return b.String()
}
