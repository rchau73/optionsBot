package tests

import (
	"errors"
	"math"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/api"
	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

// cmd/monitor-demo -scenario good|mixed|drawdown (#203): demo data with
// losing months and a drawdown, served through the real API code.

type demoSummary struct {
	Holding struct {
		Nearest *struct {
			PutStrike  *float64 `json:"put_strike"`
			CallStrike *float64 `json:"call_strike"`
		} `json:"nearest"`
	} `json:"holding"`
	Income struct {
		Months []struct {
			Month        string  `json:"month"`
			RealisedCoin float64 `json:"realised_coin"`
			RealisedUSD  float64 `json:"realised_usd"`
			Closes       int     `json:"closes"`
		} `json:"months"`
		ThisMonth struct {
			RealisedCoin float64 `json:"realised_coin"`
		} `json:"this_month"`
	} `json:"income"`
	WorstCase struct {
		Available bool `json:"available"`
		Down      struct {
			LossCoin float64 `json:"loss_coin"`
		} `json:"down"`
		Up struct {
			LossCoin float64 `json:"loss_coin"`
		} `json:"up"`
	} `json:"worst_case"`
}

type demoStatus struct {
	Environment string `json:"environment"`
	Deployment  string `json:"deployment"`
	Version     string `json:"version"`
}

// Scenario: a losing month is served.
func TestMonitorDemo_MixedServesALosingMonth(t *testing.T) {
	get := demoAPI(t, "-scenario", "mixed")
	var s demoSummary
	get("/api/summary", &s)
	losing := 0
	for _, m := range s.Income.Months {
		if m.Closes > 0 && m.RealisedCoin < 0 && m.RealisedUSD < 0 {
			losing++
		}
	}
	if losing == 0 {
		t.Fatalf("no month with negative net income in coin and USD: %+v", s.Income.Months)
	}
	assertDemoMarker(t, get, "mixed")
}

// Scenario: drawdown — the worst case exceeds the latest month's income and
// an open leg is within 20 % of its stop mark.
func TestMonitorDemo_Drawdown(t *testing.T) {
	get := demoAPI(t, "-scenario", "drawdown")
	var s demoSummary
	get("/api/summary", &s)
	worst := max(s.WorstCase.Down.LossCoin, s.WorstCase.Up.LossCoin)
	if !s.WorstCase.Available || worst <= s.Income.ThisMonth.RealisedCoin {
		t.Errorf("worst case %.5f coin does not exceed this month's income %.5f", worst, s.Income.ThisMonth.RealisedCoin)
	}
	var positions struct {
		Strangles []struct {
			Legs []struct {
				Instrument   string  `json:"instrument"`
				Mark         float64 `json:"mark"`
				StopLossMark float64 `json:"stop_loss_mark"`
			} `json:"legs"`
		} `json:"strangles"`
	}
	get("/api/positions", &positions)
	near := false
	for _, st := range positions.Strangles {
		for _, l := range st.Legs {
			if l.StopLossMark > 0 && l.Mark < l.StopLossMark && l.Mark >= 0.8*l.StopLossMark {
				near = true
			}
		}
	}
	if !near {
		t.Errorf("no open leg within 20 %% of its stop mark: %+v", positions.Strangles)
	}
	assertDemoMarker(t, get, "drawdown")
}

// Scenario: good — steady income, no losing month; and clearly simulated.
func TestMonitorDemo_GoodIsSteadyAndMarked(t *testing.T) {
	get := demoAPI(t, "-scenario", "good")
	var s demoSummary
	get("/api/summary", &s)
	for _, m := range s.Income.Months {
		if m.Closes > 0 && m.RealisedCoin <= 0 {
			t.Errorf("month %s lost %.5f coin in the good scenario", m.Month, m.RealisedCoin)
		}
	}
	// The range bar's strikes (#320) come with the demo's nearest strangle.
	if n := s.Holding.Nearest; n == nil || n.PutStrike == nil || n.CallStrike == nil || *n.PutStrike >= *n.CallStrike {
		t.Errorf("nearest strangle %+v", n)
	}
	assertDemoMarker(t, get, "good")
}

// Scenario: default unchanged — no deployment marker added, still the demo.
func TestMonitorDemo_DefaultUnchanged(t *testing.T) {
	get := demoAPI(t)
	var st demoStatus
	get("/api/status", &st)
	if st.Deployment != "" || st.Version != "" || !strings.Contains(st.Environment, "demo") {
		t.Errorf("default demo status %+v", st)
	}
}

// cmd/monitor-demo -scenario hedged (#827): the default book with the futures
// hedge on, served through the real API code.

type hedgedMove struct {
	Spot        float64  `json:"spot"`
	LossCoin    float64  `json:"loss_coin"`
	LossUSD     float64  `json:"loss_usd"`
	PctOfEquity *float64 `json:"pct_of_equity"`
}

type hedgedSummary struct {
	Holding struct {
		Strangles int `json:"strangles"`
		Legs      int `json:"legs"`
	} `json:"holding"`
	WorstCase struct {
		Available bool       `json:"available"`
		Model     string     `json:"model"`
		Down      hedgedMove `json:"down"`
		Up        hedgedMove `json:"up"`
		Hedge     *struct {
			SizeUSD     float64    `json:"size_usd"`
			AvgPrice    float64    `json:"avg_price"`
			OptionsDown hedgedMove `json:"options_down"`
			OptionsUp   hedgedMove `json:"options_up"`
		} `json:"hedge"`
	} `json:"worst_case"`
	LastAction *struct {
		Kind       string  `json:"kind"`
		Instrument string  `json:"instrument"`
		Rule       string  `json:"rule"`
		Reason     string  `json:"reason"`
		Side       string  `json:"side"`
		SizeUSD    float64 `json:"size_usd"`
	} `json:"last_action"`
}

// Scenario: the hedged demo starts and says what it is.
func TestMonitorDemo_HedgedStartsAndSaysWhatItIs(t *testing.T) {
	get := demoAPI(t, "-scenario", "hedged")
	assertDemoMarker(t, get, "hedged")
	var h struct {
		Hedge struct {
			Enabled    bool    `json:"enabled"`
			Testnet    bool    `json:"testnet"`
			Instrument string  `json:"instrument"`
			PerpUSD    float64 `json:"perp_usd"`
			PerpAvg    float64 `json:"perp_avg_price"`
		} `json:"hedge"`
		Switchable bool `json:"switchable"`
	}
	get("/api/hedge", &h)
	if !h.Hedge.Enabled || !h.Hedge.Testnet || h.Hedge.Instrument != "BTC-PERPETUAL" || h.Hedge.PerpUSD == 0 || h.Hedge.PerpAvg <= 0 || h.Switchable {
		t.Errorf("/api/hedge %+v: want the hedge on, testnet, a BTC-PERPETUAL position, not switchable", h)
	}
	var s hedgedSummary
	get("/api/summary", &s)
	if s.WorstCase.Hedge == nil || s.WorstCase.Hedge.SizeUSD == 0 {
		t.Fatalf("/api/summary has no perpetual in its worst case: %+v", s.WorstCase)
	}
	// The perpetual is no fourth strangle.
	if s.Holding.Strangles != 3 || s.Holding.Legs != 6 {
		t.Errorf("holding %+v, want the default demo's 3 strangles and 6 legs", s.Holding)
	}
}

// Scenario: an unknown scenario is refused.
func TestMonitorDemo_UnknownScenarioIsRefused(t *testing.T) {
	out, err := exec.Command(buildDemo(t), "-scenario", "nothing").CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("-scenario nothing: err %v, want exit status 2\n%s", err, out)
	}
	for _, name := range []string{"good", "mixed", "drawdown", "hedged", "frozen", "comprehension"} {
		if !strings.Contains(string(out), name) {
			t.Errorf("the error %q does not list %s", out, name)
		}
	}
}

// Scenario: the worst case includes the hedge — read a few times while the
// demo runs (spot and the perpetual move).
func TestMonitorDemo_HedgedWorstCaseIncludesTheHedge(t *testing.T) {
	get := demoAPI(t, "-scenario", "hedged")
	for i := 0; i < 4; i++ {
		if i > 0 {
			time.Sleep(2 * time.Second)
		}
		var s hedgedSummary
		get("/api/summary", &s)
		wc := s.WorstCase
		if !wc.Available || wc.Hedge == nil || !strings.Contains(wc.Model, "perpetual") {
			t.Fatalf("read %d: worst case %+v: want one with the perpetual, labelled", i, wc)
		}
		h := wc.Hedge
		t.Logf("read %d: perpetual %.0f USD at %.0f; down %.5f (options %.5f), up %.5f (options %.5f) BTC",
			i, h.SizeUSD, h.AvgPrice, wc.Down.LossCoin, h.OptionsDown.LossCoin, wc.Up.LossCoin, h.OptionsUp.LossCoin)
		for _, m := range []struct {
			name          string
			hedged, alone hedgedMove
		}{{"down", wc.Down, h.OptionsDown}, {"up", wc.Up, h.OptionsUp}} {
			if m.hedged.LossCoin <= 0 || m.hedged.LossUSD <= 0 || m.hedged.PctOfEquity == nil || *m.hedged.PctOfEquity <= 0 {
				t.Errorf("read %d %s: %+v, want a loss in coin, USD and %% of equity", i, m.name, m.hedged)
			}
			// The figure is the options alone plus the hedge's share at the moved price.
			share := h.SizeUSD * (1/h.AvgPrice - 1/m.hedged.Spot)
			if want := m.alone.LossCoin - share; math.Abs(m.hedged.LossCoin-want) > 1e-9 {
				t.Errorf("read %d %s: %.9f BTC, want the options' %.9f less the perpetual's %.9f", i, m.name, m.hedged.LossCoin, m.alone.LossCoin, share)
			}
			if want := m.alone.LossUSD - share*m.hedged.Spot; math.Abs(m.hedged.LossUSD-want) > 1e-6 {
				t.Errorf("read %d %s: %.6f USD, want %.6f", i, m.name, m.hedged.LossUSD, want)
			}
		}
		// The key's note: the hedged figure is smaller than the options alone.
		if hedged, alone := max(wc.Down.LossCoin, wc.Up.LossCoin), max(h.OptionsDown.LossCoin, h.OptionsUp.LossCoin); hedged >= alone {
			t.Errorf("read %d: the larger hedged loss %.5f BTC is not smaller than the options alone %.5f BTC", i, hedged, alone)
		}
	}
}

// Scenario: the Last action can be a hedge trade — the hedge sells the
// perpetual at start, after the last option trade.
func TestMonitorDemo_HedgedLastActionIsAHedgeTrade(t *testing.T) {
	get := demoAPI(t, "-scenario", "hedged")
	want, _ := api.ExplainHedge(orders.HedgeFill)
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(250 * time.Millisecond) {
		var s hedgedSummary
		get("/api/summary", &s)
		if a := s.LastAction; a != nil && a.Kind == "hedge" {
			if a.Instrument != "BTC-PERPETUAL" || a.Rule != orders.HedgeFill || a.Reason != want || (a.Side != "sell" && a.Side != "buy") || a.SizeUSD <= 0 {
				t.Errorf("hedge last action %+v: want a BTC-PERPETUAL hedge_fill, sold or bought, with the hedge sentence", a)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no hedge trade as the last action within 30 s: %+v", s.LastAction)
		}
	}
}

// cmd/monitor-demo -scenario frozen (#975): a bot that opens nothing new,
// served through the real API code, so the idle note is the API's own.

// Scenario: the frozen demo says why it is not trading, and still answers the
// four questions — a book held, a losing month, a worst case, a last action.
func TestMonitorDemo_FrozenIsIdleOnPurpose(t *testing.T) {
	get := demoAPI(t, "-scenario", "frozen")
	assertDemoMarker(t, get, "frozen")
	var s struct {
		demoSummary
		Holding struct {
			Strangles int `json:"strangles"`
			Legs      int `json:"legs"`
			Calls     int `json:"calls"`
			Puts      int `json:"puts"`
		} `json:"holding"`
		LastAction *struct {
			Kind string `json:"kind"`
			Rule string `json:"rule"`
		} `json:"last_action"`
		Idle *api.Idle `json:"idle"`
	}
	get("/api/summary", &s)
	if s.Idle == nil || s.Idle.Reason != "risk_frozen" || !s.Idle.Blocked || !s.Idle.Held || s.Idle.Seq == 0 || s.Idle.Plain == "" || s.Idle.Detail == "" {
		t.Errorf("idle %+v: want risk_frozen, blocked, held, from a journal line with its sentence and numbers", s.Idle)
	}
	// One-sided on purpose: the stopped put's repair is held.
	if s.Holding.Strangles != 3 || s.Holding.Legs != 5 || s.Holding.Calls != 3 || s.Holding.Puts != 2 {
		t.Errorf("holding %+v: want 3 strangles, 5 legs (3 calls, 2 puts)", s.Holding)
	}
	if a := s.LastAction; a == nil || a.Kind != "close" || a.Rule != "stop_loss" {
		t.Errorf("last action %+v: want the put's stop-loss", a)
	}
	losing := 0
	for _, m := range s.Income.Months {
		if m.Closes > 0 && m.RealisedCoin < 0 && m.RealisedUSD < 0 {
			losing++
		}
	}
	if losing == 0 || !s.WorstCase.Available {
		t.Errorf("want a losing month and a worst case: months %+v, worst case %+v", s.Income.Months, s.WorstCase)
	}
	// The screens beyond the summary agree with the freeze (#978 review): the
	// regime is negative with the flip above spot, and the stopped put is a
	// held leg with its stop and cooldown, as a real bot serves it.
	var st struct {
		Market   orders.MarketSnapshot  `json:"market"`
		HeldLegs []strategy.HeldLegView `json:"held_legs"`
	}
	get("/api/status", &st)
	if m := st.Market; !strings.HasPrefix(m.GEXRegime, "NEGATIVE") || m.GammaFlip <= m.Spot {
		t.Errorf("market %+v: want a negative regime with the flip above spot", m)
	}
	if len(st.HeldLegs) != 1 {
		t.Fatalf("held legs %+v: want the stopped put only", st.HeldLegs)
	}
	if h := st.HeldLegs[0]; h.StrangleID != "st-3" || h.Missing != "put" || h.Rule != strategy.HoldStopped ||
		!strings.Contains(h.Reason, "entries frozen") || h.StoppedAt == nil || h.CooldownUntil == nil || !h.CooldownUntil.After(*h.StoppedAt) {
		t.Errorf("held leg %+v: want st-3's put held after its stop, entries frozen, with a cooldown", h)
	}
	// The journal says each reason in order: GEX wait, the freeze, the held repair.
	var feed struct {
		Events []struct {
			Event string `json:"event"`
			Data  struct {
				SkipReason string `json:"skip_reason"`
				Change     string `json:"change"`
			} `json:"data"`
		} `json:"events"`
	}
	get("/api/events", &feed)
	var seen []string
	for _, e := range feed.Events {
		switch {
		case e.Data.SkipReason != "":
			seen = append(seen, strings.SplitN(e.Data.SkipReason, ":", 2)[0])
		case e.Data.Change != "":
			seen = append(seen, e.Data.Change)
		}
	}
	if got := strings.Join(seen, ","); !strings.Contains(got, "gex_wait") || !strings.Contains(got, "frozen") || !strings.Contains(got, "repair_held") {
		t.Errorf("journal reasons %q: want gex_wait, frozen and repair_held", got)
	}
	// Nothing new is sold: the journal holds no submitted or filled order.
	// The demo's step() returns before any trade for frozen, so no wait is needed (a fixed sleep proved nothing, #978 review).
	for _, e := range feed.Events {
		if e.Event == orders.EventSubmitted || e.Event == orders.EventFilled {
			t.Errorf("frozen demo journaled %s", e.Event)
		}
	}
}

// cmd/monitor-demo -scenario comprehension (#1048): the screen of a
// comprehension round. Scenario: start a round — the demo monitor shows
// everything every task of comprehension-test.md asks about, and holds still.
func TestMonitorDemo_ComprehensionShowsEveryTask(t *testing.T) {
	get := demoAPI(t, "-scenario", "comprehension", "-tick", "20ms")
	assertDemoMarker(t, get, "comprehension")
	type summary struct {
		demoSummary
		Holding struct {
			Strangles int `json:"strangles"`
			Legs      int `json:"legs"`
		} `json:"holding"`
		Income struct {
			Months []struct {
				Month  string `json:"month"`
				Closes int    `json:"closes"`
			} `json:"months"`
			UnrealisedCoin float64 `json:"unrealised_coin"`
		} `json:"income"`
		LastAction *struct {
			Kind   string `json:"kind"`
			Rule   string `json:"rule"`
			Reason string `json:"reason"`
		} `json:"last_action"`
		Spot float64 `json:"spot"`
	}
	var s summary
	get("/api/summary", &s)
	// T1: what it holds.
	if s.Holding.Strangles != 3 || s.Holding.Legs != 6 {
		t.Errorf("T1: holding %+v, want 3 strangles and 6 legs", s.Holding)
	}
	// T2: money made (a closed month) and money not final (open P&L).
	closed := 0
	thisMonth := time.Now().UTC().Format("2006-01")
	for _, m := range s.Income.Months {
		if m.Month < thisMonth && m.Closes > 0 {
			closed++
		}
	}
	if closed == 0 || s.Income.UnrealisedCoin == 0 {
		t.Errorf("T2: %d closed months, open P&L %v: want both", closed, s.Income.UnrealisedCoin)
	}
	// T3: a worst case.
	if !s.WorstCase.Available || max(s.WorstCase.Down.LossCoin, s.WorstCase.Up.LossCoin) <= 0 {
		t.Errorf("T3: worst case %+v, want a loss", s.WorstCase)
	}
	// T4: the last trade with its reason, and a skipped entry.
	if a := s.LastAction; a == nil || a.Kind != "close" || a.Rule != "roi_target" || a.Reason == "" {
		t.Errorf("T4: last action %+v, want the take-profit with its reason", a)
	}
	var feed struct {
		Events []struct {
			Data struct {
				SkipReason string `json:"skip_reason"`
			} `json:"data"`
		} `json:"events"`
	}
	get("/api/events", &feed)
	skipped := false
	for _, e := range feed.Events {
		skipped = skipped || strings.HasPrefix(e.Data.SkipReason, strategy.SkipRegimeSide+":")
	}
	if !skipped {
		t.Errorf("T4: no skipped entry in the journal: %+v", feed.Events)
	}
	// T6: a put can be closed by hand (the Close… button), a call cannot.
	var st struct {
		Trend string `json:"trend"`
		Risk  struct {
			Status struct {
				Frozen         bool `json:"frozen"`
				RegimeNegative bool `json:"regime_negative"`
			} `json:"status"`
		} `json:"risk"`
	}
	get("/api/status", &st)
	// The regime is confirmed, so the Overview does not read "new trades paused".
	if rs := st.Risk.Status; rs.Frozen || !rs.RegimeNegative {
		t.Errorf("risk %+v: want a confirmed negative regime and no freeze", rs)
	}
	var positions struct {
		Strangles []strategy.StrangleView `json:"strangles"`
	}
	get("/api/positions", &positions)
	puts := 0
	for _, sv := range positions.Strangles {
		for _, l := range sv.Legs {
			mc := l.ManualClose
			if mc.Allowed != (l.OptionType == "put") || mc.Reason == "" || (mc.Allowed && mc.After == "") {
				t.Errorf("T6: %s %s manual close %+v: want it allowed on puts only, with its reason and what follows", l.OptionType, l.Instrument, mc)
			}
			if mc.Allowed {
				puts++
			}
		}
	}
	if puts != 3 || st.Trend != "bear" {
		t.Errorf("T6: %d puts closable, trend %q: want 3 in a bear trend", puts, st.Trend)
	}
	// Held still: dozens of ticks later every participant sees the same figures.
	time.Sleep(500 * time.Millisecond)
	var later summary
	get("/api/summary", &later)
	if later.Spot != s.Spot || later.Income.UnrealisedCoin != s.Income.UnrealisedCoin {
		t.Errorf("the screen moved: spot %v → %v, open P&L %v → %v", s.Spot, later.Spot, s.Income.UnrealisedCoin, later.Income.UnrealisedCoin)
	}
}

// Scenario: start a round, the next participant — the script restarts the demo
// between two people, and both see the same income and P&L chart (#1048).
func TestMonitorDemo_ComprehensionIsTheSameAfterARestart(t *testing.T) {
	read := func() (months any, lastPnL [2]float64) {
		get := demoAPI(t, "-scenario", "comprehension")
		var s demoSummary
		get("/api/summary", &s)
		var h struct {
			Points []struct {
				Realised   float64 `json:"realised"`
				Unrealised float64 `json:"unrealised"`
			} `json:"points"`
		}
		get("/api/pnl/history?range=1m", &h)
		if len(s.Income.Months) == 0 || len(h.Points) == 0 {
			t.Fatalf("%d months, %d P&L points: want both", len(s.Income.Months), len(h.Points))
		}
		// The newest point: older ones are bucketed by the clock, which moved.
		last := h.Points[len(h.Points)-1]
		return s.Income.Months, [2]float64{last.Realised, last.Unrealised}
	}
	months, pnl := read()
	monthsAgain, pnlAgain := read()
	if !reflect.DeepEqual(months, monthsAgain) {
		t.Errorf("monthly income changed on restart:\n%+v\n%+v", months, monthsAgain)
	}
	if pnl != pnlAgain {
		t.Errorf("P&L chart changed on restart: %v → %v", pnl, pnlAgain)
	}
}

// Scenario: clearly simulated — /api/status reports the demo deployment.
func assertDemoMarker(t *testing.T, get func(string, any), scenario string) {
	t.Helper()
	var st demoStatus
	get("/api/status", &st)
	if st.Deployment != "demo" || st.Version != "scenario "+scenario || !strings.Contains(st.Environment, "demo") {
		t.Errorf("status %+v: want deployment demo, version %q, a demo environment", st, "scenario "+scenario)
	}
}
