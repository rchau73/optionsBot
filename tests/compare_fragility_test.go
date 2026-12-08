package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/compare"
)

// #1017: the fragility check of every changed setting of a lab run. Each
// number setting is checked on its own; a setting that is not a number, or
// whose check ran out of time, is listed as not checked with the reason.
// The inputs carry a small backtest CSV (cmpCSV) and no recorded book, so
// each neighbour's backtest runs and its replay is noted "not run" — cheap,
// and the shape is what these tests pin (the figures are
// TestCompareNeighbours_*). A setting with no figures to compare is not
// checked (TestFragility_NoFiguresToCompare).

// fragilityInputs loads config_btc.yaml against a copy with sets applied,
// with ten days of backtest data around a three-day window.
func fragilityInputs(t *testing.T, sets ...string) compare.Inputs {
	t.Helper()
	return fragilityInputsCSV(t, cmpCSV(t, 10), sets...)
}

// fragilityInputsCSV is fragilityInputs with the backtest CSV given ("" = none).
func fragilityInputsCSV(t *testing.T, csv string, sets ...string) compare.Inputs {
	t.Helper()
	t.Setenv("DERIBIT_ENV", "testnet")
	var parsed []compare.Setting
	for _, s := range sets {
		one, err := compare.ParseSetting(s)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, one)
	}
	tmp, err := compare.WriteWith("../config_btc.yaml", parsed)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(tmp) })
	in, err := compare.Load(compare.Paths{Base: "../config_btc.yaml", Proposed: tmp, CSV: csv}, cmpStart.AddDate(0, 0, 3), cmpStart.AddDate(0, 0, 5), 1, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// fragilityReport runs the plan into a report and writes it as cmd/compare does.
func fragilityReport(t *testing.T, in compare.Inputs, keys []string, deadline time.Time, now func() time.Time) (compare.Report, string) {
	t.Helper()
	r := compare.Run(in)
	r.SetFragility(compare.RunFragility(in, r, compare.PlanFragility(in.Proposed, keys), deadline, compare.LabNeighboursTimeout, now))
	_, js, err := compare.Write(r, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return r, js
}

func notCheckedKeys(r compare.Report) map[string]compare.NotChecked {
	out := map[string]compare.NotChecked{}
	for _, nc := range r.NeighboursNotChecked {
		out[nc.Key] = nc
	}
	return out
}

func intIs(p *int, want int) bool { return p != nil && *p == want }

// Scenario: two numbers changed — the report holds a fragility check for
// each: the first in `neighbours` (older readers), the second in
// `neighbours_more`; report.md has a section for each.
func TestFragility_TwoNumbersChanged(t *testing.T) {
	in := fragilityInputs(t, "stop_loss_multiplier=2.5", "gamma_flip_buffer_sd=1.2")
	r, js := fragilityReport(t, in, []string{"stop_loss_multiplier", "gamma_flip_buffer_sd", "stop_loss_multiplier"}, time.Time{}, time.Now)
	var keys []string
	for _, nb := range r.FragilityChecks() {
		keys = append(keys, nb.Key)
		if len(nb.Rows) != 5 {
			t.Errorf("%s: rows %+v", nb.Key, nb.Rows)
		}
		for _, row := range nb.Rows {
			if row.Skipped == "" && !row.Backtest.Ran {
				t.Errorf("%s %v: a checked setting's backtest must have run: %+v", nb.Key, row.Value, row)
			}
		}
	}
	if strings.Join(keys, ",") != "stop_loss_multiplier,gamma_flip_buffer_sd" || len(r.NeighboursNotChecked) != 0 {
		t.Fatalf("checked %v (a key asked twice runs once), not checked %+v", keys, r.NeighboursNotChecked)
	}
	if r.Neighbours == nil || r.Neighbours.Key != "stop_loss_multiplier" || len(r.NeighboursMore) != 1 {
		t.Errorf("the first check stays in neighbours, the rest in neighbours_more: %+v / %+v", r.Neighbours, r.NeighboursMore)
	}
	md := neighboursMarkdown(t, r)
	for _, w := range []string{"## Neighbours of `stop_loss_multiplier` (fragility)", "## Neighbours of `gamma_flip_buffer_sd` (fragility)"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown lacks %q", w)
		}
	}
	if strings.Contains(md, "Fragility not checked") {
		t.Error("nothing was left unchecked")
	}
	if c, m := compare.FragilityCounts(js); !intIs(c, 2) || !intIs(m, 0) {
		t.Errorf("counts %v %v, want 2 checked, 0 missed", c, m)
	}
	lines := strings.Join(compare.FragilityLines(&r), "\n")
	for _, w := range []string{"`stop_loss_multiplier`: no fragile spot", "`gamma_flip_buffer_sd`: no fragile spot"} {
		if !strings.Contains(lines, w) {
			t.Errorf("labpr lines lack %q:\n%s", w, lines)
		}
	}
}

// Scenario: a setting that cannot be checked — a choice beside a number:
// the number is checked, the choice listed as not checked with the reason,
// and it does not count against "every changed number checked".
func TestFragility_SettingThatCannotBeChecked(t *testing.T) {
	in := fragilityInputs(t, `gex_direction="bias"`, "stop_loss_multiplier=2.5")
	r, js := fragilityReport(t, in, []string{"gex_direction", "stop_loss_multiplier", "no_such_key"}, time.Time{}, time.Now)
	if len(r.FragilityChecks()) != 1 || r.Neighbours.Key != "stop_loss_multiplier" {
		t.Fatalf("checks %+v", r.FragilityChecks())
	}
	nc := notCheckedKeys(r)
	if g := nc["gex_direction"]; g.Number || g.Reason != "a choice setting has no neighbours, only numbers do" || g.Title == "" {
		t.Errorf("the choice: %+v", g)
	}
	if k := nc["no_such_key"]; k.Number || !strings.Contains(k.Reason, "not a setting of the catalogue") {
		t.Errorf("an unknown key: %+v", k)
	}
	md := neighboursMarkdown(t, r)
	if !strings.Contains(md, "## Fragility not checked") || !strings.Contains(md, "- `gex_direction`: a choice setting has no neighbours, only numbers do.") {
		t.Errorf("markdown must name the choice with its reason:\n%s", md)
	}
	if c, m := compare.FragilityCounts(js); !intIs(c, 1) || !intIs(m, 0) {
		t.Errorf("counts %v %v, want 1 checked, 0 numbers missed", c, m)
	}
	risks := strings.Join(compare.CandidateRisks(&r), "\n")
	if !strings.Contains(risks, "gex_direction not checked for fragility: a choice setting") {
		t.Errorf("risks must name it:\n%s", risks)
	}
}

// Scenario: the check runs out of time — the report is written whole, the
// settings not finished read as not checked, never as no sharp change.
func TestFragility_RunsOutOfTime(t *testing.T) {
	in := fragilityInputs(t, "stop_loss_multiplier=2.5", "gamma_flip_buffer_sd=1.2")
	deadline := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	// The clock is before the deadline for the first setting's four
	// neighbours, past it from then on.
	calls := 0
	now := func() time.Time {
		calls++
		if calls <= 4 {
			return deadline.Add(-time.Minute)
		}
		return deadline.Add(time.Second)
	}
	r, js := fragilityReport(t, in, []string{"stop_loss_multiplier", "gamma_flip_buffer_sd"}, deadline, now)
	if len(r.FragilityChecks()) != 1 || r.Neighbours.Key != "stop_loss_multiplier" {
		t.Fatalf("the first setting finished in time: %+v", r.FragilityChecks())
	}
	g := notCheckedKeys(r)["gamma_flip_buffer_sd"]
	if !g.Number || g.Reason != compare.NotFinishedReason(compare.LabNeighboursTimeout) || !strings.Contains(g.Reason, "not checked") {
		t.Errorf("the unfinished setting: %+v", g)
	}
	md := neighboursMarkdown(t, r)
	if strings.Contains(md, "Neighbours of `gamma_flip_buffer_sd`") || !strings.Contains(md, "- `gamma_flip_buffer_sd`: the check did not finish") {
		t.Errorf("an unfinished check has no table, only its reason:\n%s", md)
	}
	if c, m := compare.FragilityCounts(js); !intIs(c, 1) || !intIs(m, 1) {
		t.Errorf("counts %v %v, want 1 checked, 1 missed", c, m)
	}
	lines := strings.Join(compare.FragilityLines(&r), "\n")
	if !strings.Contains(lines, "`gamma_flip_buffer_sd` not checked: the check did not finish") || strings.Contains(lines, "`gamma_flip_buffer_sd`: no fragile spot") {
		t.Errorf("labpr lines:\n%s", lines)
	}

	// Past the deadline from the start: nothing checked, the report still whole.
	r, _ = fragilityReport(t, in, []string{"stop_loss_multiplier"}, deadline, func() time.Time { return deadline.Add(time.Hour) })
	if r.Neighbours != nil || len(r.NeighboursNotChecked) != 1 || len(r.Diffs) == 0 {
		t.Errorf("out of time at once: %+v / %+v", r.Neighbours, r.NeighboursNotChecked)
	}
}

// A "[]" key moves every element together when they hold one value (as -set
// wrote them); elements with different values are not checked, with the reason.
func TestFragility_EveryElementKey(t *testing.T) {
	in := fragilityInputs(t, "dte_delta_matrix[].deltas[0]=0.17")
	r, _ := fragilityReport(t, in, []string{"dte_delta_matrix[].deltas[0]", "dte_delta_matrix[].dte"}, time.Time{}, time.Now)
	if len(r.FragilityChecks()) != 1 {
		t.Fatalf("checks %+v, not checked %+v", r.FragilityChecks(), r.NeighboursNotChecked)
	}
	nb := *r.Neighbours
	if nb.Key != "dte_delta_matrix[].deltas[0]" || nb.Proposed != 0.17 || nb.Title != "Slot entry delta" {
		t.Errorf("plan %+v", nb)
	}
	tried := 0
	for _, row := range nb.Rows {
		// Every element moves: 0.136 keeps the 0.10 drift threshold within 75 % of each slot's delta.
		if row.Skipped != "" && !strings.HasPrefix(row.Skipped, "refused by Validate") {
			t.Errorf("%v: %+v", row.Value, row)
		}
		if row.StepPct != 0 && row.Skipped == "" {
			tried++
			if !row.Backtest.Ran {
				t.Errorf("%v must have loaded and run its backtest: %+v", row.Value, row)
			}
		}
	}
	// Every element moved through -set's "[]": at least the +10/+20 % values load.
	if tried == 0 {
		t.Errorf("no moved value loaded, so the [] key was not moved: %+v", nb.Rows)
	}
	dte := notCheckedKeys(r)["dte_delta_matrix[].dte"]
	if !dte.Number || !strings.Contains(dte.Reason, "its elements hold different values (25, 50)") {
		t.Errorf("elements with different values: %+v", dte)
	}
}

// A number setting none of whose neighbours could be tried (0 ± 10/20 %
// rounds to 0 every time) is not checked, with the reason — never "checked,
// no fragile spot" — and counts against every changed number checked.
func TestFragility_NoNeighbourTried(t *testing.T) {
	in := fragilityInputs(t, "delta_drift_threshold=0", "stop_loss_multiplier=2.5")
	r, js := fragilityReport(t, in, []string{"delta_drift_threshold", "stop_loss_multiplier"}, time.Time{}, time.Now)
	for _, nb := range r.FragilityChecks() {
		if nb.Key == "delta_drift_threshold" {
			t.Fatalf("a setting with no neighbour run is listed as checked: %+v", nb)
		}
	}
	d := notCheckedKeys(r)["delta_drift_threshold"]
	if !d.Number || d.Reason != compare.NoNeighbourReason || d.Title == "" {
		t.Errorf("not checked: %+v", d)
	}
	if c, m := compare.FragilityCounts(js); !intIs(c, 1) || !intIs(m, 1) {
		t.Errorf("counts %v %v, want 1 checked, 1 missed", c, m)
	}
	lines := strings.Join(compare.FragilityLines(&r), "\n")
	if !strings.Contains(lines, "`delta_drift_threshold` not checked: no value 10 % or 20 % away") || strings.Contains(lines, "`delta_drift_threshold`: no fragile spot") {
		t.Errorf("labpr lines:\n%s", lines)
	}
}

// A number setting whose neighbours were tried but gave no figures to
// compare — no backtest data and no recorded book, or every run failing (a
// CSV with no day in the window) — is not checked, with the reason, never
// "checked, no fragile spot", and counts against every changed number checked.
func TestFragility_NoFiguresToCompare(t *testing.T) {
	cases := map[string]string{
		"no data":         "",
		"every run fails": cmpCSV(t, 2), // days 0–1; the window is days 3–5
	}
	for name, csv := range cases {
		t.Run(name, func(t *testing.T) {
			in := fragilityInputsCSV(t, csv, "stop_loss_multiplier=2.5", "gamma_flip_buffer_sd=1.2")
			r, js := fragilityReport(t, in, []string{"stop_loss_multiplier", "gamma_flip_buffer_sd"}, time.Time{}, time.Now)
			if checks := r.FragilityChecks(); len(checks) != 0 {
				t.Fatalf("a setting with no figures to compare is listed as checked: %+v", checks)
			}
			nc := notCheckedKeys(r)
			for _, key := range []string{"stop_loss_multiplier", "gamma_flip_buffer_sd"} {
				if d := nc[key]; !d.Number || d.Reason != compare.NoFiguresReason || d.Title == "" {
					t.Errorf("%s: %+v", key, d)
				}
			}
			if c, m := compare.FragilityCounts(js); !intIs(c, 0) || !intIs(m, 2) {
				t.Errorf("counts %v %v, want 0 checked, 2 missed", c, m)
			}
			lines := strings.Join(compare.FragilityLines(&r), "\n")
			if !strings.Contains(lines, "`stop_loss_multiplier` not checked: no backtest or replay figures") || strings.Contains(lines, "no fragile spot") {
				t.Errorf("labpr lines:\n%s", lines)
			}
		})
	}
}

// The time limit reads in words, as the monitor guide says it, not as Go's 20m0s.
func TestFragility_TimeLimitInWords(t *testing.T) {
	for limit, want := range map[time.Duration]string{
		compare.LabNeighboursTimeout: "within its 20-minute time limit",
		90 * time.Second:             "within its 90-second time limit",
		2 * time.Hour:                "within its 2-hour time limit",
	} {
		if got := compare.NotFinishedReason(limit); !strings.Contains(got, want) {
			t.Errorf("%v: %q lacks %q", limit, got, want)
		}
	}
}

// Metric: cmd/labstats reports the share of done runs with every changed
// number checked, over the runs that changed a number; runs recorded before
// the count are counted apart.
func TestFragility_StatsShareEveryNumberChecked(t *testing.T) {
	dir := labStatsDir(t,
		labStatsReq{n: 1, requester: "ana", status: compare.StatusDone, minutes: 10, runID: "20261116T081000Z"},
		labStatsReq{n: 2, requester: "ana", status: compare.StatusDone, minutes: 10, runID: "20261116T082000Z"},
		labStatsReq{n: 3, requester: "ana", status: compare.StatusDone, minutes: 10, runID: "20261116T083000Z"},
		labStatsReq{n: 4, requester: "ana", status: compare.StatusDone, minutes: 10, runID: "20261116T084000Z"},
	)
	path := filepath.Join(dir, "requests")
	reqs, _, err := compare.ReadLabRequests(path)
	if err != nil {
		t.Fatal(err)
	}
	// Every number checked; one ran out of time; no number changed (a choice
	// only: counted in neither); the 4th has no count (before #1017).
	for i, pair := range [][2]int{{2, 0}, {1, 1}, {0, 0}} {
		r := reqs[i]
		c, m := pair[0], pair[1]
		r.FragilityChecked, r.FragilityMissed = &c, &m
		if err := compare.SaveLabRequest(path, r); err != nil {
			t.Fatal(err)
		}
	}
	s, md, js := labStatsRun(t, dir)
	if s.FragilityRuns != 2 || s.FullFragility != 1 || s.FullFragilityPct != 50 || s.FragilityUnknown != 1 {
		t.Fatalf("runs %d, full %d (%v %%), unknown %d; want 2, 1 (50 %%), 1", s.FragilityRuns, s.FullFragility, s.FullFragilityPct, s.FragilityUnknown)
	}
	if !strings.Contains(md, "| Done runs with every changed number checked for fragility | 1 of 2 (50 %) |") || !strings.Contains(js, `"full_fragility_pct":50`) {
		t.Errorf("markdown or JSON lacks the share:\n%s\n%s", md, js)
	}
	judged := false
	for _, tg := range s.Targets {
		if strings.Contains(tg.Name, "fragility") {
			judged = tg.Met != nil && !*tg.Met
		}
		if strings.Contains(tg.Name, "median time") && tg.Want != "<= 30 min" {
			t.Errorf("the median stays against its 30-minute target: %+v", tg)
		}
	}
	if !judged {
		t.Errorf("the fragility target (%v %%) is not judged as not met at 50 %%: %+v", compare.LabTargetFullFragilityPct, s.Targets)
	}
}

// The runner copies the counts into the done record; the run stays done
// with a setting left unchecked.
func TestFragility_RunnerRecordsCounts(t *testing.T) {
	o, _ := labQueue(t, labReqID)
	const runID = "20261105T010000Z"
	report := `{"underlying":"BTC","neighbours":{"key":"gamma_flip_buffer_sd","cliffs":[]},` +
		`"neighbours_not_checked":[{"key":"roi_take_profit","number":true,"reason":"the check did not finish"},{"key":"gex_direction","number":false,"reason":"a choice"}]}`
	run := func(_ context.Context, args []string) (string, error) {
		dir := filepath.Join(o.OutDir, runID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte(report), 0o644); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(dir, "report.md") + ", " + filepath.Join(dir, "report.json") + "\n", nil
	}
	if _, err := compare.RunLabQueue(context.Background(), o, func() time.Time { return labNow }, run, nil); err != nil {
		t.Fatal(err)
	}
	r := labRequest(t, o, labReqID)
	if r.Status != compare.StatusDone || !intIs(r.FragilityChecked, 1) || !intIs(r.FragilityMissed, 1) {
		t.Errorf("record %+v", r)
	}
}

// Scenario: an older report — one `neighbours` and no new field still reads
// as before; a report without a check gives no counts.
func TestFragility_OlderReport(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.json")
	if err := os.WriteFile(old, []byte(`{"neighbours": {"key": "gamma_flip_buffer_sd", "cliffs": [{"detail": "x"}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var r compare.Report
	raw, _ := os.ReadFile(old)
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.FragilityChecks()) != 1 || !r.FragilityAsked() {
		t.Errorf("an older report's one check: %+v", r.FragilityChecks())
	}
	if lines := compare.FragilityLines(&r); len(lines) != 1 || lines[0] != "`gamma_flip_buffer_sd` fragile: x" {
		t.Errorf("lines %q", lines)
	}
	if c, m := compare.FragilityCounts(old); !intIs(c, 1) || !intIs(m, 0) {
		t.Errorf("counts %v %v", c, m)
	}
	none := filepath.Join(dir, "none.json")
	_ = os.WriteFile(none, []byte(`{"underlying": "BTC"}`), 0o644)
	if c, m := compare.FragilityCounts(none); c != nil || m != nil {
		t.Errorf("no check, no count: %v %v", c, m)
	}
	if c, _ := compare.FragilityCounts(filepath.Join(dir, "missing.json")); c != nil {
		t.Error("a missing report has no count")
	}
	if lines := compare.FragilityLines(&compare.Report{}); len(lines) != 1 || lines[0] != "no fragility check was run for this setting" {
		t.Errorf("no check: %q", lines)
	}
}
