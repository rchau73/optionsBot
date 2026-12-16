package tests

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/compare"
	"optionsbot/internal/evidence"
)

// The lab's stress block (#998): shock titles with one definition, the counts
// cmd/labrun copies into the done record, cmd/labstats' share and the lab PR
// body's lines in percentages only.

// Shock titles have one definition: every standard shock has one, and the
// monitor's copy (frontend/content/lab-stress.json) is what cmd/paramdocs writes.
func TestLabStress_EveryShockHasATitleAndTheMonitorCopyIsCurrent(t *testing.T) {
	for _, s := range evidence.StandardShocks {
		if strings.TrimSpace(evidence.ShockTitles[s]) == "" {
			t.Errorf("standard shock %q has no title in evidence.ShockTitles", s)
		}
	}
	want, err := compare.LabStressJSON()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", compare.LabStressFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s is stale: run go run ./cmd/paramdocs", compare.LabStressFile)
	}
}

func labStressOutcomes(failed ...string) []evidence.StressOutcome {
	var out []evidence.StressOutcome
	for _, s := range evidence.StandardShocks {
		o := evidence.StressOutcome{Shock: s, ReturnPct: -6.5, WorstEquityPct: -12.25, WorstMMPct: 41.5,
			EquityEnd: 1.8765, Realised: -0.1234, VsHoldCoin: 0.4321, VsHoldUSD: 43210, Command: "go run ./cmd/stress -dir /Users/someone/data/stress/btc"}
		for _, f := range failed {
			if f == s {
				o = evidence.StressOutcome{Shock: s, Error: "exit status 1: panic in /Users/someone/x.go"}
			}
		}
		out = append(out, o)
	}
	return out
}

func TestLabStress_ShocksRunCount(t *testing.T) {
	all := len(evidence.StandardShocks)
	for name, c := range map[string]struct {
		outcomes []evidence.StressOutcome
		want     int
	}{
		"all":         {labStressOutcomes(), all},
		"one failed":  {labStressOutcomes("chop"), all - 1},
		"none":        {nil, 0},
		"duplicate":   {append(labStressOutcomes(), evidence.StressOutcome{Shock: "crash"}), all},
		"not a shock": {[]evidence.StressOutcome{{Shock: "flash"}}, 0},
	} {
		if got := compare.StressShocksRun(c.outcomes); got != c.want {
			t.Errorf("%s: %d shocks, want %d", name, got, c.want)
		}
	}
}

// cmd/labrun copies how many shocks ran for both configs into the done
// record; a report without a stress section leaves the counts out.
func TestLabStress_DoneRecordCopiesCounts(t *testing.T) {
	str := func(p *int) string {
		if p == nil {
			return "nil"
		}
		return strconv.Itoa(*p)
	}
	all := strconv.Itoa(len(evidence.StandardShocks))
	for name, c := range map[string]struct {
		report         string
		base, proposed string
	}{
		"one failed": {`{"stress":{"ran":true,"base":[{"shock":"crash"},{"shock":"rally"},{"shock":"crash40"},{"shock":"rally40"},{"shock":"chop"}],` +
			`"proposed":[{"shock":"crash"},{"shock":"rally"},{"shock":"crash40"},{"shock":"rally40","error":"boom"},{"shock":"chop"}]}}`, all, "4"},
		"not run": {`{"stress":{"ran":false,"note":"not run","base":null,"proposed":null}}`, "0", "0"},
		"older":   {`{"underlying":"BTC"}`, "nil", "nil"},
	} {
		o, _ := labQueue(t, labReqID)
		id := "20261105T010000Z"
		run := func(_ context.Context, _ []string) (string, error) {
			dir := filepath.Join(o.OutDir, id)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "report.json"), []byte(c.report), 0o644); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(dir, "report.md") + ", " + filepath.Join(dir, "report.json") + "\n", nil
		}
		if _, err := compare.RunLabQueue(context.Background(), o, func() time.Time { return labNow }, run, nil); err != nil {
			t.Fatal(err)
		}
		r := labRequest(t, o, labReqID)
		if r.Status != compare.StatusDone || str(r.StressShocksBase) != c.base || str(r.StressShocksProposed) != c.proposed {
			t.Errorf("%s: status %s, shocks %s and %s; want done, %s and %s", name, r.Status, str(r.StressShocksBase), str(r.StressShocksProposed), c.base, c.proposed)
		}
	}
}

// Metric: cmd/labstats reports the share of done runs with every shock run
// for both configs, and the runs recorded before the count.
func TestLabStress_StatsShareWithEveryShock(t *testing.T) {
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
	all := len(evidence.StandardShocks)
	// Both full, a proposed shock failed, none run; the 4th has no count (before #998).
	for i, pair := range [][2]int{{all, all}, {all, all - 1}, {0, 0}} {
		r := reqs[i]
		b, p := pair[0], pair[1]
		r.StressShocksBase, r.StressShocksProposed = &b, &p
		if err := compare.SaveLabRequest(path, r); err != nil {
			t.Fatal(err)
		}
	}
	s, md, js := labStatsRun(t, dir)
	if s.FullStress != 1 || s.FullStressPct != 25 || s.StressUnknown != 1 {
		t.Fatalf("full %d (%v %%), unknown %d; want 1 (25 %%), 1", s.FullStress, s.FullStressPct, s.StressUnknown)
	}
	if !strings.Contains(md, "| Done coin-settled runs with all 5 stress shocks run for both configs | 1 of 4 (25 %) |") ||
		!strings.Contains(js, `"full_stress_pct_of_done":25`) {
		t.Errorf("markdown or JSON lacks the share:\n%s\n%s", md, js)
	}
	met := false
	for _, tg := range s.Targets {
		if strings.HasPrefix(tg.Name, "done runs with every stress") {
			met = tg.Met != nil && !*tg.Met
		}
	}
	if !met {
		t.Errorf("the stress target (%v %%) is not judged as not met at 25 %%: %+v", compare.LabTargetFullStressPct, s.Targets)
	}
}

// The lab PR body: each shock current and proposed in percentages, a failed
// side "did not run", the not-modelled line — and no amount, command or path.
func TestLabStress_PRBodyInPercentagesOnly(t *testing.T) {
	st := compare.CandidateStatus{RunID: "20261105T010000Z", Underlying: "BTC", Person: "alice", RecordedAt: "2026-11-05T02:00:00Z"}
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, time.UTC)
	r := &compare.Report{Underlying: "BTC", Stress: compare.Stress{Ran: true, BookAt: &at,
		Source: "/Users/someone/data/stress/btc (scripts/stress_inputs.sh) through cmd/stress",
		Base:   labStressOutcomes(), Proposed: labStressOutcomes("rally40"), NotModelled: []string{"repair_cooldown_hours"}}}
	body := compare.LabPRBody(st, "| a | b |", r, nil)
	crash := "  - " + evidence.ShockTitles["crash"] + ": current return -6.50 %, lowest equity -12.25 %, highest maintenance margin 41.50 %; proposed return -6.50 %"
	rally40 := "  - " + evidence.ShockTitles["rally40"] + ": current return -6.50 %, lowest equity -12.25 %, highest maintenance margin 41.50 %; proposed did not run\n"
	for _, want := range []string{"- stress, standard shocks on the captured book of 2026-11-04T10:00:00Z, current and proposed:\n", crash, rally40,
		"- not modelled by the stress: `repair_cooldown_hours` (", compare.StressNotModelled} {
		if !strings.Contains(body, want) {
			t.Errorf("PR body lacks %q:\n%s", want, body)
		}
	}
	for _, leak := range []string{"1.8765", "43210", "0.4321", "0.1234", "/Users/someone", "cmd/stress -dir", "panic", "exit status"} {
		if strings.Contains(body, leak) {
			t.Errorf("PR body holds %q:\n%s", leak, body)
		}
	}
	if reasons := compare.LabPRPrivacyReasons(body, st.Person); len(reasons) > 0 {
		t.Errorf("PR body refused: %v\n%s", reasons, body)
	}

	// Stress did not run: the one plain sentence, no path from the report's note.
	r = &compare.Report{Underlying: "BTC", Stress: compare.Stress{Note: "no captured book in /Users/someone/data/stress/btc"}}
	body = compare.LabPRBody(st, "| a | b |", r, nil)
	if !strings.Contains(body, "- stress: "+compare.StressNotRun+"\n") || strings.Contains(body, "/Users/someone") || strings.Contains(body, "not modelled") {
		t.Errorf("a stress that did not run:\n%s", body)
	}
}
