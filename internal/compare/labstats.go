package compare

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/evidence"
)

// The lab's usage report (#824, epic E9, cmd/labstats): how the lab is used
// and whether its runs finish, from its own files only — the request queue
// (COMPARE_DIR/requests/), the recorded changes (applied/), the dropped
// proposals (dropped/, #890), the candidates'
// status (candidates/<id>/candidate.json) and whether a done run's analysis
// was written (<run id>/analysis.json). It reads ids, statuses and times:
// no setting value, amount, account detail or name reaches the report; a
// requester is a short hash. Read-only.

// LabStatsDays is the default window: the last 28 days.
const LabStatsDays = 28

// The targets, assumptions to confirm after the first four weeks (#824).
const (
	LabTargetDonePct       = 90.0
	LabTargetMedianMinutes = 30.0
	// LabTargetFullStressPct (#998): done runs with every standard shock run
	// for both configs, an assumption to confirm after four weeks.
	LabTargetFullStressPct = 90.0
	// LabTargetFullFragilityPct (#1017): done runs that changed a number
	// setting with every changed number checked for fragility, an assumption.
	LabTargetFullFragilityPct = 90.0
)

// LabMinReplayDays is the fewest days of the 7 the replay must cover for a
// preview to give a confirm token (#926): PREVIEW_MIN_REPLAY_DAYS in
// frontend/lib/labpreview.js, the same value (tests/lab_coverage_test.go
// TestLabCoverage_FloorMatchesPreview checks both). An assumption the product owner may change.
const LabMinReplayDays = 4

// LabNoRequests is the report of a window without a request.
const LabNoRequests = "no requests in the window"

// LabUsageFiles is what ReadLabUsage found in COMPARE_DIR.
type LabUsageFiles struct {
	Requests          []LabRequest
	Unreadable        int             // request files that cannot be read or parsed
	Applied           map[string]bool // run ids with a recorded change (applied/<id>.json)
	AppliedUnreadable int             // applied/ files whose name is not a run id
	Dropped           map[string]bool // run ids whose proposal a manager dropped (dropped/<id>.json, #890)
	DroppedUnreadable int             // dropped/ files whose name is not a run id
	CorePolicyRefused map[string]bool // run ids whose candidate was refused for the product owner
	Analysed          map[string]bool // run ids with an analysis written beside their report
	// LiveFrom is the live day on file of each recorded change that has one
	// (applied/<id>.live, #1050); an unreadable one is the zero time.
	LiveFrom map[string]time.Time
}

// ReadLabUsage reads the lab's files under compareDir. Missing folders are an
// empty lab; a request file that cannot be read is counted, never skipped
// silently.
func ReadLabUsage(compareDir string) (LabUsageFiles, error) {
	f := LabUsageFiles{Applied: map[string]bool{}, Dropped: map[string]bool{}, CorePolicyRefused: map[string]bool{}, Analysed: map[string]bool{},
		LiveFrom: map[string]time.Time{}}
	reqs, skipped, err := ReadLabRequests(filepath.Join(compareDir, "requests"))
	if err != nil {
		return f, fmt.Errorf("read the request queue: %w", err)
	}
	f.Requests, f.Unreadable = reqs, len(skipped)
	entries, err := os.ReadDir(filepath.Join(compareDir, "applied"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return f, fmt.Errorf("read the recorded changes: %w", err)
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		if !runIDRe.MatchString(id) {
			f.AppliedUnreadable++
			continue
		}
		f.Applied[id] = true
		if day, ok, err := ReadLiveFrom(compareDir, id); ok || err != nil {
			f.LiveFrom[id] = day
		}
		if refusedForProductOwner(filepath.Join(compareDir, "candidates", id, CandidateStatusFile)) {
			f.CorePolicyRefused[id] = true
		}
	}
	dropped, err := os.ReadDir(filepath.Join(compareDir, "dropped"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return f, fmt.Errorf("read the dropped proposals: %w", err)
	}
	for _, e := range dropped {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		if !runIDRe.MatchString(id) {
			f.DroppedUnreadable++
			continue
		}
		f.Dropped[id] = true
	}
	for _, r := range reqs {
		if r.Status != StatusDone || !runIDRe.MatchString(r.RunID) {
			continue
		}
		if _, err := os.Stat(filepath.Join(compareDir, r.RunID, "analysis.json")); err == nil {
			f.Analysed[r.RunID] = true
		}
	}
	return f, nil
}

// refusedForProductOwner says whether a candidate.json says refused as a core
// policy without the product owner's approval; a missing or bad file says no.
func refusedForProductOwner(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var st struct {
		Status            string `json:"status"`
		NeedsProductOwner bool   `json:"needs_product_owner"`
	}
	return json.Unmarshal(raw, &st) == nil && st.Status == CandidateRefused && st.NeedsProductOwner
}

// LabStats is the report: counts, shares and minutes only.
type LabStats struct {
	From              time.Time        `json:"from"`
	To                time.Time        `json:"to"`
	Days              int              `json:"days"`
	Requests          int              `json:"requests"`
	Done              int              `json:"done"`
	Failed            int              `json:"failed"`
	Expired           int              `json:"expired"`
	Open              int              `json:"open"` // queued or running
	DonePct           float64          `json:"done_pct"`
	FailedPct         float64          `json:"failed_pct"`
	ExpiredPct        float64          `json:"expired_pct"`
	Unreadable        int              `json:"unreadable"`
	AppliedUnreadable int              `json:"applied_unreadable"`
	MedianMinutes     *float64         `json:"median_minutes_to_done"` // nil: no done run
	Managers          int              `json:"managers"`
	PerManagerWeek    []LabManagerWeek `json:"per_manager_week"`
	Recorded          int              `json:"recorded_changes"`
	RecordedPctOfDone float64          `json:"recorded_pct_of_done"`
	Dropped           int              `json:"dropped_proposals"`   // done runs whose proposal was dropped, none recorded (#890)
	Decided           int              `json:"decided"`             // done runs ending in a decision: recorded or dropped
	DecidedPctOfDone  float64          `json:"decided_pct_of_done"` // the lab's metric (#890)
	DroppedUnreadable int              `json:"dropped_unreadable"`
	CorePolicyRefused int              `json:"core_policy_refused"`
	AnalysesWritten   int              `json:"analyses_written"`
	// Replay coverage of the done runs (#926), from the done records.
	ThinReplay    int     `json:"thin_replay"`             // under LabMinReplayDays: no confirm token
	ThinReplayPct float64 `json:"thin_replay_pct_of_done"` // of all done runs
	FullReplay    int     `json:"full_replay"`             // every day of the window replayed
	FullReplayPct float64 `json:"full_replay_pct_of_done"` // the metric of #926
	ReplayUnknown int     `json:"replay_unknown"`          // done before #926: no count
	// The 12-week history (#982), from the done records: the median run
	// time of the done runs before the history pass and of those with it
	// (tried, written or not), against LabTargetMedianMinutes; the runs whose
	// backtest history ran in every week (the metric) and those without one.
	MedianMinutesBeforeHistory *float64 `json:"median_minutes_before_history"` // nil: no such run
	MedianMinutesWithHistory   *float64 `json:"median_minutes_with_history"`
	FullHistory                int      `json:"full_history"`             // backtest history LabHistoryWeeks of LabHistoryWeeks
	FullHistoryPct             float64  `json:"full_history_pct_of_done"` // of all done runs
	HistoryNotRun              int      `json:"history_not_run"`          // the pass was tried and failed
	HistoryRunning             int      `json:"history_running"`          // the pass is still running: in neither median
	// The stress shocks (#998), from the done records: the runs with every
	// standard shock run for both configs (the metric, target
	// LabTargetFullStressPct) and those recorded before the count.
	// Coin-settled (BTC, ETH) runs only since #1092: the USDC-settled ones are
	// counted apart below, so they do not dilute this share.
	FullStress    int     `json:"full_stress"`
	FullStressPct float64 `json:"full_stress_pct_of_done"` // of the coin-settled done runs
	StressUnknown int     `json:"stress_unknown"`          // done before #998: no count
	CoinDone      int     `json:"coin_settled_done"`       // done runs of BTC or ETH (the share's base)
	// The USDC-settled (SOL, XRP) done runs (#1092): those with every shock
	// run for both configs (the metric, target LabTargetFullStressPct) and
	// their share; 0 while the shocks are not validated for them.
	LinearDone          int     `json:"linear_done"`
	LinearFullStress    int     `json:"linear_full_stress"`
	LinearFullStressPct float64 `json:"linear_full_stress_pct_of_done"` // of LinearDone
	// The fragility check (#1017), from the done records: of the done runs
	// that changed a number setting, those with every changed number checked
	// (the metric, target LabTargetFullFragilityPct); runs recorded before the
	// count are counted apart, in neither.
	FragilityRuns    int     `json:"fragility_runs"` // done runs with a changed number and a count
	FullFragility    int     `json:"full_fragility"`
	FullFragilityPct float64 `json:"full_fragility_pct"` // of FragilityRuns
	FragilityUnknown int     `json:"fragility_unknown"`  // done before #1017, or no check: no count
	// The follow-up (#1050), over every recorded change, not only the
	// window's: recorded, live (a live day on file, read from the journal or
	// set by hand) and followed (live, and its LabFollowDays window over).
	ChangesRecorded int               `json:"changes_recorded"`
	ChangesLive     int               `json:"changes_live"`
	ChangesFollowed int               `json:"changes_followed"`
	FollowedPct     float64           `json:"followed_pct_of_recorded"` // the metric of #1050
	Targets         []LabTargetResult `json:"targets"`
}

// LabManagerWeek is one manager's requests in one ISO week, under a short hash.
type LabManagerWeek struct {
	Week     string `json:"week"`
	Manager  string `json:"manager"`
	Requests int    `json:"requests"`
}

// LabTargetResult is one target; Met is nil when there is nothing to judge.
type LabTargetResult struct {
	Name string `json:"name"`
	Want string `json:"want"`
	Met  *bool  `json:"met"`
}

// ManagerHash is a requester as 8 hex characters of its SHA-256: the same
// person is the same hash across weeks, never a name.
func ManagerHash(requester string) string {
	sum := sha256.Sum256([]byte(requester))
	return hex.EncodeToString(sum[:])[:8]
}

// ComputeLabStats is the report of the requests made in the days before now.
func ComputeLabStats(f LabUsageFiles, now time.Time, days int) LabStats {
	if days < 1 {
		days = LabStatsDays
	}
	to := now.UTC()
	s := LabStats{From: to.AddDate(0, 0, -days), To: to, Days: days, Unreadable: f.Unreadable,
		AppliedUnreadable: f.AppliedUnreadable, DroppedUnreadable: f.DroppedUnreadable, PerManagerWeek: []LabManagerWeek{}}
	var minutes, before, with []float64
	perWeek := map[LabManagerWeek]int{}
	managers := map[string]bool{}
	for _, r := range f.Requests {
		at := r.RequestedAt.UTC()
		if !at.After(s.From) || at.After(to) {
			continue
		}
		s.Requests++
		switch r.Status {
		case StatusDone:
			s.Done++
			took := r.UpdatedAt.Sub(r.RequestedAt).Minutes()
			minutes = append(minutes, took)
			switch {
			case r.HistoryNote == HistoryRunning:
				// Its UpdatedAt is before the pass: in neither median.
				s.HistoryRunning++
			case r.HistoryWeeks == nil && r.HistoryNote == "":
				before = append(before, took)
			case r.HistoryWeeks == nil:
				with = append(with, took)
				s.HistoryNotRun++
			default:
				with = append(with, took)
				if *r.HistoryWeeks >= LabHistoryWeeks {
					s.FullHistory++
				}
			}
			if f.Applied[r.RunID] {
				s.Recorded++
				if f.CorePolicyRefused[r.RunID] {
					s.CorePolicyRefused++
				}
			} else if f.Dropped[r.RunID] {
				// A run is one decision: a recorded change wins over a drop file beside it.
				s.Dropped++
			}
			if f.Analysed[r.RunID] && r.Note == "" {
				s.AnalysesWritten++
			}
			switch {
			case r.ReplayDays == nil || r.WindowDays == nil:
				s.ReplayUnknown++
			case *r.ReplayDays < LabMinReplayDays:
				s.ThinReplay++
			}
			if r.ReplayDays != nil && r.WindowDays != nil && *r.WindowDays > 0 && *r.ReplayDays >= *r.WindowDays {
				s.FullReplay++
			}
			all := len(evidence.StandardShocks)
			full := r.StressShocksBase != nil && r.StressShocksProposed != nil && *r.StressShocksBase >= all && *r.StressShocksProposed >= all
			switch {
			case config.IsLinear(r.Underlying):
				s.LinearDone++
				if full {
					s.LinearFullStress++
				}
			case r.StressShocksBase == nil || r.StressShocksProposed == nil:
				s.CoinDone++
				s.StressUnknown++
			default:
				s.CoinDone++
				if full {
					s.FullStress++
				}
			}
			switch {
			case r.FragilityChecked == nil || r.FragilityMissed == nil:
				s.FragilityUnknown++
			case *r.FragilityChecked+*r.FragilityMissed == 0: // no number changed: nothing to check
			default:
				s.FragilityRuns++
				if *r.FragilityMissed == 0 {
					s.FullFragility++
				}
			}
		case StatusFailed:
			s.Failed++
		case StatusExpired:
			s.Expired++
		default:
			s.Open++
		}
		y, w := at.ISOWeek()
		h := ManagerHash(r.Requester)
		managers[h] = true
		perWeek[LabManagerWeek{Week: fmt.Sprintf("%d-W%02d", y, w), Manager: h}]++
	}
	s.Managers = len(managers)
	s.ChangesRecorded = len(f.Applied)
	for id, day := range f.LiveFrom {
		if !f.Applied[id] {
			continue
		}
		s.ChangesLive++
		if !day.IsZero() && !day.AddDate(0, 0, LabFollowDays).After(to) {
			s.ChangesFollowed++
		}
	}
	s.FollowedPct = pctOf(s.ChangesFollowed, s.ChangesRecorded)
	for k, n := range perWeek {
		k.Requests = n
		s.PerManagerWeek = append(s.PerManagerWeek, k)
	}
	sort.Slice(s.PerManagerWeek, func(i, j int) bool {
		a, b := s.PerManagerWeek[i], s.PerManagerWeek[j]
		if a.Week != b.Week {
			return a.Week < b.Week
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return a.Manager < b.Manager
	})
	s.DonePct, s.FailedPct, s.ExpiredPct = pctOf(s.Done, s.Requests), pctOf(s.Failed, s.Requests), pctOf(s.Expired, s.Requests)
	s.RecordedPctOfDone = pctOf(s.Recorded, s.Done)
	s.Decided = s.Recorded + s.Dropped
	s.DecidedPctOfDone = pctOf(s.Decided, s.Done)
	s.ThinReplayPct, s.FullReplayPct = pctOf(s.ThinReplay, s.Done), pctOf(s.FullReplay, s.Done)
	s.FullHistoryPct = pctOf(s.FullHistory, s.Done)
	s.FullStressPct = pctOf(s.FullStress, s.CoinDone)
	s.LinearFullStressPct = pctOf(s.LinearFullStress, s.LinearDone)
	s.FullFragilityPct = pctOf(s.FullFragility, s.FragilityRuns)
	s.MedianMinutes, s.MedianMinutesBeforeHistory, s.MedianMinutesWithHistory = medianMinutes(minutes), medianMinutes(before), medianMinutes(with)
	s.Targets = labTargets(s)
	return s
}

// medianMinutes is the median to one decimal; nil for none.
func medianMinutes(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	m := math.Round(median(xs)*10) / 10
	return &m
}

// minutesText is a median against the 30-minute target, in words.
func minutesText(m *float64) string {
	switch {
	case m == nil:
		return "no finished run"
	case *m <= LabTargetMedianMinutes:
		return num(*m) + " min (target met)"
	}
	return num(*m) + " min (target not met)"
}

func labTargets(s LabStats) []LabTargetResult {
	done := LabTargetResult{Name: "done share", Want: ">= " + num(LabTargetDonePct) + " %"}
	if s.Requests > 0 {
		met := s.DonePct >= LabTargetDonePct
		done.Met = &met
	}
	fast := LabTargetResult{Name: "median time to a finished run", Want: "<= " + num(LabTargetMedianMinutes) + " min"}
	if s.MedianMinutes != nil {
		met := *s.MedianMinutes <= LabTargetMedianMinutes
		fast.Met = &met
	}
	stress := LabTargetResult{Name: "done runs with every stress shock run for both configs", Want: ">= " + num(LabTargetFullStressPct) + " %"}
	if s.CoinDone > 0 {
		met := s.FullStressPct >= LabTargetFullStressPct
		stress.Met = &met
	}
	linear := LabTargetResult{Name: "done USDC-settled runs with every stress shock run for both configs", Want: ">= " + num(LabTargetFullStressPct) + " %"}
	if s.LinearDone > 0 {
		met := s.LinearFullStressPct >= LabTargetFullStressPct
		linear.Met = &met
	}
	fragility := LabTargetResult{Name: "done runs with every changed number checked for fragility", Want: ">= " + num(LabTargetFullFragilityPct) + " %"}
	if s.FragilityRuns > 0 {
		met := s.FullFragilityPct >= LabTargetFullFragilityPct
		fragility.Met = &met
	}
	return []LabTargetResult{done, fast, stress, linear, fragility}
}

func pctOf(n, of int) float64 {
	if of == 0 {
		return 0
	}
	return math.Round(float64(n)/float64(of)*1000) / 10
}

// num is a figure without trailing zeros: 50, 33.3.
func num(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

// LabStatsMarkdown is the report as a short Markdown section.
func LabStatsMarkdown(s LabStats) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Lab usage\n\nRequests made %s – %s UTC (%d days).\n\n",
		s.From.Format("2006-01-02 15:04"), s.To.Format("2006-01-02 15:04"), s.Days)
	if s.Requests == 0 {
		b.WriteString(LabNoRequests + ".\n")
		writeFollowCounts(&b, s)
		writeUnreadable(&b, s)
		return b.String()
	}
	medianText := "no finished run"
	if s.MedianMinutes != nil {
		medianText = num(*s.MedianMinutes) + " min"
	}
	b.WriteString("| Figure | Value |\n|---|---|\n")
	fmt.Fprintf(&b, "| Requests | %d |\n", s.Requests)
	fmt.Fprintf(&b, "| Done | %d (%s %%) |\n", s.Done, num(s.DonePct))
	fmt.Fprintf(&b, "| Failed | %d (%s %%) |\n", s.Failed, num(s.FailedPct))
	fmt.Fprintf(&b, "| Expired | %d (%s %%) |\n", s.Expired, num(s.ExpiredPct))
	fmt.Fprintf(&b, "| Still queued or running | %d |\n", s.Open)
	fmt.Fprintf(&b, "| Median time to a finished run | %s |\n", medianText)
	fmt.Fprintf(&b, "| Managers | %d |\n", s.Managers)
	fmt.Fprintf(&b, "| Done runs with a recorded change | %d of %d (%s %%) |\n", s.Recorded, s.Done, num(s.RecordedPctOfDone))
	fmt.Fprintf(&b, "| Done runs with a dropped proposal | %d |\n", s.Dropped)
	fmt.Fprintf(&b, "| Done runs ending in a decision (recorded or dropped) | %d of %d (%s %%) |\n", s.Decided, s.Done, num(s.DecidedPctOfDone))
	fmt.Fprintf(&b, "| Recorded changes refused as a core policy | %d |\n", s.CorePolicyRefused)
	fmt.Fprintf(&b, "| AI analyses written (withheld until L10) | %d |\n", s.AnalysesWritten)
	fmt.Fprintf(&b, "| Done runs replayed on under %d days (no confirm token) | %d of %d (%s %%) |\n", LabMinReplayDays, s.ThinReplay, s.Done, num(s.ThinReplayPct))
	fmt.Fprintf(&b, "| Done runs replayed on every day of their window | %d of %d (%s %%) |\n", s.FullReplay, s.Done, num(s.FullReplayPct))
	fmt.Fprintf(&b, "| Done runs with no replay count (before #926) | %d |\n", s.ReplayUnknown)
	fmt.Fprintf(&b, "| Median time to a finished run, before the 12-week history (target %s min) | %s |\n", num(LabTargetMedianMinutes), minutesText(s.MedianMinutesBeforeHistory))
	fmt.Fprintf(&b, "| Median time to a finished run, with the 12-week history (target %s min) | %s |\n", num(LabTargetMedianMinutes), minutesText(s.MedianMinutesWithHistory))
	fmt.Fprintf(&b, "| Done runs with a backtest history of %d of %d weeks | %d of %d (%s %%) |\n", LabHistoryWeeks, LabHistoryWeeks, s.FullHistory, s.Done, num(s.FullHistoryPct))
	fmt.Fprintf(&b, "| Done runs whose history pass failed | %d |\n", s.HistoryNotRun)
	fmt.Fprintf(&b, "| Done runs whose history pass is still running (in neither median) | %d |\n", s.HistoryRunning)
	fmt.Fprintf(&b, "| Done coin-settled runs with all %d stress shocks run for both configs | %d of %d (%s %%) |\n", len(evidence.StandardShocks), s.FullStress, s.CoinDone, num(s.FullStressPct))
	fmt.Fprintf(&b, "| Done coin-settled runs with no stress count (before #998) | %d |\n", s.StressUnknown)
	fmt.Fprintf(&b, "| Done USDC-settled runs with all %d stress shocks run for both configs | %d of %d (%s %%) |\n", len(evidence.StandardShocks), s.LinearFullStress, s.LinearDone, num(s.LinearFullStressPct))
	fmt.Fprintf(&b, "| Done runs with every changed number checked for fragility | %d of %d (%s %%) |\n", s.FullFragility, s.FragilityRuns, num(s.FullFragilityPct))
	fmt.Fprintf(&b, "| Done runs with no fragility count (before #1017) | %d |\n", s.FragilityUnknown)
	b.WriteString("\n| Week | Manager | Requests |\n|---|---|---|\n")
	for _, m := range s.PerManagerWeek {
		fmt.Fprintf(&b, "| %s | %s | %d |\n", m.Week, m.Manager, m.Requests)
	}
	b.WriteString("\nTargets (assumptions to confirm after the first four weeks):\n\n")
	for _, t := range s.Targets {
		state := "too early to judge"
		if t.Met != nil && *t.Met {
			state = "met"
		} else if t.Met != nil {
			state = "not met"
		}
		fmt.Fprintf(&b, "- %s %s: %s\n", t.Name, t.Want, state)
	}
	writeFollowCounts(&b, s)
	writeUnreadable(&b, s)
	return b.String()
}

// writeFollowCounts is the follow-up's line (#1050): every recorded change,
// those live and those followed over a whole window.
func writeFollowCounts(b *strings.Builder, s LabStats) {
	fmt.Fprintf(b, "\nRecorded changes, all time: %d recorded, %d live, %d followed over a whole %d-day window (%s %% of recorded; target 100 %%, an assumption).\n",
		s.ChangesRecorded, s.ChangesLive, s.ChangesFollowed, LabFollowDays, num(s.FollowedPct))
}

func writeUnreadable(b *strings.Builder, s LabStats) {
	if s.Unreadable > 0 {
		fmt.Fprintf(b, "\nUnreadable request files (counted in no figure above): %d.\n", s.Unreadable)
	}
	if s.AppliedUnreadable > 0 {
		fmt.Fprintf(b, "\nRecorded-change files not named by a run id: %d.\n", s.AppliedUnreadable)
	}
	if s.DroppedUnreadable > 0 {
		fmt.Fprintf(b, "\nDropped-proposal files not named by a run id: %d.\n", s.DroppedUnreadable)
	}
}
