package compare

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The lab's history (#982, epic E9): beside the 7-day headline, a second pass
// over the last LabHistoryWeeks whole ISO weeks runs RunWindows by week and is
// written into the run's report as its own `history` section, so one calm
// week does not decide a change. Per source it counts the weeks the proposal
// did better, worse or tied, names each config's worst week and largest
// weekly drawdown, and lists the weeks with no data — never filled, never
// counted as a tie. cmd/labrun runs it as a second cmd/compare call
// (-history-into); a failure or a time-out only notes the run.

// LabHistoryWeeks is how many whole ISO weeks the history looks back: fixed
// in code, an assumption (#982) the product owner may change.
const LabHistoryWeeks = 12

// LabHistoryTimeout is how long the history pass may take before the run is
// left done without it (cmd/labrun's -history-timeout default).
const LabHistoryTimeout = time.Hour

// HistoryNotRun is what a run without a history says (the preview, labpr,
// the follow-up).
const HistoryNotRun = "the 12-week history was not run for this run"

// HistoryNotWritten heads a done request's HistoryNote when the pass failed.
const HistoryNotWritten = "history not run: "

// HistoryRunning is a done request's HistoryNote while its history pass runs:
// cmd/labstats leaves such a run out of both medians.
const HistoryRunning = "history running"

// HistoryRunnerStopped is why a pass a stopped runner left running did not
// finish (the next runner pass records it).
const HistoryRunnerStopped = "the runner stopped before the history finished"

// The states of a report's history_status: the history is being computed,
// or its pass failed. A report with its history has no status.
const (
	HistoryStateRunning = "running"
	HistoryStateNotRun  = "not_run"
)

// HistoryStatus marks a report whose history is not in it yet (#982), so the
// monitor says "still being computed" rather than "not run" during the pass.
type HistoryStatus struct {
	State     string    `json:"state"` // HistoryStateRunning | HistoryStateNotRun
	StartedAt time.Time `json:"started_at"`
	Note      string    `json:"note,omitempty"` // why it was not run
}

// LabHistoryWindow is the last LabHistoryWeeks whole ISO weeks before now's
// UTC day: from a Monday to the last Sunday that is over.
func LabHistoryWindow(now time.Time) (from, to time.Time) {
	today := now.UTC().Truncate(24 * time.Hour)
	// Days back to the last Sunday that is over: Monday 1, Sunday 7.
	back := (int(today.Weekday())+6)%7 + 1
	to = today.AddDate(0, 0, -back)
	return to.AddDate(0, 0, -7*LabHistoryWeeks+1), to
}

// History is the week-by-week comparison over the lab's history window.
type History struct {
	Label    string        `json:"label"` // LabLabel
	Weeks    int           `json:"weeks"` // weeks in the window
	From     time.Time     `json:"from"`
	To       time.Time     `json:"to"` // last day, included
	Backtest HistorySource `json:"backtest"`
	Replay   HistorySource `json:"replay"`
	// Windows are the weekly rows behind the counts (RunWindows).
	Windows WindowReport `json:"windows"`
}

// HistorySource is one source over the history's weeks. Only weeks where
// both configs ran are counted; the others are Missing.
type HistorySource struct {
	Run     int      `json:"run"` // weeks with both configs' figures
	Of      int      `json:"of"`  // weeks in the window
	Better  int      `json:"better"`
	Worse   int      `json:"worse"`
	Tied    int      `json:"tied"`
	Missing []string `json:"missing"` // weeks not run, named, never filled
	// Why the first missing week did not run (a week's own note).
	MissingNote string `json:"missing_note,omitempty"`
	// Each config's worst week (lowest net) and largest weekly drawdown.
	WorstWeekBase           *HistoryWeek `json:"worst_week_base"`
	WorstWeekProposed       *HistoryWeek `json:"worst_week_proposed"`
	LargestDrawdownBase     *HistoryWeek `json:"largest_drawdown_base"`
	LargestDrawdownProposed *HistoryWeek `json:"largest_drawdown_proposed"`
}

// HistoryWeek is one week of one config: the amount in the source's unit
// (USD for the backtest, the coin for the replay) and as % of the starting
// equity. For a drawdown both are the depth, ≥ 0.
type HistoryWeek struct {
	Label  string  `json:"label"`
	Amount float64 `json:"amount"`
	Pct    float64 `json:"pct"`
}

// BuildHistory sums a weekly WindowReport: pure. replayEquity is the replay's
// starting balance in the coin (each week replays from it), the basis of its
// drawdown percentages; ≤ 0 leaves them 0.
func BuildHistory(wr WindowReport, from, to time.Time, replayEquity float64) History {
	n := len(wr.Rows)
	return History{Label: LabLabel, Weeks: n, From: from, To: to, Windows: wr,
		Backtest: historySource(wr.Rows, n, BacktestEquityUSD, func(r WindowRow) WindowSide { return r.Backtest }),
		Replay:   historySource(wr.Rows, n, replayEquity, func(r WindowRow) WindowSide { return r.Replay })}
}

func historySource(rows []WindowRow, of int, equity float64, sideOf func(WindowRow) WindowSide) HistorySource {
	s := HistorySource{Of: of, Missing: []string{}}
	pct := func(x float64) float64 {
		if equity <= 0 {
			return 0
		}
		return x / equity * 100
	}
	for _, r := range rows {
		sd := sideOf(r)
		if !sd.Ran {
			s.Missing = append(s.Missing, r.Label)
			if s.MissingNote == "" {
				s.MissingNote = sd.Note
			}
			continue
		}
		s.Run++
		switch sign(sd.Diff.Net) {
		case 1:
			s.Better++
		case -1:
			s.Worse++
		default:
			s.Tied++
		}
		s.WorstWeekBase = lower(s.WorstWeekBase, HistoryWeek{r.Label, sd.Base.Net, sd.Base.ReturnPct})
		s.WorstWeekProposed = lower(s.WorstWeekProposed, HistoryWeek{r.Label, sd.Proposed.Net, sd.Proposed.ReturnPct})
		bd, pd := math.Abs(sd.Base.MaxDrawdown), math.Abs(sd.Proposed.MaxDrawdown)
		s.LargestDrawdownBase = deeper(s.LargestDrawdownBase, HistoryWeek{r.Label, bd, pct(bd)})
		s.LargestDrawdownProposed = deeper(s.LargestDrawdownProposed, HistoryWeek{r.Label, pd, pct(pd)})
	}
	return s
}

func lower(cur *HistoryWeek, w HistoryWeek) *HistoryWeek {
	if cur == nil || w.Amount < cur.Amount {
		return &w
	}
	return cur
}

func deeper(cur *HistoryWeek, w HistoryWeek) *HistoryWeek {
	if cur == nil || w.Amount > cur.Amount {
		return &w
	}
	return cur
}

// RunHistory is the second pass on in (its From and To the history window):
// the backtest and the replay once per ISO week, stress not re-run.
func RunHistory(in Inputs) History {
	return BuildHistory(RunWindows(in, Week), in.From, in.To, in.Equity)
}

// historySentence is one source's counts in plain words.
func historySentence(name string, s HistorySource) string {
	if s.Run == 0 {
		return fmt.Sprintf("%s: no week ran of %d", name, s.Of)
	}
	line := fmt.Sprintf("%s: the proposal did better in %d, worse in %d, tied in %d of %d weeks run (of %d)",
		name, s.Better, s.Worse, s.Tied, s.Run, s.Of)
	if len(s.Missing) > 0 {
		line += "; no data for " + strings.Join(s.Missing, ", ")
	}
	return line
}

// HistoryLine is the history in one line, percentages and counts only: what
// the lab follow-up and cmd/labpr's body carry. nil → HistoryNotRun.
func HistoryLine(h *History) string {
	if h == nil {
		return HistoryNotRun
	}
	line := fmt.Sprintf("%d-week history (%s, %s – %s): %s", h.Weeks, LabLabel,
		h.From.Format(time.DateOnly), h.To.Format(time.DateOnly), historySentence("backtest", h.Backtest))
	if b := h.Backtest; b.WorstWeekBase != nil && b.WorstWeekProposed != nil {
		line += fmt.Sprintf(", worst week %.2f %% → %.2f %%", b.WorstWeekBase.Pct, b.WorstWeekProposed.Pct)
	}
	return line + "; " + historySentence("replay", h.Replay)
}

// HistoryMarkdown is the report's "History" section: the counts per source,
// each config's worst week and largest weekly drawdown, then the weekly rows.
func HistoryMarkdown(h History, u string) string {
	b := &strings.Builder{}
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("%s\n\n", historyHeading)
	p("The last %d whole ISO weeks, %s → %s UTC, each week run on its own (%s). A week with no data is named and counted nowhere.\n\n",
		h.Weeks, h.From.Format(time.DateOnly), h.To.Format(time.DateOnly), h.Label)
	for _, s := range []struct {
		name, unit string
		src        HistorySource
	}{{"Backtest", "USD", h.Backtest}, {"Replay", u, h.Replay}} {
		p("- %s.\n", historySentence(s.name, s.src))
		if s.src.Run > 0 {
			p("  - worst week: base %s (%+.2f %%), proposed %s (%+.2f %%)\n", s.src.WorstWeekBase.Label, s.src.WorstWeekBase.Pct,
				s.src.WorstWeekProposed.Label, s.src.WorstWeekProposed.Pct)
			p("  - largest weekly drawdown (%s): base %s (%.2f %%), proposed %s (%.2f %%)\n", s.unit, s.src.LargestDrawdownBase.Label,
				s.src.LargestDrawdownBase.Pct, s.src.LargestDrawdownProposed.Label, s.src.LargestDrawdownProposed.Pct)
		}
		if s.src.MissingNote != "" {
			p("  - why a week has no data: %s\n", s.src.MissingNote)
		}
	}
	p("\n")
	writeWindows(b, h.Windows, u)
	return b.String()
}

const historyHeading = "## History: week by week"

// AddHistory writes h into the report in dir: report.json gains (or replaces)
// its `history` and report.md its History section, each through a temporary
// file and a rename, so the monitor never reads half a report. Every other
// field of report.json is kept as it was, except history_status, which the
// written history replaces.
func AddHistory(dir string, h History) error {
	fields, err := readReportFields(dir)
	if err != nil {
		return err
	}
	var underlying, unit string
	_ = json.Unmarshal(fields["underlying"], &underlying)
	_ = json.Unmarshal(fields["unit"], &unit) // the replay's money (#949); an older report has none
	if unit == "" {
		unit = underlying
	}
	hj, err := json.Marshal(h)
	if err != nil {
		return err
	}
	fields["history"] = hj
	delete(fields, "history_status")
	md := filepath.Join(dir, "report.md")
	text, err := os.ReadFile(md)
	if err != nil {
		return err
	}
	body := string(text)
	if i := strings.Index(body, historyHeading); i >= 0 {
		body = body[:i] // a second pass replaces the first
	}
	body += HistoryMarkdown(h, strings.ToUpper(unit))
	if err := writeAtomic(md, []byte(body)); err != nil {
		return err
	}
	return writeReportFields(dir, fields)
}

// MarkHistory sets report.json's history_status in dir (atomically, every
// other field kept). A status is set only while the report has no history:
// it removes a `history` a stopped pass may have left, so the report never
// shows a history its run record says was not run.
func MarkHistory(dir string, st HistoryStatus) error {
	fields, err := readReportFields(dir)
	if err != nil {
		return err
	}
	sj, err := json.Marshal(st)
	if err != nil {
		return err
	}
	fields["history_status"] = sj
	delete(fields, "history")
	md := filepath.Join(dir, "report.md")
	if text, err := os.ReadFile(md); err == nil {
		if i := strings.Index(string(text), historyHeading); i >= 0 {
			if err := writeAtomic(md, text[:i]); err != nil {
				return err
			}
		}
	}
	return writeReportFields(dir, fields)
}

// readReportFields reads dir's report.json as raw fields, so a rewrite keeps
// every field, also those this package does not know.
func readReportFields(dir string) (map[string]json.RawMessage, error) {
	js := filepath.Join(dir, "report.json")
	raw, err := os.ReadFile(js)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("%s: %w", js, err)
	}
	if fields == nil {
		return nil, errors.New(js + ": not a report")
	}
	return fields, nil
}

func writeReportFields(dir string, fields map[string]json.RawMessage) error {
	out, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, "report.json"), append(out, '\n'))
}

func writeAtomic(file string, data []byte) error {
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// ReportHistoryWeeks reads how many weeks the backtest history ran from a
// report.json: nil when the file has no history or cannot be read.
func ReportHistoryWeeks(reportPath string) *int {
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		return nil
	}
	var r struct {
		History *struct {
			Backtest struct {
				Run int `json:"run"`
			} `json:"backtest"`
		} `json:"history"`
	}
	if json.Unmarshal(raw, &r) != nil || r.History == nil {
		return nil
	}
	n := r.History.Backtest.Run
	return &n
}
