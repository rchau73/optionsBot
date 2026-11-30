package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

// "Why people left" (#947): the anonymous weekly count of exit reasons the
// monitor keeps when a person deletes their account
// (frontend/lib/analytics/exitCounter.js; surveys.md §3). The file holds
// (ISO week, reason_code) → count only: no user, session, name, text or time
// finer than the week. It outlives the deletion, unlike the events.

// ExitCountsFile is the counter file the monitor writes beside events.jsonl.
const ExitCountsFile = "exit_reasons.json"

// ExitShareMin is the fewest answers in a week before shares are shown;
// under it a week shows counts only.
const ExitShareMin = 5

// ExitWeeksShown is how many weeks the block lists: the report's week and
// the ones before it.
const ExitWeeksShown = 4

// ExitsOff is what the block says when the counter file does not exist.
const ExitsOff = "no exit-reason counter file: the count is off (EXIT_REASON_COUNTS, waiting for counsel's C4) or nobody has left with a reason yet"

// ExitsLeft is the report's "Why people left" block. Counts, and shares from
// ExitShareMin answers; a week without a count is NoEvents, never 0.
type ExitsLeft struct {
	File    string     `json:"file"`
	Missing bool       `json:"missing"`
	Error   string     `json:"error,omitempty"` // the file could not be read: no week is shown
	Weeks   []ExitWeek `json:"weeks,omitempty"` // oldest first
}

// ExitWeek is one ISO week of the counter.
type ExitWeek struct {
	Week     string       `json:"week"`
	NoEvents bool         `json:"no_events,omitempty"`
	Answers  int          `json:"answers"`
	TooFew   bool         `json:"too_few,omitempty"` // under ExitShareMin answers: no shares
	Reasons  []ExitReason `json:"reasons,omitempty"` // most first, ties by code
}

// ExitReason is one reason code's count in a week.
type ExitReason struct {
	Code     string   `json:"code"`
	Count    int      `json:"count"`
	SharePct *float64 `json:"share_pct,omitempty"`
}

// exitCounter is the file's shape.
type exitCounter struct {
	Weeks map[string]map[string]int `json:"weeks"`
}

// LoadExitCounts reads the counter file: week → code → count, with every code
// the exit question does not ask counted under "other" and counts under 1
// left out. A missing file is (nil, true, nil); an unreadable one an error.
func LoadExitCounts(path string) (map[string]map[string]int, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	var c exitCounter
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", path, err)
	}
	out := map[string]map[string]int{}
	for week, codes := range c.Weeks {
		for code, n := range codes {
			if n < 1 {
				continue
			}
			if !slices.Contains(exitCodes, code) {
				code = "other"
			}
			if out[week] == nil {
				out[week] = map[string]int{}
			}
			out[week][code] += n
		}
	}
	return out, false, nil
}

// BuildExitsLeft is the block for the `weeks` ISO weeks ending with the one
// that starts at from (a Monday), oldest first.
func BuildExitsLeft(counts map[string]map[string]int, file string, missing bool, from time.Time, weeks int) *ExitsLeft {
	e := &ExitsLeft{File: file, Missing: missing}
	if missing {
		return e
	}
	for k := weeks - 1; k >= 0; k-- {
		start := from.UTC().AddDate(0, 0, -7*k)
		y, n := start.ISOWeek()
		label := fmt.Sprintf("%d-W%02d", y, n)
		w := ExitWeek{Week: label}
		codes := counts[label]
		for _, c := range codes {
			w.Answers += c
		}
		if w.Answers == 0 {
			w.NoEvents = true
			e.Weeks = append(e.Weeks, w)
			continue
		}
		w.TooFew = w.Answers < ExitShareMin
		for code, c := range codes {
			r := ExitReason{Code: code, Count: c}
			if !w.TooFew {
				r.SharePct = pct(c, w.Answers)
			}
			w.Reasons = append(w.Reasons, r)
		}
		sort.Slice(w.Reasons, func(i, j int) bool {
			if w.Reasons[i].Count != w.Reasons[j].Count {
				return w.Reasons[i].Count > w.Reasons[j].Count
			}
			return w.Reasons[i].Code < w.Reasons[j].Code
		})
		e.Weeks = append(e.Weeks, w)
	}
	return e
}

// Lines is the block in words, one line per week: what cmd/usage prints and
// the report's Markdown lists.
func (e *ExitsLeft) Lines() []string {
	switch {
	case e.Error != "":
		return []string{"the exit-reason counter could not be read, so no week is shown: " + e.Error}
	case e.Missing:
		return []string{ExitsOff + "."}
	}
	var out []string
	for _, w := range e.Weeks {
		if w.NoEvents {
			out = append(out, w.Week+": no events")
			continue
		}
		parts := make([]string, 0, len(w.Reasons))
		for _, r := range w.Reasons {
			if r.SharePct != nil {
				parts = append(parts, fmt.Sprintf("%s %d (%s)", r.Code, r.Count, fmtPct(r.SharePct)))
			} else {
				parts = append(parts, fmt.Sprintf("%s %d", r.Code, r.Count))
			}
		}
		line := fmt.Sprintf("%s: %d answer(s) — %s", w.Week, w.Answers, strings.Join(parts, ", "))
		if w.TooFew {
			line += fmt.Sprintf(" (under %d answers: counts only, no shares)", ExitShareMin)
		}
		out = append(out, line)
	}
	return out
}

// exitsMarkdown is the block in the report.
func exitsMarkdown(b *strings.Builder, e *ExitsLeft) {
	fmt.Fprintf(b, "## Why people left (Q8)\n\nSource: `%s` — the anonymous weekly count of exit reasons kept when an account is deleted "+
		"(no user, session, name or text). Counts; shares only from %d answers in a week; a week without a count is \"no events\", never 0.\n\n",
		e.File, ExitShareMin)
	for _, l := range e.Lines() {
		b.WriteString("- " + l + "\n")
	}
	b.WriteString("\n")
}
