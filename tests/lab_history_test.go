package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/compare"
	"optionsbot/internal/recorder"
)

// #982: the lab's 12-week history. After a done 7-day run the runner makes a
// second cmd/compare call (-history-into) that compares the last 12 whole ISO
// weeks week by week and writes it into the run's report as `history`; a
// failure or a time-out leaves the run done with a history_note.

// labHistoryRows are n weekly rows of the history window ending on to:
// the backtest ran every week (diffs as given, cycled), the replay only in
// the weeks of replayWeeks (indexes).
func labHistoryRows(to time.Time, diffs []float64, replayWeeks ...int) []compare.WindowRow {
	from := to.AddDate(0, 0, -7*compare.LabHistoryWeeks+1)
	var rows []compare.WindowRow
	for i, w := range compare.Windows(from, to, compare.Week) {
		d := diffs[i%len(diffs)]
		base := compare.Figures{Net: -100 * float64(i%5), ReturnPct: -0.1 * float64(i%5), MaxDrawdown: 50 * float64(i%4)}
		prop := compare.Figures{Net: base.Net + d, ReturnPct: base.ReturnPct + d/1000, MaxDrawdown: base.MaxDrawdown + 10}
		row := compare.WindowRow{Window: w,
			Backtest: compare.WindowSide{Ran: true, Base: base, Proposed: prop, Diff: compare.Figures{Net: d, ReturnPct: d / 1000}},
			Replay:   compare.WindowSide{Note: "no recorded book between the two days (data/btc/data/market)"}}
		if slices.Contains(replayWeeks, i) {
			row.Replay = compare.WindowSide{Ran: true, Base: compare.Figures{Net: -0.01, MaxDrawdown: 0.02},
				Proposed: compare.Figures{Net: -0.01, MaxDrawdown: -0.03}, Diff: compare.Figures{}}
		}
		rows = append(rows, row)
	}
	return rows
}

func TestLabHistory_Window(t *testing.T) {
	cases := []struct {
		now      time.Time
		from, to string
	}{
		{time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC), "2026-09-07", "2026-11-29"},   // a Thursday: the week in progress is left out
		{time.Date(2026, 11, 30, 0, 0, 1, 0, time.UTC), "2026-09-07", "2026-11-29"},   // a Monday: yesterday's Sunday ends the window
		{time.Date(2026, 11, 29, 23, 59, 0, 0, time.UTC), "2026-08-31", "2026-11-22"}, // a Sunday: not over yet
	}
	for _, c := range cases {
		from, to := compare.LabHistoryWindow(c.now)
		if from.Format(time.DateOnly) != c.from || to.Format(time.DateOnly) != c.to {
			t.Errorf("%s: %s → %s, want %s → %s", c.now, from.Format(time.DateOnly), to.Format(time.DateOnly), c.from, c.to)
		}
		if from.Weekday() != time.Monday || to.Weekday() != time.Sunday {
			t.Errorf("%s: not whole ISO weeks", c.now)
		}
		if n := len(compare.Windows(from, to, compare.Week)); n != compare.LabHistoryWeeks {
			t.Errorf("%s: %d weeks", c.now, n)
		}
	}
}

// Scenario: thin replay history — recorded books for 2 of the 12 weeks: the
// replay history says 2 of 12 and names the missing weeks; no missing week is
// counted as a tie or as zero.
func TestLabHistory_ThinReplayHistory(t *testing.T) {
	_, to := compare.LabHistoryWindow(labNow)
	rows := labHistoryRows(to, []float64{50, -20, 0}, 10, 11)
	wr := compare.WindowReport{Unit: compare.Week, Rows: rows, Summary: compare.SummarizeWindows(rows)}
	h := compare.BuildHistory(wr, rows[0].From, to, 2)

	rp := h.Replay
	if rp.Run != 2 || rp.Of != 12 || len(rp.Missing) != 10 {
		t.Fatalf("replay %+v", rp)
	}
	if rp.Tied != 2 || rp.Better+rp.Worse+rp.Tied != rp.Run {
		t.Errorf("only the 2 weeks run are counted (both equal): %+v", rp)
	}
	var want []string
	for _, r := range rows[:10] {
		want = append(want, r.Label)
	}
	if !reflect.DeepEqual(rp.Missing, want) || !strings.Contains(rp.MissingNote, "no recorded book") {
		t.Errorf("missing %v (%q), want %v", rp.Missing, rp.MissingNote, want)
	}
	// The drawdown is the depth, from the replay's starting balance: 0.03 of 2 = 1.5 %.
	if d := rp.LargestDrawdownProposed; d == nil || d.Amount != 0.03 || d.Pct != 1.5 {
		t.Errorf("replay drawdown %+v", d)
	}
	bt := h.Backtest
	if bt.Run != 12 || bt.Of != 12 || bt.Better != 4 || bt.Worse != 4 || bt.Tied != 4 || len(bt.Missing) != 0 {
		t.Errorf("backtest %+v", bt)
	}
	if bt.WorstWeekBase == nil || bt.WorstWeekBase.Amount != -400 || bt.WorstWeekBase.Label != rows[4].Label {
		t.Errorf("worst base week %+v", bt.WorstWeekBase)
	}
	if bt.LargestDrawdownProposed == nil || bt.LargestDrawdownProposed.Amount != 160 || bt.LargestDrawdownProposed.Pct != 0.16 {
		t.Errorf("largest proposed drawdown %+v", bt.LargestDrawdownProposed)
	}

	line := compare.HistoryLine(&h)
	for _, w := range []string{"12-week history", compare.LabLabel, "better in 4, worse in 4, tied in 4 of 12 weeks", "replay: the proposal did better in 0, worse in 0, tied in 2 of 2 weeks run (of 12)", "no data for " + rows[0].Label} {
		if !strings.Contains(line, w) {
			t.Errorf("line lacks %q: %s", w, line)
		}
	}
	md := compare.HistoryMarkdown(h, "BTC")
	for _, w := range []string{"## History: week by week", "tied in 2 of 2 weeks run (of 12)", "why a week has no data: no recorded book", "## By week"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown lacks %q:\n%s", w, md)
		}
	}
	if got := compare.HistoryLine(nil); got != compare.HistoryNotRun {
		t.Errorf("nil history: %q", got)
	}
}

// The history pass on real data: the backtest and the replay week by week
// (books for the first week only), written into a report beside its headline.
func TestLabHistory_RunAndAddToReport(t *testing.T) {
	t.Setenv("DERIBIT_ENV", "testnet")
	market, csv := winBooks(t)
	in := winInputs(t, market, csv, takeProfit30(t))
	var w42 []recorder.Snapshot
	for _, s := range in.Snaps {
		if s.At.Before(winW43) {
			w42 = append(w42, s)
		}
	}
	in.Snaps = w42
	h := compare.RunHistory(in)
	if h.Weeks != 2 || h.Backtest.Run != 2 || h.Replay.Run != 1 || !reflect.DeepEqual(h.Replay.Missing, []string{"2026-W43"}) {
		t.Fatalf("history weeks %d, backtest %+v, replay %+v", h.Weeks, h.Backtest, h.Replay)
	}

	dir := t.TempDir()
	headline := compare.Report{Disclaimer: compare.Disclaimer, Underlying: "BTC", From: winFrom, To: winTo, ReplayDays: 4, WindowDays: 7,
		Backtest: compare.Backtest{Ran: true, EquityUSD: 100000, Proposed: compare.BacktestRun{ReturnPct: 1.25}}}
	if _, _, err := compare.Write(headline, dir); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "report.json"))
	for range 2 { // a second pass replaces the first
		if err := compare.AddHistory(dir, h); err != nil {
			t.Fatal(err)
		}
	}
	var back compare.Report
	data, _ := os.ReadFile(filepath.Join(dir, "report.json"))
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.History == nil || back.History.Replay.Run != 1 || back.History.Label != compare.LabLabel {
		t.Fatalf("history in report.json: %+v", back.History)
	}
	back.History = nil
	var first compare.Report
	_ = json.Unmarshal(before, &first)
	if !reflect.DeepEqual(back, first) {
		t.Errorf("the headline changed:\n got %+v\nwant %+v", back, first)
	}
	md, _ := os.ReadFile(filepath.Join(dir, "report.md"))
	if n := strings.Count(string(md), "## History: week by week"); n != 1 || !strings.Contains(string(md), "## Backtest (USD)") {
		t.Errorf("report.md has %d history sections:\n%s", n, md)
	}
	if w := compare.ReportHistoryWeeks(filepath.Join(dir, "report.json")); w == nil || *w != 2 {
		t.Errorf("history weeks %v", w)
	}
	if err := compare.AddHistory(t.TempDir(), h); err == nil {
		t.Error("no report: want an error")
	}
}

// A week the backtest CSV has no row for is not run: named as missing, never
// counted as a tie or as a week that made 0 (review of #987). The CSV ends on
// 2026-11-05; the span runs to Monday 2026-11-09 (2026-W46).
func TestLabHistory_WeekWithoutBacktestDataIsMissing(t *testing.T) {
	t.Setenv("DERIBIT_ENV", "testnet")
	market, csv := winBooks(t)
	in := winInputs(t, market, csv, takeProfit30(t))
	in.To = time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	h := compare.RunHistory(in)
	bt := h.Backtest
	if h.Weeks != 5 || bt.Run != 4 || !reflect.DeepEqual(bt.Missing, []string{"2026-W46"}) {
		t.Fatalf("weeks %d, backtest %+v", h.Weeks, bt)
	}
	if bt.Better+bt.Worse+bt.Tied != bt.Run || !strings.Contains(bt.MissingNote, "no backtest data between 2026-11-09") {
		t.Errorf("the missing week is counted or not explained: %+v", bt)
	}
	for _, w := range []*compare.HistoryWeek{bt.WorstWeekBase, bt.WorstWeekProposed, bt.LargestDrawdownBase, bt.LargestDrawdownProposed} {
		if w == nil || w.Label == "2026-W46" {
			t.Errorf("a missing week named as a worst week: %+v", w)
		}
	}
}

func TestLabHistory_Args(t *testing.T) {
	o := compare.LabRunOptions{Base: "config_{u}.yaml", OutDir: "out", Replay: "data/{u}/data/market", Stress: "data/stress/{u}", Days: 7}
	r := compare.LabRequest{ID: labReqID, Underlying: "BTC", Settings: []compare.LabSetting{{Key: "gamma_flip_buffer_sd", Value: 1.2}}}
	all := func(string) bool { return true }
	got, err := compare.HistoryArgs(r, o, labNow, all, "out/20261105T010000Z")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-base", "config_btc.yaml", "-from", "2026-08-10", "-to", "2026-11-01", "-set", "gamma_flip_buffer_sd=1.2",
		"-replay", "data/btc/data/market", "-stress", "data/stress/btc", "-history-into", "out/20261105T010000Z"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("args\n got %q\nwant %q", got, want)
	}
	if _, err := compare.HistoryArgs(compare.LabRequest{Underlying: "btc"}, o, labNow, all, "x"); err == nil {
		t.Error("a bad request: want an error")
	}
}

// The lab follow-up and cmd/labpr's body carry one history line: the counts
// in percentages and weeks, never an amount; "not run" without one.
func TestLabHistory_FollowUpAndPRLine(t *testing.T) {
	_, to := compare.LabHistoryWindow(labNow)
	rows := labHistoryRows(to, []float64{50, -20, 0}, 11)
	h := compare.BuildHistory(compare.WindowReport{Unit: compare.Week, Rows: rows}, rows[0].From, to, 1)
	st := compare.CandidateStatus{RunID: "20261105T010000Z", Underlying: "BTC", Person: "alice", RecordedAt: "2026-11-05T02:00:00Z"}
	for _, c := range []struct {
		history *compare.History
		want    string
	}{{&h, compare.HistoryLine(&h)}, {nil, compare.HistoryNotRun}} {
		r := &compare.Report{Underlying: "BTC", History: c.history}
		body := compare.LabPRBody(st, "| a | b |", r, nil)
		if !strings.Contains(body, "- "+c.want+"\n") {
			t.Errorf("PR body lacks %q:\n%s", c.want, body)
		}
		if reasons := compare.LabPRPrivacyReasons(body, st.Person); len(reasons) > 0 {
			t.Errorf("PR body refused: %v\n%s", reasons, body)
		}
		f := compare.BuildLabFollow(compare.LabFollowInput{RunID: st.RunID, Report: r, LiveFrom: labNow, Now: labNow})
		if f.History != c.want || !strings.Contains(compare.LabFollowMarkdown(f), "History before the change: "+c.want) {
			t.Errorf("follow-up history %q", f.History)
		}
	}
	if f := compare.BuildLabFollow(compare.LabFollowInput{ReportNote: "gone", LiveFrom: labNow, Now: labNow}); !strings.Contains(f.History, "cannot be read") {
		t.Errorf("no report: %q", f.History)
	}
}

// historyCompare is a cmd/compare stand-in: the 7-day call writes a report
// like fakeCompare; the history call (-history-into) runs history.
func historyCompare(t *testing.T, o compare.LabRunOptions, history func(ctx context.Context, dir string) error) (compare.CompareFunc, *[][]string) {
	var calls [][]string
	main := fakeCompare(t, o, "20261105T010000Z")
	return func(ctx context.Context, args []string) (string, error) {
		calls = append(calls, args)
		if i := slices.Index(args, "-history-into"); i >= 0 {
			if err := history(ctx, args[i+1]); err != nil {
				return "", err
			}
			return "history written\n", nil
		}
		return main(ctx, args)
	}, &calls
}

// Scenario: a finished run has a history — the 7-day headline as before and
// a 12-week history with the weeks better, worse and tied.
func TestLabHistory_FinishedRunHasHistory(t *testing.T) {
	o, _ := labQueue(t, labReqID)
	o.History = true
	_, to := compare.LabHistoryWindow(labNow)
	rows := labHistoryRows(to, []float64{50, -20, 0})
	h := compare.BuildHistory(compare.WindowReport{Unit: compare.Week, Rows: rows}, rows[0].From, to, 1)
	analysed := 0 // one analysis call per run
	analyze := func(_ context.Context, report string) error {
		// The analysis reads the report after the history pass (#1030).
		if data, _ := os.ReadFile(report); !strings.Contains(string(data), `"history":`) {
			t.Errorf("the analysis did not get the history:\n%s", data)
		}
		analysed++
		return nil
	}
	run, calls := historyCompare(t, o, func(_ context.Context, dir string) error {
		// During the pass the run is done (confirmable), says the history is
		// running and its analysis is pending.
		if req := labRequest(t, o, labReqID); req.Status != compare.StatusDone || req.HistoryNote != compare.HistoryRunning || !req.AnalysisPending {
			t.Errorf("during the pass: request %+v", req)
		}
		if st := reportHistoryStatus(t, dir); st == nil || st.State != compare.HistoryStateRunning || !st.StartedAt.Equal(labNow) {
			t.Errorf("during the pass: report status %+v", st)
		}
		if analysed > 0 {
			t.Error("the analysis ran before the history")
		}
		return compare.AddHistory(dir, h)
	})
	// fakeCompare's report has no report.md: give it one.
	headlineRun := func(ctx context.Context, args []string) (string, error) {
		out, err := run(ctx, args)
		if err == nil && !slices.Contains(args, "-history-into") {
			if werr := os.WriteFile(filepath.Join(o.OutDir, "20261105T010000Z", "report.md"), []byte("# Settings comparison\n"), 0o644); werr != nil {
				t.Fatal(werr)
			}
		}
		return out, err
	}
	sum, err := compare.RunLabQueue(context.Background(), o, func() time.Time { return labNow }, headlineRun, analyze)
	if err != nil || sum.Done != 1 {
		t.Fatalf("sum %+v, err %v", sum, err)
	}
	if len(*calls) != 2 || !slices.Contains((*calls)[0], "-neighbours") || slices.Contains((*calls)[0], "-history-into") {
		t.Fatalf("calls %q", *calls)
	}
	req := labRequest(t, o, labReqID)
	if analysed != 1 || req.AnalysisPending {
		t.Errorf("analysis calls %d, request %+v", analysed, req)
	}
	if req.Status != compare.StatusDone || req.RunID != "20261105T010000Z" || req.HistoryWeeks == nil || *req.HistoryWeeks != 12 || req.HistoryNote != "" {
		t.Fatalf("request %+v", req)
	}
	var back compare.Report
	data, _ := os.ReadFile(filepath.Join(o.OutDir, req.RunID, "report.json"))
	if err := json.Unmarshal(data, &back); err != nil || back.Underlying != "BTC" || back.History == nil || back.HistoryStatus != nil {
		t.Fatalf("report %s: %v", data, err)
	}
	if b := back.History.Backtest; b.Run != 12 || b.Better != 4 || b.Worse != 4 || b.Tied != 4 {
		t.Errorf("backtest history %+v", b)
	}
}

// Scenario: the history pass fails — the run is done, the note says why, and
// the report has no history (the preview then says it was not run).
func TestLabHistory_PassFails(t *testing.T) {
	cases := []struct {
		name    string
		history func(ctx context.Context, dir string) error
		timeout time.Duration
		note    string
	}{
		{"error", func(context.Context, string) error { return errors.New("no backtest data for 2026-W33") }, 0, "no backtest data for 2026-W33"},
		{"too slow", func(ctx context.Context, _ string) error { <-ctx.Done(); return ctx.Err() }, 20 * time.Millisecond, "the history took longer than 20ms"},
		{"no history written", func(context.Context, string) error { return nil }, 0, "the comparison wrote no history into the report"},
		// A pass that wrote its history and then failed: the report must not
		// show a history its run says was not run.
		{"written then failed", func(_ context.Context, dir string) error {
			_, to := compare.LabHistoryWindow(labNow)
			rows := labHistoryRows(to, []float64{1})
			if err := os.WriteFile(filepath.Join(dir, "report.md"), []byte("# Settings comparison\n"), 0o644); err != nil {
				return err
			}
			if err := compare.AddHistory(dir, compare.BuildHistory(compare.WindowReport{Rows: rows}, rows[0].From, to, 1)); err != nil {
				return err
			}
			return errors.New("killed")
		}, 0, "killed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o, _ := labQueue(t, labReqID)
			o.History, o.HistoryTimeout = true, c.timeout
			run, _ := historyCompare(t, o, c.history)
			sum, err := compare.RunLabQueue(context.Background(), o, func() time.Time { return labNow }, run, nil)
			if err != nil || sum.Done != 1 || sum.Failed != 0 {
				t.Fatalf("sum %+v, err %v", sum, err)
			}
			req := labRequest(t, o, labReqID)
			if req.Status != compare.StatusDone || req.HistoryWeeks != nil || req.HistoryNote != compare.HistoryNotWritten+c.note || req.Note != "" {
				t.Errorf("request %+v", req)
			}
			if w := compare.ReportHistoryWeeks(filepath.Join(o.OutDir, req.RunID, "report.json")); w != nil {
				t.Errorf("report has a history: %d", *w)
			}
			if st := reportHistoryStatus(t, filepath.Join(o.OutDir, req.RunID)); st == nil || st.State != compare.HistoryStateNotRun || st.Note != c.note {
				t.Errorf("report status %+v, want not run: %q", st, c.note)
			}
			if md, _ := os.ReadFile(filepath.Join(o.OutDir, req.RunID, "report.md")); strings.Contains(string(md), "## History") {
				t.Errorf("report.md keeps a history:\n%s", md)
			}
		})
	}
}

// reportHistoryStatus reads history_status from dir's report.json.
func reportHistoryStatus(t *testing.T, dir string) *compare.HistoryStatus {
	t.Helper()
	var r compare.Report
	data, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r.HistoryStatus
}

// A runner that stopped during the history pass left a done run saying
// "history running": the next pass records it as not run, on the request and
// in the report, and the run stays done (review of #987).
func TestLabHistory_StoppedRunnerMidHistory(t *testing.T) {
	o, _ := labQueue(t, labReqID)
	o.History = true
	run, _ := historyCompare(t, o, func(context.Context, string) error { return nil })
	if _, err := compare.RunLabQueue(context.Background(), o, func() time.Time { return labNow }, run, nil); err != nil {
		t.Fatal(err)
	}
	req := labRequest(t, o, labReqID)
	dir := filepath.Join(o.OutDir, req.RunID)
	// As a runner killed mid-pass leaves it.
	req.HistoryNote = compare.HistoryRunning
	if err := compare.SaveLabRequest(o.QueueDir, req); err != nil {
		t.Fatal(err)
	}
	if err := compare.MarkHistory(dir, compare.HistoryStatus{State: compare.HistoryStateRunning, StartedAt: labNow}); err != nil {
		t.Fatal(err)
	}
	later := labNow.Add(2 * time.Hour)
	if _, err := compare.RunLabQueue(context.Background(), o, func() time.Time { return later }, run, nil); err != nil {
		t.Fatal(err)
	}
	got := labRequest(t, o, labReqID)
	if got.Status != compare.StatusDone || got.HistoryNote != compare.HistoryNotWritten+compare.HistoryRunnerStopped {
		t.Errorf("request %+v", got)
	}
	if st := reportHistoryStatus(t, dir); st == nil || st.State != compare.HistoryStateNotRun || st.Note != compare.HistoryRunnerStopped {
		t.Errorf("report status %+v", st)
	}
}

// Without History (the default of LabRunOptions) the runner makes one call, as before.
func TestLabHistory_OffByDefault(t *testing.T) {
	o, _ := labQueue(t, labReqID)
	run, calls := historyCompare(t, o, func(context.Context, string) error { t.Fatal("history ran"); return nil })
	if _, err := compare.RunLabQueue(context.Background(), o, func() time.Time { return labNow }, run, nil); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Errorf("calls %q", *calls)
	}
	if req := labRequest(t, o, labReqID); req.HistoryWeeks != nil || req.HistoryNote != "" {
		t.Errorf("request %+v", req)
	}
}

// cmd/labstats: the median run time before and with the history pass,
// against the 30-minute target, and the share of runs with 12 of 12 weeks.
func TestLabHistory_Stats(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	weeks := func(n int) *int { return &n }
	done := func(i int, minutes int, hw *int, note string) compare.LabRequest {
		at := now.Add(-time.Duration(i+1) * time.Hour)
		return compare.LabRequest{ID: fmt.Sprintf("20261203T%02d0000Z-0000000%d", i, i), Requester: "mgr", RequestedAt: at,
			UpdatedAt: at.Add(time.Duration(minutes) * time.Minute), Status: compare.StatusDone, RunID: "20261203T000000Z",
			HistoryWeeks: hw, HistoryNote: note}
	}
	files := compare.LabUsageFiles{Requests: []compare.LabRequest{
		done(0, 10, nil, ""), done(1, 20, nil, ""), // before #982
		done(2, 40, weeks(12), ""), done(3, 50, weeks(11), ""), done(4, 60, nil, compare.HistoryNotWritten+"boom"),
	}}
	s := compare.ComputeLabStats(files, now, 28)
	if s.MedianMinutesBeforeHistory == nil || *s.MedianMinutesBeforeHistory != 15 || s.MedianMinutesWithHistory == nil || *s.MedianMinutesWithHistory != 50 {
		t.Fatalf("medians %v %v", s.MedianMinutesBeforeHistory, s.MedianMinutesWithHistory)
	}
	if s.FullHistory != 1 || s.FullHistoryPct != 20 || s.HistoryNotRun != 1 {
		t.Errorf("history counts %+v", s)
	}
	md := compare.LabStatsMarkdown(s)
	for _, w := range []string{"before the 12-week history (target 30 min) | 15 min (target met)", "with the 12-week history (target 30 min) | 50 min (target not met)",
		"backtest history of 12 of 12 weeks | 1 of 5 (20 %)", "history pass failed | 1"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown lacks %q:\n%s", w, md)
		}
	}
	// A run whose history is still running (or whose runner stopped mid-pass)
	// is in neither median: its time is before the pass.
	files.Requests = append(files.Requests, done(5, 1, nil, compare.HistoryRunning))
	s = compare.ComputeLabStats(files, now, 28)
	if s.HistoryRunning != 1 || *s.MedianMinutesBeforeHistory != 15 || *s.MedianMinutesWithHistory != 50 {
		t.Errorf("running history counted: %d, medians %v %v", s.HistoryRunning, *s.MedianMinutesBeforeHistory, *s.MedianMinutesWithHistory)
	}
	if md := compare.LabStatsMarkdown(s); !strings.Contains(md, "still running (in neither median) | 1") {
		t.Errorf("markdown lacks the running count:\n%s", md)
	}
	empty := compare.ComputeLabStats(compare.LabUsageFiles{}, now, 28)
	if empty.MedianMinutesBeforeHistory != nil || empty.MedianMinutesWithHistory != nil {
		t.Errorf("no runs: %+v", empty)
	}
}
