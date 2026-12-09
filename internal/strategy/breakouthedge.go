package strategy

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"optionsbot/internal/config"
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
	days     []orders.DailyClose // completed UTC days, oldest first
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
// FixedBreakoutRefreshMinutes, a new UTC day) and moves today's candle to spot.
func (s *Strategy) refreshBreakout(ctx context.Context, now time.Time, spot float64) {
	b := &s.fh.bo
	today := now.UTC().Truncate(24 * time.Hour)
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
			b.days, b.live = b.days[:0], orders.DailyClose{}
			for _, r := range rows {
				d := r.Date.UTC().Truncate(24 * time.Hour)
				r.Date = d
				switch {
				case d.Before(today):
					if n := len(b.days); n > 0 && b.days[n-1].Date.Equal(d) {
						b.days[n-1] = r
					} else {
						b.days = append(b.days, r)
					}
				case d.Equal(today):
					b.live = r
				}
			}
		}
	}
	if !b.live.Date.Equal(today) {
		b.live = orders.DailyClose{Date: today}
	}
	b.live = extendCandle(b.live, spot)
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
	st := BreakoutHedgeState(s.fh.bo.days, s.fh.bo.live, DefaultBreakoutParams())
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
	inUSD := m.usage.Unit != "" && m.usage.Unit != s.cfg.Underlying
	target := BreakoutTargetUSD(st.Side, m.usage.MarginBalance, inUSD, spot, config.FixedBreakoutHedgeSharePct)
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
			return fmt.Sprintf("breakout signal: %s; target %d %% of the margin balance = %+.0f USD, held %+.0f USD: %s %s of %s at %.2f (IOC)",
				st.Detail(), config.FixedBreakoutHedgeSharePct, target, perp.Size, side, s.perpAmount(usd), s.perpName(), price)
		})
}

// noteBreakoutSignal journals the signal when its side, day or event changes
// (and once at startup): one hedge_signal line.
func (s *Strategy) noteBreakoutSignal(st BreakoutState) {
	key := fmt.Sprintf("%d|%s|%s", st.Side, st.Since.Format("2006-01-02"), st.Event)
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
