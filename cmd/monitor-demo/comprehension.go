package main

import (
	"fmt"
	"math/rand"
	"time"

	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

// -scenario comprehension (#1048): the screen of a comprehension round
// (docs/product/education/comprehension-run-sheet.md). It holds everything a
// task asks about — three strangles, closed months, a last trade with its
// reason, an entry the bot skipped, and puts a person may close by hand — and
// it is held still and seeded, so every participant sees the same figures,
// also after the restart between two of them.
//
// The story is one a real bot can be in: the gamma regime is confirmed
// negative in a bear trend, so the bot sells no new puts and the ones it
// holds may be closed from the monitor. The price is just under the gamma flip,
// inside the buffer, so nothing is being shed. The demo serves no close route:
// pressing "Buy back at market" closes nothing.

// The marks as a multiple of the entry price: the calls gained, the puts lost,
// so the open P&L has both signs and is not zero.
const (
	comprehensionCallMark = 0.70
	comprehensionPutMark  = 1.15
)

// comprehensionFlip is the gamma flip against spot: above it (a negative
// regime), closer than the shed's buffer.
const comprehensionFlip = 1.02

// comprehensionTradeAgo is how long before the start the last trade was.
const comprehensionTradeAgo = 50 * time.Minute

// comprehensionSeed fixes the made-up income and P&L history of a round.
const comprehensionSeed = 1

// demoRand draws the demo's past (closed trades, P&L history): the same
// figures on every start of a comprehension round, new ones otherwise.
func demoRand(scenario string) *rand.Rand {
	seed := time.Now().UnixNano()
	if scenario == scenarioComprehension {
		seed = comprehensionSeed
	}
	return rand.New(rand.NewSource(seed))
}

// setUpComprehension prices the book and journals the skipped entry. Call
// before run.
func (s *simulation) setUpComprehension() {
	for _, l := range s.legs {
		l.mark = l.entry * comprehensionCallMark
		if l.typ == "put" {
			l.mark = l.entry * comprehensionPutMark
		}
	}
	slot := s.legs[0].slot
	s.journal.LogSkipped(strategy.SkipRegimeSide+": "+s.comprehensionBlock("put")+" (demo)", s.ctx(nil, &slot))
}

// comprehensionLastTrade is the newest trade: a call bought back for a profit.
func comprehensionLastTrade(rp orders.Replay, spot, scale float64, now time.Time) orders.Replay {
	const pnl = 0.0026
	rp.Events++
	rp.Trades = append(rp.Trades, orders.Trade{Seq: rp.Events, At: now.Add(-comprehensionTradeAgo), Kind: "close", Instrument: "demo-call",
		OptionType: "call", Qty: 0.3, Reason: "roi_target", Detail: "take-profit: the call had earned its target share of the premium (demo)",
		PnL: pnl * scale, PnLUSD: pnl * spot, Spot: spot})
	return rp
}

// comprehensionSMA is a bear trend: the price under SMA9, SMA9 under SMA21.
func (s *simulation) comprehensionSMA() strategy.SMALevels {
	l := s.smaLevels()
	l.SMA9, l.SMA21 = s.base*1.01, s.base*1.025
	l.TrendDir, l.Reason = strategy.SMATrendOf(l.Price, l.SwingHigh, l.SwingLow, l.SMA9, l.SMA21)
	l.Trend = map[int]string{1: "bull", -1: "bear", 0: "neutral"}[l.TrendDir]
	return l
}

// comprehensionBlock is the regime-side rule's own answer for optType.
func (s *simulation) comprehensionBlock(optType string) string {
	sma := s.comprehensionSMA()
	structure := strategy.TrendStructure(sma.Price, sma.SMA9, sma.SMA21)
	return strategy.RegimeSideBlockReason(optType, sma.TrendDir, structure, s.riskStatus(time.Now()))
}

// comprehensionManualClose is what the bot says about closing a leg by hand:
// allowed on the side it no longer sells, as the strategy decides it.
func (s *simulation) comprehensionManualClose(optType string, now time.Time) strategy.ManualCloseView {
	sma := s.comprehensionSMA()
	structure := strategy.TrendStructure(sma.Price, sma.SMA9, sma.SMA21)
	if why := strategy.ManualCloseBlockReason(optType, sma.TrendDir, structure, s.riskStatus(now)); why != "" {
		return strategy.ManualCloseView{Reason: why}
	}
	return strategy.ManualCloseView{Allowed: true, Reason: s.comprehensionBlock(optType),
		After: fmt.Sprintf("repair is held as after a stop-out: no re-sell while the confirmed regime is negative or entries are frozen, and not before %s (%dh cooldown)",
			now.Add(demoRepairCooldownHours*time.Hour).UTC().Format("Jan 2 15:04 UTC"), demoRepairCooldownHours)}
}
