package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/account"
	"optionsbot/internal/api"
	"optionsbot/internal/history"
)

// The P&L history is trimmed on disk to the retention at every start (#1084).

const trimRetention = 366 * 24 * time.Hour

var trimNow = time.Date(2027, 12, 15, 18, 0, 0, 0, time.UTC)

// trimLine is one history line as RecordPnL writes it, with a balance.
func trimLine(t *testing.T, at time.Time, total, equity float64) string {
	t.Helper()
	e, lim, ok := equity, 20.0, true
	b, err := json.Marshal(history.Point{T: at, Realised: total, Total: total, Spot: 90000, RealisedUSD: total * 90000, TotalUSD: total * 90000,
		IMLimitPct: &lim, EntriesAllowed: &ok, MarginBalance: &e, Equity: &e, Unit: "BTC"})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// trimFixture returns the lines of a history: three days older than the
// retention with three lines each (the last written first on day 2, so "last"
// means latest in time, not in the file), and 40 days inside it, one line
// every 6 hours — the retained lines are returned apart.
func trimFixture(t *testing.T) (old, retained []string, oldLast []string) {
	t.Helper()
	cutoff := trimNow.Add(-trimRetention)
	for d := 3; d >= 1; d-- {
		day := cutoff.AddDate(0, 0, -d).Truncate(24 * time.Hour)
		lines := []string{
			trimLine(t, day.Add(1*time.Hour), float64(d), 1),
			trimLine(t, day.Add(5*time.Hour), float64(d)+0.1, 1.1),
			trimLine(t, day.Add(23*time.Hour), float64(d)+0.2, 1.2), // the day's last
		}
		if d == 2 {
			lines[1], lines[2] = lines[2], lines[1]
		}
		old = append(old, lines...)
		if d == 2 {
			oldLast = append(oldLast, lines[1])
		} else {
			oldLast = append(oldLast, lines[2])
		}
	}
	for i := 160; i > 0; i-- {
		at := trimNow.Add(-time.Duration(i) * 6 * time.Hour)
		retained = append(retained, trimLine(t, at, 0.001*float64(160-i), 1+0.0001*float64(160-i)))
	}
	return old, retained, oldLast
}

func writeLines(t *testing.T, path string, lines []string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func trimRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Scenario: a start on a file with lines older than the retention leaves a
// file without them (one line per older UTC day, its last); the next start
// reads the smaller file and leaves it alone.
func TestHistoryTrim_StartDropsLinesOlderThanRetention(t *testing.T) {
	old, retained, oldLast := trimFixture(t)
	path := filepath.Join(t.TempDir(), "pnl_history.jsonl")
	writeLines(t, path, append(append([]string{}, old...), retained...))

	h, err := history.Open(path, trimRetention, trimNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(h.Points(trimNow.Add(-10*trimRetention), trimNow)); got != len(retained) {
		t.Errorf("points in memory %d, want the %d retained", got, len(retained))
	}
	h.Close()

	want := strings.Join(append(append([]string{}, oldLast...), retained...), "\n") + "\n"
	if got := trimRead(t, path); got != want {
		t.Fatalf("trimmed file:\n%s\nwant:\n%s", got, want)
	}
	if _, err := os.Stat(history.TrimTempPath(path)); !os.IsNotExist(err) {
		t.Errorf("temp file left behind: %v", err)
	}

	// The next start: nothing older than a day's single line → no rewrite.
	res, err := history.TrimFile(path, trimRetention, trimNow.Add(time.Minute))
	if err != nil || res.Trimmed || res.LinesBefore != len(oldLast)+len(retained) || res.LinesAfter != res.LinesBefore {
		t.Errorf("second trim = %+v, %v; want untouched with %d lines", res, err, len(oldLast)+len(retained))
	}
	h, err = history.Open(path, trimRetention, trimNow.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	h.Close()
	if got := trimRead(t, path); got != want {
		t.Error("second start rewrote the file")
	}
}

// Scenario: the trim counts what it did; unreadable lines go with a rewrite.
func TestHistoryTrim_ResultAndUnreadableLines(t *testing.T) {
	old, retained, oldLast := trimFixture(t)
	path := filepath.Join(t.TempDir(), "pnl.jsonl")
	lines := append(append(append([]string{}, old...), "not json"), retained...)
	writeLines(t, path, lines)

	res, err := history.TrimFile(path, trimRetention, trimNow)
	if err != nil {
		t.Fatal(err)
	}
	want := history.TrimResult{Trimmed: true, LinesBefore: len(lines), LinesAfter: len(oldLast) + len(retained), OlderDaysKept: 3, UnreadableLeft: 1}
	if res != want {
		t.Errorf("result %+v, want %+v", res, want)
	}
	if strings.Contains(trimRead(t, path), "not json") {
		t.Error("unreadable line kept")
	}
}

// Scenario: nothing to trim — a missing file, a file inside the retention,
// and older lines already one per day are all left as they are.
func TestHistoryTrim_NothingToTrim(t *testing.T) {
	dir := t.TempDir()
	if res, err := history.TrimFile(filepath.Join(dir, "missing.jsonl"), trimRetention, trimNow); err != nil || res.Trimmed {
		t.Errorf("missing file: %+v, %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "missing.jsonl")); !os.IsNotExist(err) {
		t.Error("trim created the missing file")
	}

	_, retained, oldLast := trimFixture(t)
	for name, lines := range map[string][]string{
		"recent":     retained,
		"daily-old":  append(append([]string{}, oldLast...), retained...),
		"torn-tail":  append(append([]string{}, retained...), `{"t":"2027-12-15T12:0`),
		"empty-file": {},
	} {
		path := filepath.Join(dir, name+".jsonl")
		writeLines(t, path, lines)
		before := trimRead(t, path)
		info, _ := os.Stat(path)
		if res, err := history.TrimFile(path, trimRetention, trimNow); err != nil || res.Trimmed {
			t.Errorf("%s: %+v, %v", name, res, err)
		}
		after, _ := os.Stat(path)
		if trimRead(t, path) != before || !os.SameFile(info, after) {
			t.Errorf("%s: file rewritten", name)
		}
	}
}

// Scenario: a crash between the temp write and the rename leaves the
// original intact — the temp file is present, the original unchanged, and
// the next start loads fine (and trims, replacing the stale temp file).
func TestHistoryTrim_CrashBeforeRenameLeavesOriginal(t *testing.T) {
	old, retained, oldLast := trimFixture(t)
	path := filepath.Join(t.TempDir(), "pnl_history.jsonl")
	full := append(append([]string{}, old...), retained...)
	writeLines(t, path, full)
	original := trimRead(t, path)
	// What a crash after the temp write leaves: a half-written temp file.
	if err := os.WriteFile(history.TrimTempPath(path), []byte(oldLast[0]+"\n{\"t\":\"20"), 0o644); err != nil {
		t.Fatal(err)
	}
	if trimRead(t, path) != original {
		t.Fatal("original changed")
	}

	h, err := history.Open(path, trimRetention, trimNow)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if got := len(h.Points(trimNow.Add(-trimRetention), trimNow)); got != len(retained) {
		t.Errorf("loaded %d points, want %d", got, len(retained))
	}
	if _, err := os.Stat(history.TrimTempPath(path)); !os.IsNotExist(err) {
		t.Errorf("stale temp file still there: %v", err)
	}
	if got := strings.Count(trimRead(t, path), "\n"); got != len(oldLast)+len(retained) {
		t.Errorf("file has %d lines after the start, want %d", got, len(oldLast)+len(retained))
	}
}

// Scenario: a trim that cannot complete leaves the original file as it was
// and the start still loads it.
func TestHistoryTrim_FailedTrimKeepsOriginalAndLoads(t *testing.T) {
	old, retained, _ := trimFixture(t)
	path := filepath.Join(t.TempDir(), "pnl_history.jsonl")
	writeLines(t, path, append(append([]string{}, old...), retained...))
	original := trimRead(t, path)
	// The temp path is a non-empty directory: it can be neither removed nor written.
	tmp := history.TrimTempPath(path)
	if err := os.MkdirAll(filepath.Join(tmp, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := history.TrimFile(path, trimRetention, trimNow); err == nil {
		t.Error("want an error")
	}
	h, err := history.Open(path, trimRetention, trimNow)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if trimRead(t, path) != original {
		t.Error("original changed by a failed trim")
	}
	if got := len(h.Points(trimNow.Add(-trimRetention), trimNow)); got != len(retained) {
		t.Errorf("loaded %d points, want %d", got, len(retained))
	}
}

// Scenario: /api/balance and /api/performance return the same for the
// retained window — built, as their handlers do, from a store opened on the
// trimmed file and from one opened on only the retained lines (the golden).
func TestHistoryTrim_BalanceAndPerformanceUnchanged(t *testing.T) {
	old, retained, _ := trimFixture(t)
	dir := t.TempDir()
	trimmedPath, goldenPath := filepath.Join(dir, "full.jsonl"), filepath.Join(dir, "golden.jsonl")
	writeLines(t, trimmedPath, append(append([]string{}, old...), retained...))
	writeLines(t, goldenPath, retained)

	trimmed, err := history.Open(trimmedPath, trimRetention, trimNow)
	if err != nil {
		t.Fatal(err)
	}
	defer trimmed.Close()
	golden, err := history.Open(goldenPath, trimRetention, trimNow)
	if err != nil {
		t.Fatal(err)
	}
	defer golden.Close()

	asJSON := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	views := func(s *history.Store) map[string]string {
		out := map[string]string{}
		pts := s.Points(trimNow.Add(-account.TransferLookback), trimNow)
		out["balance"] = asJSON(api.BuildBalance(api.BalanceInput{Unit: "BTC", Points: pts, Spot: 90000, USDPer: 90000}, trimNow))
		for _, rng := range []string{"7d", "30d"} {
			d := api.PerformanceRanges[rng]
			out["performance "+rng] = asJSON(api.BuildPerformance(s.Points(trimNow.Add(-d), trimNow), trimNow.Add(-d), trimNow, rng, "testnet", "BTC"))
		}
		all := s.Points(time.Time{}, trimNow)
		out["performance all"] = asJSON(api.BuildPerformance(all, all[0].T, trimNow, "all", "testnet", "BTC"))
		return out
	}
	got, want := views(trimmed), views(golden)
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s differs after the trim:\n got %s\nwant %s", k, got[k], w)
		}
		if !bytes.Contains([]byte(w), []byte(`"unit":"BTC"`)) {
			t.Errorf("%s: golden looks empty: %s", k, w)
		}
	}
	if len(want) != 4 {
		t.Errorf("views %d, want 4", len(want))
	}
}
