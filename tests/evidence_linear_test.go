package tests

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/evidence"
	"optionsbot/internal/history"
	"optionsbot/internal/orders"
)

// #1004: SOL and XRP enter the track record. A linear bot's amounts are
// USDC (its history's pnl_unit), labelled so in the weekly report, the
// track record, the pack and the E2 comment; a section without its inputs
// says why; BTC and ETH read as before.

// solPoints are hourly USDC history points of a SOL bot from start for
// hours, spot 150 (the hold benchmark's), the total rising 0.5 USDC an hour.
func solPoints(start time.Time, hours int) []history.Point {
	var pts []history.Point
	for h := 0; h < hours; h++ {
		im, limit, allowed := 10.0, 20.0, true
		pts = append(pts, history.Point{T: start.Add(time.Duration(h) * time.Hour), Total: 0.5 * float64(h), Unrealised: 2,
			Spot: 150 + 0.01*float64(h), PnLUnit: history.LinearPnLUnit, IMPct: &im, IMLimitPct: &limit, EntriesAllowed: &allowed})
	}
	return pts
}

func solInputs(t *testing.T, pts []history.Point) evidence.Inputs {
	t.Helper()
	cfg, err := config.Load("../config_sol.yaml")
	if err != nil {
		t.Fatal(err)
	}
	slot := &orders.SlotRef{DTE: 25, Delta: 0.16}
	at := evWeek.From.Add(50 * time.Hour)
	trades := []orders.Trade{
		{At: at.Add(-24 * time.Hour), Kind: "open", Slot: slot, Instrument: "SOL_USDC-30OCT26-180-C", OptionType: "call", Qty: 10, Price: 1.2, Unit: "USDC"},
		{At: at, Kind: "close", Slot: slot, Instrument: "SOL_USDC-30OCT26-180-C", OptionType: "call", Qty: 10, Price: 0.4,
			Reason: "roi_target", PnL: 7.5, Fees: 0.5, Spot: 150, Unit: "USDC"},
	}
	return evidence.Inputs{Env: "mvp", Bot: "sol", Window: evWeek, Cfg: cfg, Config: "config_sol.yaml",
		Trades: trades, Journal: "data/sol/orders.log", Points: pts, History: "data/sol/data/pnl_history.jsonl",
		Market: "stable/data/sol/data/market", Equity: 5000, EquitySource: "account.json", StressDir: "data/stress/sol"}
}

func reportMarkdown(t *testing.T, r evidence.Report) string {
	t.Helper()
	var b bytes.Buffer
	if err := evidence.WriteMarkdown(&b, r); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestEvidence_AmountUnit(t *testing.T) {
	for _, c := range []struct{ bot, pnlUnit, want string }{
		{"btc", "", "BTC"}, {"eth", "", "ETH"},
		{"sol", "USDC", "USDC"}, {"xrp", "USDC", "USDC"},
		{"sol", "", "USDC"}, {"xrp", "", "USDC"}, // no history point yet: never SOL or XRP
	} {
		if got := evidence.AmountUnit(c.bot, c.pnlUnit); got != c.want {
			t.Errorf("AmountUnit(%q, %q) = %q, want %q", c.bot, c.pnlUnit, got, c.want)
		}
	}
}

// Scenario: a linear bot's units — given a history with pnl_unit USDC, the
// report, track record and pack label amounts USDC, none SOL as an amount.
func TestEvidence_ALinearBotsUnits(t *testing.T) {
	pts := solPoints(evWeek.From, 7*24)
	r := evidence.Build(solInputs(t, pts))
	if r.Unit != "USDC" {
		t.Fatalf("report unit %q, want USDC", r.Unit)
	}
	md := reportMarkdown(t, r)
	for _, want := range []string{"# Evidence report — mvp SOL, 2026-W42", "Amounts in USDC unless marked USD",
		"Equity at the start: 5000.0000 USDC", "| | Closes | USDC | USD |"} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	for _, bad := range []string{"Amounts in SOL", "0000 SOL", "| SOL |", "Fees SOL", "Gap SOL"} {
		if strings.Contains(md, bad) {
			t.Errorf("report labels an amount SOL: %q", bad)
		}
	}
	if !strings.Contains(md, "- SOL 150 → 152: holding") { // holding the coin stays the benchmark
		t.Errorf("hold benchmark is not the coin's:\n%s", md)
	}
	// A USDC close is worth its amount in USD, never × the coin's spot.
	if r.Attr.Net.USD == nil || math.Abs(*r.Attr.Net.USD-7.5) > 1e-9 {
		t.Errorf("attribution's net USD = %v, want 7.5 (USDC = USD)", r.Attr.Net.USD)
	}

	tr := evidence.BuildTrackRecord(evidence.TrackInputs{Env: "mvp", Bot: "sol", Account: "testnet", Points: pts,
		History: "h.jsonl", Weekly: []evidence.Report{r}})
	if tr.Unit != "USDC" {
		t.Fatalf("track record unit %q, want USDC", tr.Unit)
	}
	var b bytes.Buffer
	if err := evidence.WriteTrackMarkdown(&b, tr); err != nil {
		t.Fatal(err)
	}
	tmd := b.String()
	for _, want := range []string{"Amounts in USDC unless marked USD", "| Week | Net USDC |", "Gap USDC", "net in USDC < 0"} {
		if !strings.Contains(tmd, want) {
			t.Errorf("track record lacks %q", want)
		}
	}
	if strings.Contains(tmd, "Net SOL") || strings.Contains(tmd, "Amounts in SOL") {
		t.Errorf("track record labels an amount SOL")
	}

	pk := evidence.BuildPack(evidence.PackInputs{Env: "mvp", Bot: "sol", Account: "testnet", Track: &tr, Latest: &r})
	if pk.Unit != "USDC" {
		t.Errorf("pack unit %q, want USDC", pk.Unit)
	}
	var names []string
	for _, s := range pk.Sections {
		for _, f := range s.Figures {
			names = append(names, f.Name)
			if f.Unit == "SOL" || strings.HasSuffix(f.Display, " SOL") {
				t.Errorf("pack figure %q is labelled SOL: %q", f.Name, f.Display)
			}
		}
	}
	joined := strings.Join(names, "\n")
	for _, want := range []string{"Net return in USDC", "Max drawdown in USDC"} {
		if !strings.Contains(joined, want) {
			t.Errorf("pack lacks the row %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "Net return in coin") {
		t.Errorf("a USDC amount named in coin")
	}
}

// A linear bot without a history point yet still never reads as its coin.
func TestEvidence_ALinearBotWithoutHistoryIsUSDC(t *testing.T) {
	r := evidence.Build(solInputs(t, nil))
	if r.Unit != "USDC" || !strings.Contains(reportMarkdown(t, r), "Amounts in USDC") {
		t.Errorf("unit %q, want USDC", r.Unit)
	}
	if tr := evidence.BuildTrackRecord(evidence.TrackInputs{Env: "mvp", Bot: "xrp"}); tr.Unit != "USDC" {
		t.Errorf("track unit %q, want USDC", tr.Unit)
	}
}

// Scenario: a section without inputs — no recorded books, no stress inputs:
// the section says why, the others are still written.
func TestEvidence_ASectionWithoutInputs(t *testing.T) {
	in := solInputs(t, solPoints(evWeek.From, 7*24))
	evidence.RunStress(&in, "go run ./cmd/stress") // never run: not validated for a USDC-settled coin
	if in.StressNote != evidence.LinearStressNote || len(in.Stress) != 0 {
		t.Fatalf("stress note %q, outcomes %d", in.StressNote, len(in.Stress))
	}
	r := evidence.Build(in)
	md := reportMarkdown(t, r)
	if r.Stress.Ran || r.Stress.Note != evidence.LinearStressNote || !strings.Contains(md, "Not run: "+evidence.LinearStressNote) {
		t.Errorf("stress section does not say why: ran=%v note=%q", r.Stress.Ran, r.Stress.Note)
	}
	if r.Replay.Ran || !strings.Contains(md, "Not run: no recorded book in the week (stable/data/sol/data/market)") {
		t.Errorf("replay section does not say why: %q", r.Replay.Note)
	}
	if r.Gap.Known || !strings.Contains(md, "## Gap (replay − live)\n\nNot available: the replay did not run.") {
		t.Errorf("gap section without the replay")
	}
	for _, s := range []string{"## Live", "## Benchmark: holding the coin", "## Margin utilisation", "## Return on margin"} {
		if !strings.Contains(md, s) {
			t.Errorf("section %q missing", s)
		}
	}
	if r.Live.Closes != 1 || math.Abs(r.Live.Realised-7.5) > 1e-9 {
		t.Errorf("live section: %d closes, realised %v", r.Live.Closes, r.Live.Realised)
	}

	// Without a captured book a linear bot's note is still the reason, not "run stress_inputs.sh".
	in.StressNote, in.StressDir = "", t.TempDir()
	evidence.RunStress(&in, "go run ./cmd/stress")
	if in.StressNote != evidence.LinearStressNote {
		t.Errorf("no book: note %q", in.StressNote)
	}
}

// A linear bot's starting equity is its USDC margin balance (account.json's
// USDC asset), the unit of its P&L.
func TestEvidence_LinearEquityFromTheUSDCAsset(t *testing.T) {
	root := t.TempDir()
	mk := func(rel, text string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("data/stress/sol/account.json", `{"snapshot":{"assets":[{"currency":"SOL","margin_balance":3},{"currency":"USDC","margin_balance":5000}]}}`)
	in := evidence.Load("mvp", "sol", evidence.BotPaths(root, root, "sol"), evWeek, 0, &bytes.Buffer{})
	if in.Equity != 5000 {
		t.Errorf("equity %v, want the USDC asset's 5000", in.Equity)
	}
}

// A bot's first week says how many days it covers.
func TestEvidence_AFirstWeekSaysItsDays(t *testing.T) {
	r := evidence.Build(solInputs(t, solPoints(evWeek.From.Add(4*24*time.Hour), 3*24)))
	md := reportMarkdown(t, r)
	if !strings.Contains(md, "3 of 7 days") || len(r.Missing.HistoryDays) != 4 {
		t.Errorf("first week: missing %v\n%s", r.Missing.HistoryDays, md)
	}
}

// Scenario: BTC and ETH are unchanged — no unit field, the coin's labels.
func TestEvidence_BTCAndETHUnchanged(t *testing.T) {
	r := evidence.Build(evInputs(t, evRecord(t)))
	if r.Unit != "" {
		t.Fatalf("BTC report unit %q, want empty", r.Unit)
	}
	js, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(js, &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["unit"]; ok {
		t.Errorf("a BTC report gained a top-level unit field")
	}
	md := reportMarkdown(t, r)
	for _, want := range []string{"# Evidence report — stable BTC", "Amounts in BTC unless marked USD", "Equity at the start: 1.0000 BTC",
		"| Shock | vs holding BTC |"} {
		if !strings.Contains(md, want) {
			t.Errorf("BTC report lacks %q", want)
		}
	}
	if strings.Contains(md, "USDC") {
		t.Errorf("a BTC report mentions USDC")
	}
	for _, bot := range []string{"btc", "eth"} {
		tr := evidence.BuildTrackRecord(evidence.TrackInputs{Env: "stable", Bot: bot, Points: trackPoints(), History: "h.jsonl"})
		if tr.Unit != "" {
			t.Errorf("%s track unit %q", bot, tr.Unit)
		}
		pk := evidence.BuildPack(evidence.PackInputs{Env: "stable", Bot: bot, Account: "testnet", Track: &tr})
		if pk.Unit != "" {
			t.Errorf("%s pack unit %q", bot, pk.Unit)
		}
		found := false
		for _, f := range pk.Sections[0].Figures {
			if f.Name == "Net return in coin" {
				found = f.Unit == strings.ToUpper(bot)
			}
		}
		if !found {
			t.Errorf("%s pack: no \"Net return in coin\" row in %s", bot, strings.ToUpper(bot))
		}
	}
}
