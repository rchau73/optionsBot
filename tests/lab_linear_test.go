package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"optionsbot/internal/compare"
	"optionsbot/internal/config"
	"optionsbot/internal/orders"
)

// The lab runs the SOL and XRP configs (#949): they are candidates with no
// twin, the comparison's money is in USDC, the daily backtest (coin-settled
// pricing, BTC data) is refused with a plain sentence instead of a wrong
// number, and the coin-settled stress shocks are not run for them.

// Scenario: the SOL config is a candidate (and XRP's), with no twin.
func TestLabLinear_SOLAndXRPAreCandidatesWithoutTwin(t *testing.T) {
	for _, f := range []string{"config_sol.yaml", "config_xrp.yaml"} {
		if !slices.Contains(compare.CandidateConfigs, f) {
			t.Errorf("%s is not in CandidateConfigs %v", f, compare.CandidateConfigs)
		}
		if _, ok := compare.ConfigTwins[f]; ok {
			t.Errorf("%s has a twin: its pull request must change it alone", f)
		}
		u := strings.ToUpper(strings.TrimSuffix(strings.TrimPrefix(f, "config_"), ".yaml"))
		if config.LabShippedConfigs[u] != f {
			t.Errorf("LabShippedConfigs[%s] = %q, want %s (the monitor's lab checks a %s value against it)", u, config.LabShippedConfigs[u], f, u)
		}
	}
}

// solRecord writes the fixture record for config_sol.yaml.
func solRecord(t *testing.T) compare.CandidateOptions {
	t.Helper()
	o := candSetup(t, "config_sol.yaml", "")
	path := filepath.Join(o.CompareDir, "applied", candID+".json")
	var rec map[string]any
	if err := json.Unmarshal(mustRead(t, path), &rec); err != nil {
		t.Fatal(err)
	}
	rec["account"].(map[string]any)["underlying"] = "SOL"
	body, _ := json.MarshalIndent(rec, "", "  ")
	candWrite(t, path, body)
	return o
}

// Scenario: a config pull request — a ready SOL candidate changes
// config_sol.yaml only, and no BTC config is touched.
func TestLabLinear_SOLCandidateAndPullRequestTouchOnlyItsFile(t *testing.T) {
	watched := []string{"../config_btc.yaml", "../config_btc.mvp.yaml", "../config_eth.yaml", "../config_sol.yaml", "../config_xrp.yaml"}
	before := map[string]string{}
	for _, f := range watched {
		before[f] = string(mustRead(t, f))
	}
	o := solRecord(t)
	st := runCandidate(t, o)
	if st.Status != compare.CandidateReady || st.Underlying != "SOL" || st.Config != "config_sol.yaml" {
		t.Fatalf("SOL candidate: %+v", st)
	}
	cand := mustRead(t, filepath.Join(candDir(o), compare.CandidateConfigFile))
	if got := changedLines(t, []byte(before["../config_sol.yaml"]), cand); len(got) != 1 || !strings.Contains(got[0], "0.002") {
		t.Errorf("candidate changed %v, want the slippage line alone", got)
	}
	plan, err := compare.PlanLabPR(o.CompareDir, "..", candID)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 1 || plan.Files[0].Path != "config_sol.yaml" {
		var paths []string
		for _, f := range plan.Files {
			paths = append(paths, f.Path)
		}
		t.Errorf("the pull request changes %v, want config_sol.yaml only", paths)
	}
	if !strings.Contains(plan.Body, compare.LabPRMergeLine) {
		t.Error("the body lacks the line that a person's merge is the approval")
	}
	if r := compare.LabPRPrivacyReasons(plan.Body, "maria"); len(r) > 0 {
		t.Errorf("the body is not public-safe: %v", r)
	}
	for _, f := range watched {
		if string(mustRead(t, f)) != before[f] {
			t.Errorf("%s changed", f)
		}
	}
}

// A SOL record naming a BTC file is refused: no cross-over.
func TestLabLinear_SOLRecordOnBTCConfigRefused(t *testing.T) {
	o := solRecord(t)
	path := filepath.Join(o.CompareDir, "applied", candID+".json")
	var rec map[string]any
	_ = json.Unmarshal(mustRead(t, path), &rec)
	rec["account"].(map[string]any)["config"] = "config_btc.yaml"
	body, _ := json.Marshal(rec)
	candWrite(t, path, body)
	if st := runCandidate(t, o); st.Status != compare.CandidateRefused || !reasonsHave(st, "trades BTC, the record is for SOL") {
		t.Fatalf("SOL on config_btc.yaml: %+v", st)
	}
}

// An amount in SOL or XRP never reaches a public pull request body.
func TestLabLinear_PrivacyRefusesCoinAmounts(t *testing.T) {
	for _, text := range []string{"fees 12.5 SOL", "net 3,000 XRP", "start 5,000 USDC"} {
		if len(compare.LabPRPrivacyReasons(text, "")) == 0 {
			t.Errorf("%q passed the privacy check", text)
		}
	}
	if r := compare.LabPRPrivacyReasons("return +1.20 % in SOL's replay", ""); len(r) > 0 {
		t.Errorf("a percentage was refused: %v", r)
	}
}

func TestLabLinear_BacktestRefusal(t *testing.T) {
	cases := []struct {
		underlying, csv string
		want            string // "" = runs
	}{
		{"SOL", "BTC", "cannot price SOL's USDC-settled options"},
		{"SOL", "SOL", "cannot price SOL's USDC-settled options"},
		{"xrp", "", "cannot price XRP's USDC-settled options"},
		{"ETH", "BTC", "the backtest data holds BTC options, not ETH"},
		{"BTC", "btc", ""},
		{"BTC", "", ""}, // unknown: the backtest says what is wrong with its file
	}
	for _, c := range cases {
		got := compare.BacktestRefusal(c.underlying, c.csv)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s on %q: %q, want %q", c.underlying, c.csv, got, c.want)
		}
	}
}

func TestLabLinear_CSVUnderlying(t *testing.T) {
	if got, err := compare.CSVUnderlying(cmpCSV(t, 2)); err != nil || got != "BTC" {
		t.Errorf("BTC data: %q, %v", got, err)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{"empty.csv": "", "nocol.csv": "date,mid\n2026-10-01,1\n", "header.csv": "date,underlying\n"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := compare.CSVUnderlying(p); err != nil || got != "" {
			t.Errorf("%s: %q, %v; want \"\" (unknown)", name, got, err)
		}
	}
	if _, err := compare.CSVUnderlying(filepath.Join(dir, "missing.csv")); err == nil {
		t.Error("a missing file read without error")
	}
}

// Scenario: no cross-over — a SOL comparison on the default (BTC) backtest
// data runs no backtest, says why, reads its USDC balance and skips the
// coin-settled stress shocks; an ETH config on BTC data is refused too.
func TestLabLinear_SOLLoadRefusesBTCDataAndReadsUSDC(t *testing.T) {
	stress := t.TempDir()
	acct := `{"snapshot":{"assets":[{"currency":"SOL","margin_balance":3},{"currency":"USDC","margin_balance":5000}]}}`
	if err := os.WriteFile(filepath.Join(stress, "account.json"), []byte(acct), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DERIBIT_ENV", "testnet")
	from, to := cmpStart.AddDate(0, 0, 3), cmpStart.AddDate(0, 0, 9)
	var notes bytes.Buffer
	in, err := compare.Load(compare.Paths{Base: "../config_sol.yaml", Proposed: "../config_sol.yaml", CSV: cmpCSV(t, 30), Stress: stress}, from, to, 0, &notes)
	if err != nil {
		t.Fatal(err)
	}
	if in.CSV != "" || !strings.Contains(in.BacktestNote, "USDC-settled") {
		t.Errorf("csv %q, note %q: want no backtest and why", in.CSV, in.BacktestNote)
	}
	if in.Equity != 5000 {
		t.Errorf("starting balance %v, want the USDC margin balance 5000, never the SOL asset", in.Equity)
	}
	compare.RunStress(&in, "sh -c 'exit 1'")
	if in.StressNote != compare.StressLinearNote("SOL") || in.BaseStress != nil {
		t.Errorf("stress note %q, outcomes %v", in.StressNote, in.BaseStress)
	}
	r := compare.Run(in)
	if r.Backtest.Ran || r.Backtest.Note != in.BacktestNote || r.Unit != "USDC" || r.Underlying != "SOL" {
		t.Errorf("backtest ran %v note %q, unit %q", r.Backtest.Ran, r.Backtest.Note, r.Unit)
	}
	var md bytes.Buffer
	if err := compare.WriteMarkdown(&md, r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Replay of recorded books (USDC)", "## Stress shocks (USDC)", "Not run: " + in.BacktestNote, "Not run: " + compare.StressLinearNote("SOL")} {
		if !strings.Contains(md.String(), want) {
			t.Errorf("report.md lacks %q:\n%s", want, md.String())
		}
	}

	eth, err := compare.Load(compare.Paths{Base: "../config_eth.yaml", Proposed: "../config_eth.yaml", CSV: cmpCSV(t, 30)}, from, to, 0, &notes)
	if err != nil {
		t.Fatal(err)
	}
	if eth.CSV != "" || !strings.Contains(eth.BacktestNote, "holds BTC options, not ETH") {
		t.Errorf("ETH on BTC data: csv %q note %q", eth.CSV, eth.BacktestNote)
	}
}

// Scenario: the SOL config is a candidate — its comparison runs on recorded
// SOL books and gives return, worst week, drawdown and fees in USDC under
// the disclaimer; a book covering too few days is counted as thin (no
// confirm token in the lab's preview).
func TestLabLinear_SOLReplayInUSDCAndThinCoverage(t *testing.T) {
	base, err := config.Load(filepath.Join("..", "config_sol.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	proposed := *base
	proposed.ROITakeProfit = 0.6
	snaps := solBook(t)
	var closes []orders.DailyClose
	for d := 40; d >= 1; d-- {
		closes = append(closes, orders.DailyClose{Date: snaps[0].At.AddDate(0, 0, -d), Close: 70})
	}
	from := snaps[0].At
	in := compare.Inputs{BasePath: "config_sol.yaml", ProposedPath: "proposed.yaml", Base: base, Proposed: &proposed,
		From: from, To: from.AddDate(0, 0, 4), Market: "data/sol/data/market", Snaps: snaps, Closes: closes,
		Equity: 5000, EquitySource: "test", BacktestNote: compare.BacktestRefusal("SOL", "BTC")}
	compare.RunStress(&in, "none")
	r := compare.Run(in)
	if !r.Replay.Ran || r.Replay.Base.Error != "" || r.Replay.Proposed.Error != "" {
		t.Fatalf("replay: %+v", r.Replay)
	}
	if r.Replay.Base.Entries == 0 || r.Replay.Base.Fees <= 0 {
		t.Errorf("base replay entered %d, fees %v: want the SOL strangle traded", r.Replay.Base.Entries, r.Replay.Base.Fees)
	}
	// Sized on the USDC balance under the lowest band (20 %): coin terms would read ~70× too small a margin.
	if r.Replay.Base.MaxIMPct <= 0 || r.Replay.Base.MaxIMPct > 20.5 {
		t.Errorf("IM max %.2f %%, want within the 20 %% limit of the USDC balance", r.Replay.Base.MaxIMPct)
	}
	if r.ReplayDays != 5 || r.WindowDays != 5 || r.Unit != "USDC" {
		t.Errorf("coverage %d of %d, unit %q", r.ReplayDays, r.WindowDays, r.Unit)
	}
	var md bytes.Buffer
	if err := compare.WriteMarkdown(&md, r); err != nil {
		t.Fatal(err)
	}
	text := md.String()
	for _, want := range []string{compare.Disclaimer, "starting margin balance 5000.0000 USDC", "| Return % |", "| Worst week % |", "| Max drawdown |", "| Fees |"} {
		if !strings.Contains(text, want) {
			t.Errorf("report.md lacks %q", want)
		}
	}
	for _, bad := range []string{" SOL ·", "5000.0000 SOL", "(SOL)", "BTC"} {
		if strings.Contains(text, bad) {
			t.Errorf("report.md holds %q: a figure in the coin or another coin", bad)
		}
	}
	risks := compare.CandidateRisks(&r)
	if len(risks) == 0 || !strings.HasPrefix(risks[0], "replay of recorded books: worst week") {
		t.Errorf("risks beside the result: %v", risks)
	}

	// Thin: two recorded days of a 7-day window.
	in.Snaps, in.To = snaps[:48], from.AddDate(0, 0, 6)
	thin := compare.Run(in)
	if thin.ReplayDays != 2 || thin.WindowDays != 7 || thin.ReplayDays >= compare.LabMinReplayDays {
		t.Errorf("thin coverage %d of %d", thin.ReplayDays, thin.WindowDays)
	}
	md.Reset()
	_ = compare.WriteMarkdown(&md, thin)
	if !strings.Contains(md.String(), compare.CoverageLine(2, 7)) {
		t.Errorf("report.md lacks %q", compare.CoverageLine(2, 7))
	}
}
