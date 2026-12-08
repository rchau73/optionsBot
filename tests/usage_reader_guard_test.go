package tests

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// Every event the plan collects answers a question (event-plan.md §1: "An
// event that answers none is not collected"), so every event of §2 is read by
// internal/usage — or named here with the reason no report reads it (#1005).

// usageUnreadEvents is the allow-list: event → why internal/usage does not
// read it. Alphabetical; an event that gets a reader must leave it.
var usageUnreadEvents = map[string]string{
	"consent_answered":     "sent only after a yes, so it cannot count the no's: the Analytics page's consent line reads the server-side counts (yes, no, not asked) instead",
	"consent_notice_shown": "sent only with a yes, so it cannot count the notices shown: the Analytics page's consent line reads the server-side counts instead",
}

// usageReaderSources is internal/usage's Go source less plan.go, whose
// allow-list names every event without reading any.
func usageReaderSources(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("../internal/usage/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no internal/usage source: %v", err)
	}
	var b strings.Builder
	for _, f := range files {
		if filepath.Base(f) == "plan.go" {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(raw)
	}
	return b.String()
}

// unreadEvents lists the plan's events no reader source names (as a quoted
// string) and that are not on the allow-list, sorted.
func unreadEvents(events []string, src string, allowed map[string]string) []string {
	var out []string
	for _, e := range events {
		if strings.Contains(src, `"`+e+`"`) {
			continue
		}
		if _, ok := allowed[e]; ok {
			continue
		}
		out = append(out, e)
	}
	sort.Strings(out)
	return out
}

func planEventNames(t *testing.T) []string {
	t.Helper()
	p := loadEventPlan(t)
	names := make([]string, 0, len(p.events))
	for e := range p.events {
		names = append(names, e)
	}
	sort.Strings(names)
	return names
}

// Scenario: every planned event has a reader in the usage report, or a reason.
func TestUsageReaderGuard_EveryPlannedEventIsRead(t *testing.T) {
	names := planEventNames(t)
	if len(names) < 30 {
		t.Fatalf("only %d events parsed: the plan's table format changed?", len(names))
	}
	if missing := unreadEvents(names, usageReaderSources(t), usageUnreadEvents); len(missing) > 0 {
		t.Errorf("event(s) in event-plan.md §2 that internal/usage never reads: %s — "+
			"add a line of the report that reads each, or put it in usageUnreadEvents with a one-line reason", strings.Join(missing, ", "))
	}
	// The allow-list stays true: each entry is a planned event, still unread, with a reason.
	src := usageReaderSources(t)
	for e, why := range usageUnreadEvents {
		switch {
		case !slices.Contains(names, e):
			t.Errorf("usageUnreadEvents names %q, which is not in event-plan.md §2: remove it", e)
		case strings.Contains(src, `"`+e+`"`):
			t.Errorf("usageUnreadEvents names %q, which internal/usage now reads: remove it", e)
		case strings.TrimSpace(why) == "":
			t.Errorf("usageUnreadEvents[%q] has no reason", e)
		}
	}
}

// Scenario: a new event nobody reads — the guard fails naming it.
func TestUsageReaderGuard_ANewEventNobodyReadsIsNamed(t *testing.T) {
	names := append(planEventNames(t), "bell_shaken")
	got := unreadEvents(names, usageReaderSources(t), usageUnreadEvents)
	if !slices.Equal(got, []string{"bell_shaken"}) {
		t.Fatalf("unread events = %v, want exactly [bell_shaken]", got)
	}
	// On the allow-list with a reason, it passes.
	allowed := map[string]string{"bell_shaken": "a test event"}
	for k, v := range usageUnreadEvents {
		allowed[k] = v
	}
	if got := unreadEvents(names, usageReaderSources(t), allowed); len(got) != 0 {
		t.Fatalf("allow-listed event still reported: %v", got)
	}
}
