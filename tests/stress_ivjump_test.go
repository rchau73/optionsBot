package tests

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/replay"
)

// The implied-volatility jump (#1024): cmd/stress -shock ivjump|ivjumprally
// multiplies every option's modelled price at the same delta for a few hours
// (replay.IVJump), so a stop rule can finally be asked to hold a 12-04-type
// stop, and the jump then reverts or turns into a rally through the strike.

func TestIVJump_PriceMultiple(t *testing.T) {
	start := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	j := replay.IVJump{Multiple: 3.5, Start: start, Length: 4 * time.Hour}
	cases := []struct {
		name string
		at   time.Time
		want float64
	}{
		{"before the window", start.Add(-time.Nanosecond), 1},
		{"its first instant", start, 3.5},
		{"inside", start.Add(3 * time.Hour), 3.5},
		{"its end is excluded", start.Add(4 * time.Hour), 1},
		{"after", start.Add(24 * time.Hour), 1},
	}
	for _, c := range cases {
		if got := j.PriceMultiple(c.at); got != c.want {
			t.Errorf("%s: %g, want %g", c.name, got, c.want)
		}
	}
	if got := (replay.IVJump{}).PriceMultiple(start); got != 1 {
		t.Errorf("no spike (zero value): %g, want 1", got)
	}
}

func TestIVJump_Check(t *testing.T) {
	ok := replay.IVJump{Multiple: replay.IVJumpDefaultMultiple, Length: time.Duration(replay.IVJumpDefaultHours * float64(time.Hour))}
	if err := ok.Check(); err != nil {
		t.Errorf("defaults refused: %v", err)
	}
	for _, bad := range []replay.IVJump{{Multiple: 0.5, Length: time.Hour}, {Multiple: 3, Length: 0}, {Multiple: 3, Length: -time.Hour}} {
		if bad.Check() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	// 12-04's stops paid 3.3–3.5× the premium: the default sits there, above
	// today's stop (loss 2× = price 3×) and under fallcall:3's (price 4×).
	if m := replay.IVJumpDefaultMultiple; m <= 3 || m >= 4 {
		t.Errorf("default multiple %g: want between today's stop (3× price) and fallcall:3's (4×)", m)
	}
}

// stressRun is one cmd/stress run's RESULT line, its summary's stops held
// and its IVJUMP line.
type stressRun struct {
	out                      string
	netPct, worstEq, worstMM float64
	stops, held, deltaExits  int
	ivjump                   []string
}

// buildStress builds cmd/stress into the test's temp folder.
func buildStress(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs cmd/stress")
	}
	bin := filepath.Join(t.TempDir(), "stress")
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/stress").CombinedOutput(); err != nil {
		t.Fatalf("build cmd/stress: %v\n%s", err, out)
	}
	return bin
}

// runStress runs bin on the book in dir, summary only.
func runStress(t *testing.T, bin, dir string, args ...string) stressRun {
	t.Helper()
	out, err := exec.Command(bin, append([]string{"-dir", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("cmd/stress %v: %v\n%s", args, err, out)
	}
	r := stressRun{out: string(out)}
	num := func(s string) float64 {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatalf("number %q: %v\n%s", s, err, out)
		}
		return v
	}
	for _, line := range strings.Split(r.out, "\n") {
		f := strings.Split(line, "\t")
		switch f[0] {
		case "RESULT":
			r.netPct, r.stops, r.deltaExits = num(f[4]), int(num(f[7])), int(num(f[8]))
			r.worstMM, r.worstEq = num(f[11]), num(f[12])
		case "IVJUMP":
			r.ivjump = f[1:]
		}
	}
	m := regexp.MustCompile(`stops held (\d+)`).FindStringSubmatch(r.out)
	if m == nil || !strings.Contains(r.out, "RESULT\t") {
		t.Fatalf("no RESULT line or stops held in:\n%s", out)
	}
	r.held = int(num(m[1]))
	return r
}

// stressBookDir writes a captured book (scripts/stress_inputs.sh's files):
// BTC at 100,000 with DVOL 60 and one short call 50 days out at |Δ| ≈ 0.16,
// sold at the price cmd/stress's model gives it, so it starts at its mark.
func stressBookDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	const spot, dvol = 100000.0, 60.0
	start := time.Now().UTC().Truncate(24 * time.Hour)
	expiry := start.AddDate(0, 0, 50).Add(8 * time.Hour)
	years := expiry.Sub(start).Hours() / 24 / 365
	// cmd/stress's MODEL: Black–Scholes, the call's IV = DVOL × (1 + 0.37 ln(K/S)).
	callAt := func(k float64) (float64, float64) {
		sig := dvol / 100 * (1 + 0.37*math.Log(k/spot))
		sq := sig * math.Sqrt(years)
		d1 := (math.Log(spot/k) + 0.5*sig*sig*years) / sq
		n := func(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }
		return (spot*n(d1) - k*n(d1-sq)) / spot, n(d1)
	}
	strike := spot
	for _, d := callAt(strike); d > 0.16; _, d = callAt(strike) {
		strike += 1000
	}
	entry, _ := callAt(strike)

	var dv, closes [][2]float64
	for i := 400; i >= 1; i-- {
		ms := float64(start.AddDate(0, 0, -i).UnixMilli())
		dv = append(dv, [2]float64{ms, dvol})
		closes = append(closes, [2]float64{ms, spot * (1 + 0.002*math.Sin(float64(i)))})
	}
	files := map[string]any{
		"market.json": map[string]any{"spot": spot, "dvol": dv, "closes": closes},
		"positions.json": map[string]any{"strangles": []any{map[string]any{
			"slot": map[string]any{"dte": 50, "delta": 0.16},
			"legs": []any{map[string]any{"option_type": "call", "strike": strike, "expiry": expiry, "qty": 0.5, "entry_price": entry}},
		}}},
		"account.json": map[string]any{"snapshot": map[string]any{"assets": []any{
			map[string]any{"currency": "BTC", "margin_balance": 1.0, "initial_margin": 0.05, "maintenance_margin": 0.04},
		}}},
	}
	for name, v := range files {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Scenario: the spike reverts — net result, worst equity and max MM are
// reported for today and fallcall:3, and the looser stop changes the outcome.
func TestStressIVJump_SpikeReverts(t *testing.T) {
	bin, dir := buildStress(t), stressBookDir(t)
	today := runStress(t, bin, dir, "-shock", "ivjump", "-stopvariant", "today")
	loose := runStress(t, bin, dir, "-shock", "ivjump", "-stopvariant", "fallcall:3")
	for name, r := range map[string]stressRun{"today": today, "fallcall:3": loose} {
		if r.worstEq > 0 || r.worstMM <= 0 {
			t.Errorf("%s: worst equity %.2f %% / max MM %.1f %%: want both reported", name, r.worstEq, r.worstMM)
		}
		if len(r.ivjump) != 5 || r.ivjump[0] != "3.50" || r.ivjump[1] != "4.0" {
			t.Errorf("%s: IVJUMP line %v, want the default ×3.50 for 4.0 h", name, r.ivjump)
		}
	}
	if today.held != 0 {
		t.Errorf("today held %d stops: the bot's rule holds none", today.held)
	}
	if loose.held < 1 || loose.stops >= today.stops {
		t.Errorf("fallcall:3 held %d, stops %d vs today's %d: the spike must ask the looser stop to hold a call\n%s", loose.held, loose.stops, today.stops, today.out)
	}
}

// Scenario: the spike turns into a rally — spot passes the book's call
// strike, and both rows' net results are there for the looser stop's extra loss.
func TestStressIVJump_SpikeThenRally(t *testing.T) {
	bin, dir := buildStress(t), stressBookDir(t)
	today := runStress(t, bin, dir, "-shock", "ivjumprally", "-stopvariant", "today")
	loose := runStress(t, bin, dir, "-shock", "ivjumprally", "-stopvariant", "fallcall:3")
	for name, r := range map[string]stressRun{"today": today, "fallcall:3": loose} {
		if len(r.ivjump) != 5 || r.ivjump[4] != "through" {
			t.Fatalf("%s: IVJUMP line %v: spot must rally through the book's call strike", name, r.ivjump)
		}
		peak, _ := strconv.ParseFloat(r.ivjump[2], 64)
		strike, _ := strconv.ParseFloat(r.ivjump[3], 64)
		if strike <= 0 || peak <= strike {
			t.Errorf("%s: peak %s not above the book's call strike %s", name, r.ivjump[2], r.ivjump[3])
		}
	}
	if loose.held < 1 {
		t.Errorf("fallcall:3 held no stop in the rally path")
	}
	if today.netPct == loose.netPct && today.stops == loose.stops {
		t.Errorf("both rows equal (net %.2f %%, stops %d): the looser stop's extra loss cannot be read", today.netPct, today.stops)
	}
}

// Scenario: the bot is unchanged — the other shocks ignore the new flags,
// and the default stop rule is today's.
func TestStressIVJump_DefaultsUnchanged(t *testing.T) {
	bin, dir := buildStress(t), stressBookDir(t)
	base := runStress(t, bin, dir, "-shock", "crash")
	withFlags := runStress(t, bin, dir, "-shock", "crash", "-ivjump", "6", "-ivjumphours", "48")
	if base.out != withFlags.out {
		t.Errorf("-ivjump changed -shock crash:\n%s\n---\n%s", base.out, withFlags.out)
	}
	if strings.Contains(base.out, "IVJUMP") || strings.Contains(base.out, "IV JUMP") {
		t.Errorf("-shock crash reports an IV jump:\n%s", base.out)
	}
	if !strings.Contains(base.out, "stop rule today") {
		t.Errorf("the default stop rule is not today's:\n%s", base.out)
	}
	if v, _ := replay.ParseStopVariant(""); v != (replay.StopVariant{}) {
		t.Errorf("default stop variant %v, want today's", v)
	}
}

// Scenario: a hedge-only bot (#1061) holds no options, so its captured account
// shows no IM to calibrate the margin model from. The stress runs on the model
// as it is: every figure a number, never the NaN that broke cmd/evidence's
// JSON for mvp in 2026-W52.
func TestStress_EmptyBookHasNoNaN(t *testing.T) {
	bin, dir := buildStress(t), stressBookDir(t)
	empty := map[string]any{
		"positions.json": map[string]any{"strangles": []any{}},
		"account.json": map[string]any{"snapshot": map[string]any{"assets": []any{
			map[string]any{"currency": "BTC", "margin_balance": 0.5, "initial_margin": 0, "maintenance_margin": 0},
		}}},
	}
	for name, v := range empty {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := runStress(t, bin, dir)
	if strings.Contains(r.out, "NaN") || math.IsNaN(r.worstMM) || math.IsNaN(r.netPct) {
		t.Fatalf("an empty book's stress has NaN figures:\n%s", r.out)
	}
}
