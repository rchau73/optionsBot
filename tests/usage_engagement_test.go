package tests

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/usage"
)

// The engagement alerts (#1113): weekly active people, first-session
// activation and the Needs you follow rate against the mean of the 4 full
// weeks before; a fall of 30 % or more on 5 people or more is an alert.

// engageEvents loads fixture lines as accepted events (none rejected).
func engageEvents(t *testing.T, lines []string) []usage.Event {
	t.Helper()
	lg, err := usage.Load(writeUsageEvents(t, lines))
	if err != nil {
		t.Fatal(err)
	}
	if len(lg.Rejected) > 0 {
		t.Fatalf("fixture lines rejected: %v", lg.Rejected)
	}
	return lg.Events
}

// activeWeeks: in each week, people 1..n of that week have a session.
func activeWeeks(t *testing.T, perWeek map[string]int) []string {
	var lines []string
	for wk, n := range perWeek {
		from := usageWeek(t, wk).From
		for u := 1; u <= n; u++ {
			lines = append(lines, usageLine(t, "session_started", from.Add(time.Duration(u)*time.Hour), u, nil))
		}
	}
	return lines
}

func engageMetric(t *testing.T, g *usage.Engagement, metric string) usage.EngagementMetric {
	t.Helper()
	for _, m := range g.Metrics {
		if m.Metric == metric {
			return m
		}
	}
	t.Fatalf("no metric %s in %+v", metric, g.Metrics)
	return usage.EngagementMetric{}
}

// engageAt judges the report week `wk` as cmd/usage does: now = its end.
func engageAt(t *testing.T, events []usage.Event, wk string) *usage.Engagement {
	w := usageWeek(t, wk)
	return usage.EngagementAt(events, w.From, w.To)
}

// Scenario: a metric falls 30 % below its 4-week mean.
func TestUsageEngagement_FallRaisesAlert(t *testing.T) {
	ev := engageEvents(t, activeWeeks(t, map[string]int{"2026-W40": 10, "2026-W41": 10, "2026-W42": 10, "2026-W43": 10, "2026-W44": 6}))
	g := engageAt(t, ev, "2026-W44")
	m := engageMetric(t, g, usage.EngageActive)
	if m.Status != usage.EngageAlert || g.Alerts != 1 {
		t.Fatalf("status %s, alerts %d; want one alert: %+v", m.Status, g.Alerts, m)
	}
	if *m.Current != 6 || *m.Base != 10 || *m.ChangePct != -40 {
		t.Errorf("figures %v / %v (%v %%), want 6 / 10 (-40 %%)", *m.Current, *m.Base, *m.ChangePct)
	}
	for _, want := range []string{"ALERT", "Weekly active people", "2026-W44", "6 people", "10.0", "2026-W40 – 2026-W43", "-40 %"} {
		if !strings.Contains(m.Line, want) {
			t.Errorf("text %q lacks %q", m.Line, want)
		}
	}
	// A fall just under the bar is no alert: 7 of a mean of 10 is -30 %, 8 is -20 %.
	ev = engageEvents(t, activeWeeks(t, map[string]int{"2026-W40": 10, "2026-W41": 10, "2026-W42": 10, "2026-W43": 10, "2026-W44": 8}))
	if m := engageMetric(t, engageAt(t, ev, "2026-W44"), usage.EngageActive); m.Status != usage.EngageOK {
		t.Errorf("-20 %%: status %s, want ok", m.Status)
	}
	ev = engageEvents(t, activeWeeks(t, map[string]int{"2026-W40": 10, "2026-W41": 10, "2026-W42": 10, "2026-W43": 10, "2026-W44": 7}))
	if m := engageMetric(t, engageAt(t, ev, "2026-W44"), usage.EngageActive); m.Status != usage.EngageAlert {
		t.Errorf("-30 %%: status %s, want alert (the bar is inclusive)", m.Status)
	}
}

// Scenario: a metric falls 30 % below its 4-week mean — the shares: the
// Needs you follow rate and activation, each judged on its newest complete week.
func TestUsageEngagement_SharesFallRaiseAlert(t *testing.T) {
	var lines []string
	user := 0
	for i, wk := range []string{"2026-W39", "2026-W40", "2026-W41", "2026-W42", "2026-W43"} {
		from := usageWeek(t, wk).From
		followers, activated := 8, 5
		if i == 4 {
			followers, activated = 2, 1
		}
		for n := 1; n <= 10; n++ {
			at := from.Add(time.Duration(n) * time.Hour)
			lines = append(lines, usageLine(t, "needs_you_listed", at, n, map[string]any{"kind": "survey"}))
			if n <= followers {
				lines = append(lines, usageLine(t, "notification_followed", at.Add(time.Hour), n, map[string]any{"kind": "survey"}))
			}
		}
		for n := 1; n <= 5; n++ { // 5 new people a week, distinct from the others
			user++
			u, at := 100+user, from.Add(time.Duration(30+n)*time.Hour)
			lines = append(lines,
				usageLine(t, "session_started", at, u, nil),
				usageLine(t, "screen_viewed", at.Add(time.Minute), u, map[string]any{"screen": "overview"}))
			if n <= activated {
				lines = append(lines, usageLine(t, "tip_opened", at.Add(2*time.Minute), u, map[string]any{"tip_id": "tip.worst_case"}))
			}
		}
	}
	lines = append(lines, usageLine(t, "session_started", usageWeek(t, "2026-W44").From.Add(time.Hour), 1, nil))
	g := engageAt(t, engageEvents(t, lines), "2026-W44")

	ny := engageMetric(t, g, usage.EngageNeedsYou)
	if ny.Week != "2026-W43" || ny.Status != usage.EngageAlert || *ny.Current != 20 || *ny.Base != 80 || ny.People != 10 || ny.BasePeople != 40 {
		t.Errorf("Needs you: %+v; want W43 alert, 20 %% of 10 against 80 %% of 40", ny)
	}
	if !strings.Contains(ny.Line, "20 % of 10 people, against 80 % of 40 over 2026-W39 – 2026-W42") {
		t.Errorf("Needs you text %q", ny.Line)
	}
	act := engageMetric(t, g, usage.EngageActivation)
	if act.Week != "2026-W43" || act.Status != usage.EngageAlert || *act.Current != 20 || *act.Base != 100 {
		t.Errorf("activation: %+v; want W43 alert, 20 %% against 100 %%", act)
	}
}

// Scenario: too few people — under 5 in the base, "too few people to judge", no alert.
func TestUsageEngagement_TooFewPeople(t *testing.T) {
	ev := engageEvents(t, activeWeeks(t, map[string]int{"2026-W40": 4, "2026-W41": 4, "2026-W42": 4, "2026-W43": 4, "2026-W44": 1}))
	g := engageAt(t, ev, "2026-W44")
	if g.Alerts != 0 {
		t.Fatalf("alerts %d on a base of 4 people, want none", g.Alerts)
	}
	for _, m := range g.Metrics {
		if m.Status != usage.EngageTooFew || !strings.Contains(m.Line, usage.EngagementTooFew) {
			t.Errorf("%s: status %s, text %q; want too few people to judge", m.Metric, m.Status, m.Line)
		}
	}
	// A week without events is left out of the base, never counted as a zero.
	ev = engageEvents(t, activeWeeks(t, map[string]int{"2026-W40": 10, "2026-W42": 10, "2026-W43": 10, "2026-W44": 9}))
	m := engageMetric(t, engageAt(t, ev, "2026-W44"), usage.EngageActive)
	if m.Status != usage.EngageOK || *m.Base != 10 {
		t.Errorf("a missing week: base %v status %s, want 10 and ok", *m.Base, m.Status)
	}
}

// Scenario: recovery — an alert last week, back inside the threshold this week.
func TestUsageEngagement_Recovery(t *testing.T) {
	ev := engageEvents(t, activeWeeks(t, map[string]int{"2026-W39": 10, "2026-W40": 10, "2026-W41": 10, "2026-W42": 10, "2026-W43": 6, "2026-W44": 9}))
	if m := engageMetric(t, engageAt(t, ev, "2026-W43"), usage.EngageActive); m.Status != usage.EngageAlert {
		t.Fatalf("W43: status %s, want the alert the recovery follows", m.Status)
	}
	g := engageAt(t, ev, "2026-W44")
	m := engageMetric(t, g, usage.EngageActive)
	if m.Status != usage.EngageOK || !m.Recovered || g.Alerts != 0 || g.Recovered != 1 {
		t.Fatalf("W44: %+v (alerts %d, recovered %d); want ok and recovered", m, g.Alerts, g.Recovered)
	}
	if !strings.HasPrefix(m.Line, "recovered Weekly active people, 2026-W44: back inside the threshold") {
		t.Errorf("text %q", m.Line)
	}
}

// Scenario: planned events — the alert reads only events of the analytics plan.
func TestUsageEngagement_ReadsPlannedEventsOnly(t *testing.T) {
	for _, e := range usage.EngagementEvents {
		if _, ok := usage.Events[e]; !ok {
			t.Errorf("the engagement alert reads %q, which is not in the analytics plan (usage.Events)", e)
		}
	}
	if !slices.IsSorted(usage.EngagementEvents) {
		t.Error("EngagementEvents: keep them in alphabetical order")
	}
	// The events each metric needs to compute are listed.
	for _, need := range []string{"session_started", "screen_viewed", "needs_you_listed", "notification_followed"} {
		if !slices.Contains(usage.EngagementEvents, need) {
			t.Errorf("EngagementEvents lacks %q, which the alert reads", need)
		}
	}
}

// The rule takes now: a metric is judged on its newest week complete at now
// (activation a day after the week, the Needs you rate 7 days after).
func TestUsageEngagement_JudgedWeekFollowsNow(t *testing.T) {
	w44 := usageWeek(t, "2026-W44")
	g := usage.EngagementAt(nil, w44.From, w44.To)
	want := map[string]string{usage.EngageActive: "2026-W44", usage.EngageActivation: "2026-W43", usage.EngageNeedsYou: "2026-W43"}
	for m, wk := range want {
		if got := engageMetric(t, g, m).Week; got != wk {
			t.Errorf("%s judged on %s, want %s", m, got, wk)
		}
	}
	g = usage.EngagementAt(nil, w44.From, w44.To.Add(25*time.Hour))
	if got := engageMetric(t, g, usage.EngageActivation).Week; got != "2026-W44" {
		t.Errorf("a day after W44 ends, activation judged on %s, want 2026-W44", got)
	}
}

// The report carries the block, its rule in words, in JSON and in Markdown.
func TestUsageEngagement_InReport(t *testing.T) {
	r := bellReport(t)
	if r.Engagement == nil || len(r.Engagement.Metrics) != len(usage.EngagementMetrics) {
		t.Fatalf("report engagement %+v", r.Engagement)
	}
	js, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `"engagement":{"rule":`) {
		t.Error("the report's JSON has no engagement block")
	}
	var md strings.Builder
	if err := usage.Markdown(&md, r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Engagement alerts", "30 % or more", "4 full weeks", "5 people or more", "an assumption"} {
		if !strings.Contains(md.String(), want) {
			t.Errorf("the report's Markdown lacks %q", want)
		}
	}
}
