package tests

import (
	"strings"
	"testing"
	"time"

	"optionsbot/internal/api"
	"optionsbot/internal/marketdata"
	"optionsbot/internal/orders"
)

// The DVOL sanity gate (#796): a live DVOL reading the market does not
// support is kept out of the tracker, so the flip buffer and the IV
// percentile keep the last good value.

var gateT0 = time.Date(2026, 11, 14, 5, 36, 0, 0, time.UTC)

func reading(min float64, value, spot, atm float64) marketdata.DVOLReading {
	return marketdata.DVOLReading{At: gateT0.Add(time.Duration(min * float64(time.Minute))), Value: value, Spot: spot, ATMIV: atm}
}

// check is CheckDVOL as "is the reading itself used".
func check(g *marketdata.DVOLGate, r marketdata.DVOLReading, inUse float64) (bool, *marketdata.DVOLRejection) {
	use, rej := g.CheckDVOL(r, inUse)
	return use > 0 && use == r.Value, rej
}

// Scenario: a long disagreement falls back to the marks (#932).
func TestDVOLGate_LongMarksDisagreementFallsBackToTheMarks(t *testing.T) {
	var g marketdata.DVOLGate
	// 2026-11-26: the startup value 75.5, testnet DVOL ~78–82, marks ≈ 50.
	use, rej := g.CheckDVOL(reading(0, 82.1, 91000, 48.8), 75.5)
	if use != 0 || rej == nil || rej.Reason != marketdata.DVOLReasonMarks || rej.Kept != 75.5 {
		t.Fatalf("the first reading off the marks is rejected, 75.5 kept: use=%v %+v", use, rej)
	}
	hold := marketdata.DVOLMarksFallbackAfter.Minutes()
	if use, _ := g.CheckDVOL(reading(hold-1, 78.2, 91000, 50.3), 75.5); use != 0 {
		t.Errorf("before the hold the value in use stays, got use=%v", use)
	}
	use, rej = g.CheckDVOL(reading(hold, 78.2, 91000, 50.3), 75.5)
	if use != 50.3 {
		t.Fatalf("after %v the marks' ATM IV 50.3 is used, got %v", marketdata.DVOLMarksFallbackAfter, use)
	}
	if rej == nil || rej.Reason != marketdata.DVOLReasonMarksFallback || rej.Kept != 50.3 || rej.Value != 78.2 ||
		!strings.Contains(rej.Detail, "78.2") || !strings.Contains(rej.Detail, "50.3") ||
		!strings.Contains(rej.Detail, "75.5") || !strings.Contains(rej.Detail, "2h0m") ||
		!strings.Contains(rej.Detail, marketdata.DVOLFallbackMarker) {
		t.Errorf("the fallback is reported with DVOL, the marks, the value replaced and the age: %+v", rej)
	}
	// It goes on silently, following the marks, however long it lasts.
	for i, atm := range []float64{49.6, 51, 50.2} {
		at := hold + 30*float64(i+1)
		if use, rej := g.CheckDVOL(reading(at, 80, 91000, atm), 50.3); use != atm || rej != nil {
			t.Errorf("minute %.0f: the marks' %v used without a new line, got use=%v rej=%+v", at, atm, use, rej)
		}
	}
	// A few minutes without marks: the marks' last value stays.
	last := hold + 90
	if use, rej := g.CheckDVOL(reading(last+5, 80, 91000, 0), 50.2); use != 0 || rej != nil {
		t.Errorf("marks paused: nothing recorded, got use=%v rej=%+v", use, rej)
	}
	// DVOL back in line with the marks: the reading itself is used, the episode ends.
	if ok, rej := check(&g, reading(last+10, 55, 91000, 50), 50.2); !ok || rej != nil {
		t.Errorf("DVOL within ×/÷ 1.5 of the marks is used again, got ok=%v %+v", ok, rej)
	}
	// A new episode starts from scratch: rejected, the hold counted again.
	use, rej = g.CheckDVOL(reading(last+11, 90, 91000, 50), 55)
	if use != 0 || rej == nil || rej.Reason != marketdata.DVOLReasonMarks {
		t.Errorf("a new disagreement is rejected first, got use=%v %+v", use, rej)
	}
}

// Scenario (#957): DVOL hovering at the 1.5× limit is one episode, so the
// 2-hour fallback applies (mvp BTC 2026-12-01: DVOL 69–71, marks 44–47,
// 192 episodes and no fallback before the hysteresis).
func TestDVOLGate_HoveringAtTheLimitIsOneEpisode(t *testing.T) {
	var g marketdata.DVOLGate
	check(&g, reading(-1, 60, 91000, 46), 0) // 1.30×: accepted, no episode
	hold := marketdata.DVOLMarksFallbackAfter.Minutes()
	var lines []*marketdata.DVOLRejection
	for m := 0.0; m < hold; m += 2 {
		v := 70.6 // 1.53×: rejected
		if int(m)%4 == 2 {
			v = 68.5 // 1.49×: within the limit, but not enough to end the episode
		}
		use, rej := g.CheckDVOL(reading(m, v, 91000, 46), 60)
		if use != 0 {
			t.Fatalf("minute %.0f: DVOL %v (%.2f×) inside a running episode must not be used, got %v", m, v, v/46, use)
		}
		if rej != nil {
			lines = append(lines, rej)
		}
	}
	// One line for the episode, then the re-reports at 30, 60 and 90 minutes.
	if len(lines) != 4 || lines[0].Reason != marketdata.DVOLReasonMarks || strings.Contains(lines[0].Detail, "since") {
		t.Fatalf("one episode and its three 30-min re-reports expected, got %d: %+v", len(lines), lines)
	}
	if !strings.Contains(lines[1].Detail, "limit ×/÷ 1.4") || !strings.Contains(lines[1].Detail, "rejecting since 30m") {
		t.Errorf("a re-report names the re-accept limit and the age: %q", lines[1].Detail)
	}
	use, rej := g.CheckDVOL(reading(hold, 69, 91000, 46), 60)
	if use != 46 || rej == nil || rej.Reason != marketdata.DVOLReasonMarksFallback {
		t.Fatalf("after 2 h the marks' 46 is used, reported once: use=%v %+v", use, rej)
	}
	// In the fallback a reading at 1.45× does not end it; one at 1.35× does.
	if use, rej := g.CheckDVOL(reading(hold+5, 66.7, 91000, 46), 46); use != 46 || rej != nil {
		t.Errorf("1.45× during the fallback: the marks stay, silently, got use=%v rej=%+v", use, rej)
	}
	if ok, rej := check(&g, reading(hold+10, 62.1, 91000, 46), 46); !ok || rej != nil {
		t.Errorf("1.35× ends the fallback: the reading is used, got ok=%v %+v", ok, rej)
	}
	// With no episode running, the full 1.5× applies again.
	if ok, _ := check(&g, reading(hold+11, 68.5, 91000, 46), 62.1); !ok {
		t.Error("1.49× with no episode running must be accepted")
	}
}

// Below the marks the re-accept limit mirrors: ÷ 1.4 ends an episode, ÷ 1.45 does not.
func TestDVOLGate_ReacceptBelowTheMarks(t *testing.T) {
	var g marketdata.DVOLGate
	if _, rej := g.CheckDVOL(reading(0, 30, 91000, 46), 40); rej == nil {
		t.Fatal("÷ 1.53 is rejected")
	}
	if ok, _ := check(&g, reading(1, 31.7, 91000, 46), 40); ok {
		t.Error("÷ 1.45 inside the episode must stay rejected")
	}
	if ok, _ := check(&g, reading(2, 33.5, 91000, 46), 40); !ok {
		t.Error("÷ 1.37 ends the episode")
	}
}

// Without marks for longer than DVOLHoldMax, a fallback hands over to the
// jump rule, compared with the marks' value it used: the gate never sticks.
func TestDVOLGate_FallbackWithoutMarksEndsAfterTheHold(t *testing.T) {
	var g marketdata.DVOLGate
	g.CheckDVOL(reading(0, 80, 91000, 50), 75.5)
	hold := marketdata.DVOLMarksFallbackAfter.Minutes()
	if use, _ := g.CheckDVOL(reading(hold, 80, 91000, 50), 75.5); use != 50 {
		t.Fatalf("fallback expected, got use=%v", use)
	}
	if use, _ := g.CheckDVOL(reading(hold+29, 80, 91000, 0), 50); use != 0 {
		t.Errorf("29 min without marks: the fallback value stays, got use=%v", use)
	}
	if ok, _ := check(&g, reading(hold+31, 80, 91000, 0), 50); !ok {
		t.Error("over 30 min without marks the reading is taken: nothing is held for ever")
	}
}

// A jump episode (no marks) never falls back: there is nothing to fall back to.
func TestDVOLGate_JumpEpisodeHasNoFallback(t *testing.T) {
	var g marketdata.DVOLGate
	g.CheckDVOL(reading(0, 40, 66800, 0), 0)
	g.CheckDVOL(reading(1, 80, 66800, 0), 40)
	if use, rej := g.CheckDVOL(reading(10, 80, 66800, 0), 40); use != 0 || rej != nil {
		t.Errorf("within the hold: rejected silently, got use=%v rej=%+v", use, rej)
	}
	at := marketdata.DVOLMarksFallbackAfter.Minutes() + 1
	if use, _ := g.CheckDVOL(reading(at, 80, 66800, 0), 40); use != 80 {
		t.Errorf("past the hold the jump rule takes the reading itself, got use=%v", use)
	}
}

// The monitor's plain words tell a fallback from a rejection, reading the
// detail the gate itself writes.
func TestDVOLGate_PlainWordsNameTheFallback(t *testing.T) {
	var g marketdata.DVOLGate
	_, first := g.CheckDVOL(reading(0, 82, 91000, 50), 75.5)
	_, fb := g.CheckDVOL(reading(marketdata.DVOLMarksFallbackAfter.Minutes(), 80, 91000, 50), 75.5)
	if first == nil || fb == nil {
		t.Fatalf("a rejection then a fallback expected, got %+v / %+v", first, fb)
	}
	for _, c := range []struct{ detail, want string }{
		{first.Detail, "The last good reading stays in use"},
		{fb.Detail, "uses the options' own at-the-money volatility"},
	} {
		plain, unknown := api.ExplainEvent(event(orders.EventRisk, map[string]any{"change": orders.RiskDVOLRejected, "detail": c.detail}))
		if unknown != "" || !strings.Contains(plain, c.want) {
			t.Errorf("%q: %q (unknown %q), want %q", c.detail, plain, unknown, c.want)
		}
	}
}

// Scenario: a single bad print is still ignored.
func TestDVOLGate_SingleBadPrintIsStillIgnored(t *testing.T) {
	var g marketdata.DVOLGate
	g.CheckDVOL(reading(0, 50, 91000, 50), 0)
	use, rej := g.CheckDVOL(reading(1, 90, 91000, 50), 50)
	if use != 0 || rej == nil || rej.Kept != 50 || rej.Reason != marketdata.DVOLReasonMarks {
		t.Errorf("one reading of 90 against marks of 50: 50 stays, got use=%v %+v", use, rej)
	}
	if ok, _ := check(&g, reading(2, 51, 91000, 50), 50); !ok {
		t.Error("the next good reading is used")
	}
}

// Scenario: an implausible DVOL jump is not used (no option marks: the jump rule).
func TestDVOLGate_ImplausibleJumpIsNotUsed(t *testing.T) {
	var g marketdata.DVOLGate
	if ok, _ := check(&g, reading(0, 40.9, 66800, 0), 0); !ok {
		t.Fatal("the first reading must be accepted")
	}
	ok, rej := check(&g, reading(8, 110.7, 67100, 0), 40.9) // spot +0.45 %
	if ok || rej == nil {
		t.Fatalf("a +170 %% jump with spot flat must be rejected, got ok=%v rej=%v", ok, rej)
	}
	if rej.Reason != "jump" || rej.Value != 110.7 || rej.Kept != 40.9 ||
		!strings.Contains(rej.Detail, "110.7") || !strings.Contains(rej.Detail, "40.9") {
		t.Errorf("the rejection must name both values: %+v", rej)
	}
	// Later readings of the same episode are rejected without a new line.
	if ok, rej := check(&g, reading(9, 111, 67000, 0), 40.9); ok || rej != nil {
		t.Errorf("the episode goes on silently, got ok=%v rej=%v", ok, rej)
	}
	// The 2026-11-14 staircase: each step is a jump from the last good value.
	var s marketdata.DVOLGate
	check(&s, reading(0, 56, 66800, 0), 0)
	for i, v := range []float64{72, 84, 103, 111} {
		if ok, _ := check(&s, reading(float64(2*i+2), v, 66800, 0), 56); ok {
			t.Errorf("staircase step %.0f with spot flat must be rejected", v)
		}
	}
}

// Scenario: an implausible DVOL jump is not used (the option marks disagree).
func TestDVOLGate_ReadingFarFromTheMarksIsNotUsed(t *testing.T) {
	var g marketdata.DVOLGate
	check(&g, reading(0, 46.3, 65800, 40), 0)
	ok, rej := check(&g, reading(170, 123.5, 65800, 39.5), 46.3) // 2026-11-15 09:00
	if ok || rej == nil || rej.Reason != "marks" || rej.ATMIV != 39.5 {
		t.Fatalf("DVOL 3× the marks' ATM IV must be rejected, got ok=%v %+v", ok, rej)
	}
	// It stays rejected however long the marks disagree, re-reported every 30 min.
	if ok, rej := check(&g, reading(190, 120, 65800, 40), 46.3); ok || rej != nil {
		t.Errorf("within 30 min: rejected silently, got ok=%v rej=%v", ok, rej)
	}
	ok, rej = check(&g, reading(201, 120, 65800, 40), 46.3)
	if ok || rej == nil || !strings.Contains(rej.Detail, "rejecting since 31m") {
		t.Errorf("a long episode is reported again with its age, got ok=%v %+v", ok, rej)
	}
	// Back in line with the marks: accepted, the episode ends.
	if ok, _ := check(&g, reading(202, 44, 65800, 40), 46.3); !ok {
		t.Error("a reading close to the marks must be accepted")
	}
}

// Scenario: a real vol spike is still followed.
func TestDVOLGate_RealVolSpikeIsFollowed(t *testing.T) {
	// The marks rose with it.
	var g marketdata.DVOLGate
	check(&g, reading(0, 40, 100000, 38), 0)
	if ok, rej := check(&g, reading(60, 70, 92000, 64), 40); !ok {
		t.Errorf("DVOL 70 with marks at 64 must be accepted, got %+v", rej)
	}
	// No marks: spot fell 8 %, so the jump has a market behind it.
	var j marketdata.DVOLGate
	check(&j, reading(0, 40, 100000, 0), 0)
	if ok, rej := check(&j, reading(60, 70, 92000, 0), 40); !ok {
		t.Errorf("DVOL 40 → 70 with spot −8 %% must be accepted, got %+v", rej)
	}
}

func TestDVOLGate_EdgeCases(t *testing.T) {
	// A move within 25 % is not a jump.
	var g marketdata.DVOLGate
	check(&g, reading(0, 40, 66800, 0), 0)
	if ok, _ := check(&g, reading(1, 49.9, 66800, 0), 40); !ok {
		t.Error("+24.75 % must be accepted")
	}
	// A drop is a jump too.
	var d marketdata.DVOLGate
	check(&d, reading(0, 127.3, 63900, 0), 0)
	if ok, _ := check(&d, reading(1, 46.3, 63900, 0), 127.3); ok {
		t.Error("−64 % with spot flat must be rejected")
	}
	// Without marks a jump is held off at most 30 min, then the level is taken.
	var h marketdata.DVOLGate
	check(&h, reading(0, 40, 66800, 0), 0)
	check(&h, reading(1, 80, 66800, 0), 40)
	if ok, _ := check(&h, reading(30, 80, 66800, 0), 40); ok {
		t.Error("29 min into the episode: still rejected")
	}
	if ok, _ := check(&h, reading(31, 80, 66800, 0), 40); !ok {
		t.Error("30 min into the episode the new level must be accepted")
	}
	// Spot unknown counts as no move: the jump is rejected.
	var u marketdata.DVOLGate
	check(&u, reading(0, 40, 0, 0), 0)
	if ok, _ := check(&u, reading(1, 90, 0, 0), 40); ok {
		t.Error("a jump with spot unknown must be rejected")
	}
	// Marks decide over the jump rule: within ×/÷ 1.5 of them, accepted.
	var m marketdata.DVOLGate
	check(&m, reading(0, 40, 66800, 0), 0)
	if ok, _ := check(&m, reading(1, 58, 66800, 40), 40); !ok {
		t.Error("1.45× the marks must be accepted even as a jump")
	}
	// The first reading far from the marks is rejected; the startup value stays.
	var f marketdata.DVOLGate
	ok, rej := check(&f, reading(0, 125, 66800, 40), 55)
	if ok || rej == nil || rej.Kept != 55 {
		t.Errorf("a first reading 3× the marks must be rejected, keeping 55: ok=%v %+v", ok, rej)
	}
}

func TestDVOLGate_ATMMarkIV(t *testing.T) {
	now := gateT0
	opt := func(dte int, strike float64, typ string, iv float64, age time.Duration) *marketdata.Instrument {
		i := &marketdata.Instrument{Strike: strike, OptionType: typ, Expiry: now.Add(time.Duration(dte)*24*time.Hour + time.Hour)}
		i.Greeks.IV = iv
		if age >= 0 {
			i.UpdatedAt = now.Add(-age)
		}
		return i
	}
	insts := []*marketdata.Instrument{
		opt(28, 66000, "call", 0.40, time.Second), opt(28, 66000, "put", 0.42, time.Second),
		opt(28, 70000, "call", 0.55, time.Second), // farther from spot
		opt(3, 66000, "call", 0.90, time.Second),  // under 7 DTE
		opt(60, 66000, "call", 0.60, time.Second), // farther from 30 DTE
		opt(31, 66000, "call", 0.99, -1),          // never quoted
		opt(32, 66000, "call", 0.99, time.Hour),   // stale ticker
	}
	if got := marketdata.ATMMarkIV(insts, 66500, now); got < 40.99 || got > 41.01 {
		t.Errorf("ATM IV = mean of the 28-DTE 66000 call and put = 41, got %v", got)
	}
	if got := marketdata.ATMMarkIV(insts, 0, now); got != 0 {
		t.Errorf("spot unknown: 0, got %v", got)
	}
	if got := marketdata.ATMMarkIV(insts[3:4], 66500, now); got != 0 {
		t.Errorf("only a 3-DTE option: 0, got %v", got)
	}
	if got := marketdata.ATMMarkIV(nil, 66500, now); got != 0 {
		t.Errorf("no instruments: 0, got %v", got)
	}
}

// The manager applies the gate to live pushes: the flip buffer (DVOL) and
// the IV percentile keep the last good value, and the rejection is queued once.
func TestMarketData_RejectsImplausibleDVOLPush(t *testing.T) {
	gw := newFakeFeedGateway()
	gw.results["public/get_instruments"] = instrumentsJSON(time.Now(), 24)
	m := startManager(t, gw)

	gw.push("deribit_price_index.btc_usd", `{"index_name":"btc_usd","price":66800}`)
	gw.push("deribit_volatility_index.btc_usd", `{"volatility":40.9,"index_name":"btc_usd"}`)
	eventually(t, time.Second, "first DVOL applied", func() bool { return m.DVOL() == 40.9 })
	pct := m.IVPercentile()

	gw.push("deribit_volatility_index.btc_usd", `{"volatility":110.7,"index_name":"btc_usd"}`)
	gw.push("deribit_volatility_index.btc_usd", `{"volatility":111.2,"index_name":"btc_usd"}`)
	gw.push("deribit_price_index.btc_usd", `{"index_name":"btc_usd","price":66801}`) // marker
	eventually(t, time.Second, "marker processed", func() bool { return m.UnderlyingPrice() == 66801 })

	if m.DVOL() != 40.9 || m.IVPercentile() != pct {
		t.Errorf("the rejected readings must not be used: DVOL %v, percentile %v (was %v)", m.DVOL(), m.IVPercentile(), pct)
	}
	rej := m.TakeDVOLRejections()
	if len(rej) != 1 || rej[0].Value != 110.7 || rej[0].Kept != 40.9 {
		t.Fatalf("one rejection with both values, got %+v", rej)
	}
	if again := m.TakeDVOLRejections(); len(again) != 0 {
		t.Errorf("the queue is drained, got %+v", again)
	}
}

// The strategy journals each queued rejection as a dvol_rejected risk line.
func TestStrategy_JournalsDVOLRejected(t *testing.T) {
	f := newStrategyFixture(t)
	f.market.rejectDVOL(marketdata.DVOLRejection{Value: 110.7, Kept: 40.9, Reason: "jump",
		Detail: "DVOL 110.7 rejected, 40.9 kept: +171 % in 8m0s with spot +0.45 %"})
	f.startRun()

	eventually(t, 2*time.Second, "dvol_rejected journaled", func() bool {
		return len(f.journal.riskChanges(orders.RiskDVOLRejected)) > 0
	})
	got := f.journal.riskChanges(orders.RiskDVOLRejected)
	if len(got) != 1 || !strings.Contains(got[0].Detail, "110.7") || !strings.Contains(got[0].Detail, "40.9") {
		t.Errorf("one dvol_rejected line with both values, got %+v", got)
	}
}
