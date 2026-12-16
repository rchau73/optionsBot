package evidence

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"optionsbot/internal/orders"
)

// Hedge only (#1061): a bot switched to hedge only (#1059) runs the futures
// hedge's perpetual and sells no options. Its weeks say nothing about the
// strangle engine, so the weekly report marks them, the replay vs live gap
// and its trend leave them out (the replay would sell strangles the live bot
// never held) and the twelve-week scoreboard does not count them — listing
// each one with the reason, never dropping it silently.
//
// The intervals come from the journal's hedge_mode_changed lines: the
// options_off field of lines written since #1061, else the detail texts the
// strategy writes ("hedge only ON by", "hedge only OFF by", "hedge only
// ends"). Any hedge_mode_changed line with the hedge switched off ends hedge
// only too: it cannot run without the hedge.

// A week's hedge-only status.
const (
	HedgeOnlyWhole       = "whole week"   // hedge only from the week's start to its end
	HedgeOnlyPart        = "part"         // hedge only for part of the week
	HedgeOnlyNo          = "no"           // the journal was read: no hedge-only time
	HedgeOnlyNotRecorded = "not recorded" // the journal was not read: unknown, never "no"
)

// HedgeOnlyNotComparable is why a week with hedge-only time has no replay vs
// live gap: the replay sells strangles the live bot did not hold.
const HedgeOnlyNotComparable = "hedge only ran this week (%s): the live bot sold no options for that time, so the replay's strangles are not comparable"

// HedgeOnlyNotEngine is why the scoreboard does not count such a week.
const HedgeOnlyNotEngine = "hedge only (%s): the bot held no strangles for that time, so the week says nothing about the engine"

// The journal's detail texts of hedge-only switches written before the
// options_off field (internal/strategy/futureshedge.go).
const (
	hedgeOnlyOnDetail   = "hedge only ON by"
	hedgeOnlyOffDetail  = "hedge only OFF by"
	hedgeOnlyEndsDetail = "hedge only ends"
)

// HedgeOnlySwitch is one journal line that switched hedge only on or off.
type HedgeOnlySwitch struct {
	At time.Time
	On bool
}

// HedgeOnlyInterval is one stretch of hedge only inside a week.
type HedgeOnlyInterval struct {
	From  time.Time `json:"from"`
	To    time.Time `json:"to"` // exclusive
	Hours float64   `json:"hours"`
}

// HedgeOnlyWeek is a week's hedge-only status, read from the journal.
type HedgeOnlyWeek struct {
	Status    string              `json:"status"` // whole week | part | no | not recorded ("" = a report before #1061)
	Hours     float64             `json:"hours"`
	Source    string              `json:"source"`
	Note      string              `json:"note,omitempty"` // why not recorded
	Intervals []HedgeOnlyInterval `json:"intervals"`
}

// HedgeOnlyInputs are the journal's hedge-only switches; Read false = the
// journal was not read (every week is then not recorded, Note says why).
type HedgeOnlyInputs struct {
	Switches []HedgeOnlySwitch
	Read     bool
	Source   string
	Note     string
}

// Any is whether the week had hedge-only time: it is then no engine week.
func (h HedgeOnlyWeek) Any() bool {
	return h.Status == HedgeOnlyWhole || h.Status == HedgeOnlyPart
}

// Text is the status alone: "whole week", "part (12.5 h)", "no", "not
// recorded", or "not measured" for a report written before it.
func (h HedgeOnlyWeek) Text() string {
	switch h.Status {
	case "":
		return NotMeasured
	case HedgeOnlyPart:
		return fmt.Sprintf("%s (%s)", HedgeOnlyPart, hoursText(h.Hours))
	}
	return h.Status
}

// Line is the weekly report's line: "hedge only: whole week".
func (h HedgeOnlyWeek) Line() string { return "hedge only: " + h.Text() }

// HedgeOnlySwitchOf reads one hedge_mode_changed line: whether it switched
// hedge only, and to what. The options_off field wins; an older line is read
// from its detail; the hedge switched off always ends hedge only.
func HedgeOnlySwitchOf(r orders.HedgeRecord) (on, ok bool) {
	if r.Event != orders.EventHedge || r.Change != orders.HedgeModeChanged {
		return false, false
	}
	switch {
	case r.OptionsOff != nil:
		return *r.OptionsOff, true
	case r.Enabled != nil && !*r.Enabled:
		return false, true // no hedge, no hedge only (the line says "hedge only ends" when it was on)
	case strings.HasPrefix(r.Detail, hedgeOnlyOnDetail):
		return true, true
	case strings.HasPrefix(r.Detail, hedgeOnlyOffDetail), strings.Contains(r.Detail, hedgeOnlyEndsDetail):
		return false, true
	}
	return false, false
}

// HedgeOnlyIntervals are the stretches of hedge only inside [from, to),
// oldest first. A stretch switched on before from carries into the week; one
// never switched off runs to the week's end. Pure.
func HedgeOnlyIntervals(switches []HedgeOnlySwitch, from, to time.Time) []HedgeOnlyInterval {
	sw := append([]HedgeOnlySwitch(nil), switches...)
	sort.SliceStable(sw, func(i, j int) bool { return sw[i].At.Before(sw[j].At) })
	out := []HedgeOnlyInterval{}
	on, since := false, time.Time{}
	add := func(a, b time.Time) {
		if a.Before(from) {
			a = from
		}
		if b.After(to) {
			b = to
		}
		if a.Before(b) {
			out = append(out, HedgeOnlyInterval{From: a.UTC(), To: b.UTC(), Hours: b.Sub(a).Hours()})
		}
	}
	for _, s := range sw {
		if !s.At.Before(to) {
			break
		}
		switch {
		case s.On && !on:
			on, since = true, s.At
		case !s.On && on:
			add(since, s.At)
			on = false
		}
	}
	if on {
		add(since, to)
	}
	return out
}

// BuildHedgeOnlyWeek is the pure status of [from, to).
func BuildHedgeOnlyWeek(in HedgeOnlyInputs, from, to time.Time) HedgeOnlyWeek {
	h := HedgeOnlyWeek{Status: HedgeOnlyNotRecorded, Source: in.Source, Intervals: []HedgeOnlyInterval{}}
	if !in.Read {
		h.Note = in.Note
		return h
	}
	h.Intervals = HedgeOnlyIntervals(in.Switches, from, to)
	for _, iv := range h.Intervals {
		h.Hours += iv.Hours
	}
	switch {
	case h.Hours <= 0:
		h.Status = HedgeOnlyNo
	case len(h.Intervals) == 1 && !h.Intervals[0].From.After(from) && !h.Intervals[0].To.Before(to):
		h.Status = HedgeOnlyWhole
	default:
		h.Status = HedgeOnlyPart
	}
	return h
}

// ReadHedgeOnlySwitches reads a journal's hedge-only switches, oldest first
// as written; an undecodable hedge line is counted and skipped.
func ReadHedgeOnlySwitches(path string) (out []HedgeOnlySwitch, bad int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("open journal %s: %w", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	marker := `"` + orders.HedgeModeChanged + `"`
	for sc.Scan() {
		line := sc.Bytes()
		if !strings.Contains(string(line), marker) {
			continue
		}
		var r orders.HedgeRecord
		if json.Unmarshal(line, &r) != nil {
			bad++
			continue
		}
		if on, ok := HedgeOnlySwitchOf(r); ok {
			out = append(out, HedgeOnlySwitch{At: r.Timestamp, On: on})
		}
	}
	if err := sc.Err(); err != nil {
		return out, bad, fmt.Errorf("read journal %s: %w", path, err)
	}
	return out, bad, nil
}

// LoadHedgeOnly reads a journal's hedge-only switches; a journal not read
// leaves every week not recorded, with why.
func LoadHedgeOnly(journal string, note func(string, ...any)) HedgeOnlyInputs {
	in := HedgeOnlyInputs{Source: journal + " (hedge_mode_changed lines)"}
	sw, bad, err := ReadHedgeOnlySwitches(journal)
	if err != nil {
		note("hedge-only switches not read: %v", err)
		in.Note = "journal not read"
		return in
	}
	if bad > 0 {
		note("journal: %d unreadable hedge_mode_changed lines skipped", bad)
	}
	in.Switches, in.Read = sw, true
	return in
}

// writeHedgeOnly is the weekly report's line near the headline.
func writeHedgeOnly(p func(string, ...any), h HedgeOnlyWeek) {
	src := h.Source
	if src == "" {
		src = "not read"
	}
	p("**%s**", h.Line())
	switch {
	case h.Any():
		var spans []string
		for _, iv := range h.Intervals {
			spans = append(spans, fmt.Sprintf("%s → %s UTC", iv.From.Format("2006-01-02 15:04"), iv.To.Format("2006-01-02 15:04")))
		}
		p(" — %s. The bot sold no options for that time: replay vs live is not comparable and the twelve-week scoreboard does not count the week; the live results below are shown in full.", strings.Join(spans, "; "))
	case h.Status == HedgeOnlyNotRecorded && h.Note != "":
		p(" (%s) — whether the bot ran hedge only is unknown.", h.Note)
	}
	p(" Source: %s.\n\n", src)
}

// hedgeOnlyCell is a week row's hedge-only cell.
func hedgeOnlyCell(r WeekRow) string {
	if r.HedgeOnly == "" {
		return NotMeasured
	}
	return r.HedgeOnly
}
