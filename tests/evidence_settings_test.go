package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/evidence"
	"optionsbot/internal/orders"
)

// Settings changes in the evidence (#1026): the journal's config_loaded
// lines mark the weeks whose settings changed, in the weekly report, the
// track record, the trend and the pack; and the decided direction trial
// stops at its last week.

func setDay(d, h int) time.Time { return time.Date(2026, 10, d, h, 0, 0, 0, time.UTC) }

// setRecords are a journal's config_loaded lines: the first record on
// Oct 13 (W42) with bias, a plain restart on Oct 19 and a change to sma on
// Oct 20 (both W43). W41 has no line at or before it.
func setRecords() []orders.ConfigRecord {
	bias := map[string]any{"gex_direction": "bias", "repair_cooldown_hours": 72}
	sma := map[string]any{"gex_direction": "sma", "repair_cooldown_hours": 72}
	first := orders.NextConfigRecord(nil, bias, setDay(13, 8))
	restart := orders.NextConfigRecord(&first, bias, setDay(19, 8))
	change := orders.NextConfigRecord(&restart, sma, setDay(20, 9))
	change.Version = "v0.3.1"
	return []orders.ConfigRecord{first, restart, change}
}

func setInputs(recs []orders.ConfigRecord) evidence.SettingsInputs {
	return evidence.SettingsInputs{Records: recs, Read: true, Source: "data/btc/orders.log (config_loaded lines)"}
}

func setWeek(t *testing.T, in evidence.SettingsInputs, week string) evidence.SettingsWeek {
	t.Helper()
	w, err := evidence.ParseWeek(week)
	if err != nil {
		t.Fatal(err)
	}
	return evidence.BuildSettingsWeek(in, w.From, w.To)
}

// Scenario: a settings change is marked — a config_loaded line in a week
// changes gex_direction: the week names the day and the setting.
func TestSettings_AChangeIsMarked(t *testing.T) {
	t.Parallel()
	s := setWeek(t, setInputs(setRecords()), "2026-W43")
	if s.Status != evidence.SettingsChanged || len(s.Changes) != 1 {
		t.Fatalf("W43 %+v: want one change", s)
	}
	c := s.Changes[0]
	if c.Day != "2026-10-20" || len(c.Keys) != 1 || c.Keys[0].Key != "gex_direction" || c.Keys[0].Title != "Direction source" || c.Version != "v0.3.1" {
		t.Fatalf("change %+v: want 2026-10-20 gex_direction (Direction source) v0.3.1", c)
	}
	if want := "changed: 2026-10-20 gex_direction (Direction source), version v0.3.1"; s.Line() != want {
		t.Errorf("line %q, want %q", s.Line(), want)
	}
	// Keys only: no value of the setting reaches the report.
	data, _ := json.Marshal(s)
	if strings.Contains(string(data), "bias") || strings.Contains(string(data), `"sma"`) {
		t.Errorf("settings week carries a value: %s", data)
	}
	var b bytes.Buffer
	if err := evidence.WriteMarkdown(&b, evidence.Build(evidence.Inputs{Env: "stable", Bot: "btc", Window: mustWeek(t, "2026-W43"),
		Settings: setInputs(setRecords())})); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Settings", "**Settings changed 1 time(s) this week**", "2026-10-20 09:00 UTC: `gex_direction` (Direction source) · version v0.3.1"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("weekly report lacks %q", want)
		}
	}
}

// Scenario: a plain restart — only unchanged config_loaded lines in a week:
// the week shows no change. A first record is not a change either.
func TestSettings_APlainRestartIsNoChange(t *testing.T) {
	t.Parallel()
	recs := setRecords()[:2] // the first record (W42) and the restart (W43)
	for _, week := range []string{"2026-W42", "2026-W43", "2026-W44"} {
		if s := setWeek(t, setInputs(recs), week); s.Status != evidence.SettingsNoChange || len(s.Changes) != 0 || s.Line() != "no change" {
			t.Errorf("%s: %+v, want no change", week, s)
		}
	}
}

// Scenario: old journal — a week with no config_loaded line at or before it
// reads "not recorded", never "no change"; so does a journal not read.
func TestSettings_OldJournalIsNotRecorded(t *testing.T) {
	t.Parallel()
	if s := setWeek(t, setInputs(setRecords()), "2026-W41"); s.Status != evidence.SettingsNotRecorded {
		t.Errorf("W41 before the first line: %+v, want not recorded", s)
	}
	if s := setWeek(t, setInputs(nil), "2026-W43"); s.Status != evidence.SettingsNotRecorded {
		t.Errorf("no line at all: %+v, want not recorded", s)
	}
	s := setWeek(t, evidence.SettingsInputs{Note: "journal not read"}, "2026-W43")
	if s.Status != evidence.SettingsNotRecorded || s.Note != "journal not read" {
		t.Errorf("journal not read: %+v", s)
	}
	var b bytes.Buffer
	if err := evidence.WriteMarkdown(&b, evidence.Build(evidence.Inputs{Env: "stable", Bot: "btc", Window: mustWeek(t, "2026-W41"),
		Settings: setInputs(setRecords())})); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "not recorded: no config_loaded line at or before the week's end") || strings.Contains(b.String(), "No change this week") {
		t.Errorf("weekly report of an old journal:\n%s", b.String())
	}
}

func TestSettings_TitlesFromTheCatalogue(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]string{
		"gex_direction":    "Direction source",
		"dte_delta_matrix": "Slot days to expiry / Slot entry delta",
		"iv_source":        "", // not a tuned key: the key alone
	} {
		if got := evidence.SettingTitle(key); got != want {
			t.Errorf("SettingTitle(%q) = %q, want %q", key, got, want)
		}
	}
	// Diff's keys are top-level YAML keys: each has a title or is a fixed value.
	cfg, err := config.Load("../config_btc.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if evidence.SettingTitle("gex_direction") == "" || config.Effective(cfg)["gex_direction"] == nil {
		t.Error("gex_direction must be a config_loaded key with a title")
	}
}

// The track record, the trend and the pack carry the status per week from
// the journal, say under the table that a change splits the record, and
// count the weeks whose status is known.
func TestSettings_TrackRecordTrendAndPack(t *testing.T) {
	t.Parallel()
	pts := trackPoints()
	root := trackClone(t, pts, "2026-W41", "2026-W43")
	journal := evidence.BotPaths(root, root, "btc").Journal
	var b bytes.Buffer
	b.WriteString(`{"timestamp":"2026-10-12T00:00:00Z","event":"skip","reason":"gex_wait"}` + "\n")
	for _, r := range setRecords() {
		line, _ := json.Marshal(r)
		b.Write(append(line, '\n'))
	}
	b.WriteString(`{"event":"config_loaded","timestamp":` + "\n") // a torn line
	if err := os.MkdirAll(filepath.Dir(journal), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journal, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	var notes bytes.Buffer
	in := evidence.LoadTrack("stable", "btc", root, &notes)
	if !in.Settings.Read || len(in.Settings.Records) != 3 || !strings.Contains(notes.String(), "1 unreadable config_loaded lines skipped") {
		t.Fatalf("settings inputs %+v, notes %q", in.Settings, notes.String())
	}
	tr := evidence.BuildTrackRecord(in)
	want := map[string]string{"2026-W41": evidence.SettingsNotRecorded, "2026-W42": evidence.SettingsNoChange, "2026-W43": evidence.SettingsChanged}
	for _, r := range tr.Weeks {
		if r.Settings != want[r.Week] {
			t.Errorf("track %s: settings %q, want %q", r.Week, r.Settings, want[r.Week])
		}
	}
	if tr.Counts.SettingsKnown != 2 || strings.Join(tr.Counts.SettingsChangedWeeks, ",") != "2026-W43" {
		t.Errorf("counts %+v: want 2 known, changed in 2026-W43", tr.Counts)
	}
	var md bytes.Buffer
	if err := evidence.WriteTrackMarkdown(&md, tr); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"| Settings |", "| " + evidence.SettingsNotRecorded + " |", "| settings changed: 1 (2026-10-20 gex_direction (Direction source), version v0.3.1) |",
		"Status known for 2 of 3 weeks; changed in: 2026-W43", evidence.SettingsCaveat} {
		if !strings.Contains(md.String(), w) {
			t.Errorf("track record markdown lacks %q", w)
		}
	}
	// The week without a report (W42) still carries its settings status.
	if !regexp.MustCompile(`\| 2026-W42 \| not reported \|[ |]*no change \|`).MatchString(md.String()) {
		t.Errorf("W42 row:\n%s", md.String())
	}

	trend := evidence.WithTrendSettings(evidence.BuildTrend("stable", "btc", in.WeeklySource, in.Weekly, in.Unreadable), in.Settings)
	if len(trend.Weeks) != 3 || trend.Weeks[2].Settings != evidence.SettingsChanged || trend.Counts.SettingsKnown != 2 {
		t.Fatalf("trend weeks %+v counts %+v", trend.Weeks, trend.Counts)
	}
	md.Reset()
	if err := evidence.WriteTrendMarkdown(&md, trend); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md.String(), "settings changed: 1") || !strings.Contains(md.String(), evidence.SettingsCaveat) || strings.Contains(md.String(), "bias") {
		t.Errorf("trend markdown:\n%s", md.String())
	}

	pk := evidence.BuildPack(evidence.PackInputs{Env: "stable", Bot: "btc", Account: evidence.AccountLive, Track: &tr, TrackPath: "data/evidence/track-record/btc.json"})
	var sec *evidence.PackSection
	for i := range pk.Sections {
		if pk.Sections[i].Title == "Settings changes" {
			sec = &pk.Sections[i]
		}
	}
	if sec == nil || len(sec.Risks) != 1 || sec.Risks[0] != evidence.SettingsCaveat {
		t.Fatalf("pack has no settings section with the caveat: %+v", pk.Sections)
	}
	got := map[string]string{}
	for _, f := range sec.Figures {
		got[f.Name] = f.Display
	}
	if !strings.HasPrefix(got["Weeks with the settings status known"], "2 of 3") || got["Weeks whose settings changed"] != "1" ||
		!strings.Contains(got["2026-W43"], "gex_direction") {
		t.Errorf("pack settings figures %v", got)
	}
}

// The direction scorecard's live rows name the source the bot ran that week
// from its journal, never today's config (#1026).
func TestSettings_DirectionLiveRowNamesTheSourceItRan(t *testing.T) {
	t.Parallel()
	recs := setRecords()
	for week, want := range map[string]string{"2026-W41": "", "2026-W42": "bias", "2026-W43": "bias → sma", "2026-W44": "sma"} {
		w := mustWeek(t, week)
		if got := evidence.SettingValueIn(recs, "gex_direction", w.From, w.To); got != want {
			t.Errorf("%s: %q, want %q", week, got, want)
		}
	}
	in := dirInputs(t, evRecord(t))
	in.Envs[0].Direction, in.Envs[0].Ran = "sma", "bias" // today's config says sma; the journal says bias ran
	in.Envs[1].Ran = evidence.SettingsNotRecorded
	r := evidence.BuildDirection(in)
	if r.Live[0].Source != "bias" || r.Live[0].GapPP == nil {
		t.Errorf("stable live row %q (gap %v): want bias, compared with bias's replay", r.Live[0].Source, r.Live[0].GapPP)
	}
	if r.Live[1].Source != evidence.SettingsNotRecorded || r.Live[1].GapPP != nil {
		t.Errorf("mvp live row %q (gap %v): want not recorded and no gap", r.Live[1].Source, r.Live[1].GapPP)
	}
}

// The trial's last week and decision are defined once in Go and carried by
// evidence_week.py with the same values.
func TestSettings_DirectionTrialEnd(t *testing.T) {
	t.Parallel()
	if evidence.DirectionTrialEnded("2026-W48") || !evidence.DirectionTrialEnded("2026-W49") || evidence.DirectionTrialEnded("2026-11-30") {
		t.Error("DirectionTrialEnded: W48 is the last trial week")
	}
	src, err := os.ReadFile("../scripts/agents/evidence_week.py")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`TRIAL_LAST_WEEK = "` + evidence.DirectionTrialLastWeek + `"`,
		`TRIAL_DECISION = "` + evidence.DirectionTrialDecision + `"`,
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("evidence_week.py lacks %s", want)
		}
	}
	var b bytes.Buffer
	r := evidence.DirectionReport{Bot: "btc", Week: "2026-W49", From: mustWeek(t, "2026-W49").From, To: mustWeek(t, "2026-W49").To}
	if err := evidence.WriteDirectionMarkdown(&b, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), evidence.DirectionTrialDecision) {
		t.Errorf("a scorecard after the trial does not say it was decided:\n%s", b.String())
	}
}

func mustWeek(t *testing.T, week string) evidence.Window {
	t.Helper()
	w, err := evidence.ParseWeek(week)
	if err != nil {
		t.Fatal(err)
	}
	return w
}
