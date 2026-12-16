package tests

import (
	"os"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/usage"
)

// The usage report's "Notification bell" section (#1005): people who opened
// the bell, follows by kind and people who followed, the report's week and the
// 3 before it.

// bellFixture: W44 has 12 active people — 1–4 open the bell, 1 follows two
// surveys, 2 a bot event; W43 has 3 people, 1 opens and follows a what's new;
// W42 has no event; W41 one visit and no bell.
func bellFixture(t *testing.T) []string {
	w41, w43, w44 := usageWeek(t, "2026-W41").From, usageWeek(t, "2026-W43").From, usageWeek(t, "2026-W44").From
	h := func(base time.Time, n int) time.Time { return base.Add(time.Duration(n) * time.Hour) }
	lines := []string{usageLine(t, "session_started", h(w41, 1), 40, nil)}
	for n := 1; n <= 3; n++ {
		lines = append(lines, usageLine(t, "session_started", h(w43, n), n, nil))
	}
	lines = append(lines,
		usageLine(t, "notifications_opened", h(w43, 5), 1, nil),
		usageLine(t, "notification_followed", h(w43, 5), 1, map[string]any{"kind": "whats_new"}),
	)
	for n := 1; n <= 12; n++ {
		lines = append(lines, usageLine(t, "session_started", h(w44, n), n, nil))
	}
	for n := 1; n <= 4; n++ {
		lines = append(lines, usageLine(t, "notifications_opened", h(w44, 20+n), n, nil))
	}
	lines = append(lines,
		usageLine(t, "notifications_opened", h(w44, 30), 1, nil), // a second open, one person
		usageLine(t, "notification_followed", h(w44, 31), 1, map[string]any{"kind": "survey"}),
		usageLine(t, "notification_followed", h(w44, 32), 1, map[string]any{"kind": "survey"}),
		usageLine(t, "notification_followed", h(w44, 33), 2, map[string]any{"kind": "bot_event"}),
	)
	return lines
}

func bellReport(t *testing.T) usage.Report {
	t.Helper()
	lg, err := usage.Load(writeUsageEvents(t, bellFixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	if len(lg.Rejected) > 0 {
		t.Fatalf("fixture lines rejected: %v", lg.Rejected)
	}
	w := usageWeek(t, "2026-W44")
	return usage.Build(lg.Events, w.From, w.To)
}

func bellWeekOf(t *testing.T, b *usage.Bell, week string) usage.BellWeek {
	t.Helper()
	for _, w := range b.Weeks {
		if w.Week == week {
			return w
		}
	}
	t.Fatalf("no bell week %s in %+v", week, b.Weeks)
	return usage.BellWeek{}
}

// #1077: account changes seen in Active sessions are counted by change and
// added to the week's line; a week without any keeps its line as it was.
func TestUsageBell_AccountChangesSeen(t *testing.T) {
	w44 := usageWeek(t, "2026-W44")
	h := func(n int) time.Time { return w44.From.Add(time.Duration(n) * time.Hour) }
	lines := append(bellFixture(t),
		usageLine(t, "account_change_notice_seen", h(40), 3, map[string]any{"change": "role_changed"}),
		usageLine(t, "account_change_notice_seen", h(41), 3, map[string]any{"change": "password_reset"}),
		usageLine(t, "account_change_notice_seen", h(42), 4, map[string]any{"change": "role_changed"}),
	)
	lg, err := usage.Load(writeUsageEvents(t, lines))
	if err != nil {
		t.Fatal(err)
	}
	if len(lg.Rejected) > 0 {
		t.Fatalf("fixture lines rejected: %v", lg.Rejected)
	}
	b := usage.Build(lg.Events, w44.From, w44.To).Bell
	w := bellWeekOf(t, b, "2026-W44")
	if w.ChangesSeen["role_changed"] != 2 || w.ChangesSeen["password_reset"] != 1 {
		t.Fatalf("W44 changes seen = %v", w.ChangesSeen)
	}
	if got := b.Lines()[3]; !strings.HasSuffix(got, "; account changes seen in Active sessions: password_reset 1, role_changed 2") {
		t.Fatalf("W44 line = %q", got)
	}
	if got := b.Lines()[2]; strings.Contains(got, "account changes") {
		t.Fatalf("W43 line names account changes it has none of: %q", got)
	}
}

// Scenario: the bell was used.
func TestUsageBell_TheBellWasUsed(t *testing.T) {
	b := bellReport(t).Bell
	if b == nil {
		t.Fatal("the report has no bell section")
	}
	var weeks []string
	for _, w := range b.Weeks {
		weeks = append(weeks, w.Week)
	}
	if strings.Join(weeks, " ") != "2026-W41 2026-W42 2026-W43 2026-W44" {
		t.Fatalf("weeks = %v, want W41 … W44 oldest first", weeks)
	}
	w := bellWeekOf(t, b, "2026-W44")
	if w.Active != 12 || w.Opened != 4 || w.Followed != 2 {
		t.Fatalf("W44 = %d active, %d opened, %d followed; want 12, 4, 2", w.Active, w.Opened, w.Followed)
	}
	if w.Follows["survey"] != 2 || w.Follows["bot_event"] != 1 || w.Follows["whats_new"] != 0 {
		t.Fatalf("W44 follows = %v", w.Follows)
	}
	if w.OpenedPct == nil || *w.OpenedPct < 33.3 || *w.OpenedPct > 33.4 || w.FollowedPct == nil || *w.FollowedPct < 16.6 || *w.FollowedPct > 16.7 {
		t.Fatalf("W44 shares = %v, %v; want 33.3 %%, 16.7 %%", w.OpenedPct, w.FollowedPct)
	}
	if w.Note != "" {
		t.Fatalf("W44 note = %q, want none at 12 people", w.Note)
	}
	got := b.Lines()[3]
	want := "2026-W44: 4 of 12 active people opened the bell (33 %); 2 followed at least one item (17 %); follows by kind: bot_event 1, survey 2"
	if got != want {
		t.Fatalf("W44 line\n got %q\nwant %q", got, want)
	}
}

// Scenario: small base — under 10 active people, counts and no share.
func TestUsageBell_SmallBase(t *testing.T) {
	b := bellReport(t).Bell
	w := bellWeekOf(t, b, "2026-W43")
	if w.Active != 3 || w.Opened != 1 || w.Followed != 1 || w.Follows["whats_new"] != 1 {
		t.Fatalf("W43 = %+v", w)
	}
	if w.OpenedPct != nil || w.FollowedPct != nil || w.Note != usage.TooFew {
		t.Fatalf("W43 under %d people: shares %v %v note %q; want none and %q", usage.BellMinUsers, w.OpenedPct, w.FollowedPct, w.Note, usage.TooFew)
	}
	line := b.Lines()[2]
	if strings.Contains(line, "%") || !strings.Contains(line, "1 of 3 active people") || !strings.Contains(line, "counts only, no shares") {
		t.Fatalf("W43 line = %q", line)
	}
	// One person short of the floor still has no share; at the floor it has one.
	lg, _ := usage.Load(writeUsageEvents(t, bellFixture(t)))
	w44 := usageWeek(t, "2026-W44")
	var nine []usage.Event
	for _, e := range lg.Events {
		if e.UserID != mustUser(10) && e.UserID != mustUser(11) && e.UserID != mustUser(12) {
			nine = append(nine, e)
		}
	}
	if got := bellWeekOf(t, usage.Build(nine, w44.From, w44.To).Bell, "2026-W44"); got.Active != 9 || got.OpenedPct != nil {
		t.Fatalf("9 people: %+v, want no share", got)
	}
}

func mustUser(n int) string {
	uid, _ := usageUser(n)
	return uid
}

// Scenario: no events in a week — it reads "no events", never 0.
func TestUsageBell_NoEventsInAWeek(t *testing.T) {
	b := bellReport(t).Bell
	w := bellWeekOf(t, b, "2026-W42")
	if !w.NoEvents || w.OpenedPct != nil {
		t.Fatalf("W42 = %+v, want no_events", w)
	}
	if got := b.Lines()[1]; got != "2026-W42: no events" {
		t.Fatalf("W42 line = %q", got)
	}
	// A week with events and no bell use reads 0 of its people: a real zero.
	if got := b.Lines()[0]; got != "2026-W41: 0 of 1 active people opened the bell; 0 followed at least one item; follows by kind: none (too few to judge: under 10 active people, counts only, no shares)" {
		t.Fatalf("W41 line = %q", got)
	}
}

// The plan's "Needs you items acted on within 7 days" is said not measured, with why.
func TestUsageBell_NeedsYouIsNotMeasured(t *testing.T) {
	b := bellReport(t).Bell
	if b.NeedsYouActed != usage.NeedsYouNotMeasured || !strings.HasPrefix(b.NeedsYouActed, "not measured: ") {
		t.Fatalf("needs_you_acted = %q", b.NeedsYouActed)
	}
	lines := b.Lines()
	if lines[len(lines)-1] != "Needs you items acted on within 7 days: "+usage.NeedsYouNotMeasured {
		t.Fatalf("last line = %q", lines[len(lines)-1])
	}
	plan, err := os.ReadFile(eventPlanPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plan), "not measured") {
		t.Fatal("event-plan.md does not say the Needs you share is not measured")
	}
}

// The written report carries the section in Markdown and JSON, counts only.
func TestUsageBell_WrittenReport(t *testing.T) {
	w := usageWeek(t, "2026-W44")
	out := t.TempDir()
	_, paths, err := usage.Run(writeUsageEvents(t, bellFixture(t)), w.From, w.To, w.Label, out)
	if err != nil {
		t.Fatal(err)
	}
	md, _ := os.ReadFile(paths[0])
	js, _ := os.ReadFile(paths[1])
	if !strings.Contains(string(md), "## Notification bell (Q3, Q5)") || !strings.Contains(string(md), "- 2026-W42: no events") {
		t.Fatalf("Markdown has no bell section:\n%s", md)
	}
	if !strings.Contains(string(js), `"bell"`) || !strings.Contains(string(js), `"needs_you_acted"`) {
		t.Fatal("JSON has no bell block")
	}
	uid, sid := usageUser(1)
	for _, s := range []string{uid, sid} {
		if strings.Contains(string(md), s) || strings.Contains(string(js), s) {
			t.Fatalf("an id leaked into the report: %s", s)
		}
	}
}

// The other planned events with no reader before #1005 are counted: Q3's
// panel closes, Details section jumps, the Overview's layer and unit switches;
// Q7's data downloads and sign-in summaries.
func TestUsageBell_OtherUnreadEventsAreCounted(t *testing.T) {
	w := usageWeek(t, "2026-W44")
	at := w.From.Add(time.Hour)
	lines := []string{
		usageLine(t, "panel_collapsed", at, 1, map[string]any{"panel": "held", "open_ms": 1000}),
		usageLine(t, "details_section_jump", at, 1, map[string]any{"section": "hedge"}),
		usageLine(t, "overview_layer_toggle", at, 1, map[string]any{"layer": "flip"}),
		usageLine(t, "overview_unit_toggle", at, 1, map[string]any{"unit": "usd"}),
		usageLine(t, "my_data_downloaded", at, 1, map[string]any{"outcome": "refused"}),
		usageLine(t, "security_summary_seen", at, 1, map[string]any{"failed_since": "2_4"}),
		usageLine(t, "security_summary_seen", at, 2, nil),
	}
	lg, err := usage.Load(writeUsageEvents(t, lines))
	if err != nil || len(lg.Rejected) > 0 {
		t.Fatalf("load: %v %v", err, lg.Rejected)
	}
	r := usage.Build(lg.Events, w.From, w.To)
	p, tr := r.Panels, r.Trust
	if p.Collapsed["held"] != 1 || p.Sections["hedge"] != 1 || p.Layers["flip"] != 1 || p.Units["usd"] != 1 {
		t.Fatalf("panels = %+v", p)
	}
	if tr.MyData["refused"] != 1 || tr.SecuritySummary["2_4"] != 1 || tr.SecuritySummary["unset"] != 1 {
		t.Fatalf("trust = %+v", tr)
	}
}
