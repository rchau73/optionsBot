package replay

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/marketdata"
	"optionsbot/internal/recorder"
)

// The expiry-stretch study (#1003): on 2026-12-03 stable BTC bought its 25DEC
// call back close-only at 22 DTE; the 25-DTE slot then skipped
// no_free_expiry for days, because the next listed expiry (29JAN, 54 DTE)
// was past its reach of 25 × expiry_stretch (1.5) = 37 DTE. The study replays
// the same recorded books once per stretch to compare net, worst week,
// drawdown, margin used and the time slots stood empty. Study only: the bot's
// stretch stays config.FixedExpiryStretch; a change is the product owner's
// call. The close-only expiry stays held for its slot under every stretch
// (strategy.ClosedExpiries), so no stretch re-sells it.

// StretchValues are the issue's variants (-stretches all): today's and 2.2.
var StretchValues = []float64{config.FixedExpiryStretch, 2.2}

// maxStretch bounds the study: beyond 4× a 25-DTE slot would reach 100 DTE,
// another slot's ground entirely.
const maxStretch = 4.0

// ParseStretches reads "1.5,2.2" (or "all"): each a multiple of the slot's
// target DTE from 1 to maxStretch.
func ParseStretches(v string) ([]float64, error) {
	if strings.TrimSpace(v) == "all" {
		return StretchValues, nil
	}
	var out []float64
	for _, f := range strings.Split(v, ",") {
		s, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
		if err != nil || s < 1 || s > maxStretch {
			return nil, fmt.Errorf("-stretches %q: want multiples of the slot DTE from 1 to %g, comma-separated (or all)", v, maxStretch)
		}
		out = append(out, s)
	}
	return out, nil
}

// slotWaits counts, per decision, the slots that waited for a free expiry
// (entries) and turns them into hours and days (noteSlotWaits).
type slotWaits struct {
	noFree     int       // slots that skipped no_free_expiry at this decision
	last       time.Time // the previous decision
	lastNoFree int       // its waiting slots …
	lastEmpty  int       // … and its empty slots
	lastDay    time.Time // the last UTC day counted in NoFreeExpiryDays
}

// noteSlotWaits adds the previous decision's waiting and empty slots for the
// time since it (at most maxBookAge, so a recording gap does not count), and
// keeps this decision's for the next one.
func (e *engine) noteSlotWaits(at time.Time) {
	w := &e.slotWaits
	if !w.last.IsZero() {
		h := math.Min(at.Sub(w.last).Hours(), maxBookAge.Hours())
		e.res.NoFreeExpiryHours += float64(w.lastNoFree) * h
		e.res.EmptySlotHours += float64(w.lastEmpty) * h
	}
	occupied := map[config.StrangleSlot]bool{}
	for _, s := range e.book {
		occupied[s.slot] = true
	}
	w.last, w.lastNoFree, w.lastEmpty = at, w.noFree, len(e.cfg.Slots())-len(occupied)
	if day := at.UTC().Truncate(24 * time.Hour); w.noFree > 0 && !day.Equal(w.lastDay) {
		e.res.NoFreeExpiryDays++
		w.lastDay = day
	}
}

// StretchRow is one stretch's replay.
type StretchRow struct {
	Stretch float64
	Reach   string // each slot's farthest DTE under it, e.g. "25→37, 50→75"
	Result  Result
}

// StretchStudy replays snaps once per stretch, everything else as set.
func StretchStudy(snaps []recorder.Snapshot, set Settings, stretches []float64) ([]StretchRow, error) {
	if set.Cfg == nil {
		return nil, fmt.Errorf("replay: no settings")
	}
	var rows []StretchRow
	for _, x := range stretches {
		if x < 1 || x > maxStretch {
			return nil, fmt.Errorf("stretch %g: want 1 to %g", x, maxStretch)
		}
		cfg := *set.Cfg
		cfg.ExpiryStretch = x
		s := set
		s.Cfg = &cfg
		s.Trace = nil
		res, err := Run(snaps, s)
		if err != nil {
			return nil, fmt.Errorf("stretch %g: %w", x, err)
		}
		rows = append(rows, StretchRow{Stretch: x, Reach: stretchReach(&cfg, x), Result: res})
	}
	return rows, nil
}

// StretchMarkdown is one coin's table of the study, marked indicative on a
// short or gapped recording (as the other studies). Slot-hours: slots × hours.
func StretchMarkdown(coin string, rows []StretchRow, missing []time.Time) string {
	if len(rows) == 0 {
		return ""
	}
	b := studyHeader(coin, "expiry_stretch, REPLAYED", rows[0].Result, missing)
	b.WriteString("| Stretch | Reach of each slot (DTE) | Net " + coin + " | Net (% of balance) | Worst week (% of balance) | Max drawdown " + coin +
		" | IM avg / max (% of balance) | Return on margin (% of avg IM) | Slot-hours waiting (no_free_expiry) | Days with a wait | Empty slot-hours | Entries | Close-only exits | Stops | Delta exits |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range rows {
		res := r.Result
		ww, _ := WorstWeek(res.Days, res.Equity0)
		net := 0.0
		if res.Equity0 > 0 {
			net = res.Net / res.Equity0 * 100
		}
		fmt.Fprintf(b, "| %g | %s | %+.4f | %+.2f | %+.2f | %.4f | %.1f / %.1f | %+.2f | %.0f | %d | %.0f | %d | %d | %d | %d |\n",
			r.Stretch, r.Reach, res.Net, net, ww, res.MaxDrawdown, res.AvgIMPct, res.MaxIMPct, ReturnOnMargin(res),
			res.NoFreeExpiryHours, res.NoFreeExpiryDays, res.EmptySlotHours, res.Entries, res.CloseOnly, res.Stops, res.DeltaExits)
	}
	return b.String()
}

// stretchReach is the farthest DTE each slot may take under the stretch
// (marketdata.StretchHi), e.g. "25→37, 50→75".
func stretchReach(cfg *config.Config, x float64) string {
	var parts []string
	for _, sl := range cfg.Slots() {
		parts = append(parts, fmt.Sprintf("%d→%d", sl.TargetDTE, marketdata.StretchHi(sl.TargetDTE, cfg.MaxDTEDeviation, x)))
	}
	return strings.Join(parts, ", ")
}
