package main

import (
	"strconv"
	"strings"

	"optionsbot/internal/config"
)

// A USDC-settled demo bot (#1018): -underlying SOL (or XRP) serves a bot whose
// options settle in USDC, as the SOL and XRP bots do (#837), so the phone
// check can measure the monitor's USDC screens (the phone overview,
// Positions, Income, Worst case). The book is the BTC demo's, scaled: the
// same premiums and results in coin terms, valued at the coin's starting
// price, so every amount is in USDC (cents) and every figure moves alike.

// demoSpots is each demo coin's starting price; any other coin starts at BTC's.
var demoSpots = map[string]float64{"BTC": 100000, "ETH": 3500, "SOL": 150, "XRP": 2.5}

// demoSpot is underlying's starting price.
func demoSpot(underlying string) float64 {
	if spot, ok := demoSpots[strings.ToUpper(underlying)]; ok {
		return spot
	}
	return demoSpots["BTC"]
}

// amountScale turns the demo's coin-sized amounts into the bot's unit: 1 for a
// coin-settled bot (BTC, ETH: amounts in the coin), the coin's price for a
// USDC-settled one (amounts in USDC).
func amountScale(underlying string, spot float64) float64 {
	if config.IsLinear(underlying) {
		return spot
	}
	return 1
}

// instrumentPrefix is the start of the demo's option names: "BTC", or
// "SOL_USDC" for a USDC-settled coin, as Deribit names its linear options.
func instrumentPrefix(underlying string) string {
	if config.IsLinear(underlying) {
		return strings.ToUpper(underlying) + "_" + config.LinearSettlement
	}
	return underlying
}

// strikeStep is the demo's strike grid for a coin priced at spot.
func strikeStep(spot float64) float64 {
	switch {
	case spot >= 10000:
		return 1000
	case spot >= 1000:
		return 50
	case spot >= 100:
		return 5
	default:
		return 0.05
	}
}

// strikeText is a strike as an option name carries it: no trailing zeros.
func strikeText(strike float64) string {
	return strconv.FormatFloat(strike, 'f', -1, 64)
}
