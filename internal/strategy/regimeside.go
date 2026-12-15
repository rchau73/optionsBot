package strategy

import (
	"context"
	"log/slog"

	"optionsbot/internal/orders"
	"optionsbot/internal/risk"
)

// A confirmed negative gamma regime used to change only the IM limit (the
// lowest band): once confirmed it also lifted the freeze, and entries and
// top-ups sold both sides again in the middle of the move — 2026-10-09 00:00
// UTC, ETH in a bear trend topped up 2200-P and 2100-P. Dealers short gamma
// push price further the way it is going, so the side the trend runs toward
// is not sold; the other side still collects the rich premium. Stress test
// (19 paths, net of fees, vs holding): blocking all new risk instead cost
// ETH 21–27 %; this rule was +0.4–1.8 % on ETH and +20–24 % on BTC.

// The trend alone let puts through in a downtrend (#550). The SMA trend reads
// bear only while price is under SMA9; every bounce over it reads neutral, and
// in those minutes the regime-side rule sold puts with spot far under SMA21
// (2026-10-28 stable ETH: a 558-lot 2000-P repaired in a 40-second neutral,
// −16 ETH; 2026-11-23 the replay's 1500-P, shed at −10.7 ETH). Stable BTC on
// gex_direction: bias read neutral inside the flip buffer and the block never
// engaged (replay 2026-10-12 → 11-29: 0 side holds, −7.5 % vs −1.6 % on sma).
// So the side also stays held while the slow structure points that way
// (TrendStructure), whichever direction source is in use.

// TrendStructure is the slow SMA structure the regime-side hold also reads:
// −1 down (SMA9 < SMA21 and price under SMA21), +1 up (SMA9 > SMA21 and price
// over SMA21), 0 otherwise or without the SMAs. Pure.
func TrendStructure(price, sma9, sma21 float64) int {
	if price <= 0 || sma9 <= 0 || sma21 <= 0 {
		return 0
	}
	switch {
	case sma9 < sma21 && price < sma21:
		return -1
	case sma9 > sma21 && price > sma21:
		return 1
	}
	return 0
}

// RegimeSideBlockReason says why no new short of optType may be sold now (an
// entry, a top-up or a repair), or "" when it may: under a confirmed negative
// gamma regime, no puts in a bear trend or a down structure, and no calls in a
// bull trend or an up structure (structure from TrendStructure; 0 = none).
func RegimeSideBlockReason(optType string, trend, structure int, st risk.Status) string {
	if !st.RegimeUsed || !st.RegimeNegative {
		return ""
	}
	switch {
	case optType == "put" && trend < 0:
		return "confirmed negative gamma regime in a bear trend: no new puts"
	case optType == "call" && trend > 0:
		return "confirmed negative gamma regime in a bull trend: no new calls"
	case optType == "put" && trend == 0 && structure < 0:
		return "confirmed negative gamma regime in a downtrend (SMA9 < SMA21, price under SMA21): no new puts"
	case optType == "call" && trend == 0 && structure > 0:
		return "confirmed negative gamma regime in an uptrend (SMA9 > SMA21, price over SMA21): no new calls"
	}
	return ""
}

// cancelRegimeBlockedSides cancels every working entry, repair or top-up
// sell of a side the regime-side rule blocks now (cancelSide: the whole
// pending order, what filled is booked). No such sell is sent while the side
// is blocked, so one working is an order sent before the block: on
// 2026-10-20 an ETH put repair sent in a one-cycle neutral blip kept working
// after the trend turned bear again and filled 100 lots (#243). Run every
// cycle, so a block that starts at any point withdraws the order.
func (s *Strategy) cancelRegimeBlockedSides(ctx context.Context, dec GammaDecision, st risk.Status) {
	for _, optType := range []string{"put", "call"} {
		why := RegimeSideBlockReason(optType, dec.TrendDir, dec.Structure, st)
		if why == "" {
			continue
		}
		if n := s.cancelSide(ctx, optType, orders.TriggerRegimeSide, why); n > 0 {
			slog.Warn("regime side blocked: working sells of that side cancelled",
				"option_type", optType, "pending_cancelled", n, "trend", dec.Trend,
				"direction", dec.Direction, "reason", why)
		}
	}
}

// avoidsSide reports why a new short of optType may not be sold now: the GEX
// live signal sheds that side, or the confirmed regime and the trend block it.
func (d GammaDecision) avoidsSide(optType string, st risk.Status) string {
	if d.Sheds(optType) {
		return "GEX is shedding " + optType + "s"
	}
	return RegimeSideBlockReason(optType, d.TrendDir, d.Structure, st)
}
