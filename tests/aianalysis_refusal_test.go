package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"optionsbot/internal/aianalysis"
	"optionsbot/internal/compare"
)

// #1117: every figure of the lab's AI analysis traces to the run's numbers,
// or the analysis is withheld with a plain refusal. Fake models only.

// Scenario: all figures trace — the analysis is shown unchanged.
func TestAIAnalysisRefusal_AllFiguresTrace(t *testing.T) {
	path, answer := analyzeFixture(t)
	md, js, vs, err, m := runAnalyze(t, path, answer)
	if err != nil || len(vs) != 0 {
		t.Fatalf("err %v violations %v", err, vs)
	}
	var a aianalysis.Analysis
	if err := json.Unmarshal(raw0(t, js), &a); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(answer, "\n") {
		if strings.TrimSpace(line) != "" && !strings.Contains(a.Text, line) {
			t.Errorf("the analysis must be kept unchanged, missing %q", line)
		}
	}
	if md == "" || m.calls != 1 {
		t.Errorf("md %q calls %d", md, m.calls)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), aianalysis.WithheldFile)); !os.IsNotExist(err) {
		t.Errorf("no refusal for a traced analysis: %v", err)
	}
}

// Scenario: an invented figure — a drawdown of 7.3 % the run does not have:
// withheld, the refusal recorded beside the run (its numbers untouched), one
// model call and no retry.
func TestAIAnalysisRefusal_InventedFigureIsWithheld(t *testing.T) {
	path, answer := analyzeFixture(t)
	before := raw0(t, path)
	bad := strings.Replace(answer, "Run the comparison on another two weeks of recorded books.",
		"The proposal has a drawdown of 7.3 % in the backtest.", 1)
	_, _, vs, err, m := runAnalyze(t, path, bad)
	if !errors.Is(err, aianalysis.ErrRejected) || m.calls != 1 {
		t.Fatalf("err %v calls %d", err, m.calls)
	}
	if got := aianalysis.MissedMetrics(vs); len(got) != 1 || got[0] != "drawdown" {
		t.Fatalf("metrics %v (violations %v)", got, vs)
	}
	assertNothingWritten(t, path)
	w := readWithheld(t, path)
	if w.Reason != aianalysis.Refusal || len(w.Metrics) != 1 || w.Metrics[0] != "drawdown" {
		t.Errorf("withheld %+v", w)
	}
	if after := raw0(t, path); !bytes.Equal(before, after) {
		t.Errorf("the run's report must stay as it is")
	}
	// A later traced analysis replaces the refusal.
	if _, _, _, err, _ := runAnalyze(t, path, answer); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), aianalysis.WithheldFile)); !os.IsNotExist(err) {
		t.Errorf("the refusal must go once an analysis is written: %v", err)
	}
}

// A rejection that is not a figure (advice wording) writes no refusal file:
// the refusal says a number, so it is kept for numbers.
func TestAIAnalysisRefusal_OtherRejectionsWriteNoRefusal(t *testing.T) {
	path, answer := analyzeFixture(t)
	if _, _, _, err, _ := runAnalyze(t, path, answer+"\nYou should apply this change.\n"); !errors.Is(err, aianalysis.ErrRejected) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), aianalysis.WithheldFile)); !os.IsNotExist(err) {
		t.Errorf("no refusal file for advice wording: %v", err)
	}
}

// Scenario: rounding — the run has 4.07 % and the analysis says 4.1 %.
func TestAIAnalysisRefusal_Rounding(t *testing.T) {
	in := []byte(`{"unit":"BTC","backtest":{"ran":true,"base":{"return_pct":4.07,"trades":30},"proposed":{"return_pct":3.2,"trades":30}}}`)
	if got := aianalysis.Check(in, aianalysisLabel+"\nThe backtest returns 4.1 % now and 3.2 % proposed."); len(got) != 0 {
		t.Fatalf("violations: %v", got)
	}
	if got := aianalysis.Check(in, aianalysisLabel+"\nThe backtest returns 4.2 % now."); kinds(got) != aianalysis.KindNumber {
		t.Fatalf("4.2 is not 4.07 within its precision: %v", got)
	}
}

// Scenario: units differ — a USDC run quoting a coin amount does not match,
// even when the number is one of the run's.
func TestAIAnalysisRefusal_UnitsDiffer(t *testing.T) {
	usdc := []byte(`{"unit":"USDC","underlying":"SOL","replay":{"ran":true,"base":{"net":12.5,"trades":30},"proposed":{"net":14,"trades":30}}}`)
	for _, text := range []string{
		"The replay nets 12.5 SOL now.",
		"The replay nets 12.5 coin now.",
		"The replay nets 12.5 BTC now.",
		"The replay nets $12.5 now.", // no backtest: the run has no USD figure
	} {
		got := aianalysis.Check(usdc, aianalysisLabel+"\n"+text)
		if kinds(got) != aianalysis.KindUnit || got[0].Metric != "net" {
			t.Errorf("%q: violations %v", text, got)
		}
	}
	if got := aianalysis.Check(usdc, aianalysisLabel+"\nThe replay nets 12.5 USDC now and 14 USDC proposed."); len(got) != 0 {
		t.Errorf("USDC on a USDC run: %v", got)
	}
	coin := []byte(`{"unit":"BTC","backtest":{"ran":true,"base":{"fees_usd":412.5,"trades":30},"proposed":{"trades":30}},"replay":{"ran":true,"base":{"net":0.0123,"trades":30},"proposed":{"trades":30}}}`)
	if got := aianalysis.Check(coin, aianalysisLabel+"\nThe replay nets 0.0123 BTC, fees are 412.5 USD."); len(got) != 0 {
		t.Errorf("BTC and USD on a BTC run with a backtest: %v", got)
	}
	if got := aianalysis.Check(coin, aianalysisLabel+"\nThe replay nets 0.0123 USDC."); kinds(got) != aianalysis.KindUnit {
		t.Errorf("USDC on a BTC run: %v", got)
	}
}

// Allowed lists: dates, week labels, setting names and the proposal's values
// are not figures to match.
func TestAIAnalysisRefusal_AllowedLists(t *testing.T) {
	in := comparisonJSON(30, "")
	text := aianalysisLabel + "\nOn 2026-10-12, in week 2026-W42, gamma_flip_buffer_sd goes from 1.5 to 1 and the SMA9 trend is unchanged."
	if got := aianalysis.Check(in, text); len(got) != 0 {
		t.Fatalf("violations: %v", got)
	}
}

// Scenario: logging — a miss is logged with the metric name only, never an
// amount; the run's note says the refusal and no figure.
func TestAIAnalysisRefusal_MissLoggedWithMetricOnly(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	path, answer := analyzeFixture(t)
	bad := strings.Replace(answer, "Run the comparison on another two weeks of recorded books.",
		"The proposal has a drawdown of 7.3 % in the backtest.", 1)
	analyze := aianalysis.LabAnalyzer(&fakeAnalysisModel{answer: bad}, "fake", labNowFn)
	err := analyze(context.Background(), path)
	if !errors.Is(err, aianalysis.ErrWithheld) || err.Error() != aianalysis.Refusal {
		t.Fatalf("err %v", err)
	}
	logged := buf.String()
	if !strings.Contains(logged, `"metrics":"drawdown"`) || !strings.Contains(logged, "lab analysis withheld") {
		t.Errorf("log %s", logged)
	}
	for _, amount := range []string{"7.3", "backtest."} {
		if strings.Contains(logged, amount) || strings.Contains(err.Error(), amount) {
			t.Errorf("%q leaked: log %s err %v", amount, logged, err)
		}
	}
	if note := compare.AnalysisNotWritten + compare.ShortReason(err); strings.ContainsAny(note, "0123456789") {
		t.Errorf("note carries a figure: %q", note)
	}
}

// The refusal is one sentence, the same in Go and in the monitor's lab route.
func TestAIAnalysisRefusal_SameSentenceInMonitor(t *testing.T) {
	js, err := os.ReadFile("../frontend/lib/lab.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `ANALYSIS_REFUSED = "`+aianalysis.Refusal+`"`) ||
		!strings.Contains(string(js), `"`+aianalysis.WithheldFile+`"`) {
		t.Errorf("frontend/lib/lab.js must carry aianalysis.Refusal and WithheldFile word for word")
	}
	doc, err := os.ReadFile("../docs/product/lab/example-analysis.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), `"reason": "`+aianalysis.Refusal+`"`) {
		t.Errorf("docs/product/lab/example-analysis.md must show the refusal case with aianalysis.Refusal")
	}
}

func readWithheld(t *testing.T, reportPath string) aianalysis.Withheld {
	t.Helper()
	var w aianalysis.Withheld
	if err := json.Unmarshal(raw0(t, filepath.Join(filepath.Dir(reportPath), aianalysis.WithheldFile)), &w); err != nil {
		t.Fatal(err)
	}
	return w
}
