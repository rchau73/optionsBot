package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"optionsbot/internal/usage"
)

// "Why people left" (#947): the anonymous weekly exit-reason counter the
// monitor keeps when an account is deleted, read by cmd/usage.

func exitsReport(t *testing.T, counter string) (usage.Report, string) {
	t.Helper()
	w := usageWeek(t, "2026-W43")
	path := filepath.Join(t.TempDir(), usage.ExitCountsFile)
	if counter != "" {
		if err := os.WriteFile(path, []byte(counter), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r, paths, err := usage.RunWithRunning(writeUsageEvents(t, nil), w.From, w.To, w.Label, t.TempDir(),
		usage.DefaultRules(), usage.DefaultFlatRules(), usage.DropBaseWeeks, nil, path)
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

// Scenario: the weekly report — 7 coded exits print a count per reason (with
// shares); a week under 5 answers prints counts without shares; a week
// without a count is "no events", never 0.
func TestUsageExits_WeeklyReport(t *testing.T) {
	r, written := exitsReport(t, `{"weeks": {
		"2026-W43": {"price": 3, "losses": 2, "other": 1, "made_up": 1},
		"2026-W42": {"trust": 2, "switched": 1},
		"2026-W30": {"price": 9}
	}}`)
	e := r.ExitsLeft
	if e == nil || e.Missing || e.Error != "" {
		t.Fatalf("block = %+v, want the counter read", e)
	}
	var weeks []string
	for _, w := range e.Weeks {
		weeks = append(weeks, w.Week)
	}
	if got := strings.Join(weeks, ","); got != "2026-W40,2026-W41,2026-W42,2026-W43" {
		t.Fatalf("weeks = %s, want the report's week and the 3 before, oldest first", got)
	}

	w43 := e.Weeks[3]
	if w43.Answers != 7 || w43.TooFew {
		t.Fatalf("W43 = %+v, want 7 answers with shares", w43)
	}
	want := map[string]int{"price": 3, "losses": 2, "other": 2} // the unknown code counted as other
	if len(w43.Reasons) != len(want) {
		t.Fatalf("W43 reasons = %+v, want %v", w43.Reasons, want)
	}
	for _, rc := range w43.Reasons {
		if want[rc.Code] != rc.Count || rc.SharePct == nil {
			t.Errorf("W43 %s = %d (share %v), want %d with a share", rc.Code, rc.Count, rc.SharePct, want[rc.Code])
		}
	}
	if w43.Reasons[0].Code != "price" {
		t.Errorf("first reason = %s, want the most frequent (price)", w43.Reasons[0].Code)
	}

	w42 := e.Weeks[2]
	if w42.Answers != 3 || !w42.TooFew {
		t.Fatalf("W42 = %+v, want 3 answers, too few for shares", w42)
	}
	for _, rc := range w42.Reasons {
		if rc.SharePct != nil {
			t.Errorf("W42 %s has a share under %d answers", rc.Code, usage.ExitShareMin)
		}
	}
	for _, w := range e.Weeks[:2] {
		if !w.NoEvents || w.Answers != 0 || w.Reasons != nil {
			t.Errorf("%s = %+v, want no events", w.Week, w)
		}
	}

	lines := strings.Join(e.Lines(), "\n")
	for _, s := range []string{
		"2026-W43: 7 answer(s) — price 3 (43 %), losses 2 (29 %), other 2 (29 %)",
		"2026-W42: 3 answer(s) — trust 2, switched 1 (under 5 answers: counts only, no shares)",
		"2026-W41: no events",
		"2026-W40: no events",
	} {
		if !strings.Contains(lines, s) {
			t.Errorf("lines miss %q:\n%s", s, lines)
		}
		if !strings.Contains(written, s) {
			t.Errorf("written report misses %q", s)
		}
	}
	if strings.Contains(lines, ": 0") || strings.Contains(lines, "W40: 0") {
		t.Errorf("a week without a count reads 0:\n%s", lines)
	}
	if !strings.Contains(written, "## Why people left") || !strings.Contains(written, `"why_people_left"`) {
		t.Error("the report's Markdown or JSON lacks the block")
	}
	// The week has no events at all, yet the block is there: deleted people's events are gone.
	if r.EventsInWeek != 0 {
		t.Fatalf("fixture has %d events, want none", r.EventsInWeek)
	}
}

// Off (no counter file) and an unreadable file: the block says so and the
// report is still written.
func TestUsageExits_MissingOrUnreadable(t *testing.T) {
	r, written := exitsReport(t, "")
	if r.ExitsLeft == nil || !r.ExitsLeft.Missing || len(r.ExitsLeft.Weeks) != 0 {
		t.Fatalf("missing file: block = %+v", r.ExitsLeft)
	}
	if !strings.Contains(written, usage.ExitsOff) {
		t.Error("missing file: the report does not say the count is off")
	}

	r, written = exitsReport(t, "{not json")
	if r.ExitsLeft == nil || r.ExitsLeft.Error == "" || len(r.ExitsLeft.Weeks) != 0 {
		t.Fatalf("unreadable file: block = %+v", r.ExitsLeft)
	}
	if !strings.Contains(written, "could not be read") {
		t.Error("unreadable file: the report does not name it")
	}

	// No path given (the plain Run): no block at all.
	w := usageWeek(t, "2026-W43")
	plain, _, err := usage.Run(writeUsageEvents(t, nil), w.From, w.To, w.Label, t.TempDir())
	if err != nil || plain.ExitsLeft != nil {
		t.Fatalf("Run without a counter: block = %+v, err %v", plain.ExitsLeft, err)
	}
}

// The counter is read as counts only: a count under 1 is left out and the
// block holds no field but week, code and count.
func TestUsageExits_LoadCountsOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), usage.ExitCountsFile)
	if err := os.WriteFile(path, []byte(`{"weeks": {"2026-W43": {"price": 0, "trust": -2, "losses": 1}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	counts, missing, err := usage.LoadExitCounts(path)
	if err != nil || missing {
		t.Fatalf("load: missing %v err %v", missing, err)
	}
	if len(counts["2026-W43"]) != 1 || counts["2026-W43"]["losses"] != 1 {
		t.Fatalf("counts = %v, want losses 1 only", counts)
	}
}
