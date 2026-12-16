package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/compare"
	"optionsbot/internal/orders"
)

// A lab change's live day read from the bot's journal (#1050): one test per
// scenario of the ticket, on the record of tests/testdata/lab_applied_record.json
// (backtest.slippage_pct 0.001 → "0.002", recorded 2026-11-05 09:12 UTC).

// labLiveLine is a config_loaded line at `at` with the given settings.
func labLiveLine(at time.Time, settings map[string]any) orders.ConfigRecord {
	return orders.ConfigRecord{Timestamp: at, Event: orders.EventConfig, Fingerprint: fmt.Sprint(settings), Settings: settings}
}

func labLiveRecord(t *testing.T) compare.AppliedRecord {
	t.Helper()
	var rec compare.AppliedRecord
	if err := json.Unmarshal(mustRead(t, filepath.Join("testdata", "lab_applied_record.json")), &rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

// writeLabJournal writes the BTC journal of root: the lines, plus a fill line
// the reader must skip.
func writeLabJournal(t *testing.T, root string, lines ...orders.ConfigRecord) {
	t.Helper()
	dir := filepath.Join(root, "data", "btc")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString(`{"event":"fill","timestamp":"2026-11-06T00:00:00Z"}` + "\n")
	for _, l := range lines {
		raw, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(append(raw, '\n'))
	}
	if err := os.WriteFile(filepath.Join(dir, "orders.log"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

var (
	labOld = map[string]any{"backtest.slippage_pct": 0.001, "max_mm_pct": 50.0}
	labNew = map[string]any{"backtest.slippage_pct": 0.002, "max_mm_pct": 50.0}
)

// Scenario: the change is live — the live day is recorded and the follow-up lists the run.
func TestLabLive_TheChangeIsLive(t *testing.T) {
	rec := labLiveRecord(t)
	recs := []orders.ConfigRecord{
		labLiveLine(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), labNew), // before the record: not counted
		labLiveLine(time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC), labOld),
		labLiveLine(time.Date(2026, 11, 10, 3, 0, 0, 0, time.UTC), labNew),
		labLiveLine(time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC), labNew), // a restart
	}
	if l := compare.FindLabLive(rec, recs); l.State != compare.LabLiveOn || l.Day != "2026-11-10" || l.EndedOn != "" {
		t.Fatalf("FindLabLive = %+v", l)
	}

	compareDir, root := labFollowDirs(t, labFollowHistory())
	writeLabJournal(t, root, recs...)
	out, code := runLabFollow(t, "-all", "-detect-live", "-env", "mvp", "-compare", compareDir, "-root", root)
	for _, want := range []string{"## Lab follow-up", "- run " + labFollowID + " (mvp): live from 2026-11-10; day written", "### Run " + labFollowID, "Live from 2026-11-10"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("exit %d, lacks %q:\n%s", code, want, out)
		}
	}
	if got := string(mustRead(t, compare.LiveFromPath(compareDir, labFollowID))); got != "2026-11-10\n" {
		t.Errorf(".live = %q", got)
	}
	// Keys only: no value, name or token in the output.
	stdout := out[:strings.LastIndex(out, "\ntime=")+1]
	for _, banned := range []string{"maria", "0.002", "0.001", "aaaaaaaa"} {
		if strings.Contains(stdout, banned) {
			t.Errorf("output carries %q:\n%s", banned, stdout)
		}
	}
	// The environment defaults to the clone's folder name.
	if got := compare.LabEnvName(filepath.Join(root, "envs", "stable")); got != "stable" {
		t.Errorf("LabEnvName = %q", got)
	}
}

// Scenario: not merged — no such line: nothing is written and the report says not live yet.
func TestLabLive_NotMerged(t *testing.T) {
	rec := labLiveRecord(t)
	for name, recs := range map[string][]orders.ConfigRecord{
		"no line":         nil,
		"only old values": {labLiveLine(time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), labOld)},
		"new only before": {labLiveLine(time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC), labNew)},
	} {
		if l := compare.FindLabLive(rec, recs); l.State != compare.LabLiveNotYet || l.Day != "" || !strings.Contains(l.Text, "not live yet") {
			t.Errorf("%s: %+v", name, l)
		}
	}
	compareDir, root := labFollowDirs(t, labFollowHistory())
	writeLabJournal(t, root, labLiveLine(time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), labOld))
	out, code := runLabFollow(t, "-all", "-detect-live", "-compare", compareDir, "-root", root)
	if code != 0 || !strings.Contains(out, "not live yet") || !strings.Contains(out, compare.LabNoFollowUps) {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if _, err := os.Stat(compare.LiveFromPath(compareDir, labFollowID)); !os.IsNotExist(err) {
		t.Errorf("a .live file was written: %v", err)
	}
}

// Scenario: only some keys — nothing is written and the report names the keys still old.
func TestLabLive_OnlySomeKeys(t *testing.T) {
	rec := labLiveRecord(t)
	rec.Changes = append(rec.Changes, rec.Changes[0])
	rec.Changes[1].Key, rec.Changes[1].New = "max_mm_pct", 60.0
	recs := []orders.ConfigRecord{labLiveLine(time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC), labNew)}
	l := compare.FindLabLive(rec, recs)
	if l.State != compare.LabLivePartly || l.Day != "" || fmt.Sprint(l.OldKeys) != "[max_mm_pct]" ||
		!strings.Contains(l.Text, "max_mm_pct") || strings.Contains(l.Text, "backtest.slippage_pct") || strings.Contains(l.Text, "60") {
		t.Errorf("FindLabLive = %+v", l)
	}

	compareDir, root := labFollowDirs(t, labFollowHistory())
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(compareDir, "applied", labFollowID+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	writeLabJournal(t, root, recs...)
	lives, err := compare.DetectLabLive(compare.LabFollowOptions{CompareDir: compareDir, Root: root}, "mvp", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(lives) != 1 || lives[0].State != compare.LabLivePartly || lives[0].Written {
		t.Fatalf("DetectLabLive = %+v %v", lives, err)
	}
	if _, err := os.Stat(compare.LiveFromPath(compareDir, labFollowID)); !os.IsNotExist(err) {
		t.Errorf("a .live file was written: %v", err)
	}
}

// Scenario: date set by hand — it is kept.
func TestLabLive_DateSetByHand(t *testing.T) {
	compareDir, root := labFollowDirs(t, labFollowHistory())
	writeLabJournal(t, root, labLiveLine(time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), labNew))
	if err := compare.RecordLiveFrom(compareDir, labFollowID, labFollowLive); err != nil {
		t.Fatal(err)
	}
	lives, err := compare.DetectLabLive(compare.LabFollowOptions{CompareDir: compareDir, Root: root}, "mvp", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(lives) != 1 || lives[0].State != compare.LabLiveKept || lives[0].Day != "2026-11-10" || lives[0].Written {
		t.Fatalf("DetectLabLive = %+v %v", lives, err)
	}
	if got := string(mustRead(t, compare.LiveFromPath(compareDir, labFollowID))); got != "2026-11-10\n" {
		t.Errorf(".live = %q, the day set by hand must stay", got)
	}
}

// Scenario: reverted — the follow-up window ends on the revert day and says so.
func TestLabLive_Reverted(t *testing.T) {
	rec := labLiveRecord(t)
	revert := labFollowLive.Add(3*24*time.Hour + 6*time.Hour) // 2026-11-13 06:00
	recs := []orders.ConfigRecord{
		labLiveLine(time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), labNew),
		labLiveLine(revert, labOld),
		labLiveLine(revert.Add(48*time.Hour), labNew), // back again later: the first revert ends the window
	}
	l := compare.FindLabLive(rec, recs)
	if l.State != compare.LabLiveReverted || l.Day != "2026-11-10" || l.EndedOn != "2026-11-13" {
		t.Fatalf("FindLabLive = %+v", l)
	}
	if at, ok := compare.LabRevertAt(rec, recs, labFollowLive); !ok || !at.Equal(revert) {
		t.Fatalf("LabRevertAt = %v %v", at, ok)
	}
	// A day set by hand before the first line holding the values is not a revert.
	if _, ok := compare.LabRevertAt(rec, recs[1:2], labFollowLive); ok {
		t.Error("old values with no line holding the new ones is no revert")
	}

	compareDir, root := labFollowDirs(t, labFollowHistory())
	writeLabJournal(t, root, recs...)
	lives, err := compare.DetectLabLive(compare.LabFollowOptions{CompareDir: compareDir, Root: root}, "mvp", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(lives) != 1 || !lives[0].Written || lives[0].State != compare.LabLiveReverted {
		t.Fatalf("DetectLabLive = %+v %v", lives, err)
	}
	f := labFollow(t, compareDir, root, labFollowLive.AddDate(0, 0, 8), nil)
	if f.EndedOn != "2026-11-13" || !f.To.Equal(revert) || f.Days != 4 || f.State != compare.LabFollowCompared {
		t.Fatalf("follow-up ended %q to %v days %d state %q", f.EndedOn, f.To, f.Days, f.State)
	}
	if fig := labFigure(t, f, "Return"); fig.Backtested == nil || *fig.Backtested != 0.29 { // 2 % × 4 / 28
		t.Errorf("backtested return over the 4 days run: %v", fig.Backtested)
	}
	if md := compare.LabFollowMarkdown(f); !strings.Contains(md, "the change was reverted on 2026-11-13, so the window ends then") {
		t.Errorf("markdown:\n%s", md)
	}
}

// Journal unreadable — reported in words, nothing written.
func TestLabLive_JournalUnreadable(t *testing.T) {
	compareDir, root := labFollowDirs(t, labFollowHistory()) // no orders.log
	lives, err := compare.DetectLabLive(compare.LabFollowOptions{CompareDir: compareDir, Root: root}, "mvp", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(lives) != 1 || lives[0].State != compare.LabLiveUnreadable || lives[0].Written {
		t.Fatalf("DetectLabLive = %+v %v", lives, err)
	}
	if md := compare.LabLiveMarkdown(lives); !strings.Contains(md, "journal unreadable") || !strings.Contains(md, "(mvp)") {
		t.Errorf("markdown:\n%s", md)
	}
	if _, err := os.Stat(compare.LiveFromPath(compareDir, labFollowID)); !os.IsNotExist(err) {
		t.Errorf("a .live file was written: %v", err)
	}
}

// "[]" keys hold when every element holds the value; values compare as numbers.
func TestLabLive_ListKeysAndNumbers(t *testing.T) {
	rec := labLiveRecord(t)
	rec.Changes[0].Key, rec.Changes[0].New = "dte_delta_matrix[].deltas[]", "0.12"
	at := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	matrix := func(d ...any) map[string]any {
		return map[string]any{"dte_delta_matrix": []any{
			map[string]any{"dte": 7.0, "deltas": []any{d[0]}},
			map[string]any{"dte": 14.0, "deltas": []any{d[1], d[2]}},
		}}
	}
	if l := compare.FindLabLive(rec, []orders.ConfigRecord{labLiveLine(at, matrix(0.12, 0.12, 0.10))}); l.State != compare.LabLiveNotYet {
		t.Errorf("one element old: the key is not held: %+v", l)
	}
	if l := compare.FindLabLive(rec, []orders.ConfigRecord{labLiveLine(at, matrix(0.12, 0.12, 0.12))}); l.State != compare.LabLiveOn {
		t.Errorf("every element: %+v", l)
	}
	rec.Changes[0].Key, rec.Changes[0].New = "gex_direction", "sma"
	if l := compare.FindLabLive(rec, []orders.ConfigRecord{labLiveLine(at, map[string]any{"gex_direction": "sma"})}); l.State != compare.LabLiveOn {
		t.Errorf("a word: %+v", l)
	}
	if l := compare.FindLabLive(rec, []orders.ConfigRecord{labLiveLine(at, map[string]any{"other": 1.0})}); l.State != compare.LabLiveNotYet {
		t.Errorf("a key not journaled: %+v", l)
	}
}

// cmd/labstats counts recorded, live and followed changes.
func TestLabLive_StatsCounts(t *testing.T) {
	compareDir, _ := labFollowDirs(t, nil)
	for _, id := range []string{"20261106T000000Z", "20261120T000000Z"} {
		raw := strings.Replace(string(mustRead(t, filepath.Join("testdata", "lab_applied_record.json"))), labFollowID, id, 1)
		if err := os.WriteFile(filepath.Join(compareDir, "applied", id+".json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := compare.RecordLiveFrom(compareDir, labFollowID, labFollowLive); err != nil { // window over
		t.Fatal(err)
	}
	if err := compare.RecordLiveFrom(compareDir, "20261120T000000Z", time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)); err != nil { // not over
		t.Fatal(err)
	}
	files, err := compare.ReadLabUsage(compareDir)
	if err != nil {
		t.Fatal(err)
	}
	s := compare.ComputeLabStats(files, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 28)
	if s.ChangesRecorded != 3 || s.ChangesLive != 2 || s.ChangesFollowed != 1 || s.FollowedPct != 33.3 {
		t.Fatalf("counts %d %d %d %v", s.ChangesRecorded, s.ChangesLive, s.ChangesFollowed, s.FollowedPct)
	}
	if md := compare.LabStatsMarkdown(s); !strings.Contains(md, "3 recorded, 2 live, 1 followed over a whole 7-day window (33.3 % of recorded") {
		t.Errorf("markdown:\n%s", md)
	}
}
