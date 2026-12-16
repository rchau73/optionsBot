package usage

import (
	"fmt"
	"strings"
	"time"
)

// Notification bell (#1005, event-plan.md §11): do people open the bell and
// follow what it lists? From the two events the plan already collects for it
// (#447): notifications_opened and notification_followed (by kind), plus the
// account changes seen in Active sessions (account_change_notice_seen by
// change, #1077). Counts of
// people and follows, shares of the week's active people; never a user id, an
// item's text or an amount.

// BellWeeksShown is how many weeks the section lists: the report's week and
// the ones before it.
const BellWeeksShown = 4

// BellMinUsers: a week's shares are given from this many active people; under
// it the week shows counts only (the report's small-base rule).
const BellMinUsers = DropMinBase

// NeedsYouNotMeasured is why the share of "Needs you" items acted on within 7
// days (#447) is not in the report: the events say when the bell is opened and
// an item followed, never when an item appeared, so there is no base to divide by.
const NeedsYouNotMeasured = "not measured: no event says when a Needs you item appeared in the bell, " +
	"so the share acted on within 7 days has no base (adding one is a story of its own)"

// Bell is the report's "Notification bell" section, oldest week first.
type Bell struct {
	Weeks    []BellWeek `json:"weeks"`
	MinUsers int        `json:"min_users"` // BellMinUsers
	// NeedsYouActed is the plan's "Needs you items acted on within 7 days":
	// NeedsYouNotMeasured while no event says an item appeared.
	NeedsYouActed string `json:"needs_you_acted"`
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
	}
	return b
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
		"the report's week and the %d before it. Shares of the week's active people from %d of them; a week without events is \"no events\", never 0.\n\n",
		BellWeeksShown-1, bell.MinUsers)
	for _, l := range bell.Lines() {
		b.WriteString("- " + l + "\n")
	}
	b.WriteString("\n")
}
