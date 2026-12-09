package evidence

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/orders"
)

// Settings changes (#1026): every start journals a config_loaded line with
// the setting keys that changed since the previous one (#256). The weekly
// report, the track record, the trend and the evidence pack name the weeks
// whose settings changed, so results under two strategies are not read as
// one record. Keys only, never a value: a bot may run live.

// A week's settings status.
const (
	SettingsChanged     = "changed"      // a config_loaded line in the week changed a setting
	SettingsNoChange    = "no change"    // a line at or before the week, none in it changing a setting
	SettingsNotRecorded = "not recorded" // no config_loaded line at or before the week's end (or the journal was not read)
)

// SettingsCaveat stands under every table that joins weeks: a change splits
// the record.
const SettingsCaveat = "Figures across a settings change are not one strategy's record: read the weeks before and after it apart."

// SettingKey is a changed setting: its key and, when the catalogue names it,
// its title (config.Tunables); a fixed value has no title.
type SettingKey struct {
	Key   string `json:"key"`
	Title string `json:"title,omitempty"`
}

// SettingsChange is one start that changed the settings.
type SettingsChange struct {
	At      time.Time    `json:"at"`
	Day     string       `json:"day"` // UTC date
	Keys    []SettingKey `json:"keys"`
	Version string       `json:"version,omitempty"`
}

// SettingsWeek is a week's settings status, read from the journal.
type SettingsWeek struct {
	Status  string           `json:"status"`
	Source  string           `json:"source"`
	Note    string           `json:"note,omitempty"` // why not recorded, when the journal was not read
	Changes []SettingsChange `json:"changes"`
}

// SettingsInputs are the journal's config_loaded lines; Read false = the
// journal was not read (every week is then not recorded, Note says why).
type SettingsInputs struct {
	Records []orders.ConfigRecord
	Read    bool
	Source  string
	Note    string
}

// BuildSettingsWeek is the pure status of [from, to). A first record and a
// restart with the same settings are not changes.
func BuildSettingsWeek(in SettingsInputs, from, to time.Time) SettingsWeek {
	s := SettingsWeek{Status: SettingsNotRecorded, Source: in.Source, Changes: []SettingsChange{}}
	if !in.Read {
		s.Note = in.Note
		return s
	}
	recs := append([]orders.ConfigRecord(nil), in.Records...)
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].Timestamp.Before(recs[j].Timestamp) })
	seen := false
	for _, r := range recs {
		if !r.Timestamp.Before(to) {
			break
		}
		seen = true
		if r.Timestamp.Before(from) || r.First || r.Unchanged || len(r.Changes) == 0 {
			continue
		}
		s.Changes = append(s.Changes, SettingsChange{At: r.Timestamp.UTC(), Day: r.Timestamp.UTC().Format(time.DateOnly),
			Keys: settingKeys(r.Changes), Version: r.Version})
	}
	switch {
	case len(s.Changes) > 0:
		s.Status = SettingsChanged
	case seen:
		s.Status = SettingsNoChange
	}
	return s
}

// Line is the status in one line: "changed: 2026-11-29 gex_direction
// (Direction source), version v0.3.1", "no change" or "not recorded".
func (s SettingsWeek) Line() string {
	if s.Status == "" {
		return SettingsNotRecorded
	}
	if s.Status != SettingsChanged {
		return s.Status
	}
	parts := make([]string, len(s.Changes))
	for i, c := range s.Changes {
		keys := make([]string, len(c.Keys))
		for j, k := range c.Keys {
			keys[j] = k.Key
			if k.Title != "" {
				keys[j] += " (" + k.Title + ")"
			}
		}
		parts[i] = c.Day + " " + strings.Join(keys, ", ")
		if c.Version != "" {
			parts[i] += ", version " + c.Version
		}
	}
	return SettingsChanged + ": " + strings.Join(parts, "; ")
}

// settingKeys are the changes' keys, sorted, with their catalogue titles.
func settingKeys(changes []config.Change) []SettingKey {
	out := make([]SettingKey, 0, len(changes))
	for _, c := range changes {
		out = append(out, SettingKey{Key: c.Key, Title: SettingTitle(c.Key)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// SettingTitle is the catalogue's title of a config_loaded key: the entry of
// that key, else the titles of the entries under it ("dte_delta_matrix" →
// "Slot days to expiry / Slot entry delta"); "" for a fixed value.
func SettingTitle(key string) string {
	var titles []string
	for _, t := range config.Tunables() {
		if t.Key == key {
			return t.Title
		}
		if strings.HasPrefix(t.Key, key+"[") || strings.HasPrefix(t.Key, key+".") {
			titles = append(titles, t.Title)
		}
	}
	return strings.Join(titles, " / ")
}

// SettingValueIn is the value of key the bot ran over [from, to), from the
// config_loaded lines' settings: the one in force at from and every one a
// start in the week brought, in order ("bias → sma"); "" when no line is at
// or before to. Text only: for gex_direction (the direction scorecard).
func SettingValueIn(recs []orders.ConfigRecord, key string, from, to time.Time) string {
	recs = append([]orders.ConfigRecord(nil), recs...)
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].Timestamp.Before(recs[j].Timestamp) })
	var vals []string
	add := func(r orders.ConfigRecord) {
		v := fmt.Sprint(r.Settings[key])
		if r.Settings[key] == nil {
			v = "not recorded"
		}
		if len(vals) == 0 || vals[len(vals)-1] != v {
			vals = append(vals, v)
		}
	}
	var before *orders.ConfigRecord
	for i := range recs {
		r := recs[i]
		if !r.Timestamp.Before(to) {
			break
		}
		if r.Timestamp.Before(from) {
			before = &recs[i]
			continue
		}
		if before != nil {
			add(*before)
			before = nil
		}
		add(r)
	}
	if before != nil {
		add(*before)
	}
	return strings.Join(vals, " → ")
}

// ReadConfigRecords reads every config_loaded line of a journal, oldest
// first as written; an undecodable one is counted and skipped.
func ReadConfigRecords(path string) (recs []orders.ConfigRecord, bad int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("open journal %s: %w", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	marker := []byte(`"` + orders.EventConfig + `"`)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, marker) {
			continue
		}
		var r orders.ConfigRecord
		if json.Unmarshal(line, &r) != nil {
			bad++
			continue
		}
		if r.Event != orders.EventConfig {
			continue
		}
		recs = append(recs, r)
	}
	if err := sc.Err(); err != nil {
		return recs, bad, fmt.Errorf("read journal %s: %w", path, err)
	}
	return recs, bad, nil
}

// LoadSettings reads a journal's config_loaded lines for the settings
// status; a journal not read leaves every week not recorded, with why.
func LoadSettings(journal string, note func(string, ...any)) SettingsInputs {
	in := SettingsInputs{Source: journal + " (config_loaded lines)"}
	recs, bad, err := ReadConfigRecords(journal)
	if err != nil {
		note("settings changes not read: %v", err)
		in.Note = "journal not read"
		return in
	}
	if bad > 0 {
		note("journal: %d unreadable config_loaded lines skipped", bad)
	}
	in.Records, in.Read = recs, true
	return in
}

// WithSettings sets each row's settings status from the journal.
func WithSettings(rows []WeekRow, in SettingsInputs) []WeekRow {
	for i := range rows {
		s := BuildSettingsWeek(in, rows[i].From, rows[i].From.AddDate(0, 0, 7))
		rows[i].Settings, rows[i].SettingsChanged, rows[i].SettingsLine = s.Status, len(s.Changes), s.Line()
	}
	return rows
}

// settingsCounts counts the weeks whose status is known and those changed.
func settingsCounts(c *Counts, rows []WeekRow) {
	c.SettingsKnown, c.SettingsChangedWeeks = 0, nil
	for _, r := range rows {
		switch r.Settings {
		case SettingsChanged:
			c.SettingsKnown++
			c.SettingsChangedWeeks = append(c.SettingsChangedWeeks, r.Week)
		case SettingsNoChange:
			c.SettingsKnown++
		}
	}
}

// writeSettings is the weekly report's settings section: every change in
// the week, keys only.
func writeSettings(p func(string, ...any), s SettingsWeek) {
	src := s.Source
	if src == "" {
		src = "not read"
	}
	p("## Settings\n\nSource: %s. A first record or a restart with the same settings is no change.\n\n", src)
	switch s.Status {
	case SettingsChanged:
		p("**Settings changed %d time(s) this week** — the week's figures are not one strategy's record:\n\n", len(s.Changes))
		for _, c := range s.Changes {
			keys := make([]string, len(c.Keys))
			for i, k := range c.Keys {
				keys[i] = "`" + k.Key + "`"
				if k.Title != "" {
					keys[i] += " (" + k.Title + ")"
				}
			}
			p("- %s UTC: %s", c.At.Format("2006-01-02 15:04"), strings.Join(keys, ", "))
			if c.Version != "" {
				p(" · version %s", c.Version)
			}
			p("\n")
		}
		p("\n")
	case SettingsNoChange:
		p("No change this week.\n\n")
	default:
		p("%s: no config_loaded line at or before the week's end", SettingsNotRecorded)
		if s.Note != "" {
			p(" (%s)", s.Note)
		}
		p(" — whether the settings changed is unknown.\n\n")
	}
}

// settingsCell is a week row's settings cell.
func settingsCell(r WeekRow) string {
	switch r.Settings {
	case SettingsChanged:
		return fmt.Sprintf("settings changed: %d (%s)", r.SettingsChanged, strings.TrimPrefix(r.SettingsLine, SettingsChanged+": "))
	case SettingsNoChange:
		return SettingsNoChange
	}
	return SettingsNotRecorded
}
