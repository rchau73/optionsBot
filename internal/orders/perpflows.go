package orders

import (
	"math"
	"time"

	"optionsbot/internal/hedge"
)

// The futures hedge's perpetual rebuilt from the journal's hedge_fill and
// hedge_closed lines (#665, #1045): one calculation for the monitor's income
// (internal/api) and the weekly evidence (internal/evidence). The realised
// P&L comes from the benchmark's own book (hedge.PerpBook, inverse); a line
// journals Deribit's running funding figure, so a line's funding is the change
// since the line before, and a perpetual that goes flat starts again at 0.

// PerpFlatUSD is the size under which the perpetual counts as closed: the
// strategy's own test.
const PerpFlatUSD = 0.5

// PerpFlow is what one fill added to the hedge's result, in coin, and the
// perpetual it left open (SizeUSD signed, AvgPrice), which the evidence marks
// at later spots.
type PerpFlow struct {
	At           time.Time
	Spot         float64 // USD, the price the flow is valued at
	Fills        int
	RealisedCoin float64
	FeesCoin     float64
	FundingCoin  float64
	SizeUSD      float64 // the perpetual open after the flow
	AvgPrice     float64
}

// NetCoin is the flow's result: realised − fees + funding.
func (f PerpFlow) NetCoin() float64 { return f.RealisedCoin - f.FeesCoin + f.FundingCoin }

// FillPrice is the price a fill is booked at: its own, else the spot on its line.
func (f PerpFill) FillPrice() float64 {
	if f.Price > 0 {
		return f.Price
	}
	return f.Spot
}

// PerpFlows walks fills (oldest first) through the perpetual's book, one flow
// per fill. reading is the funding reading of the open position after the
// last fill (0 once flat), from which the caller books later funding.
func PerpFlows(fills []PerpFill) (flows []PerpFlow, reading float64) {
	var book hedge.PerpBook
	for _, f := range fills {
		price := f.FillPrice()
		usd := f.FilledUSD
		if f.Side == hedge.SideSell {
			usd = -usd
		}
		before := book.Realised
		book.Book(usd, price, f.FeeCoin)
		flows = append(flows, PerpFlow{At: f.At, Spot: price, Fills: 1, RealisedCoin: book.Realised - before,
			FeesCoin: f.FeeCoin, FundingCoin: f.FundingCoin - reading, SizeUSD: book.SizeUSD, AvgPrice: book.AvgPrice})
		reading = f.FundingCoin
		if math.Abs(book.SizeUSD) < PerpFlatUSD {
			reading = 0
		}
	}
	return flows, reading
}
