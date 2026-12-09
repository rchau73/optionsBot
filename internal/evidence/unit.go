package evidence

import (
	"strings"

	"optionsbot/internal/config"
)

// The unit of a bot's amounts (#1004). A BTC or ETH bot's P&L, fees and
// margin balance are its own coin; a SOL or XRP bot trades USDC-settled
// options, so its amounts are USDC (the P&L history's pnl_unit, read by
// perf.Summary.Unit) and are never labelled SOL or XRP. Holding the coin
// stays the benchmark for every bot: its spot is the coin's.

// AmountUnit is the unit of bot's amounts: the P&L history's own unit when
// it names one (perf.Summary.Unit), else the bot's settlement currency — the
// coin for BTC and ETH, USDC for a linear bot without a history point yet.
func AmountUnit(bot, pnlUnit string) string {
	if pnlUnit != "" {
		return pnlUnit
	}
	return config.SettlementCurrency(strings.ToUpper(bot))
}

// unitField is a report's "unit" field: empty while the amounts are the bot's
// own coin (a BTC or ETH report reads as before), else their unit.
func unitField(bot, pnlUnit string) string {
	if u := AmountUnit(bot, pnlUnit); u != strings.ToUpper(bot) {
		return u
	}
	return ""
}

// amountWord names the amounts' unit in a figure's name: "coin" for the bot's
// own coin ("Net return in coin"), else the unit ("Net return in USDC").
func amountWord(bot, unit string) string {
	if unit == "" || unit == strings.ToUpper(bot) {
		return "coin"
	}
	return unit
}

// LinearStressNote is why the standard shocks do not run on a linear bot's
// book: cmd/stress's paths and margin model are the inverse BTC/ETH options'
// (DVOL, a coin-margined account), not validated for a USDC-settled coin.
const LinearStressNote = "cmd/stress's standard shocks are validated for the inverse BTC and ETH options only " +
	"(DVOL paths, coin margin), not for a USDC-settled coin"
