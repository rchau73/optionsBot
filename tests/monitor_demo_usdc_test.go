package tests

import (
	"math"
	"strings"
	"testing"
)

// cmd/monitor-demo -underlying SOL (#1018): a USDC-settled demo bot, so the
// phone check measures the monitor's USDC screens (the phone overview,
// Positions, Income, Worst case) as the SOL and XRP bots show them (#837).

// Scenario: the SOL demo serves its amounts in USDC — the status and income
// unit, linear option names, premiums the size of the BTC demo's valued at
// SOL's price, and strikes on SOL's own grid around its price.
func TestMonitorDemo_SOLServesAUSDCBot(t *testing.T) {
	get := demoAPI(t, "-underlying", "SOL", "-steady")
	var status struct {
		Unit       string `json:"unit"`
		Underlying string `json:"underlying"`
	}
	get("/api/status", &status)
	if status.Unit != "USDC" {
		t.Errorf("status unit %q, want USDC (underlying %q)", status.Unit, status.Underlying)
	}
	var summary struct {
		Income struct {
			Unit   string `json:"unit"`
			Months []struct {
				RealisedCoin float64 `json:"realised_coin"`
				RealisedUSD  float64 `json:"realised_usd"`
				Closes       int     `json:"closes"`
			} `json:"months"`
		} `json:"income"`
	}
	get("/api/summary", &summary)
	if summary.Income.Unit != "USDC" {
		t.Errorf("income unit %q, want USDC", summary.Income.Unit)
	}
	// A USDC result is dollars: the month's amount and its USD value agree.
	// An unscaled (coin) amount would differ from its USD value about 150 times;
	// no floor on the month's size, since random trades can net close to zero (#1023 review).
	for _, m := range summary.Income.Months {
		if m.Closes == 0 {
			continue
		}
		if math.Abs(m.RealisedCoin-m.RealisedUSD) > 0.01 {
			t.Errorf("month realised %.4f USDC vs %.4f USD: want the same dollar amount", m.RealisedCoin, m.RealisedUSD)
		}
	}
	var positions struct {
		Strangles []struct {
			Legs []struct {
				Instrument string  `json:"instrument"`
				Strike     float64 `json:"strike"`
				EntryPrice float64 `json:"entry_price"`
			} `json:"legs"`
		} `json:"strangles"`
	}
	get("/api/positions", &positions)
	legs := 0
	for _, st := range positions.Strangles {
		for _, l := range st.Legs {
			legs++
			if !strings.HasPrefix(l.Instrument, "SOL_USDC-") {
				t.Errorf("instrument %q: want a linear SOL_USDC- option", l.Instrument)
			}
			// 0.012–0.014 of a coin at SOL's 150: about 1.8–2.1 USDC.
			if l.EntryPrice < 1 || l.EntryPrice > 3 {
				t.Errorf("%s entry %.4f: want a premium in USDC (about 2)", l.Instrument, l.EntryPrice)
			}
			if l.Strike < 100 || l.Strike > 220 || math.Mod(l.Strike, 5) != 0 {
				t.Errorf("%s strike %.2f: want SOL's 5-wide grid around 150", l.Instrument, l.Strike)
			}
		}
	}
	if legs != 6 {
		t.Errorf("%d legs, want the demo's 3 strangles", legs)
	}
}

// Scenario: the BTC demo is unchanged by it — coin amounts and BTC- names.
func TestMonitorDemo_BTCStaysCoinSettled(t *testing.T) {
	get := demoAPI(t, "-steady")
	var status struct {
		Unit string `json:"unit"`
	}
	get("/api/status", &status)
	if status.Unit != "BTC" {
		t.Errorf("status unit %q, want BTC", status.Unit)
	}
	var positions struct {
		Strangles []struct {
			Legs []struct {
				Instrument string  `json:"instrument"`
				EntryPrice float64 `json:"entry_price"`
			} `json:"legs"`
		} `json:"strangles"`
	}
	get("/api/positions", &positions)
	for _, st := range positions.Strangles {
		for _, l := range st.Legs {
			if !strings.HasPrefix(l.Instrument, "BTC-") || strings.Contains(l.Instrument, ".") || l.EntryPrice > 0.1 {
				t.Errorf("%s entry %.4f: want a BTC- name with a whole strike and a premium in coin", l.Instrument, l.EntryPrice)
			}
		}
	}
}
