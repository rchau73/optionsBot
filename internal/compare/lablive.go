package compare

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"optionsbot/internal/evidence"
	"optionsbot/internal/orders"
)

// The live day of a recorded change, read from the bot's journal (#1050,
// epic E9): the bot journals the settings it loads at every start
// (config_loaded, #256), so the first start after the record that runs every
// changed key at its proposed value is the day the change went live — no one
// has to type it. The weekly usage run records that day in applied/<id>.live
// before the follow-up section (cmd/labfollow -all -detect-live); a day on
// file, set by hand or found earlier, is never overwritten. A change the
// journal later shows back at another value is reverted: it keeps its day and
// the follow-up's window ends when it went back (LabRevertAt). Keys only in
// any output, never a value or a name; nothing here writes a config or calls
// a bot or the exchange.

// The states of a record's live day.
const (
	LabLiveOn         = "live"               // every key holds the proposed value: the day is written
	LabLiveNotYet     = "not live yet"       // no start after the record runs any changed key at its value
	LabLivePartly     = "partly live"        // the latest start runs some keys at their value, not all
	LabLiveReverted   = "reverted"           // it went live, then a later start ran another value: the day is written
	LabLiveUnreadable = "journal unreadable" // the bot's journal cannot be read: nothing written
	LabLiveKept       = "day on file"        // applied/<id>.live already holds a day: kept
	LabLiveBadRecord  = "record unreadable"  // the record or its time cannot be read
)

// LabLive is what the journal says about one recorded change.
type LabLive struct {
	RunID   string   `json:"run_id"`
	Env     string   `json:"env,omitempty"` // the environment whose journal was read
	State   string   `json:"state"`
	Day     string   `json:"live_from,omitempty"` // YYYY-MM-DD: live, reverted, day on file
	EndedOn string   `json:"ended_on,omitempty"`  // YYYY-MM-DD: reverted
	OldKeys []string `json:"old_keys,omitempty"`  // partly live: the keys still at another value
	Written bool     `json:"written"`             // applied/<id>.live written by this run
	Text    string   `json:"text"`
}

// FindLabLive is the live day of rec in the journal's config_loaded lines:
// the UTC day of the first line at or after the record on which every changed
// key holds its proposed value. Pure.
func FindLabLive(rec AppliedRecord, recs []orders.ConfigRecord) LabLive {
	l := LabLive{RunID: rec.RunID}
	at, err := time.Parse(time.RFC3339, rec.RecordedAt)
	if err != nil || len(rec.Changes) == 0 {
		l.State, l.Text = LabLiveBadRecord, "record unreadable: no recorded time or no changed key"
		return l
	}
	recs = sortedConfigRecords(recs)
	var liveAt, endAt time.Time
	var last *orders.ConfigRecord
	for i := range recs {
		r := recs[i]
		if r.Timestamp.Before(at) {
			continue
		}
		last = &recs[i]
		old := oldKeys(rec, r.Settings)
		switch {
		case liveAt.IsZero() && len(old) == 0:
			liveAt = r.Timestamp
		case !liveAt.IsZero() && len(old) > 0:
			endAt = r.Timestamp
		}
		if !endAt.IsZero() {
			break
		}
	}
	switch {
	case !endAt.IsZero():
		l.State, l.Day, l.EndedOn = LabLiveReverted, dayText(liveAt), dayText(endAt)
		l.Text = fmt.Sprintf("reverted: live from %s, a start on %s ran another value; the day is kept and the follow-up ends then", l.Day, l.EndedOn)
	case !liveAt.IsZero():
		l.State, l.Day = LabLiveOn, dayText(liveAt)
		l.Text = "live from " + l.Day
	case last != nil && len(oldKeys(rec, last.Settings)) < len(rec.Changes):
		l.State, l.OldKeys = LabLivePartly, oldKeys(rec, last.Settings)
		l.Text = "partly live: the bot's latest start still runs another value for " + strings.Join(l.OldKeys, ", ") + "; no day written"
	default:
		l.State, l.Text = LabLiveNotYet, "not live yet: no start since the record runs the proposed values; no day written"
	}
	return l
}

// LabRevertAt is when a change live from liveFrom went back: the first
// config_loaded line after one holding every proposed value (at or after
// liveFrom) that does not. ok is false when the journal shows no revert. Pure.
func LabRevertAt(rec AppliedRecord, recs []orders.ConfigRecord, liveFrom time.Time) (time.Time, bool) {
	held := false
	for _, r := range sortedConfigRecords(recs) {
		if r.Timestamp.Before(utcDay(liveFrom)) {
			continue
		}
		switch old := oldKeys(rec, r.Settings); {
		case len(old) == 0:
			held = true
		case held:
			return r.Timestamp, true
		}
	}
	return time.Time{}, false
}

func sortedConfigRecords(recs []orders.ConfigRecord) []orders.ConfigRecord {
	out := append([]orders.ConfigRecord(nil), recs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out
}

func dayText(t time.Time) string { return utcDay(t).Format(time.DateOnly) }

// oldKeys are the record's keys the settings do not hold at the proposed
// value (a key missing from the settings is not held), in the record's order.
func oldKeys(rec AppliedRecord, settings map[string]any) []string {
	var out []string
	for _, c := range rec.Changes {
		if !settingHolds(settings, c.Key, c.New) {
			out = append(out, c.Key)
		}
	}
	return out
}

// settingHolds says whether every value of key in a config_loaded line's
// settings equals want; "[]" in the key is every element of that list
// ("dte_delta_matrix[].deltas[]"), as cmd/compare's -set reads it.
func settingHolds(settings map[string]any, key string, want any) bool {
	leaves := settingLeaves(settings, key)
	if len(leaves) == 0 {
		return false
	}
	for _, v := range leaves {
		if !sameSetting(v, want) {
			return false
		}
	}
	return true
}

// settingLeaves are the values of key in settings: the longest dotted prefix
// that is a settings key (nested maps are flattened there, lists are not),
// then the rest walked through the list's elements.
func settingLeaves(settings map[string]any, key string) []any {
	segs := strings.Split(key, ".")
	for i := len(segs); i >= 1; i-- {
		base, each := strings.CutSuffix(strings.Join(segs[:i], "."), "[]")
		if v, ok := settings[base]; ok {
			return walkLeaves(v, each, segs[i:])
		}
	}
	return nil
}

func walkLeaves(v any, each bool, rest []string) []any {
	if each {
		list, ok := v.([]any)
		if !ok {
			return nil
		}
		var out []any
		for _, e := range list {
			out = append(out, walkLeaves(e, false, rest)...)
		}
		return out
	}
	if len(rest) == 0 {
		return []any{v}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	name, nextEach := strings.CutSuffix(rest[0], "[]")
	sub, ok := m[name]
	if !ok {
		return nil
	}
	return walkLeaves(sub, nextEach, rest[1:])
}

// sameSetting says whether a journaled value equals a recorded one: the
// record's text is read as YAML ("0.002" is 0.002), numbers compare within
// rounding.
func sameSetting(got, want any) bool {
	if s, ok := want.(string); ok {
		if parsed, err := recordValue(s); err == nil {
			want = parsed
		}
	}
	g, gok := toFloat(got)
	w, wok := toFloat(want)
	if gok && wok {
		return math.Abs(g-w) <= 1e-9*math.Max(1, math.Abs(w))
	}
	if got == nil || want == nil {
		return false
	}
	return fmt.Sprint(got) == fmt.Sprint(want)
}

// AppliedIDs are the run ids with a recorded change (applied/<id>.json), sorted.
func AppliedIDs(compareDir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(compareDir, "applied"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && runIDRe.MatchString(id) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

// LabEnvName is the environment a clone's journal belongs to: the clone's
// folder name (…/optionsBot-env/mvp → "mvp").
func LabEnvName(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		return filepath.Base(root)
	}
	return filepath.Base(abs)
}

// DetectLabLive finds the live day of every recorded change under
// o.CompareDir from the journal of its bot under o.Root (the clone whose lab
// queue holds the record, env its name) and writes applied/<id>.live for a
// change live or reverted. A day already on file is kept; not live yet, partly
// live, an unreadable journal and an unreadable record write nothing. An
// error is the applied folder itself unreadable.
func DetectLabLive(o LabFollowOptions, env string, now time.Time) ([]LabLive, error) {
	ids, err := AppliedIDs(o.CompareDir)
	if err != nil {
		return nil, err
	}
	journals := map[string][]orders.ConfigRecord{}
	journalErr := map[string]error{}
	out := []LabLive{}
	for _, id := range ids {
		l := LabLive{RunID: id, Env: env}
		if day, ok, err := ReadLiveFrom(o.CompareDir, id); ok || err != nil {
			l.State, l.Day, l.Text = LabLiveKept, dayText(day), "live day on file, kept"
			if err != nil {
				l.Day, l.Text = "", "live day on file cannot be read, kept as it is"
			}
			out = append(out, l)
			continue
		}
		rec, err := ReadAppliedRecord(o.CompareDir, id)
		if err != nil {
			l.State, l.Text = LabLiveBadRecord, "record unreadable; no day written"
			out = append(out, l)
			continue
		}
		journal := o.Journal
		if journal == "" {
			bot := strings.ToLower(rec.Account.Underlying)
			journal = evidence.BotPaths(o.Root, o.Root, bot).Journal
		}
		if _, read := journals[journal]; !read && journalErr[journal] == nil {
			recs, _, err := evidence.ReadConfigRecords(journal)
			journals[journal], journalErr[journal] = recs, err
		}
		if journalErr[journal] != nil {
			l.State, l.Text = LabLiveUnreadable, "journal unreadable: the bot's config_loaded lines cannot be read; no day written"
			out = append(out, l)
			continue
		}
		found := FindLabLive(rec, journals[journal])
		found.Env = env
		if found.Day != "" {
			day, _ := ParseLiveFrom(found.Day)
			if err := CheckLiveFrom(rec, day, now); err != nil {
				found.State, found.Day, found.EndedOn, found.Text = LabLiveNotYet, "", "", "not live yet: "+err.Error()+"; no day written"
			} else if err := RecordLiveFrom(o.CompareDir, id, day); err != nil {
				return out, fmt.Errorf("keep the live day of run %s: %w", id, err)
			} else {
				found.Written = true
			}
		}
		out = append(out, found)
	}
	return out, nil
}

// LabLiveMarkdown is the live days found, one line each, with the
// environment the day came from.
func LabLiveMarkdown(lives []LabLive) string {
	if len(lives) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Live days read from the bots' journals (config_loaded lines):\n\n")
	for _, l := range lives {
		env := ""
		if l.Env != "" {
			env = " (" + l.Env + ")"
		}
		written := ""
		if l.Written {
			written = "; day written"
		}
		fmt.Fprintf(&b, "- run %s%s: %s%s\n", l.RunID, env, l.Text, written)
	}
	return b.String()
}
