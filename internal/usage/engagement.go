package usage

import (
	"fmt"
	"io"
	"time"
)

// Engagement alerts (#1113, E13): weekly active people, first-day activation
// and the Needs you follow rate, each against the mean of the 4 full weeks
// before it. A fall past EngagementFallPct on a base of EngagementMinPeople
// people or more is an alert: the report lists it and the monitor shows it
// to admins as one bell item under Needs you (frontend/lib/engagementAlert.js).
// No new event: it reads the ones listed in EngagementEvents (a test checks
// them against the plan). Counts and shares only.

const (
	// EngagementBaseWeeks is how many full weeks before the judged one are its base.
	EngagementBaseWeeks = 4
	// EngagementFallPct: a figure EngagementFallPct % or more under its base is an alert.
	EngagementFallPct = 30.0
	// EngagementMinPeople: a base (and, for a share, the week) needs this many people.
	EngagementMinPeople = 5
)

// EngagementRule is the rule in words, written in the report: the bar is an
// assumption (#1113), kept in the constants above.
var EngagementRule = fmt.Sprintf("an alert when a figure falls %.0f %% or more below its mean over the %d full weeks before, "+
	"on %d people or more in that base (and, for a share, in the week); an assumption (#1113), revisited once there are 12 weeks of data",
	EngagementFallPct, EngagementBaseWeeks, EngagementMinPeople)

// EngagementTooFew is what a metric under EngagementMinPeople says: never an alert.
const EngagementTooFew = "too few people to judge"

// The metrics, in the report's order.
const (
	EngageActive     = "weekly_active"     // people with any event in the week
	EngageActivation = "activation"        // new people activated within a day ÷ new people (#620)
	EngageNeedsYou   = "needs_you_follows" // Needs you items acted on within 7 days ÷ people listed (#1099)
)

// EngagementMetrics are the metrics judged, in order.
var EngagementMetrics = []string{EngageActive, EngageActivation, EngageNeedsYou}

// engagementLabels are the metrics in plain words.
var engagementLabels = map[string]string{
	EngageActive:     "Weekly active people",
	EngageActivation: "First-session activation",
	EngageNeedsYou:   "Needs you follow rate",
}

// EngagementEvents are the plan's events the alert reads by name (weekly
// active people read any accepted event, which Load already limits to the
// plan). tests/usage_engagement_test.go fails on one missing from Events.
var EngagementEvents = []string{"assistant_ask", "assistant_open", "details_trade_expand", "needs_you_listed",
	"notification_followed", "screen_viewed", "session_started", "tip_opened"}

// The statuses of a judged metric.
const (
	EngageAlert  = "alert"
	EngageOK     = "ok"
	EngageTooFew = "too_few"
)

// Engagement is the report's "Engagement alerts" block.
type Engagement struct {
	Rule      string             `json:"rule"` // EngagementRule
	FallPct   float64            `json:"fall_pct"`
	MinPeople int                `json:"min_people"`
	BaseWeeks int                `json:"base_weeks"`
	Metrics   []EngagementMetric `json:"metrics"`
	Alerts    int                `json:"alerts"`    // metrics with status alert
	Recovered int                `json:"recovered"` // metrics alerting the week before, back inside the threshold now
}

// EngagementMetric is one metric of one judged week.
type EngagementMetric struct {
	Metric string `json:"metric"`
	Label  string `json:"label"`
	Week   string `json:"week"` // the week judged
	// BaseFrom, BaseTo: the first and last base weeks (weeks without any event are left out of the base).
	BaseFrom string   `json:"base_from"`
	BaseTo   string   `json:"base_to"`
	Status   string   `json:"status"`            // alert | ok | too_few
	Current  *float64 `json:"current,omitempty"` // count (weekly_active) or share in %
	Base     *float64 `json:"base,omitempty"`    // the base weeks' mean (a share: pooled over their people)
	// ChangePct is the relative change of Current against Base, in %.
	ChangePct  *float64 `json:"change_pct,omitempty"`
	People     int      `json:"people"`      // the week's people (active, new, or listed)
	BasePeople int      `json:"base_people"` // the base's people: mean active (count), or all new / listed (share)
	Share      bool     `json:"share"`
	Recovered  bool     `json:"recovered,omitempty"`
	Line       string   `json:"line"` // the metric in one line, counts and shares only
}

// engagementSettle is how long after a week ends its figure is complete:
// activation counts steps within a day of a first session, the Needs you
// follow within 7 days of a listing.
var engagementSettle = map[string]time.Duration{
	EngageActive:     0,
	EngageActivation: ActivationWindow,
	EngageNeedsYou:   NeedsYouWindow,
}

// EngagementAt judges each metric on the latest week (7-day steps aligned on
// from, the report's week the newest) whose figure is complete at now, and
// marks a metric recovered when the same rule raised it on the week before.
// Pure: events must be accepted ones; those at or after now are ignored.
func EngagementAt(events []Event, from, now time.Time) *Engagement {
	var past []Event
	for _, e := range events {
		if e.TS.Before(now) {
			past = append(past, e)
		}
	}
	g := &Engagement{Rule: EngagementRule, FallPct: EngagementFallPct, MinPeople: EngagementMinPeople, BaseWeeks: EngagementBaseWeeks}
	for _, m := range EngagementMetrics {
		ws := judgedWeek(from, now, engagementSettle[m])
		cur := judgeMetric(past, m, ws)
		prev := judgeMetric(past, m, ws.Add(-engageWeek))
		if prev.Status == EngageAlert && cur.Status == EngageOK {
			cur.Recovered = true
			g.Recovered++
		}
		if cur.Status == EngageAlert {
			g.Alerts++
		}
		cur.Line = cur.line()
		g.Metrics = append(g.Metrics, cur)
	}
	return g
}

const engageWeek = 7 * 24 * time.Hour

// judgedWeek is the start of the newest week aligned on from whose end plus
// settle is not after now.
func judgedWeek(from, now time.Time, settle time.Duration) time.Time {
	ws := from
	for ws.Add(engageWeek + settle).After(now) {
		ws = ws.Add(-engageWeek)
	}
	return ws
}

// weekFigure is a metric's week: n of of people (a count: n = of), and
// whether the week had any event.
func weekFigure(past []Event, metric string, ws time.Time) (n, of int, seen bool) {
	we := ws.Add(engageWeek)
	seen = anyEventIn(past, ws, we)
	switch metric {
	case EngageActive:
		u := countUsers(past, ws, we).Users
		return u, u, seen
	case EngageActivation:
		n, of = activationOf(Report{Activation: buildActivation(past, ws)})
		return n, of, seen
	case EngageNeedsYou:
		// The follows counted up to the end of the 7-day window only, so the
		// week reads the same whenever it is judged.
		y := needsYouWeek(past, ws, we, we.Add(NeedsYouWindow))
		for _, k := range y.Kinds {
			n += k.Acted
			of += k.Listed
		}
		return n, of, seen
	}
	return 0, 0, seen
}

// judgeMetric applies the rule to the week starting at ws.
func judgeMetric(past []Event, metric string, ws time.Time) EngagementMetric {
	m := EngagementMetric{Metric: metric, Label: engagementLabels[metric], Week: weekLabel(ws), Share: metric != EngageActive}
	n, of, _ := weekFigure(past, metric, ws)
	m.People = of
	var baseN, baseOf, weeks int
	for k := EngagementBaseWeeks; k >= 1; k-- {
		bs := ws.Add(-time.Duration(k) * engageWeek)
		bn, bof, seen := weekFigure(past, metric, bs)
		if !seen {
			continue // a week without events is in no base, never a zero
		}
		if m.BaseFrom == "" {
			m.BaseFrom = weekLabel(bs)
		}
		m.BaseTo = weekLabel(bs)
		baseN += bn
		baseOf += bof
		weeks++
	}
	if weeks == 0 {
		m.Status = EngageTooFew
		return m
	}
	var cur, base float64
	if m.Share {
		m.BasePeople = baseOf
		if baseOf < EngagementMinPeople || of < EngagementMinPeople {
			m.Status = EngageTooFew
			return m
		}
		cur, base = 100*float64(n)/float64(of), 100*float64(baseN)/float64(baseOf)
	} else {
		base = float64(baseOf) / float64(weeks)
		m.BasePeople = int(base)
		if base < EngagementMinPeople {
			m.Status = EngageTooFew
			return m
		}
		cur = float64(n)
	}
	m.Current, m.Base = &cur, &base
	m.Status = EngageOK
	if base > 0 {
		change := 100 * (cur - base) / base
		m.ChangePct = &change
		if -change >= EngagementFallPct {
			m.Status = EngageAlert
		}
	}
	return m
}

// line is the metric in one line: the two figures and the weeks, or why
// there are none.
func (m EngagementMetric) line() string {
	base := "no earlier week with events"
	if m.BaseFrom != "" {
		base = m.BaseFrom + " – " + m.BaseTo
	}
	if m.Status == EngageTooFew {
		return fmt.Sprintf("%s, %s: %s (%d people in the week, %d in the base %s; %d needed)", m.Label, m.Week, EngagementTooFew, m.People, m.BasePeople, base, EngagementMinPeople)
	}
	var figures string
	if m.Share {
		figures = fmt.Sprintf("%.0f %% of %d people, against %.0f %% of %d over %s", *m.Current, m.People, *m.Base, m.BasePeople, base)
	} else {
		figures = fmt.Sprintf("%.0f people, against a mean of %.1f over %s", *m.Current, *m.Base, base)
	}
	change := ""
	if m.ChangePct != nil {
		change = fmt.Sprintf(" (%+.0f %%)", *m.ChangePct)
	}
	switch {
	case m.Status == EngageAlert:
		return fmt.Sprintf("ALERT %s fell in %s: %s%s", m.Label, m.Week, figures, change)
	case m.Recovered:
		return fmt.Sprintf("recovered %s, %s: back inside the threshold, %s%s", m.Label, m.Week, figures, change)
	}
	return fmt.Sprintf("ok %s, %s: %s%s", m.Label, m.Week, figures, change)
}

// Lines is the block in words: the rule, then one line per metric.
func (g *Engagement) Lines() []string {
	out := []string{"Rule: " + g.Rule}
	for _, m := range g.Metrics {
		out = append(out, m.Line)
	}
	return out
}

// engagementMarkdown is the block in the report.
func engagementMarkdown(b io.Writer, g *Engagement) {
	fmt.Fprintf(b, "Alerts: %d · recovered: %d. Each metric is judged on its newest complete week "+
		"(activation counts a day after a first session, the Needs you follow rate 7 days after a listing).\n\n", g.Alerts, g.Recovered)
	for _, l := range g.Lines() {
		fmt.Fprintf(b, "- %s\n", l)
	}
	fmt.Fprintln(b)
}
