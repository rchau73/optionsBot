package usage

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Notification bell (#1005, event-plan.md §11): do people open the bell and
// follow what it lists? From the two events the plan already collects for it
// (#447): notifications_opened and notification_followed (by kind), plus the
// account changes seen in Active sessions (account_change_notice_seen by
// change, #1077), and the Needs you items listed (needs_you_listed by kind,
// #1099) as the base of the share acted on within 7 days. Counts of
// people and follows, shares of the week's active people; never a user id, an
// item's text or an amount.

// BellWeeksShown is how many weeks the section lists: the report's week and
// the ones before it.
const BellWeeksShown = 4

// BellMinUsers: a week's shares are given from this many active people; under
// it the week shows counts only (the report's small-base rule).
const BellMinUsers = DropMinBase

// NeedsYouNotMeasured is what the "Needs you items acted on within 7 days"
// line says for a window without any needs_you_listed event (#1099: events
// from before it): the share has no base, and an old window never reads 0 %.
const NeedsYouNotMeasured = "not measured: no needs_you_listed event in these weeks (the bell reports a listed item since #1099), " +
	"so the share acted on within 7 days has no base"

// NeedsYouWindow is how long after a person's first listing of a kind in a
// week a notification_followed of the same kind counts as acted on (#1099).
const NeedsYouWindow = 7 * 24 * time.Hour

// NeedsYouKinds are the bell's Needs you kinds the share is given for (#1099):
// the ones counted on the badge that the plan's kind enum names.
var NeedsYouKinds = []string{"request_needs_info", "survey"}

// NeedsYouAssociation is said beside the figure: a follow is not proof the
// item caused it.
const NeedsYouAssociation = "an association, not proof: the follow and the item may share a cause"

// Bell is the report's "Notification bell" section, oldest week first.
type Bell struct {
	Weeks    []BellWeek `json:"weeks"`
	MinUsers int        `json:"min_users"` // BellMinUsers
	// NeedsYouActed is the plan's "Needs you items acted on within 7 days" in
	// words (#1099): the weeks of NeedsYou, or NeedsYouNotMeasured when no
	// needs_you_listed event is in the weeks shown.
	NeedsYouActed string `json:"needs_you_acted"`
	// NeedsYou is the same figure per week, oldest first; nil when not measured.
	NeedsYou []NeedsYouWeek `json:"needs_you,omitempty"`
}

// NeedsYouWeek is one week of the Needs you figure (#1099).
type NeedsYouWeek struct {
	Week     string `json:"week"`
	NoEvents bool   `json:"no_events,omitempty"` // no event at all in the week: never a 0
	// NotYet: the 7-day follow window of the week's listings ends after the
	// report, so no share is given (it would read low).
	NotYet bool                    `json:"not_yet,omitempty"`
	Kinds  map[string]NeedsYouKind `json:"kinds,omitempty"` // per kind listed; absent: none listed
}

// NeedsYouKind is one kind of a week: people listed an item of it, and how
// many of them followed one of the same kind within NeedsYouWindow of their
// first listing in the week.
type NeedsYouKind struct {
	Listed   int      `json:"listed"`
	Acted    int      `json:"acted"`
	ActedPct *float64 `json:"acted_pct,omitempty"`
	Note     string   `json:"note,omitempty"` // TooFew under BellMinUsers listed people: no share
}

// BellWeek is one week of the bell.
type BellWeek struct {
	Week        string         `json:"week"`
	NoEvents    bool           `json:"no_events,omitempty"` // no event at all in the week: never a 0
	Active      int            `json:"active"`              // people with any accepted event
	Opened      int            `json:"opened"`              // … who opened the bell
	OpenedPct   *float64       `json:"opened_pct,omitempty"`
	Follows     map[string]int `json:"follows"`  // notification_followed per kind followed (a kind absent: none)
	Followed    int            `json:"followed"` // people who followed at least one item
	FollowedPct *float64       `json:"followed_pct,omitempty"`
	// ChangesSeen is account_change_notice_seen per change (#1077): changes to a
	// person's account made by someone else, seen in Active sessions. Empty: none.
	ChangesSeen map[string]int `json:"changes_seen,omitempty"`
	Note        string         `json:"note,omitempty"` // TooFew under BellMinUsers active people: no share
}

// buildBell is the section for the BellWeeksShown weeks ending with the one
// that starts at from; weeks are 7-day steps aligned on from.
func buildBell(past []Event, from time.Time) *Bell {
	const week = 7 * 24 * time.Hour
	b := &Bell{MinUsers: BellMinUsers, NeedsYouActed: NeedsYouNotMeasured}
	for k := BellWeeksShown - 1; k >= 0; k-- {
		ws := from.Add(-time.Duration(k) * week)
		b.Weeks = append(b.Weeks, bellWeek(past, ws, ws.Add(week)))
		b.NeedsYou = append(b.NeedsYou, needsYouWeek(past, ws, ws.Add(week), from.Add(week)))
	}
	if !anyListed(b.NeedsYou) {
		b.NeedsYou = nil
		return b
	}
	b.NeedsYouActed = needsYouText(b.NeedsYou)
	return b
}

func anyListed(weeks []NeedsYouWeek) bool {
	for _, w := range weeks {
		if len(w.Kinds) > 0 {
			return true
		}
	}
	return false
}

// needsYouWeek counts, per kind, the people with a needs_you_listed in
// [from, to) and those who followed the same kind within NeedsYouWindow of
// their first listing in the week. A week whose windows end after reportEnd
// is NotYet: counts of listed people only.
func needsYouWeek(past []Event, from, to, reportEnd time.Time) NeedsYouWeek {
	w := NeedsYouWeek{Week: weekLabel(from), NoEvents: !anyEventIn(past, from, to)}
	first := map[string]map[string]time.Time{} // kind → person → first listing in the week
	for _, e := range past {
		k, _ := e.Props["kind"].(string)
		if e.Name != "needs_you_listed" || e.TS.Before(from) || !e.TS.Before(to) || !slices.Contains(NeedsYouKinds, k) {
			continue
		}
		if first[k] == nil {
			first[k] = map[string]time.Time{}
		}
		if t, ok := first[k][e.UserID]; !ok || e.TS.Before(t) {
			first[k][e.UserID] = e.TS
		}
	}
	if len(first) == 0 {
		return w
	}
	w.NotYet = to.Add(NeedsYouWindow).After(reportEnd)
	w.Kinds = map[string]NeedsYouKind{}
	for k, people := range first {
		c := NeedsYouKind{Listed: len(people)}
		if !w.NotYet {
			c.Acted = actedWithin(past, k, people)
			if c.Listed < BellMinUsers {
				c.Note = TooFew
			} else {
				c.ActedPct = pct(c.Acted, c.Listed)
			}
		}
		w.Kinds[k] = c
	}
	return w
}

// actedWithin is how many of people (person → first listing) have a
// notification_followed of kind within NeedsYouWindow of their listing.
func actedWithin(past []Event, kind string, people map[string]time.Time) int {
	acted := map[string]bool{}
	for _, e := range past {
		t, listed := people[e.UserID]
		if !listed || e.Name != "notification_followed" || e.Props["kind"] != kind {
			continue
		}
		if !e.TS.Before(t) && !e.TS.After(t.Add(NeedsYouWindow)) {
			acted[e.UserID] = true
		}
	}
	return len(acted)
}

// needsYouText is the weeks in words ("2026-W43: survey 5 of 12 (42 %) acted
// on within 7 days; …"), with the association said once.
func needsYouText(weeks []NeedsYouWeek) string {
	var parts []string
	for _, w := range weeks {
		var kinds []string
		for _, k := range slices.Sorted(maps.Keys(w.Kinds)) {
			c := w.Kinds[k]
			switch {
			case w.NotYet:
				kinds = append(kinds, fmt.Sprintf("%s %d listed", k, c.Listed))
			case c.Note != "":
				kinds = append(kinds, fmt.Sprintf("%s %d of %d acted on within 7 days (%s: under %d people listed, counts only, no share)", k, c.Acted, c.Listed, c.Note, BellMinUsers))
			default:
				kinds = append(kinds, fmt.Sprintf("%s %d of %d (%s) acted on within 7 days", k, c.Acted, c.Listed, fmtPct(c.ActedPct)))
			}
		}
		switch {
		case len(kinds) == 0 && w.NoEvents:
			parts = append(parts, w.Week+": no events")
		case len(kinds) == 0:
			parts = append(parts, w.Week+": no item listed")
		case w.NotYet:
			parts = append(parts, w.Week+": not yet, its 7 days end after this report ("+strings.Join(kinds, ", ")+")")
		default:
			parts = append(parts, w.Week+": "+strings.Join(kinds, ", "))
		}
	}
	return "people listed a Needs you item (needs_you_listed) and how many followed the same kind within 7 days of their first listing in the week, by kind (" +
		NeedsYouAssociation + "): " + strings.Join(parts, "; ")
}

func bellWeek(past []Event, from, to time.Time) BellWeek {
	// Follows holds the kinds followed only: a kind absent was not followed.
	w := BellWeek{Week: weekLabel(from), Follows: map[string]int{}, ChangesSeen: map[string]int{}}
	active, opened, followed := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, e := range past {
		if e.TS.Before(from) || !e.TS.Before(to) {
			continue
		}
		active[e.UserID] = true
		switch e.Name {
		case "notifications_opened":
			opened[e.UserID] = true
		case "notification_followed":
			followed[e.UserID] = true
			inc(w.Follows, e.Props["kind"])
		case "account_change_notice_seen":
			inc(w.ChangesSeen, e.Props["change"])
		}
	}
	if len(active) == 0 {
		w.NoEvents = true
		return w
	}
	w.Active, w.Opened, w.Followed = len(active), len(opened), len(followed)
	if w.Active < BellMinUsers {
		w.Note = TooFew
		return w
	}
	w.OpenedPct = pct(w.Opened, w.Active)
	w.FollowedPct = pct(w.Followed, w.Active)
	return w
}

// Lines is the section in words, one line per week then the Needs you line:
// what cmd/usage prints and the report's Markdown lists.
func (b *Bell) Lines() []string {
	var out []string
	for _, w := range b.Weeks {
		if w.NoEvents {
			out = append(out, w.Week+": no events")
			continue
		}
		share := func(p *float64) string {
			if p == nil {
				return ""
			}
			return " (" + fmtPct(p) + ")"
		}
		line := fmt.Sprintf("%s: %d of %d active people opened the bell%s; %d followed at least one item%s; follows by kind: %s",
			w.Week, w.Opened, w.Active, share(w.OpenedPct), w.Followed, share(w.FollowedPct), followsText(w.Follows))
		if seen := followsText(w.ChangesSeen); seen != "none" {
			line += "; account changes seen in Active sessions: " + seen
		}
		if w.Note != "" {
			line += fmt.Sprintf(" (%s: under %d active people, counts only, no shares)", w.Note, b.MinUsers)
		}
		out = append(out, line)
	}
	return append(out, "Needs you items acted on within 7 days: "+b.NeedsYouActed)
}

// followsText is "kind n, …" for the kinds followed, in kind order, or "none".
func followsText(m map[string]int) string {
	var parts []string
	for _, k := range sortedKeys(m) {
		if m[k] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

// bellMarkdown is the section in the report.
func bellMarkdown(b *strings.Builder, bell *Bell) {
	fmt.Fprintf(b, "People who opened the bell (`notifications_opened`) and who followed an item (`notification_followed`, by `kind`), "+
		"and the account changes seen in Active sessions (`account_change_notice_seen`, by `change`, listed when there are some), "+
		"the report's week and the %d before it. Shares of the week's active people from %d of them; a week without events is \"no events\", never 0. "+
		"The last line is the share of Needs you items acted on within 7 days (`needs_you_listed`, #1099), by kind, from the same small base.\n\n",
		BellWeeksShown-1, bell.MinUsers)
	for _, l := range bell.Lines() {
		b.WriteString("- " + l + "\n")
	}
	b.WriteString("\n")
}
