package compare

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"optionsbot/internal/config"
)

// The fragility check of a proposed setting (#495): the proposed config is
// re-run with only that setting moved −20 %, −10 %, +10 % and +20 %, so a
// value that works only at one exact number shows as a cliff between
// neighbours. Backtest and replay only (the stress is one run of the
// proposed value); nothing here applies a setting. Several settings may be
// checked (#1017), each on its own, within one time limit; a setting that is
// not a number, or whose check did not finish, is listed as not checked with
// the reason.

// NeighbourSteps are the moves around the proposed value, in % of it.
var NeighbourSteps = []float64{-20, -10, 10, 20}

// CliffPP is the change, in percentage points of equity, of the worst week
// or the max drawdown between two adjacent values that flags a cliff. Why 1:
// a first round value, large against the reports' rounding (0.01 pp) and
// small against what a manager would accept from a 10 % nudge of one setting
// (the IM limits are 20–50 % of the balance, a stop costs twice a premium);
// revisit once neighbour runs on recorded books show the usual spread.
const CliffPP = 1.0

// Neighbours is the fragility check of one setting of the proposed config.
type Neighbours struct {
	Key      string  `json:"key"` // the YAML key, as in Diffs
	Title    string  `json:"title"`
	Unit     string  `json:"unit,omitempty"`
	Proposed float64 `json:"proposed"`
	Range    string  `json:"range"` // the catalogue's range
	// CliffThresholdPP is CliffPP, written into the report the analysis reads.
	CliffThresholdPP float64 `json:"cliff_threshold_pp"`
	// StressNote says the stress is not re-run for the neighbours.
	StressNote string `json:"stress_note"`
	// Rows are the four neighbours and the proposed value (step 0), by value.
	Rows   []NeighbourRow `json:"rows"`
	Cliffs []Cliff        `json:"cliffs"`
}

// StressNotNeighboured is Neighbours.StressNote.
const StressNotNeighboured = "stress is one run of the proposed value (section Stress shocks), not re-run for the neighbours"

// NeighbourRow is one value of the setting. Skipped says why it did not run
// (outside the catalogue's range, refused by Validate); Note says a value was
// clipped to the range.
type NeighbourRow struct {
	StepPct  float64          `json:"step_pct"` // 0 = the proposed value
	Value    float64          `json:"value"`
	Note     string           `json:"note,omitempty"`
	Skipped  string           `json:"skipped,omitempty"`
	Backtest NeighbourFigures `json:"backtest"` // fees in USD
	Replay   NeighbourFigures `json:"replay"`   // fees in the coin
}

// NeighbourFigures are one source's figures for one value; Ran is false
// with Note saying why.
type NeighbourFigures struct {
	Ran            bool    `json:"ran"`
	Note           string  `json:"note,omitempty"`
	ReturnPct      float64 `json:"return_pct"`
	WorstWeekPct   float64 `json:"worst_week_pct"` // ≤ 0
	MaxDrawdownPct float64 `json:"max_drawdown_pct"`
	Fees           float64 `json:"fees"`
	Trades         int     `json:"trades"`
}

// Cliff is a sharp change between two adjacent values that both ran.
type Cliff struct {
	Source string  `json:"source"` // backtest or replay
	Figure string  `json:"figure"` // worst_week_pct, max_drawdown_pct or return_pct
	From   float64 `json:"from_value"`
	To     float64 `json:"to_value"`
	Before float64 `json:"before"` // the figure at From
	After  float64 `json:"after"`  // and at To
	Detail string  `json:"detail"`
}

// Cliff figures.
const (
	FigureWorstWeek = "worst_week_pct"
	FigureDrawdown  = "max_drawdown_pct"
	FigureReturn    = "return_pct"
)

var indexRe = regexp.MustCompile(`\[\d+\]`)

// TunableFor is the catalogue entry of a Diffs key: list indexes match "[]".
func TunableFor(key string) (config.Tunable, bool) {
	want := indexRe.ReplaceAllString(key, "[]")
	for _, t := range config.Tunables() {
		if t.Key == want {
			return t, true
		}
	}
	return config.Tunable{}, false
}

// kindWords names a setting kind that has no neighbours in plain words.
var kindWords = map[string]string{config.KindEnum: "choice", config.KindBool: "on/off", config.KindText: "text"}

// PlanNeighbours checks that key is a number setting of proposed and lists
// its values: the four neighbours and the proposed one, with the reason any
// is skipped. Nothing is run. A key with "[]" (every element of a list, as
// -set writes it, #1017) moves every element together; it is planned only
// when they all hold the same value, since one move of several values would
// not be one setting.
func PlanNeighbours(proposed *config.Config, key string) (Neighbours, error) {
	t, ok := TunableFor(key)
	if !ok {
		return Neighbours{}, fmt.Errorf("neighbours %q: not a setting of the catalogue (docs/parameters.md)", key)
	}
	if t.Kind != config.KindNumber && t.Kind != config.KindInteger {
		kind := kindWords[t.Kind]
		if kind == "" {
			kind = t.Kind
		}
		return Neighbours{}, fmt.Errorf("neighbours %q: a %s setting has no neighbours, only numbers do", key, kind)
	}
	raw, err := proposedValue(settings(proposed), key)
	if err != nil {
		return Neighbours{}, fmt.Errorf("neighbours %q: %w", key, err)
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return Neighbours{}, fmt.Errorf("neighbours %q: value %q is not a number", key, raw)
	}
	return Neighbours{Key: key, Title: t.Title, Unit: t.Unit, Proposed: v, Range: rangeOf(t),
		CliffThresholdPP: CliffPP, StressNote: StressNotNeighboured, Rows: NeighbourValues(v, t)}, nil
}

// proposedValue is key's value among the flattened settings; for a key with
// "[]" the one value every matching element holds.
func proposedValue(flat map[string]string, key string) (string, error) {
	noKey := errors.New("the proposed config has no such key (write it as in the Differences, e.g. dte_delta_matrix[0].deltas[0])")
	if !strings.Contains(key, "[]") {
		raw, ok := flat[key]
		if !ok {
			return "", noKey
		}
		return raw, nil
	}
	re := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(key), `\[\]`, `\[\d+\]`) + "$")
	var keys []string
	for k := range flat {
		if re.MatchString(k) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "", noKey
	}
	sort.Strings(keys)
	values := map[string]bool{}
	var list []string
	for _, k := range keys {
		if !values[flat[k]] {
			values[flat[k]] = true
			list = append(list, flat[k])
		}
	}
	if len(list) > 1 {
		return "", fmt.Errorf("its elements hold different values (%s): moving them together would not be one setting, so it is not checked", strings.Join(list, ", "))
	}
	return list[0], nil
}

// NotChecked is a setting the fragility check was asked for and did not
// cover, with the reason (#1017): never to be read as "no sharp change".
type NotChecked struct {
	Key   string `json:"key"`
	Title string `json:"title,omitempty"`
	// Number says the setting is a number one: it counts against "every
	// changed number checked" (cmd/labstats).
	Number bool   `json:"number"`
	Reason string `json:"reason"`
}

// FragilityPlan is the fragility check of several settings (#1017): the
// planned number settings in the order asked, and those that cannot be
// checked, with the reason.
type FragilityPlan struct {
	Plans      []Neighbours
	NotChecked []NotChecked
}

// PlanFragility plans the neighbours of each key (duplicates once): a key
// PlanNeighbours refuses is listed as not checked with its reason, never an
// error, so one setting that cannot be checked does not stop the others.
func PlanFragility(proposed *config.Config, keys []string) FragilityPlan {
	var fp FragilityPlan
	seen := map[string]bool{}
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		nb, err := PlanNeighbours(proposed, key)
		if err == nil {
			fp.Plans = append(fp.Plans, nb)
			continue
		}
		nc := NotChecked{Key: key, Reason: strings.TrimPrefix(err.Error(), fmt.Sprintf("neighbours %q: ", key))}
		if t, ok := TunableFor(key); ok {
			nc.Title, nc.Number = t.Title, t.Kind == config.KindNumber || t.Kind == config.KindInteger
		}
		fp.NotChecked = append(fp.NotChecked, nc)
	}
	return fp
}

// NotFinishedReason is a check the time limit stopped (#1017).
func NotFinishedReason(limit time.Duration) string {
	return fmt.Sprintf("the check did not finish within its %s time limit: not checked, which says nothing about a sharp change", limitWords(limit))
}

// NoNeighbourReason is a number setting none of whose neighbours could be
// tried (each rounded or clipped onto a value already in the table, or
// refused by Validate): no cliff can be looked for, so it is not checked.
const NoNeighbourReason = "no value 10 % or 20 % away could be tried: not checked, which says nothing about a sharp change"

// NoFiguresReason is a number setting whose neighbours were tried but where
// no source (backtest or replay) gave figures for two values or more — no
// data in the window, no recorded book, or every run failed: no two values
// can be compared, so no cliff can be looked for and it is not checked.
const NoFiguresReason = "no backtest or replay figures for two values to compare: not checked, which says nothing about a sharp change"

// limitWords is a time limit in words ("20-minute"), not Go's "20m0s".
func limitWords(d time.Duration) string {
	switch {
	case d > 0 && d%time.Hour == 0:
		return fmt.Sprintf("%d-hour", d/time.Hour)
	case d > 0 && d%time.Minute == 0:
		return fmt.Sprintf("%d-minute", d/time.Minute)
	case d > 0 && d%time.Second == 0:
		return fmt.Sprintf("%d-second", d/time.Second)
	}
	return d.String()
}

// RunFragility runs every plan (RunNeighbours) until the deadline (zero =
// none): a setting whose neighbours did not all run by then — started or
// not — is listed as not checked (NotFinishedReason), never with partial
// rows, and the report stays whole. now is the clock (time.Now).
func RunFragility(in Inputs, r Report, fp FragilityPlan, deadline time.Time, limit time.Duration, now func() time.Time) (checked []Neighbours, notChecked []NotChecked) {
	notChecked = append(notChecked, fp.NotChecked...)
	for _, plan := range fp.Plans {
		stop := func() bool { return !deadline.IsZero() && now().After(deadline) }
		nb, why := runNeighbours(in, r, plan, stop)
		switch why {
		case "":
			checked = append(checked, nb)
		case whyStopped:
			notChecked = append(notChecked, NotChecked{Key: plan.Key, Title: plan.Title, Number: true, Reason: NotFinishedReason(limit)})
		default:
			notChecked = append(notChecked, NotChecked{Key: plan.Key, Title: plan.Title, Number: true, Reason: why})
		}
	}
	return checked, notChecked
}

// SetFragility writes the checks into r (#1017): the first checked setting
// stays in Neighbours for older readers, the others go to NeighboursMore,
// and the settings not checked to NeighboursNotChecked.
func (r *Report) SetFragility(checked []Neighbours, notChecked []NotChecked) {
	r.Neighbours, r.NeighboursMore, r.NeighboursNotChecked = nil, nil, notChecked
	if len(checked) > 0 {
		first := checked[0]
		r.Neighbours, r.NeighboursMore = &first, checked[1:]
	}
}

// FragilityChecks are every checked setting of r: Neighbours, then
// NeighboursMore (an older report has at most the first).
func (r Report) FragilityChecks() []Neighbours {
	if r.Neighbours == nil {
		return r.NeighboursMore
	}
	return append([]Neighbours{*r.Neighbours}, r.NeighboursMore...)
}

// FragilityAsked says whether r carries a fragility check at all: a checked
// setting or one listed as not checked.
func (r Report) FragilityAsked() bool {
	return r.Neighbours != nil || len(r.NeighboursMore) > 0 || len(r.NeighboursNotChecked) > 0
}

// NeighbourValues are proposed moved by each NeighbourStep, rounded to the
// setting's step and clipped to its catalogue range, plus proposed itself
// (step 0), in step order. A value equal to proposed or to an earlier
// neighbour once rounded or clipped is skipped, with the reason.
func NeighbourValues(proposed float64, t config.Tunable) []NeighbourRow {
	var rows []NeighbourRow
	seen := []float64{proposed}
	for _, step := range NeighbourSteps {
		v := roundTo(proposed*(1+step/100), t)
		row := NeighbourRow{StepPct: step, Value: v}
		var clip string
		switch {
		case t.Min != nil && v < *t.Min:
			v, clip = *t.Min, fmt.Sprintf("below the catalogue's minimum %s", fmtValue(*t.Min))
		case t.Max != nil && v > *t.Max:
			v, clip = *t.Max, fmt.Sprintf("above the catalogue's maximum %s", fmtValue(*t.Max))
		}
		row.Value = v
		if clip != "" {
			row.Note = clip + ": clipped to " + fmtValue(v)
		}
		for _, s := range seen {
			if math.Abs(s-v) < 1e-12 {
				if clip != "" {
					row.Skipped = fmt.Sprintf("outside the valid range (%s): clipped to %s, a value already in the table", clip, fmtValue(v))
				} else {
					row.Skipped = fmt.Sprintf("%+g %% of %s rounds to %s, a value already in the table", step, fmtValue(proposed), fmtValue(v))
				}
				row.Note = ""
				break
			}
		}
		if row.Skipped == "" {
			seen = append(seen, v)
		}
		rows = append(rows, row)
	}
	// The proposed value sits between −10 % and +10 %.
	at := len(rows) / 2
	rows = append(rows[:at], append([]NeighbourRow{{StepPct: 0, Value: proposed}}, rows[at:]...)...)
	return rows
}

// roundTo rounds v to the setting's step (whole numbers for an integer, six
// decimals when the catalogue gives no step).
func roundTo(v float64, t config.Tunable) float64 {
	step := t.Step
	if t.Kind == config.KindInteger && step < 1 {
		step = 1
	}
	if step <= 0 {
		step = 1e-6
	}
	r := math.Round(v/step) * step
	return math.Round(r*1e9) / 1e9 // drop float noise (0.1 × 3)
}

func rangeOf(t config.Tunable) string {
	switch {
	case t.Min != nil && t.Max != nil:
		return fmtValue(*t.Min) + " to " + fmtValue(*t.Max)
	case t.Min != nil:
		return "at least " + fmtValue(*t.Min)
	case t.Max != nil:
		return "at most " + fmtValue(*t.Max)
	}
	return "no bound of its own (Validate's cross rules still apply)"
}

func fmtValue(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// RunNeighbours runs the backtest and the replay of every planned neighbour
// that is not skipped — the proposed config file with only nb.Key changed,
// through config.Load (a value Validate refuses is skipped with its error) —
// takes the proposed value's figures from r, and flags the cliffs.
func RunNeighbours(in Inputs, r Report, nb Neighbours) Neighbours {
	out, _ := runNeighbours(in, r, nb, func() bool { return false })
	return out
}

// whyStopped is runNeighbours' reason when stop ended it.
const whyStopped = "stopped"

// runNeighbours is RunNeighbours, asking stop before each neighbour it runs.
// The reason is empty when the setting was checked, whyStopped when stop
// ended it before every row ran, NoNeighbourReason when no row other than
// the proposed value was left to run, NoFiguresReason when no source has
// figures for two values (#1017: never read as "no sharp change").
func runNeighbours(in Inputs, r Report, nb Neighbours, stop func() bool) (Neighbours, string) {
	rows := append([]NeighbourRow(nil), nb.Rows...)
	for i := range rows {
		row := &rows[i]
		if row.Skipped != "" {
			continue
		}
		if row.StepPct == 0 {
			row.Backtest, row.Replay = backtestFigures(r.Backtest.Note, r.Backtest.Proposed), replayFigures(r.Replay, r.Replay.Proposed)
			continue
		}
		if stop() {
			return nb, whyStopped
		}
		cfg, err := loadWith(in.ProposedPath, nb.Key, row.Value)
		if err != nil {
			row.Skipped = "refused by Validate: " + err.Error()
			continue
		}
		row.Backtest, row.Replay = neighbourBacktest(in, cfg), neighbourReplay(in, cfg)
	}
	nb.Rows = rows
	nb.Cliffs = FindCliffs(rows, nb.CliffThresholdPP)
	if !anyNeighbourTried(rows) {
		return nb, NoNeighbourReason
	}
	if !anySourceComparable(rows) {
		return nb, NoFiguresReason
	}
	return nb, ""
}

// anySourceComparable says whether one source (backtest or replay) has
// figures for two values or more, so FindCliffs had a pair to compare.
func anySourceComparable(rows []NeighbourRow) bool {
	backtest, replay := 0, 0
	for _, row := range rows {
		if row.Skipped != "" {
			continue
		}
		if row.Backtest.Ran {
			backtest++
		}
		if row.Replay.Ran {
			replay++
		}
	}
	return backtest >= 2 || replay >= 2
}

// anyNeighbourTried says whether a row other than the proposed value was
// left unskipped, so a cliff could be looked for at all.
func anyNeighbourTried(rows []NeighbourRow) bool {
	for _, row := range rows {
		if row.StepPct != 0 && row.Skipped == "" {
			return true
		}
	}
	return false
}

func neighbourBacktest(in Inputs, cfg *config.Config) NeighbourFigures {
	if in.CSV == "" {
		return NeighbourFigures{Note: backtestNote(in)}
	}
	return backtestFigures("", runBacktest(cfg, in.CSV, in.From, in.To))
}

func neighbourReplay(in Inputs, cfg *config.Config) NeighbourFigures {
	rp := Replay{Equity: in.Equity, Note: replayNote(in)}
	if rp.Note != "" {
		return NeighbourFigures{Note: rp.Note}
	}
	return replayFigures(rp, runReplay(in, cfg))
}

func backtestFigures(note string, b BacktestRun) NeighbourFigures {
	switch {
	case note != "":
		return NeighbourFigures{Note: note}
	case b.Error != "":
		return NeighbourFigures{Note: b.Error}
	}
	return NeighbourFigures{Ran: true, ReturnPct: b.ReturnPct, WorstWeekPct: b.WorstWeekPct, MaxDrawdownPct: b.MaxDrawdownPct,
		Fees: b.FeesUSD, Trades: b.Trades}
}

func replayFigures(rp Replay, run ReplayRun) NeighbourFigures {
	switch {
	case rp.Note != "":
		return NeighbourFigures{Note: rp.Note}
	case run.Error != "":
		return NeighbourFigures{Note: run.Error}
	}
	f := NeighbourFigures{Ran: true, ReturnPct: run.ReturnPct, WorstWeekPct: run.WorstWeekPct, Fees: run.Fees, Trades: run.Trades}
	if rp.Equity > 0 {
		f.MaxDrawdownPct = run.MaxDrawdown / rp.Equity * 100
	}
	return f
}

// FindCliffs compares, per source, each value with the next one that ran:
// a worst week or drawdown that moves by more than thresholdPP, or a return
// whose sign flips, is a cliff.
func FindCliffs(rows []NeighbourRow, thresholdPP float64) []Cliff {
	var out []Cliff
	sources := []struct {
		name string
		of   func(NeighbourRow) NeighbourFigures
	}{
		{"backtest", func(r NeighbourRow) NeighbourFigures { return r.Backtest }},
		{"replay", func(r NeighbourRow) NeighbourFigures { return r.Replay }},
	}
	for _, s := range sources {
		var prev *NeighbourRow
		for i := range rows {
			r := &rows[i]
			if r.Skipped != "" || !s.of(*r).Ran {
				continue
			}
			if prev != nil {
				out = append(out, cliffsBetween(s.name, *prev, *r, s.of(*prev), s.of(*r), thresholdPP)...)
			}
			prev = r
		}
	}
	return out
}

func cliffsBetween(source string, a, b NeighbourRow, fa, fb NeighbourFigures, thresholdPP float64) []Cliff {
	var out []Cliff
	add := func(figure, why string, before, after float64) {
		out = append(out, Cliff{Source: source, Figure: figure, From: a.Value, To: b.Value, Before: before, After: after,
			Detail: fmt.Sprintf("%s %s %s from %+.2f %% at %s to %+.2f %% at %s", source, strings.ReplaceAll(figure, "_", " "), why,
				before, fmtValue(a.Value), after, fmtValue(b.Value))})
	}
	moved := fmt.Sprintf("moves by more than %g pp", thresholdPP)
	if math.Abs(fb.WorstWeekPct-fa.WorstWeekPct) > thresholdPP {
		add(FigureWorstWeek, moved, fa.WorstWeekPct, fb.WorstWeekPct)
	}
	if math.Abs(fb.MaxDrawdownPct-fa.MaxDrawdownPct) > thresholdPP {
		add(FigureDrawdown, moved, fa.MaxDrawdownPct, fb.MaxDrawdownPct)
	}
	if sign(fa.ReturnPct)*sign(fb.ReturnPct) < 0 {
		add(FigureReturn, "flips sign", fa.ReturnPct, fb.ReturnPct)
	}
	return out
}

// loadWith loads the config file at path with key set to value, through
// config.Load (defaults, fixed values, Validate) on a temporary copy.
func loadWith(path, key string, value float64) (*config.Config, error) {
	tmp, err := WriteWith(path, []Setting{{Key: key, Value: value}})
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp)
	return config.Load(tmp)
}
