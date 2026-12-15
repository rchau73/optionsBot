package compare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// The lab's run requests (#641, epic E9): the monitor's POST /api/lab/requests
// writes one small file per request into a private queue folder
// (data/compare/requests/<id>.json, frontend/lib/labrequests.js); the runner
// (cmd/labrun, scripts/lab_runner.sh) takes one queued request at a time and
// runs cmd/compare with -set for each proposed value and -neighbours for each
// (#1017: the numbers are checked, the others listed as not checked), then writes the status back: running, then done (with the
// report's id) or failed (with a short reason). A request still queued a day
// after it was made is expired. After a run is done the runner asks for its
// AI analysis (#792, an injected AnalyzeFunc: cmd/analyze's code), best
// effort: a missing key, a model error or a failed check leaves the run done,
// with one line in its Note. Nothing here writes a config or applies a
// setting: the proposed config is cmd/compare's temporary copy.

// Request statuses.
const (
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusExpired = "expired"
)

// RequestMaxAge is how long a request may wait in the queue before it is
// expired; also how old the runner's lock may be before a crashed runner's
// lock is taken over.
const RequestMaxAge = 24 * time.Hour

// ReasonMaxLen caps a failed request's reason: one short line.
const ReasonMaxLen = 200

// RunnerLock is the lock folder in the queue: at most one run at a time.
const RunnerLock = ".runner.lock"

// ErrRunnerBusy says another runner holds the lock.
var ErrRunnerBusy = errors.New("another lab run is in progress")

// requestIDRe is a request id: its UTC time and a random suffix
// (20261104T230000Z-a1b2c3d4), and so its file name.
var requestIDRe = regexp.MustCompile(`^\d{8}T\d{6}Z-[0-9a-f]{8}$`)

// underlyingRe is an underlying as the monitor writes it (BTC, ETH).
var underlyingRe = regexp.MustCompile(`^[A-Z]{2,10}$`)

// LabRequest is one request file. It holds no secret and no amount: the
// person's username, the time, the underlying and the proposed values.
type LabRequest struct {
	ID          string       `json:"id"`
	Requester   string       `json:"requester"`
	RequestedAt time.Time    `json:"requested_at"`
	Underlying  string       `json:"underlying"`
	Settings    []LabSetting `json:"settings"`
	Status      string       `json:"status"`
	UpdatedAt   time.Time    `json:"updated_at"`
	RunID       string       `json:"run_id,omitempty"` // the report folder under data/compare, once done
	Reason      string       `json:"reason,omitempty"` // why it failed or expired
	Note        string       `json:"note,omitempty"`   // a done run's status note: why its analysis was not written
	// A done run's replay coverage, copied from its report.json (#926):
	// days with a recorded book of the window's days. Counts, never an
	// amount; nil when the report has none (written before #926).
	ReplayDays *int `json:"replay_days,omitempty"`
	WindowDays *int `json:"window_days,omitempty"`
	// The history pass (#982): the weeks of the LabHistoryWeeks the backtest
	// history ran in (nil: not run), and why it was not run, when it failed.
	HistoryWeeks *int   `json:"history_weeks,omitempty"`
	HistoryNote  string `json:"history_note,omitempty"`
	// AnalysisPending: the run is done and its AI analysis not yet attempted
	// (#1030: it runs after the history pass). A runner that stopped before
	// it leaves the mark; the next runner pass makes the call.
	AnalysisPending bool `json:"analysis_pending,omitempty"`
	// How many standard shocks ran for each config (#998), copied from the
	// report (ReportStressShocks): counts only; nil for a report without a
	// stress section.
	StressShocksBase     *int `json:"stress_shocks_base,omitempty"`
	StressShocksProposed *int `json:"stress_shocks_proposed,omitempty"`
	// The fragility check (#1017), copied from the report (FragilityCounts):
	// the number settings checked and those not checked; nil for a report
	// without a check, or written before the count.
	FragilityChecked *int `json:"fragility_checked,omitempty"`
	FragilityMissed  *int `json:"fragility_missed,omitempty"`
}

// ReportCoverage reads replay_days and window_days from a report.json; nil
// for each the file does not hold or cannot be read.
func ReportCoverage(reportPath string) (replayDays, windowDays *int) {
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		return nil, nil
	}
	var c struct {
		ReplayDays *int `json:"replay_days"`
		WindowDays *int `json:"window_days"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return nil, nil
	}
	return c.ReplayDays, c.WindowDays
}

// LabSetting is one proposed value of a request.
type LabSetting struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

// LabRunOptions are where the runner reads and writes. Paths may hold {u},
// the underlying in lower case (config_{u}.yaml).
type LabRunOptions struct {
	QueueDir string // data/compare/requests
	OutDir   string // data/compare: cmd/compare's -out
	Base     string // config_{u}.yaml
	Replay   string // data/{u}/data/market: passed only when it exists
	Stress   string // data/stress/{u}: passed only when it exists
	CSV      string // backtest data; "" = cmd/compare's default
	Days     int    // the window: the last Days whole UTC days
	// History runs the second pass after a done run (#982): the last
	// LabHistoryWeeks whole ISO weeks, week by week, into the run's report.
	History bool
	// HistoryTimeout bounds the history pass; ≤ 0 = LabHistoryTimeout.
	HistoryTimeout time.Duration
	// NeighboursTimeout bounds the fragility checks (#1017); ≤ 0 =
	// LabNeighboursTimeout.
	NeighboursTimeout time.Duration
}

// CompareFunc runs cmd/compare with args and returns its standard output;
// an error carries a short reason.
type CompareFunc func(ctx context.Context, args []string) (string, error)

// AnalyzeFunc writes the AI analysis beside a done run's report.json
// (analysis.md|json); an error is the plain-words reason none was written.
type AnalyzeFunc func(ctx context.Context, reportPath string) error

// AnalysisNotWritten heads a done run's Note when its analysis failed.
const AnalysisNotWritten = "analysis not written: "

// LabRunSummary counts what one runner pass did.
type LabRunSummary struct {
	Done, Failed, Expired, Orphaned int
}

// ReadLabRequests reads every request file of dir, oldest first. A file that
// is not a request id or does not parse is skipped and named in skipped
// (ids only). A missing dir is an empty queue.
func ReadLabRequests(dir string) (reqs []LabRequest, skipped []string, err error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !requestIDRe.MatchString(id) {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, e.Name()))
		var r LabRequest
		if err == nil {
			err = json.Unmarshal(body, &r)
		}
		if err != nil || r.ID != id {
			skipped = append(skipped, id)
			continue
		}
		reqs = append(reqs, r)
	}
	sort.Slice(reqs, func(i, j int) bool { return reqs[i].ID < reqs[j].ID })
	return reqs, skipped, nil
}

// SaveLabRequest writes r to its file through a temporary file and a rename,
// so the monitor never reads half a request.
func SaveLabRequest(dir string, r LabRequest) error {
	if !requestIDRe.MatchString(r.ID) {
		return fmt.Errorf("request id %q is not a request id", r.ID)
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	file := filepath.Join(dir, r.ID+".json")
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// ExpireDue reports whether a queued request has waited longer than RequestMaxAge.
func ExpireDue(r LabRequest, now time.Time) bool {
	return r.Status == StatusQueued && now.Sub(r.RequestedAt) > RequestMaxAge
}

// NeighbourKeys are the settings -neighbours is asked to check (#1017): every
// proposed setting, in the request's order, each once. cmd/compare checks
// the number ones ("[]" moves every element together) and lists the others
// as not checked, with the reason, so the preview can name them.
func NeighbourKeys(settings []LabSetting) []string {
	var out []string
	for _, s := range settings {
		if !slices.Contains(out, s.Key) {
			out = append(out, s.Key)
		}
	}
	return out
}

// LabNeighboursTimeout bounds a run's fragility checks together (#1017): up
// to 5 settings of 4 neighbours each, every one a backtest and a replay. 20
// minutes keeps a run with its checks near the 30-minute median target
// (LabTargetMedianMinutes); an assumption to revisit with cmd/labstats. A
// setting not finished by then is listed as not checked; the run stays done.
const LabNeighboursTimeout = 20 * time.Minute

// FragilityCounts reads, from a report.json, how many number settings its
// fragility check covered and how many it left unchecked (#1017, for
// cmd/labstats); nil for both when the file cannot be read, and for a report
// without a check.
func FragilityCounts(reportPath string) (checked, missed *int) {
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		return nil, nil
	}
	var r Report
	if json.Unmarshal(raw, &r) != nil || !r.FragilityAsked() {
		return nil, nil
	}
	c, m := len(r.FragilityChecks()), 0
	for _, nc := range r.NeighboursNotChecked {
		if nc.Number {
			m++
		}
	}
	return &c, &m
}

// LabWindow is the run's window: the last days whole UTC days, ending yesterday.
func LabWindow(now time.Time, days int) (from, to time.Time) {
	if days < 1 {
		days = 1
	}
	today := now.UTC().Truncate(24 * time.Hour)
	return today.AddDate(0, 0, -days), today.AddDate(0, 0, -1)
}

// CompareArgs are cmd/compare's arguments for r, or an error saying why the
// request cannot run. exists says whether a data folder is there.
func CompareArgs(r LabRequest, o LabRunOptions, now time.Time, exists func(string) bool) ([]string, error) {
	if !underlyingRe.MatchString(r.Underlying) {
		return nil, fmt.Errorf("unknown underlying %q", r.Underlying)
	}
	if len(r.Settings) == 0 {
		return nil, errors.New("no proposed value")
	}
	u := strings.ToLower(r.Underlying)
	fill := func(p string) string { return strings.ReplaceAll(p, "{u}", u) }
	base := fill(o.Base)
	if !exists(base) {
		return nil, fmt.Errorf("no config for %s (%s)", r.Underlying, filepath.Base(base))
	}
	from, to := LabWindow(now, o.Days)
	args := []string{"-base", base, "-from", from.Format(time.DateOnly), "-to", to.Format(time.DateOnly), "-out", o.OutDir}
	for _, s := range r.Settings {
		if !SettingKeyRe.MatchString(s.Key) {
			return nil, fmt.Errorf("setting %q is not a setting key", s.Key)
		}
		v, err := json.Marshal(s.Value) // 1.2, true, "bias": cmd/compare reads it as YAML
		if err != nil {
			return nil, fmt.Errorf("setting %s: %w", s.Key, err)
		}
		args = append(args, "-set", s.Key+"="+string(v))
	}
	for _, k := range NeighbourKeys(r.Settings) {
		args = append(args, "-neighbours", k)
	}
	timeout := o.NeighboursTimeout
	if timeout <= 0 {
		timeout = LabNeighboursTimeout
	}
	args = append(args, "-neighbours-timeout", timeout.String())
	if o.CSV != "" {
		args = append(args, "-csv", o.CSV)
	}
	for _, d := range []struct{ flag, path string }{{"-replay", o.Replay}, {"-stress", o.Stress}} {
		if d.path != "" && exists(fill(d.path)) {
			args = append(args, d.flag, fill(d.path))
		}
	}
	return args, nil
}

// HistoryArgs are cmd/compare's arguments for r's history pass (#982): the
// same configs and data as CompareArgs, over LabHistoryWindow, written into
// reportDir (-history-into) instead of a new report; no -neighbours. -stress
// stays: it gives the replay its starting balance (the stress is not run).
func HistoryArgs(r LabRequest, o LabRunOptions, now time.Time, exists func(string) bool, reportDir string) ([]string, error) {
	args, err := CompareArgs(r, o, now, exists)
	if err != nil {
		return nil, err
	}
	from, to := LabHistoryWindow(now)
	var out []string
	for i := 0; i < len(args); i += 2 {
		switch flag, val := args[i], args[i+1]; flag {
		case "-neighbours", "-neighbours-timeout", "-out":
		case "-from":
			out = append(out, flag, from.Format(time.DateOnly))
		case "-to":
			out = append(out, flag, to.Format(time.DateOnly))
		default:
			out = append(out, flag, val)
		}
	}
	return append(out, "-history-into", reportDir), nil
}

// reportIDRe is a report folder's name (OutDir).
var reportIDRe = regexp.MustCompile(`^\d{8}T\d{6}Z$`)

// RunIDFromOutput reads the report's id from cmd/compare's output (its last
// line: "<out>/<id>/report.md, <out>/<id>/report.json").
func RunIDFromOutput(stdout string) (string, error) {
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	_, js, ok := strings.Cut(last, ", ")
	id := filepath.Base(filepath.Dir(strings.TrimSpace(js)))
	if !ok || !reportIDRe.MatchString(id) {
		return "", errors.New("the comparison wrote no report")
	}
	return id, nil
}

// ShortReason is err as one line of at most ReasonMaxLen characters.
func ShortReason(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(s); len(r) > ReasonMaxLen {
		s = string(r[:ReasonMaxLen-1]) + "…"
	}
	return s
}

// RunLabQueue is one runner pass: it takes the lock (ErrRunnerBusy when
// another runner holds it), marks a request a stopped runner left running as
// failed (and a history it left running as not run), expires the requests
// that waited too long, then runs the queued ones oldest first, one at a
// time, until none is left. A failed run is marked failed and the queue moves
// on. A done run is published done (history marked running with o.History,
// analysis pending with analyze), then gets its history pass (#982), then one
// analyze call on the report as the pass left it (#1030), whose failure only
// writes the run's Note. A run a stopped runner left with its history running
// or its analysis pending gets both settled by the next pass.
func RunLabQueue(ctx context.Context, o LabRunOptions, now func() time.Time, run CompareFunc, analyze AnalyzeFunc) (LabRunSummary, error) {
	var sum LabRunSummary
	unlock, err := lockQueue(o.QueueDir, now())
	if err != nil {
		return sum, err
	}
	defer unlock()
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	for {
		reqs, _, err := ReadLabRequests(o.QueueDir)
		if err != nil {
			return sum, err
		}
		var next *LabRequest
		for i := range reqs {
			r := &reqs[i]
			switch {
			case r.Status == StatusRunning: // the lock is ours: a runner stopped mid-run
				sum.Orphaned++
				if err := finish(o.QueueDir, r, now(), StatusFailed, "", "the runner stopped before the run finished"); err != nil {
					return sum, err
				}
			case r.Status == StatusDone && (r.HistoryNote == HistoryRunning || r.AnalysisPending): // the lock is ours: a runner stopped mid-history or before the analysis
				if r.HistoryNote == HistoryRunning {
					if err := stopHistory(o, r, now()); err != nil {
						return sum, err
					}
				}
				log := slog.With("component", "lab", "request_id", r.ID, "run_id", r.RunID)
				if err := analyzeRun(ctx, o, r, analyze, log); err != nil {
					return sum, err
				}
			case ExpireDue(*r, now()):
				sum.Expired++
				if err := finish(o.QueueDir, r, now(), StatusExpired, "", "not run within a day of the request"); err != nil {
					return sum, err
				}
			case r.Status == StatusQueued && next == nil:
				next = r
			}
		}
		if next == nil {
			return sum, nil
		}
		if err := finish(o.QueueDir, next, now(), StatusRunning, "", ""); err != nil {
			return sum, err
		}
		args, err := CompareArgs(*next, o, now(), exists)
		var stdout string
		if err == nil {
			stdout, err = run(ctx, args)
		}
		var id string
		if err == nil {
			id, err = RunIDFromOutput(stdout)
		}
		if err != nil {
			sum.Failed++
			if err := finish(o.QueueDir, next, now(), StatusFailed, "", ShortReason(err)); err != nil {
				return sum, err
			}
			continue
		}
		sum.Done++
		next.ReplayDays, next.WindowDays = ReportCoverage(filepath.Join(o.OutDir, id, "report.json"))
		next.StressShocksBase, next.StressShocksProposed = ReportStressShocks(filepath.Join(o.OutDir, id, "report.json"))
		next.FragilityChecked, next.FragilityMissed = FragilityCounts(filepath.Join(o.OutDir, id, "report.json"))
		log := slog.With("component", "lab", "request_id", next.ID, "run_id", id)
		reportDir := filepath.Join(o.OutDir, id)
		if o.History {
			// Marked before the run is published as done, so the monitor
			// says "still being computed" during the pass, never "not run".
			next.HistoryNote = HistoryRunning
			if err := MarkHistory(reportDir, HistoryStatus{State: HistoryStateRunning, StartedAt: now().UTC()}); err != nil {
				log.Warn("lab history not marked running", "reason", err)
			}
		}
		// Published done (confirmable) with its analysis pending: a runner
		// that dies before the analysis leaves the mark, and the next pass
		// writes the analysis or its note (#1030).
		next.AnalysisPending = analyze != nil
		if err := finish(o.QueueDir, next, now(), StatusDone, id, ""); err != nil {
			return sum, err
		}
		if o.History {
			runHistory(ctx, o, next, now, exists, run, log)
			// Saved as done again: UpdatedAt now includes the history pass,
			// the run time cmd/labstats reports.
			if err := finish(o.QueueDir, next, now(), StatusDone, id, ""); err != nil {
				return sum, err
			}
		}
		// The analysis reads the report after the history pass (#1030): with
		// the history when it was written, else with history_status not_run,
		// which the analysis must name. Still one call per run.
		if err := analyzeRun(ctx, o, next, analyze, log); err != nil {
			return sum, err
		}
	}
}

// NoAnalysisStep is a pending run's note when the runner that finds it has no
// analysis step.
const NoAnalysisStep = "the runner that finished the run had no analysis step"

// analyzeRun is a done run's one analysis call, when it is pending: its
// failure only writes the run's Note, and the run is saved without the
// pending mark either way.
func analyzeRun(ctx context.Context, o LabRunOptions, r *LabRequest, analyze AnalyzeFunc, log *slog.Logger) error {
	if !r.AnalysisPending {
		return nil
	}
	r.AnalysisPending = false
	if analyze == nil {
		r.Note = AnalysisNotWritten + NoAnalysisStep
		log.Warn("lab analysis not written", "reason", NoAnalysisStep)
		return SaveLabRequest(o.QueueDir, *r)
	}
	if err := analyze(ctx, filepath.Join(o.OutDir, r.RunID, "report.json")); err != nil {
		log.Warn("lab analysis not written", "reason", err)
		r.Note = AnalysisNotWritten + ShortReason(err)
	} else {
		log.Info("lab analysis written")
	}
	return SaveLabRequest(o.QueueDir, *r)
}

// stopHistory records the history pass a stopped runner left running on a
// done run as not run, on the request and in its report.
func stopHistory(o LabRunOptions, r *LabRequest, now time.Time) error {
	r.HistoryWeeks, r.HistoryNote = nil, HistoryNotWritten+HistoryRunnerStopped
	st := HistoryStatus{State: HistoryStateNotRun, StartedAt: now.UTC(), Note: HistoryRunnerStopped}
	if err := MarkHistory(filepath.Join(o.OutDir, r.RunID), st); err != nil {
		slog.Warn("lab history not marked stopped", "component", "lab", "run_id", r.RunID, "reason", err)
	}
	return SaveLabRequest(o.QueueDir, *r)
}

// runHistory is the second pass of a done run (#982): one more cmd/compare
// call, bounded by o.HistoryTimeout, that writes the history into the run's
// report. Its outcome goes on r only (HistoryWeeks, or HistoryNote saying
// why it was not run): the run stays done either way.
func runHistory(ctx context.Context, o LabRunOptions, r *LabRequest, now func() time.Time, exists func(string) bool,
	run CompareFunc, log *slog.Logger) {
	timeout := o.HistoryTimeout
	if timeout <= 0 {
		timeout = LabHistoryTimeout
	}
	reportDir := filepath.Join(o.OutDir, r.RunID)
	started := now().UTC()
	args, err := HistoryArgs(*r, o, started, exists, reportDir)
	if err == nil {
		hctx, cancel := context.WithTimeout(ctx, timeout)
		_, err = run(hctx, args)
		if errors.Is(hctx.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("the history took longer than %s", timeout)
		}
		cancel()
	}
	if err == nil {
		if r.HistoryWeeks = ReportHistoryWeeks(filepath.Join(reportDir, "report.json")); r.HistoryWeeks == nil {
			err = errors.New("the comparison wrote no history into the report")
		}
	}
	if err != nil {
		reason := ShortReason(err)
		r.HistoryWeeks, r.HistoryNote = nil, HistoryNotWritten+reason
		log.Warn("lab history not run", "reason", err)
		if err := MarkHistory(reportDir, HistoryStatus{State: HistoryStateNotRun, StartedAt: started, Note: reason}); err != nil {
			log.Warn("lab history not marked not run", "reason", err)
		}
		return
	}
	r.HistoryNote = ""
	log.Info("lab history written", "backtest_weeks", *r.HistoryWeeks, "of", LabHistoryWeeks)
}

func finish(dir string, r *LabRequest, now time.Time, status, runID, reason string) error {
	r.Status, r.UpdatedAt, r.RunID, r.Reason = status, now.UTC(), runID, reason
	return SaveLabRequest(dir, *r)
}

// lockQueue takes the queue's lock folder; a lock older than RequestMaxAge
// (a runner that died) is taken over.
func lockQueue(dir string, now time.Time) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lock := filepath.Join(dir, RunnerLock)
	err := os.Mkdir(lock, 0o700)
	if errors.Is(err, os.ErrExist) {
		if fi, serr := os.Stat(lock); serr == nil && now.Sub(fi.ModTime()) > RequestMaxAge {
			if rerr := os.Remove(lock); rerr != nil {
				return nil, rerr
			}
			err = os.Mkdir(lock, 0o700)
		}
	}
	if errors.Is(err, os.ErrExist) {
		return nil, ErrRunnerBusy
	}
	if err != nil {
		return nil, err
	}
	return func() { os.Remove(lock) }, nil
}
