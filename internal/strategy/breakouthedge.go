package strategy

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/marketdata"
	"optionsbot/internal/orders"
)

// The breakout method of the futures hedge (breakout.go has the signal): with
// the mode ON and method "breakout" the perpetual holds
// FixedBreakoutHedgeSharePct % of the margin balance long or short, the side the
// daily swing breakouts give, and the GEX shed keeps working (only the delta
// method replaces it). Orders, rate, halts, the ledger, the switch-off close
// and the kill switch are the delta method's (tradePerp, closePerp,
// flattenPerp). Inverse perpetuals only (BTC, ETH).

// DailyCandles reads a perpetual's daily candles (orders.Executor has it).
// The bot wires the mainnet one: testnet's perpetual trades away from the
// market, and the signal is the market's.
type DailyCandles interface {
	GetDailyCloses(ctx context.Context, instrument string, days int) ([]orders.DailyClose, error)
}

// breakoutFeed is the breakout method's loop-owned state.
type breakoutFeed struct {
	days     []orders.DailyClose // completed trading days, oldest first
	live     orders.DailyClose   // today's candle: the exchange's at the last read, then the cycle's prices
	readAt   time.Time
	failed   bool // the current read failure is logged
	state    BreakoutState
	key      string // the journaled signal (side, day, event)
	target   float64
	noLinear bool // the "inverse only" refusal is logged
}

// candleSource is the breakout signal's candles: the wired mainnet reader,
// else the trading exchange.
func (s *Strategy) candleSource() DailyCandles {
	if s.candles != nil {
		return s.candles
	}
	return s.exch
}

// refreshBreakout reads the daily candles when due (first use, every
// FixedBreakoutRefreshMinutes, a new trading day) and moves today's candle to
// spot. Only candles of days before today's trading day are closed: the
// signal judges a candle once Deribit has closed it, at 08:00 UTC.
func (s *Strategy) refreshBreakout(ctx context.Context, now time.Time, spot float64) {
	b := &s.fh.bo
	today := marketdata.TradingDay(now) // Deribit's candle of today closes at 08:00 UTC tomorrow
	if b.readAt.IsZero() || now.Sub(b.readAt) >= config.FixedBreakoutRefreshMinutes*time.Minute || !b.live.Date.Equal(today) {
		rows, err := s.candleSource().GetDailyCloses(ctx, s.perpName(), config.FixedBreakoutHistoryDays)
		switch {
		case err != nil || len(rows) == 0:
			if !b.failed {
				b.failed = true
				slog.Warn("breakout hedge: daily candles unreadable — the last ones are kept", "instrument", s.perpName(), "err", err)
			}
		default:
			b.failed, b.readAt = false, now
			b.days, b.live = ClosedCandles(rows, now)
		}
	}
	if !b.live.Date.Equal(today) {
		b.live = orders.DailyClose{Date: today}
	}
	b.live = extendCandle(b.live, spot)
}

// ClosedCandles splits Deribit's daily candles (oldest first, named by the
// trading day they start) at now, pure: the candles Deribit has closed —
// every day before now's trading day, one per day, the last read of a day
// winning — and today's open candle (zero when there is none). Before 08:00
// UTC (05:00 BRT) the candle of yesterday's date is still open: it is
// today's, never a close.
func ClosedCandles(rows []orders.DailyClose, now time.Time) (days []orders.DailyClose, live orders.DailyClose) {
	today := marketdata.TradingDay(now)
	for _, r := range rows {
		r.Date = r.Date.UTC().Truncate(24 * time.Hour)
		switch {
		case r.Date.Before(today):
			if n := len(days); n > 0 && days[n-1].Date.Equal(r.Date) {
				days[n-1] = r
			} else {
				days = append(days, r)
			}
		case r.Date.Equal(today):
			live = r
		}
	}
	return days, live
}

// breakoutHedge is the cycle's hedge under the breakout method.
func (s *Strategy) breakoutHedge(ctx context.Context, m marginState, spot float64, now time.Time) {
	if s.fh.kind.Linear {
		if !s.fh.bo.noLinear {
			s.fh.bo.noLinear = true
			slog.Error("breakout hedge: inverse perpetuals only — no hedge on this coin", "underlying", s.cfg.Underlying)
		}
		s.fh.health.NotFilled("the breakout method trades inverse perpetuals only")
		return
	}
	s.refreshBreakout(ctx, now, spot)
	if len(s.fh.bo.days) == 0 {
		s.fh.health.NotFilled("no daily candles for the breakout signal")
		return
	}
	st := BreakoutHedgeState(s.fh.bo.days, s.fh.bo.live, BreakoutParamsFor(s.cfg.Underlying))
	s.fh.bo.state = st
	s.noteBreakoutSignal(st)
	perp, err := s.readPerp(ctx)
	if err != nil {
		slog.Warn("breakout hedge: cannot read the perpetual position — no hedge this cycle", "err", err)
		s.fh.health.NotFilled("the perpetual position cannot be read")
		return
	}
	s.adoptPerpDrift(perp, spot)
	spec, err := s.perpSpec(ctx)
	if err != nil {
		slog.Warn("breakout hedge: no contract size — no hedge this cycle", "err", err)
		s.fh.health.NotFilled("the perpetual's contract size cannot be read")
		return
	}
	band := hedgeBand(m, s.cfg.Underlying, spot)
	s.fh.band = band
	if band <= 0 {
		return // margin unknown: nothing to size from
	}
	hold := s.breakoutJoin(st, spot, now)
	inUSD := m.usage.Unit != "" && m.usage.Unit != s.cfg.Underlying
	target := BreakoutTargetUSD(hold, m.usage.MarginBalance, inUSD, spot, config.FixedBreakoutHedgeSharePct)
	s.fh.bo.target = target
	side, usd := BreakoutOrder(target, perp.Size, band*spot, spec.ContractSize)
	if s.fh.health.Waiting(now) {
		return // halted: nothing until the re-check
	}
	if usd == 0 && !s.fh.health.Halted() {
		s.fh.rateNoted, s.fh.awayNoted = false, false
		s.fh.health.Holding()
		return
	}
	optDelta := s.state.TotalCoinDelta()
	perpDelta := s.perpDeltaOf(perp.Size, perpMark(perp, spot))
	s.tradePerp(ctx, now, perp, spec, spot, side, usd, optDelta, perpDelta, band,
		fmt.Sprintf("breakout hedge due (target %+.0f USD, held %+.0f USD)", target, perp.Size),
		func(price float64) string {
			why := "breakout signal: " + st.Detail()
			if j := s.fh.mode.BreakoutJoin; j != nil && j.Stopped {
				why += fmt.Sprintf("; the late join's own stop at %.2f was hit: closed until the signal changes", j.Stop)
			}
			return fmt.Sprintf("%s; target %d %% of the margin balance = %+.0f USD, held %+.0f USD: %s %s of %s at %.2f (IOC)",
				why, config.FixedBreakoutHedgeSharePct, target, perp.Size, side, s.perpAmount(usd), s.perpName(), price)
		})
}

// breakoutJoin keeps the bot's trade for the signal (hedge.BreakoutJoin, in
// the mode file) and returns the side to hold: the signal's, or 0 once a late
// join's own stop was hit (until the signal changes). Journaled as
// hedge_signal when a late join starts and when its stop is hit.
func (s *Strategy) breakoutJoin(st BreakoutState, spot float64, now time.Time) int {
	prev := s.fh.mode.BreakoutJoin
	pct := BreakoutParamsFor(s.cfg.Underlying).JoinStopPct()
	j := BreakoutJoinFor(prev, st, spot, now, pct)
	if j != prev {
		s.fh.mode.BreakoutJoin, s.fh.dirty = j, true
		if j != nil && j.Late {
			s.breakoutJoinNote(fmt.Sprintf("breakout hedge joined the %s side late at %.2f (the signal's entry %.2f on %s): its own stop %.2f (%.0f %% against the join) closes it until the signal changes",
				sideName(j.Side), j.Price, st.EntryPx, st.Since.Format("2006-01-02"), j.Stop, pct))
		}
	}
	if BreakoutJoinHit(j, spot) {
		j.Stopped, j.StoppedAt = true, now
		s.fh.dirty = true
		s.breakoutJoinNote(fmt.Sprintf("breakout hedge: spot %.2f reached the late join's own stop %.2f (joined %s at %.2f): the perpetual is closed until the signal changes",
			spot, j.Stop, sideName(j.Side), j.Price))
	}
	if j != prev || (j != nil && j.Stopped && j.StoppedAt.Equal(now)) {
		_ = s.saveHedge(now, true) // logged inside; the record is rebuilt from spot if lost
	}
	if j == nil || j.Stopped {
		return 0
	}
	return st.Side
}

func (s *Strategy) breakoutJoinNote(detail string) {
	slog.Warn(detail)
	s.hedgeJournal(orders.HedgeRecord{Change: orders.HedgeSignal, OptionsDelta: s.state.TotalCoinDelta(),
		PerpDelta: s.perpDeltaOf(s.fh.perp.Size, perpMark(s.fh.perp, s.md.UnderlyingPrice())), Detail: detail})
}

func sideName(side int) string {
	switch {
	case side > 0:
		return "long"
	case side < 0:
		return "short"
	}
	return "flat"
}

// noteBreakoutSignal journals the signal when its side, day or event changes,
// or (ETH's swing-exit rule set) its stop is trailed or a swing in favour
// counted, and once at startup: one hedge_signal line.
func (s *Strategy) noteBreakoutSignal(st BreakoutState) {
	key := fmt.Sprintf("%d|%s|%s|%.2f|%d", st.Side, st.Since.Format("2006-01-02"), st.Event, st.StopPx, st.InFavour)
	if key == s.fh.bo.key {
		return
	}
	s.fh.bo.key = key
	slog.Info("breakout hedge signal", "detail", st.Detail(), "resistance", st.Resistance, "support", st.Support)
	s.hedgeJournal(orders.HedgeRecord{Change: orders.HedgeSignal, OptionsDelta: s.state.TotalCoinDelta(),
		PerpDelta: s.perpDeltaOf(s.fh.perp.Size, perpMark(s.fh.perp, s.md.UnderlyingPrice())),
		Detail:    "breakout signal: " + st.Detail()})
}

// breakoutAllowed says why the breakout method cannot be chosen ("" = it can).
func (s *Strategy) breakoutAllowed() string {
	if s.fh.kind.Linear {
		return "the breakout method trades inverse perpetuals only (BTC, ETH)"
	}
	return ""
}
