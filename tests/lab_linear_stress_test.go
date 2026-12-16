package tests

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/compare"
	"optionsbot/internal/config"
	"optionsbot/internal/evidence"
)

// The stress shocks of a SOL or XRP lab run (#1092). cmd/stress prices an
// inverse (coin-settled) book and no linear shock model has been checked
// against recorded SOL or XRP books, so the stress keeps its skip: one fixed
// sentence, a fixed reason code, never a figure; cmd/labstats counts those
// runs apart from BTC and ETH.

func linearStressConfigs(t *testing.T, file string) (*config.Config, *config.Config) {
	t.Helper()
	t.Setenv("DERIBIT_ENV", "testnet")
	base, err := config.Load(filepath.Join("..", file))
	if err != nil {
		t.Fatal(err)
	}
	proposed := *base
	proposed.ROITakeProfit = 0.6
	return base, &proposed
}

// Scenario: the stress cannot be validated or has too little data — a SOL or
// XRP run's stress block says why in one fixed sentence and shows no figure,
// with or without a captured book.
func TestLabLinearStress_NotValidatedSaysWhyWithNoFigure(t *testing.T) {
	if strings.Count(compare.StressLinearNote, ". ") != 0 || strings.Contains(compare.StressLinearNote, "%") {
		t.Errorf("not one plain sentence: %q", compare.StressLinearNote)
	}
	for _, file := range []string{"config_sol.yaml", "config_xrp.yaml"} {
		for _, dir := range []string{"", t.TempDir()} {
			base, proposed := linearStressConfigs(t, file)
			in := compare.Inputs{BasePath: file, ProposedPath: "proposed.yaml", Base: base, Proposed: proposed, StressDir: dir}
			compare.RunStress(&in, "sh -c 'exit 1'")
			if in.StressNote != compare.StressLinearNote || in.BaseStress != nil || in.ProposedStress != nil {
				t.Fatalf("%s, book %q: note %q, outcomes %v %v", file, dir, in.StressNote, in.BaseStress, in.ProposedStress)
			}
			r := compare.Run(in)
			if r.Stress.Ran || r.Stress.Reason != compare.StressReasonLinear || r.Stress.Note != compare.StressLinearNote {
				t.Errorf("%s: stress %+v", file, r.Stress)
			}
			if n := compare.StressShocksRun(r.Stress.Base) + compare.StressShocksRun(r.Stress.Proposed); n != 0 {
				t.Errorf("%s: %d shocks counted as run", file, n)
			}
			js, _ := json.Marshal(r.Stress)
			if !strings.Contains(string(js), `"reason":"linear_not_validated"`) {
				t.Errorf("%s: report.json's stress lacks the reason code: %s", file, js)
			}
		}
	}
}

// Scenario: no cross-coin figure — a SOL run handed BTC outcomes (a wrong
// runner, a stale report) keeps none of them; the PR body says the fixed
// sentence and no figure.
func TestLabLinearStress_NoCrossCoinFigure(t *testing.T) {
	base, proposed := linearStressConfigs(t, "config_sol.yaml")
	in := compare.Inputs{BasePath: "config_sol.yaml", ProposedPath: "proposed.yaml", Base: base, Proposed: proposed,
		StressDir: "data/stress/btc", StressBookAt: time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC),
		BaseStress: labStressOutcomes(), ProposedStress: labStressOutcomes()}
	r := compare.Run(in)
	if r.Stress.Ran || r.Stress.Base != nil || r.Stress.Proposed != nil || r.Stress.BookAt != nil {
		t.Fatalf("a BTC outcome kept as SOL's: %+v", r.Stress)
	}
	js, _ := json.Marshal(r)
	for _, leak := range []string{"-6.5", "41.5", "1.8765", "43210"} {
		if strings.Contains(string(js), leak) {
			t.Errorf("report.json holds %q", leak)
		}
	}
	st := compare.CandidateStatus{RunID: "20261105T010000Z", Underlying: "SOL", Person: "alice", RecordedAt: "2026-11-05T02:00:00Z"}
	body := compare.LabPRBody(st, "| a | b |", &r, nil)
	if !strings.Contains(body, "- stress: "+compare.StressLinearNote+"\n") || strings.Contains(body, compare.StressNotRun) || strings.Contains(body, "41.50 %") {
		t.Errorf("SOL PR body:\n%s", body)
	}
}

// Scenario: BTC and ETH runs are unchanged — no reason code in their stress
// block, the same notes and the same PR line as before.
func TestLabLinearStress_BTCAndETHUnchanged(t *testing.T) {
	for _, file := range []string{"config_btc.yaml", "config_eth.yaml"} {
		base, proposed := linearStressConfigs(t, file)
		in := compare.Inputs{BasePath: file, ProposedPath: "proposed.yaml", Base: base, Proposed: proposed}
		compare.RunStress(&in, "none")
		if in.StressNote != "no captured book (-stress)" {
			t.Errorf("%s: note %q", file, in.StressNote)
		}
		in.BaseStress, in.ProposedStress = labStressOutcomes(), labStressOutcomes("chop")
		r := compare.Run(in)
		js, _ := json.Marshal(r.Stress)
		if !r.Stress.Ran || r.Stress.Reason != "" || strings.Contains(string(js), `"reason"`) || len(r.Stress.Base) != len(evidence.StandardShocks) {
			t.Errorf("%s: stress %s", file, js)
		}
		if got := compare.StressNotRunSentence(compare.Stress{Note: "no captured book"}); got != compare.StressNotRun {
			t.Errorf("BTC/ETH not-run sentence %q", got)
		}
	}
}

// Scenario: usage report — cmd/labstats counts the SOL and XRP runs apart,
// so the BTC and ETH share (target 90 %) is not diluted by runs that cannot
// have a stress.
func TestLabLinearStress_StatsCountLinearRunsApart(t *testing.T) {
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
	all, zero := len(evidence.StandardShocks), 0
	// BTC full; SOL and XRP with no shock run (the linear skip); an XRP run with every shock (a future validated stress).
	for i, c := range []struct {
		underlying string
		shocks     *int
	}{{"BTC", &all}, {"SOL", &zero}, {"xrp", &zero}, {"XRP", &all}} {
		r := reqs[i]
		r.Underlying, r.StressShocksBase, r.StressShocksProposed = c.underlying, c.shocks, c.shocks
		if err := compare.SaveLabRequest(path, r); err != nil {
			t.Fatal(err)
		}
	}
	s, md, js := labStatsRun(t, dir)
	if s.CoinDone != 1 || s.FullStress != 1 || s.FullStressPct != 100 || s.StressUnknown != 0 {
		t.Errorf("BTC and ETH: done %d, full %d (%v %%), unknown %d; want 1, 1 (100 %%), 0", s.CoinDone, s.FullStress, s.FullStressPct, s.StressUnknown)
	}
	if s.LinearDone != 3 || s.LinearFullStress != 1 || s.LinearFullStressPct != 33.3 {
		t.Errorf("SOL and XRP: done %d, full %d (%v %%); want 3, 1 (33.3 %%)", s.LinearDone, s.LinearFullStress, s.LinearFullStressPct)
	}
	for _, want := range []string{"| Done coin-settled runs with all 5 stress shocks run for both configs | 1 of 1 (100 %) |",
		"| Done USDC-settled runs with all 5 stress shocks run for both configs | 1 of 3 (33.3 %) |"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	if !strings.Contains(js, `"linear_full_stress_pct_of_done":33.3`) || !strings.Contains(js, `"coin_settled_done":1`) {
		t.Errorf("JSON lacks the linear share: %s", js)
	}
	states := map[string]*bool{}
	for _, tg := range s.Targets {
		states[tg.Name] = tg.Met
	}
	coin, linear := states["done runs with every stress shock run for both configs"], states["done USDC-settled runs with every stress shock run for both configs"]
	if coin == nil || !*coin || linear == nil || *linear {
		t.Errorf("targets: BTC/ETH met %v, SOL/XRP met %v; want met, not met: %+v", coin, linear, s.Targets)
	}
}
