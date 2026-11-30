package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/compare"
	"optionsbot/internal/config"
	"optionsbot/internal/recorder"
)

// #926: a lab run says how many of its 7 days the replay on recorded books
// covered; the preview (frontend/lib/labpreview.js) refuses a token under the
// floor, and cmd/labstats counts the done runs under it.

var covFrom = time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
var covTo = covFrom.AddDate(0, 0, 6) // 7 days, both ends included

// covSnaps are books on the given day offsets from covFrom, two per day.
func covSnaps(days ...int) []recorder.Snapshot {
	var out []recorder.Snapshot
	for _, d := range days {
		at := covFrom.AddDate(0, 0, d)
		out = append(out, recorder.Snapshot{At: at.Add(time.Hour)}, recorder.Snapshot{At: at.Add(23*time.Hour + 59*time.Minute)})
	}
	return out
}

func TestLabCoverage_ReplayCoverageCountsDays(t *testing.T) {
	for _, c := range []struct {
		name       string
		snaps      []recorder.Snapshot
		replay, of int
	}{
		{"none", nil, 0, 7},
		{"3 of 7", covSnaps(0, 3, 6), 3, 7},
		{"all 7", covSnaps(0, 1, 2, 3, 4, 5, 6), 7, 7},
		{"outside the window", covSnaps(-1, 7), 0, 7},
	} {
		replay, of := compare.ReplayCoverage(c.snaps, covFrom, covTo)
		if replay != c.replay || of != c.of {
			t.Errorf("%s: %d of %d, want %d of %d", c.name, replay, of, c.replay, c.of)
		}
	}
	if r, of := compare.ReplayCoverage(covSnaps(0), covTo, covFrom); r != 0 || of != 0 {
		t.Errorf("a window ending before it starts: %d of %d, want 0 of 0", r, of)
	}
}

// covReport runs compare.Run on books for days; no equity, so the replay
// itself does not run, but the coverage is counted all the same.
func covReport(t *testing.T, market string, days ...int) (compare.Report, string, string) {
	t.Helper()
	t.Setenv("DERIBIT_ENV", "testnet")
	cfg, err := config.Load("../config_btc.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r := compare.Run(compare.Inputs{Base: cfg, Proposed: cfg, From: covFrom, To: covTo, Market: market, Snaps: covSnaps(days...)})
	js, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var md bytes.Buffer
	if err := compare.WriteMarkdown(&md, r); err != nil {
		t.Fatal(err)
	}
	return r, string(js), md.String()
}

// Scenario: partial coverage is reported.
func TestLabCoverage_PartialCoverageInReport(t *testing.T) {
	_, js, md := covReport(t, "data/market", 0, 3, 6)
	for _, want := range []string{`"replay_days":3`, `"window_days":7`} {
		if !strings.Contains(js, want) {
			t.Errorf("report.json lacks %s: %s", want, js)
		}
	}
	if !strings.Contains(md, "Replay covered 3 of 7 days.") {
		t.Errorf("report.md lacks the coverage line:\n%s", md)
	}
}

// Scenario: no replay at all — the existing notes, no coverage line.
func TestLabCoverage_NoRecordedBooksUnchanged(t *testing.T) {
	for name, c := range map[string]struct {
		market string
		days   []int
		note   string
	}{
		"no -replay":      {"", []int{0, 1}, "no recorded books (-replay)"},
		"none in window":  {"data/market", nil, "no recorded book between the two days"},
		"books elsewhere": {"data/market", []int{-3, 9}, "no recorded book between the two days"},
	} {
		r, js, md := covReport(t, c.market, c.days...)
		if r.Replay.Ran || !strings.Contains(r.Replay.Note, c.note) {
			t.Errorf("%s: replay %+v, want the note %q", name, r.Replay, c.note)
		}
		if r.ReplayDays != 0 || r.WindowDays != 7 || !strings.Contains(js, `"replay_days":0`) {
			t.Errorf("%s: %d of %d days", name, r.ReplayDays, r.WindowDays)
		}
		if strings.Contains(md, "Replay covered") {
			t.Errorf("%s: a coverage line with no book:\n%s", name, md)
		}
	}
}

func TestLabCoverage_CoverageLineWording(t *testing.T) {
	if got := compare.CoverageLine(7, 7); got != "Replay covered 7 of 7 days" {
		t.Errorf("got %q", got)
	}
	if got := compare.CoverageLine(1, 1); got != "Replay covered 1 of 1 day" {
		t.Errorf("got %q", got)
	}
}

// cmd/labrun copies the two counts into the done record; an older report
// (no counts) leaves them out.
func TestLabCoverage_DoneRecordCopiesCounts(t *testing.T) {
	for name, c := range map[string]struct {
		report     string
		replay, of string
	}{
		"partial": {`{"underlying":"BTC","replay_days":3,"window_days":7}`, "3", "7"},
		"older":   {`{"underlying":"BTC"}`, "nil", "nil"},
	} {
		o, _ := labQueue(t, labReqID)
		id := "20261105T010000Z"
		run := func(_ context.Context, _ []string) (string, error) {
			dir := filepath.Join(o.OutDir, id)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte(c.report), 0o644); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(dir, "report.md") + ", " + filepath.Join(dir, "report.json") + "\n", nil
		}
		if _, err := compare.RunLabQueue(context.Background(), o, func() time.Time { return labNow }, run, nil); err != nil {
			t.Fatal(err)
		}
		r := labRequest(t, o, labReqID)
		str := func(p *int) string {
			if p == nil {
				return "nil"
			}
			return strconv.Itoa(*p)
		}
		if r.Status != compare.StatusDone || str(r.ReplayDays) != c.replay || str(r.WindowDays) != c.of {
			t.Errorf("%s: status %s, %s of %s days; want done, %s of %s", name, r.Status, str(r.ReplayDays), str(r.WindowDays), c.replay, c.of)
		}
		raw, _ := os.ReadFile(filepath.Join(o.QueueDir, labReqID+".json"))
		if name == "older" && strings.Contains(string(raw), "replay_days") {
			t.Errorf("an older report wrote a count: %s", raw)
		}
	}
}

// Scenario: stats — the share of done runs under the minimum, as a percentage.
func TestLabCoverage_StatsShareUnderMinimum(t *testing.T) {
	dir := labStatsDir(t,
		labStatsReq{n: 1, requester: "ana", status: compare.StatusDone, minutes: 10, runID: "20261116T081000Z"},
		labStatsReq{n: 2, requester: "ana", status: compare.StatusDone, minutes: 10, runID: "20261116T082000Z"},
		labStatsReq{n: 3, requester: "ana", status: compare.StatusDone, minutes: 10, runID: "20261116T083000Z"},
		labStatsReq{n: 4, requester: "ana", status: compare.StatusDone, minutes: 10, runID: "20261116T084000Z"},
		labStatsReq{n: 5, requester: "ana", status: compare.StatusFailed},
	)
	// Coverage per done run: 2 of 7 (thin), 3 of 7 (thin), 7 of 7 (full); the 4th has none (before #926).
	path := filepath.Join(dir, "requests")
	reqs, _, err := compare.ReadLabRequests(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, days := range []int{2, 3, 7} {
		r := reqs[i]
		d, w := days, 7
		r.ReplayDays, r.WindowDays = &d, &w
		if err := compare.SaveLabRequest(path, r); err != nil {
			t.Fatal(err)
		}
	}
	s, md, js := labStatsRun(t, dir)
	if s.Done != 4 || s.ThinReplay != 2 || s.ThinReplayPct != 50 || s.FullReplay != 1 || s.FullReplayPct != 25 || s.ReplayUnknown != 1 {
		t.Fatalf("done %d, thin %d (%v %%), full %d (%v %%), unknown %d; want 4, 2 (50 %%), 1 (25 %%), 1",
			s.Done, s.ThinReplay, s.ThinReplayPct, s.FullReplay, s.FullReplayPct, s.ReplayUnknown)
	}
	for _, want := range []string{"| Done runs replayed on under 4 days (no confirm token) | 2 of 4 (50 %) |",
		"| Done runs replayed on every day of their window | 1 of 4 (25 %) |", "| Done runs with no replay count (before #926) | 1 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	for _, key := range []string{`"thin_replay":2`, `"thin_replay_pct_of_done":50`, `"full_replay_pct_of_done":25`} {
		if !strings.Contains(js, key) {
			t.Errorf("json lacks %s: %s", key, js)
		}
	}
}

// The floor is one value in two languages: the preview's and the stats'.
func TestLabCoverage_FloorMatchesPreview(t *testing.T) {
	src, err := os.ReadFile("../frontend/lib/labpreview.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const PREVIEW_MIN_REPLAY_DAYS = (\d+);`).FindSubmatch(src)
	if m == nil {
		t.Fatal("labpreview.js has no PREVIEW_MIN_REPLAY_DAYS")
	}
	if n, _ := strconv.Atoi(string(m[1])); n != compare.LabMinReplayDays {
		t.Errorf("PREVIEW_MIN_REPLAY_DAYS %d, compare.LabMinReplayDays %d: change both", n, compare.LabMinReplayDays)
	}
}
