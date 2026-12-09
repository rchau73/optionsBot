package tests

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/aianalysis"
	"optionsbot/internal/compare"
)

// #1030: the AI analysis runs after the 12-week history and must say when the
// history disagrees with the 7-day result, when history weeks are missing and
// when the history was not run. Fake models only; no test calls the API.

// historyJSON is a report's `history` with the replay's weeks better and worse
// as given and the missing weeks named (the backtest: 6 better, 6 worse).
func historyJSON(better, worse int, missing ...string) string {
	quoted := make([]string, len(missing))
	for i, m := range missing {
		quoted[i] = `"` + m + `"`
	}
	return `, "history": {"label": "lab", "weeks": 12,
    "backtest": {"run": 12, "of": 12, "better": 6, "worse": 6, "tied": 0, "missing": []},
    "replay": {"run": ` + strconv.Itoa(better+worse) + `, "of": 12, "better": ` + strconv.Itoa(better) + `, "worse": ` + strconv.Itoa(worse) +
		`, "tied": 0, "missing": [` + strings.Join(quoted, ", ") + `],
      "worst_week_base": {"label": "2026-W40", "amount": -0.004, "pct": -0.31},
      "worst_week_proposed": {"label": "2026-W41", "amount": -0.009, "pct": -0.74}}}`
}

// withSentence adds s to the end of goodAnalysis (its last section).
func withSentence(s string) string { return goodAnalysis + "\n" + s }

const disagreeSentence = "In the replay the 7-day result and the history disagree: the proposal leads over the 7 days and trails in most history weeks."

// Scenario: disagreement said — a proposal better over 7 days (the replay's
// net 0.0151 against 0.0123) and worse in most history weeks: the check fails
// unless one sentence says they disagree, and nothing is written.
func TestAIAnalysis_DisagreementSaid(t *testing.T) {
	cases := []struct {
		name     string
		history  string
		analysis string
		want     string // violation kinds
	}{
		{"disagreement not said", historyJSON(2, 9), goodAnalysis, aianalysis.KindCaveat},
		{"disagreement said", historyJSON(2, 9), withSentence(disagreeSentence), ""},
		{"said without naming the tool", historyJSON(2, 9), withSentence("The 7-day result and the history disagree."), aianalysis.KindCaveat},
		{"negated", historyJSON(2, 9), withSentence("The replay history does not contradict the 7-day result."), aianalysis.KindCaveat},
		{"negated, contracted", historyJSON(2, 9), withSentence("The replay history doesn’t disagree with the 7-day result."), aianalysis.KindCaveat},
		{"said, then no setting pointed to", historyJSON(2, 9), withSentence("In the replay the 7-day result and the history disagree, so this run does not point to one setting."), ""},
		{"negated, does not point the other way", historyJSON(2, 9), withSentence("The replay history does not point the other way from the 7-day result."), aianalysis.KindCaveat},
		{"negated, doesn't point the other way", historyJSON(2, 9), withSentence("The replay history doesn't point the other way."), aianalysis.KindCaveat},
		{"unrelated sentence without the history", historyJSON(2, 9), withSentence("In the replay, calls and puts moved in opposite directions."), aianalysis.KindCaveat},
		{"history agrees", historyJSON(9, 2), goodAnalysis, ""},
		{"history tied", historyJSON(5, 5), goodAnalysis, ""},
		{"history not run in any week", historyJSON(0, 0), goodAnalysis, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// The 7-day figures of the sentence are the report's (7 = window_days).
			report := comparisonJSON(30, `, "window_days": 7`+c.history)
			if got := kinds(aianalysis.Check(report, c.analysis)); got != c.want {
				t.Errorf("violations %q, want %q: %v", got, c.want, aianalysis.Check(report, c.analysis))
			}
		})
	}
	// The backtest's side: its window net_usd against its own history's weeks.
	backtest := func(baseNet, proposedNet string, better, worse int) []byte {
		s := string(comparisonJSON(30, `, "window_days": 7`+historyJSON(9, 2)))
		s = strings.Replace(s, `"stops": 2}`, `"stops": 2, "net_usd": `+baseNet+`}`, 1)
		s = strings.Replace(s, `"stops": 1}`, `"stops": 1, "net_usd": `+proposedNet+`}`, 1)
		return []byte(strings.Replace(s, `"better": 6, "worse": 6`, `"better": `+strconv.Itoa(better)+`, "worse": `+strconv.Itoa(worse), 1))
	}
	const backtestSaid = "In the backtest the 7-day result and the history disagree."
	for _, c := range []struct {
		name     string
		report   []byte
		analysis string
		want     string
	}{
		{"backtest better over the window, worse in the history", backtest("100", "250", 2, 9), goodAnalysis, aianalysis.KindCaveat},
		{"backtest worse over the window, better in the history", backtest("250", "100", 9, 2), goodAnalysis, aianalysis.KindCaveat},
		{"backtest disagreement said", backtest("100", "250", 2, 9), withSentence(backtestSaid), ""},
		{"only the replay named", backtest("100", "250", 2, 9), withSentence(disagreeSentence), aianalysis.KindCaveat},
		{"backtest agrees", backtest("100", "250", 9, 2), goodAnalysis, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := kinds(aianalysis.Check(c.report, c.analysis)); got != c.want {
				t.Errorf("violations %q, want %q: %v", got, c.want, aianalysis.Check(c.report, c.analysis))
			}
		})
	}

	// A 7-day tie favours no side: nothing to disagree with.
	tied := strings.Replace(string(comparisonJSON(30, historyJSON(2, 9))), `"net": 0.0151`, `"net": 0.0123`, 1)
	if vs := aianalysis.Check([]byte(tied), goodAnalysis); len(vs) != 0 {
		t.Errorf("7-day tie: %v", vs)
	}

	// Through the generator: the failing answer writes nothing.
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, comparisonJSON(30, historyJSON(2, 9)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, vs, err, _ := runAnalyze(t, path, goodAnalysis)
	if err != aianalysis.ErrRejected || !strings.Contains(kinds(vs), aianalysis.KindCaveat) {
		t.Fatalf("want rejected with a caveat, got %v %v", err, vs)
	}
	for _, f := range []string{"analysis.md", "analysis.json"} {
		if fileExists(filepath.Join(dir, f)) {
			t.Errorf("%s written for a rejected answer", f)
		}
	}
}

// Missing history weeks must be said, in a sentence naming the tool.
func TestAIAnalysis_MissingHistoryWeeksMustBeSaid(t *testing.T) {
	report := comparisonJSON(30, historyJSON(9, 2, "2026-W33"))
	if got := kinds(aianalysis.Check(report, goodAnalysis)); got != aianalysis.KindCaveat {
		t.Errorf("missing weeks not said: %q", got)
	}
	for _, s := range []string{
		"Some weeks are missing from the replay history, so it covers fewer weeks than the window.",
		"The replay history is missing 2026-W33.", // the week named by its label alone
	} {
		if vs := aianalysis.Check(report, withSentence(s)); len(vs) != 0 {
			t.Errorf("missing weeks said in %q: %v", s, vs)
		}
	}
	// A label that is not one of the missing weeks does not stand for "week".
	if got := kinds(aianalysis.Check(report, withSentence("The replay history is missing 2026-W34."))); got == "" {
		t.Errorf("another week's label accepted")
	}
	for _, s := range []string{"No weeks are missing from the replay history.", "In the replay history, no week is missing."} {
		if got := kinds(aianalysis.Check(report, withSentence(s))); got != aianalysis.KindCaveat {
			t.Errorf("negated %q accepted: %q", s, got)
		}
	}
}

// 12, the history's length, is an allowed figure only when the history was
// not run; any other report must hold it.
func TestAIAnalysis_TwelveAllowedOnlyWhenHistoryNotRun(t *testing.T) {
	notRun := comparisonJSON(30, `, "history_status": {"state": "not_run", "reason": "timed out"}`)
	if vs := aianalysis.Check(notRun, withSentence(notRunSentence)); len(vs) != 0 {
		t.Errorf("not run: %v", vs)
	}
	invented := withSentence("The replay had 12 stops.")
	for name, report := range map[string][]byte{"no history": comparisonJSON(30, ""), "history written": comparisonJSON(30, historyJSON(5, 5))} {
		vs := aianalysis.Check(report, invented)
		caught := slices.ContainsFunc(vs, func(v aianalysis.Violation) bool { return v.Kind == aianalysis.KindNumber && v.Text == "12" })
		if name == "no history" && !caught {
			t.Errorf("%s: an invented 12 accepted: %v", name, vs)
		}
		if name == "history written" && caught {
			t.Errorf("%s: 12 is history.weeks, yet rejected: %v", name, vs)
		}
	}
}

// Scenario: figures grounded — every history number in the text is a value of
// report.json; one that is not is caught.
func TestAIAnalysis_HistoryFiguresGrounded(t *testing.T) {
	report := comparisonJSON(30, historyJSON(9, 2))
	good := withSentence("Over the history the replay proposal did better in 9 and worse in 2 of 11 weeks run, of 12; its worst week is -0.74 % against -0.31 %.")
	if vs := aianalysis.Check(report, good); len(vs) != 0 {
		t.Fatalf("grounded history figures: %v", vs)
	}
	for _, c := range []struct{ from, to, figure string }{{"did better in 9", "did better in 8", "8"}, {"-0.74 %", "-0.75 %", "0.75"}} {
		vs := aianalysis.Check(report, strings.Replace(good, c.from, c.to, 1))
		if !slices.ContainsFunc(vs, func(v aianalysis.Violation) bool { return v.Kind == aianalysis.KindNumber && v.Text == c.figure }) {
			t.Errorf("%q not caught: %v", c.to, vs)
		}
	}
}

const notRunSentence = "The 12-week history was not run for this run, so the analysis reads the headline window only."

// Scenario: history not run — a history pass that timed out: the analysis is
// written from the 7-day report and says the history was not run; an answer
// that does not say it is rejected and noted on the run, which stays done.
func TestLabAnalysis_HistoryNotRun(t *testing.T) {
	answer, err := os.ReadFile("testdata/aianalysis/answer.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		answer  string
		written bool
	}{
		{"says it", string(answer) + "\n" + notRunSentence + "\n", true},
		{"does not say it", string(answer), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, _ := labQueue(t, labReqID)
			o.History, o.HistoryTimeout = true, 20*time.Millisecond
			main := labCompareWithReport(t, o)
			run := func(ctx context.Context, args []string) (string, error) {
				if slices.Contains(args, "-history-into") {
					<-ctx.Done() // the pass times out
					return "", ctx.Err()
				}
				return main(ctx, args)
			}
			m := &fakeAnalysisModel{answer: c.answer}
			if _, err := compare.RunLabQueue(context.Background(), o, labNowFn, run, aianalysis.LabAnalyzer(m, "fake", labNowFn)); err != nil {
				t.Fatal(err)
			}
			if m.calls != 1 || !strings.Contains(m.user, `"state": "not_run"`) || strings.Contains(m.user, `"history": {`) {
				t.Errorf("one call on the 7-day report marked not run: %d calls\n%s", m.calls, m.user)
			}
			r := labRequest(t, o, labReqID)
			if r.Status != compare.StatusDone || r.AnalysisPending || !strings.HasPrefix(r.HistoryNote, compare.HistoryNotWritten) {
				t.Errorf("request %+v", r)
			}
			_, js := labAnalysisFiles(o)
			if fileExists(js) != c.written {
				t.Errorf("analysis written %v, want %v (note %q)", fileExists(js), c.written, r.Note)
			}
			if !c.written && !strings.Contains(r.Note, "history was not run") {
				t.Errorf("note %q does not name the missing caveat", r.Note)
			}
		})
	}
}

// A runner that died before the analysis must not leave a run that silently
// never gets its note: the next pass makes the one call (after marking a
// running history not run), or notes why it could not.
func TestLabAnalysis_StoppedRunnerGetsItsAnalysis(t *testing.T) {
	for _, c := range []struct {
		name           string
		historyRunning bool
		analyze        bool
	}{
		{"stopped before the analysis", false, true},
		{"stopped mid-history", true, true},
		{"next runner has no analysis step", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, _ := labQueue(t, labReqID)
			o.History = true
			run, _ := historyCompare(t, o, func(context.Context, string) error { return nil })
			if _, err := compare.RunLabQueue(context.Background(), o, labNowFn, run, nil); err != nil {
				t.Fatal(err)
			}
			req := labRequest(t, o, labReqID)
			dir := filepath.Join(o.OutDir, req.RunID)
			// As a runner killed before its analysis leaves it.
			req.AnalysisPending, req.Note = true, ""
			if c.historyRunning {
				req.HistoryNote = compare.HistoryRunning
				if err := compare.MarkHistory(dir, compare.HistoryStatus{State: compare.HistoryStateRunning, StartedAt: labNow}); err != nil {
					t.Fatal(err)
				}
			}
			if err := compare.SaveLabRequest(o.QueueDir, req); err != nil {
				t.Fatal(err)
			}
			calls := 0
			var analyze compare.AnalyzeFunc
			if c.analyze {
				analyze = func(_ context.Context, report string) error {
					calls++
					if c.historyRunning {
						if st := reportHistoryStatus(t, filepath.Dir(report)); st == nil || st.State != compare.HistoryStateNotRun {
							t.Errorf("the analysis ran before the history was marked not run: %+v", st)
						}
					}
					return nil
				}
			}
			later := func() time.Time { return labNow.Add(2 * time.Hour) }
			for range 2 { // a second pass calls nothing more
				if _, err := compare.RunLabQueue(context.Background(), o, later, run, analyze); err != nil {
					t.Fatal(err)
				}
			}
			got := labRequest(t, o, labReqID)
			if got.Status != compare.StatusDone || got.AnalysisPending {
				t.Errorf("request %+v", got)
			}
			if c.analyze && (calls != 1 || got.Note != "") {
				t.Errorf("calls %d, note %q", calls, got.Note)
			}
			if !c.analyze && got.Note != compare.AnalysisNotWritten+compare.NoAnalysisStep {
				t.Errorf("note %q", got.Note)
			}
			if c.historyRunning && got.HistoryNote != compare.HistoryNotWritten+compare.HistoryRunnerStopped {
				t.Errorf("history note %q", got.HistoryNote)
			}
		})
	}
}
