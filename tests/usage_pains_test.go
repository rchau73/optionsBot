package tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/usage"
)

// Repeated pains (#1031): a survey pain code chosen by 5 distinct people over
// the last 4 complete weeks is named in the report (usage.sh then notifies
// and, behind a switch, files one Triage ticket; scripts/agents/test_usage.py).

// painsReport runs the report of 2026-W43 on lines and an optional exit counter.
func painsReport(t *testing.T, lines []string, counter string) (usage.Report, string) {
	t.Helper()
	w := usageWeek(t, "2026-W43")
	exits := filepath.Join(t.TempDir(), usage.ExitCountsFile)
	if counter != "" {
		if err := os.WriteFile(exits, []byte(counter), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r, paths, err := usage.RunWithRunning(writeUsageEvents(t, lines), w.From, w.To, w.Label, t.TempDir(),
		usage.DefaultRules(), usage.DefaultFlatRules(), usage.DropBaseWeeks, nil, exits)
	if err != nil {
		t.Fatal(err)
	}
	var written string
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		written += string(b)
	}
	return r, written
}

// painNPS: people from..to each answer NPS with score and code at `at`.
func painNPS(t *testing.T, at time.Time, from, to int, score, code string) []string {
	var out []string
	for n := from; n <= to; n++ {
		out = append(out, usageLine(t, "survey_answered", at.Add(time.Duration(n)*time.Minute), n,
			map[string]any{"survey_id": "nps", "score": score, "reason_code": code}))
	}
	return out
}

// Scenario: below the floor — 4 people picked too_complex: no pain, the
// report says "below the floor".
func TestUsagePains_BelowTheFloor(t *testing.T) {
	w43 := usageWeek(t, "2026-W43").From
	lines := painNPS(t, w43, 1, 4, "3", "too_complex")
	// One person answering twice still counts once.
	lines = append(lines, painNPS(t, w43.Add(time.Hour), 1, 1, "5", "too_complex")...)
	r, written := painsReport(t, lines, "")
	p := r.RepeatedPains
	if p == nil || len(p.Pains) != 0 || p.Note != usage.BelowFloor {
		t.Fatalf("pains = %+v, want none, below the floor", p)
	}
	if !strings.Contains(written, "## Repeated pains") || !strings.Contains(written, "below the floor: no code chosen by 5 people") {
		t.Errorf("report misses the below-the-floor line:\n%s", written)
	}
	if !p.ExitsOff {
		t.Error("no counter file: exits must read as off")
	}
	// The line covers a corrupt file too, so nobody reads it as a switch turned off (#1031 review).
	if !strings.Contains(written, "the anonymous exit counter is off or its file unreadable") {
		t.Errorf("report misses the exits-not-counted line:\n%s", written)
	}
}

// Scenario: repeated pain — 5 people picked too_complex over 4 weeks (spread
// across them): one pain with its words, window and count, in the report.
func TestUsagePains_RepeatedPainNamed(t *testing.T) {
	var lines []string
	for i, wk := range []string{"2026-W40", "2026-W41", "2026-W42", "2026-W43", "2026-W43"} {
		lines = append(lines, painNPS(t, usageWeek(t, wk).From.Add(time.Duration(i)*time.Hour), i+1, i+1, "6", "too_complex")...)
	}
	r, written := painsReport(t, lines, "")
	p := r.RepeatedPains
	if p == nil || len(p.Pains) != 1 {
		t.Fatalf("pains = %+v, want one", p)
	}
	got := p.Pains[0]
	if got.Survey != "nps" || got.Code != "too_complex" || got.People != 5 || got.Words != "too hard to understand" || got.Question != "to_improve" {
		t.Fatalf("pain = %+v", got)
	}
	if got.SharePct == nil || *got.SharePct != 100 {
		t.Errorf("share = %v, want 100 %% of the 5 NPS respondents", got.SharePct)
	}
	if strings.Join(p.Weeks, ",") != "2026-W40,2026-W41,2026-W42,2026-W43" {
		t.Errorf("weeks = %v", p.Weeks)
	}
	if !strings.Contains(written, `nps too_complex (to_improve, "too hard to understand"): 5 people in 2026-W40 … 2026-W43`) {
		t.Errorf("report misses the pain line:\n%s", written)
	}
	if !strings.Contains(written, `"repeated_pains"`) {
		t.Error("the JSON lacks repeated_pains")
	}
}

// What counts: scores 9–10 never, a week before the window never, other and
// none never, hardest_to_find by person, exits from the counter's 4 weeks.
func TestUsagePains_WhatCounts(t *testing.T) {
	w43 := usageWeek(t, "2026-W43").From
	var lines []string
	lines = append(lines, painNPS(t, w43, 1, 6, "9", "steady_income")...)                      // promoters
	lines = append(lines, painNPS(t, usageWeek(t, "2026-W39").From, 1, 6, "2", "price")...)    // before the window
	lines = append(lines, painNPS(t, w43, 10, 16, "4", "other")...)                            // other
	lines = append(lines, painNPS(t, usageWeek(t, "2026-W44").From, 20, 26, "4", "losses")...) // after the window
	lines = append(lines, painNPS(t, w43.Add(2*time.Hour), 30, 35, "8", "made_up_code")...)    // miscoded → other
	for n := 40; n <= 45; n++ {
		lines = append(lines, usageLine(t, "survey_answered", w43.Add(time.Duration(n)*time.Minute), n,
			map[string]any{"survey_id": "answers", "hardest_to_find": "worst_case", "came_for": "income"}))
		lines = append(lines, usageLine(t, "survey_answered", w43.Add(time.Duration(n)*time.Minute+time.Second), n+100,
			map[string]any{"survey_id": "answers", "hardest_to_find": "none"}))
	}
	r, _ := painsReport(t, lines, `{"weeks": {"2026-W41": {"price": 3, "other": 9}, "2026-W43": {"price": 2, "trust": 4}, "2026-W39": {"trust": 9}}}`)
	p := r.RepeatedPains
	want := map[string]int{"answers worst_case": 6, "exit price": 5}
	if len(p.Pains) != len(want) {
		t.Fatalf("pains = %+v, want %v", p.Pains, want)
	}
	for _, pn := range p.Pains {
		if want[pn.Survey+" "+pn.Code] != pn.People {
			t.Errorf("pain %s %s = %d, want %v", pn.Survey, pn.Code, pn.People, want)
		}
	}
	if p.ExitsOff || p.Respondents["exit"] != 18 || p.Respondents["answers"] != 12 {
		t.Errorf("respondents = %v (exits off %v), want exit 18, answers 12", p.Respondents, p.ExitsOff)
	}
	// Codes and counts only: no user or session id in the block.
	b, _ := json.Marshal(p)
	uid, sid := usageUser(40)
	if strings.Contains(string(b), uid) || strings.Contains(string(b), sid) {
		t.Errorf("the block carries an id: %s", b)
	}
}

// The floor's boundary on the exit counter: 4 is nothing, 5 is a pain.
func TestUsagePains_FloorBoundary(t *testing.T) {
	to := usageWeek(t, "2026-W43").To
	for n, want := range map[int]int{4: 0, 5: 1} {
		p := usage.BuildRepeatedPains(nil, map[string]map[string]int{"2026-W43": {"too_complex": n}}, to)
		if len(p.Pains) != want {
			t.Errorf("%d exits: %d pains, want %d", n, len(p.Pains), want)
		}
	}
}
