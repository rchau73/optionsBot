package strategy

import (
	"context"
	"fmt"
	"math"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/hedge"
)

// HedgeView is the futures hedge experiment as the monitor shows it
// (GET /api/hedge). Deltas in coin, the perpetual in USD.
type HedgeView struct {
	Available   bool      `json:"available"`
	Unavailable string    `json:"unavailable,omitempty"` // why it cannot be switched on
	Enabled     bool      `json:"enabled"`
	Since       time.Time `json:"since"`
	By          string    `json:"by,omitempty"`
	KillSwitch  bool      `json:"kill_switch"`
	// Halted: the hedge sends no orders for a reason retrying cannot cure,
	// until RecheckAt looks again (#664). NotHolding is why the hedge is not
	// holding the delta now (halted, rejected, unfilled): the shed is back.
	Halted      bool      `json:"halted"`
	HaltReason  string    `json:"halt_reason,omitempty"`
	HaltedAt    time.Time `json:"halted_at"`
	RecheckAt   time.Time `json:"recheck_at"`
	NotHolding  string    `json:"not_holding,omitempty"`
	Underlying  string    `json:"underlying"`
	Instrument  string    `json:"instrument"`
	ContractUSD float64   `json:"contract_usd,omitempty"` // 0 until read from Deribit
	// The perpetual as last read from the exchange (PerpAsOf zero: not read
	// yet; the bot reads it every cycle while the mode is on).
	PerpUSD       float64 `json:"perp_usd"`
	PerpDeltaCoin float64 `json:"perp_delta_coin"`
	PerpAvg       float64 `json:"perp_avg_price"`
	PerpMark      float64 `json:"perp_mark_price"`
	// LedgerAvg is the perpetual's average price in the benchmark's ledger:
	// the index on index pricing (#664), for the payoff charts (#695).
	LedgerAvg      float64   `json:"ledger_avg_price"`
	UnrealisedCoin float64   `json:"unrealised_coin"`
	FundingCoin    float64   `json:"funding_coin"`
	PerpAsOf       time.Time `json:"perp_as_of"`
	OptionsDelta   float64   `json:"options_delta_coin"`
	NetDelta       float64   `json:"net_delta_coin"`
	BandCoin       float64   `json:"band_coin"`
	BandPct        float64   `json:"band_pct"`
	OrdersLastHour int       `json:"orders_last_hour"`
	MaxPerHour     int       `json:"max_orders_per_hour"`
	// ShedNow is the side the GEX shed closes this cycle ("puts", "calls" or
	// ""): with the mode on those legs are kept while the hedge can trade;
	// switched off, they are bought back on the next cycle.
	ShedNow string `json:"shed_now"`
	// StoodDown: why the hedge stands down while the book holds one option
	// type only (#813); "" while it hedges.
	StoodDown string        `json:"stood_down,omitempty"`
	Benchmark hedge.Summary `json:"benchmark"`
	// Method is how the perpetual is sized: "delta" (holds the book's delta,
	// replaces the shed) or "breakout" (a fixed share long or short by the
	// daily swing breakouts, the shed keeps working). Breakout is that
	// method's signal and target (nil under the delta method or before the
	// first candles).
	Method            string         `json:"method"`
	Breakout          *BreakoutState `json:"breakout,omitempty"`
	BreakoutTargetUSD float64        `json:"breakout_target_usd,omitempty"`
	BreakoutSharePct  float64        `json:"breakout_share_pct,omitempty"`
	// BreakoutReadAt: when the daily candles behind Breakout were last read
	// (a failed read keeps the last ones): the monitor hides old lines (#1036).
	BreakoutReadAt *time.Time `json:"breakout_read_at,omitempty"`
	// OptionsOff: hedge only (#1059) — the bot sells no options, the
	// perpetual runs alone; OptionsOffSince is when that began.
	OptionsOff      bool       `json:"options_off"`
	OptionsOffSince *time.Time `json:"options_off_since,omitempty"`
	// BreakoutJoin: the bot's trade on the signal — where it joined and,
	// when it joined late, its own stop and whether that was hit.
	BreakoutJoin *hedge.BreakoutJoin `json:"breakout_join,omitempty"`
	// Testnet: the hedge is only ever on a test account's prices.
	Testnet bool `json:"testnet"`
	// The real perpetual's closed result and fees (coin, from the ledger).
	RealisedCoin float64 `json:"realised_coin"`
	FeesCoin     float64 `json:"fees_coin"`
	// BookScenarios: the one-day move table of the Positions page (#666);
	// empty while a leg has no greeks or there is no spot.
	BookScenarios []hedge.BookScenario `json:"book_scenarios"`
	// A linear (USDC) perpetual, SOL/XRP (#836): its size in SizeUnit (the
	// coin); PerpUSD and ContractUSD are then their value at the average price.
	PerpSize float64 `json:"perp_size,omitempty"`
	SizeUnit string  `json:"size_unit,omitempty"`
}

// standDownWords is the view's reason for a hedge standing down (#813).
func standDownWords(side string, enabled bool) string {
	if side == "" || !enabled {
		return ""
	}
	return "the book holds " + side + " only, so the hedge stands down and the book keeps its direction"
}

func shedSideWord(a GammaAction) string {
	switch a {
	case GammaActionClosePuts:
		return "puts"
	case GammaActionCloseCalls:
		return "calls"
	}
	return ""
}

// hedgeView builds the view from loop-owned state. Call on the Run goroutine.
func (s *Strategy) hedgeView(now time.Time) HedgeView {
	spot := s.md.UnderlyingPrice()
	p := s.fh.perp
	mark := perpMark(p, spot)
	optDelta := s.hedgeOptionsDelta()
	perpDelta := s.perpDeltaOf(p.Size, mark)
	v := HedgeView{
		Available: s.futures != nil && s.fh.path != "", Enabled: s.fh.mode.Enabled, Since: s.fh.mode.Since,
		By: s.fh.mode.By.User, Underlying: s.cfg.Underlying, Instrument: s.perpName(), ContractUSD: s.fh.spec.ContractSize,
		PerpUSD: p.Size, PerpDeltaCoin: perpDelta, PerpAvg: p.AveragePrice, PerpMark: mark, LedgerAvg: s.fh.mode.Ledger.Real.AvgPrice,
		UnrealisedCoin: p.FloatingPnL, FundingCoin: p.RealizedFunding, PerpAsOf: s.fh.perpAt,
		OptionsDelta: optDelta, NetDelta: optDelta + perpDelta,
		BandCoin: s.fh.band, BandPct: config.FixedFuturesHedgeBandPct,
		OrdersLastHour: len(pruneHour(append([]time.Time(nil), s.fh.sent...), now)), MaxPerHour: config.FixedFuturesHedgeMaxPerHour,
		ShedNow:   shedSideWord(s.fh.shedSide),
		StoodDown: standDownWords(s.fh.stoodDown, s.fh.mode.Enabled),
		Method:    s.fh.mode.MethodOf(),
		Benchmark: s.hedgePricing().Summarise(s.fh.mode.Ledger, p.RealizedFunding, mark, spot),
		Halted:    s.fh.health.Halted(), HaltReason: s.fh.health.HaltReason, HaltedAt: s.fh.health.HaltedAt, RecheckAt: s.fh.health.RecheckAt,
		NotHolding: s.fh.health.NotHolding(config.FixedFuturesHedgeUnfilledCycles),
	}
	if s.fh.mode.Enabled && s.fh.mode.OptionsOff {
		since := s.fh.mode.OptionsOffSince
		v.OptionsOff, v.OptionsOffSince = true, &since
	}
	if v.Method == hedge.MethodBreakout && s.fh.bo.state.Days > 0 {
		st := s.fh.bo.state
		v.Breakout, v.BreakoutTargetUSD, v.BreakoutSharePct = &st, s.fh.bo.target, config.FixedBreakoutHedgeSharePct
		if at := s.fh.bo.readAt; !at.IsZero() {
			v.BreakoutReadAt = &at
		}
		if j := s.fh.mode.BreakoutJoin; j != nil {
			c := *j // a copy: the loop changes its own
			v.BreakoutJoin = &c
		}
	}
	// The real perpetual is only read while the mode is on; what a failed
	// close left open still counts.
	if !v.Enabled && math.Abs(p.Size) < s.perpDust() {
		v.NetDelta = optDelta
	}
	if v.UnrealisedCoin == 0 && p.Size != 0 {
		v.UnrealisedCoin = s.fh.kind.PnL(p.Size, p.AveragePrice, mark)
	}
	v.Testnet = !s.cfg.IsLive()
	v.RealisedCoin, v.FeesCoin = s.fh.mode.Ledger.Real.Realised, s.fh.mode.Ledger.Real.Fees
	if s.fh.kind.Linear {
		s.linearView(&v, mark)
	}
	v.BookScenarios = []hedge.BookScenario{}
	if len(s.state.UnpricedLegs()) == 0 {
		v.BookScenarios = s.fh.kind.BookScenarios(spot, s.state.TotalNetDelta(), s.state.NetGamma(), p.Size)
	}
	switch {
	case s.futures == nil:
		v.Unavailable = "this bot has no futures connection"
	case s.fh.path == "":
		v.Unavailable = "this bot has no data file to keep the mode in"
	}
	return v
}

// linearView keeps the view's units for a linear (USDC) perpetual (#836): the
// size in the coin moves to PerpSize, PerpUSD and ContractUSD become their
// value at the average price (the mark before one exists), so contracts =
// PerpUSD ÷ ContractUSD still holds and the inverse P&L the summary and the
// payoff count from the average price is the linear one exactly:
// size·avg × (1/avg − 1/S) coin = size × (S − avg) USDC at S. The USDC P&L,
// fees and funding are shown in coin at the mark, as for BTC/ETH.
func (s *Strategy) linearView(v *HedgeView, mark float64) {
	at := v.PerpAvg
	if at <= 0 {
		at = mark
	}
	v.PerpSize, v.SizeUnit = v.PerpUSD, s.cfg.Underlying
	v.PerpUSD *= at
	v.ContractUSD = perpStep(s.fh.kind, s.fh.spec) * at
	coin := func(usdc float64) float64 {
		if mark <= 0 {
			return 0
		}
		return usdc / mark
	}
	v.UnrealisedCoin, v.FundingCoin = coin(v.UnrealisedCoin), coin(v.FundingCoin)
	v.RealisedCoin, v.FeesCoin = coin(v.RealisedCoin), coin(v.FeesCoin)
	v.Benchmark = v.Benchmark.InCoin(mark)
}

// HedgeState is the published hedge view. Safe from any goroutine.
func (s *Strategy) HedgeState() HedgeView {
	s.pub.mu.RLock()
	defer s.pub.mu.RUnlock()
	v := s.pub.hedge
	v.KillSwitch = s.pub.halted
	return v
}

// HedgePreview is what switching the hedge off would do now and leave:
// the perpetual's result, delta and margin now → after, and the options'
// P&L for spot moves without the hedge.
type HedgePreview struct {
	hedge.Preview
	Underlying string  `json:"underlying"`
	Instrument string  `json:"instrument"`
	Spot       float64 `json:"spot"`
	// Margin, % of the margin balance (Deribit's figures): now, and after
	// the perpetual is removed (simulate_portfolio). MarginError says why
	// the after figures are missing.
	MarginUnit  string  `json:"margin_unit"`
	IMPctNow    float64 `json:"im_pct_now"`
	MMPctNow    float64 `json:"mm_pct_now"`
	IMPctAfter  float64 `json:"im_pct_after"`
	MMPctAfter  float64 `json:"mm_pct_after"`
	LimitIMPct  float64 `json:"limit_im_pct"`
	MaxMMPct    float64 `json:"max_mm_pct"`
	MarginError string  `json:"margin_error,omitempty"`
	// ShedNext: the side the GEX shed would buy back on the next cycle once
	// the hedge is off ("" none); Warnings in plain words.
	ShedNext string    `json:"shed_next"`
	Warnings []string  `json:"warnings"`
	AsOf     time.Time `json:"as_of"`
}

// HedgePreview reads the exchange and prices the switch-off. Read-only:
// nothing is sent but simulate_portfolio. Safe from any goroutine (it does
// not touch the loop's state).
func (s *Strategy) HedgePreview(ctx context.Context) (HedgePreview, error) {
	if s.futures == nil {
		return HedgePreview{}, fmt.Errorf("the futures hedge is not available on this bot")
	}
	rows, err := s.futures.GetFuturePositions(ctx, s.cfg.Underlying)
	if err != nil {
		return HedgePreview{}, fmt.Errorf("read the perpetual position: %w", err)
	}
	spot := s.md.UnderlyingPrice()
	var p struct {
		size, avg, mark, floating, funding float64
	}
	for _, r := range rows {
		if r.InstrumentName == s.perpName() {
			size, err := PerpPositionSize(r, s.fh.kind.Linear)
			if err != nil {
				return HedgePreview{}, fmt.Errorf("read the perpetual position: %w", err)
			}
			p.size, p.avg, p.mark, p.floating, p.funding = size, r.AveragePrice, r.MarkPrice, r.FloatingPnL, r.RealizedFunding
		}
	}
	out := HedgePreview{
		Preview: hedge.BuildPreview(hedge.PreviewInput{
			Spot: spot, OptionsDelta: s.hedgeOptionsDelta(), ScenarioDelta: s.state.TotalNetDelta(), OptionsGamma: s.state.NetGamma(),
			PerpUSD: p.size, PerpAvg: p.avg, PerpMark: p.mark, Unrealised: p.floating, Funding: p.funding,
			FeeRate: config.FixedFuturesHedgeFeeRate, Kind: s.fh.kind,
		}),
		Underlying: s.cfg.Underlying, Instrument: s.perpName(), Spot: spot, AsOf: time.Now(), Warnings: []string{},
	}
	if s.fh.kind.Linear {
		out.SizeUnit = s.cfg.Underlying
	}
	rs := s.riskView().Status
	out.LimitIMPct, out.MaxMMPct = rs.LimitIMPct, rs.MaxMMPct
	if sum, err := s.exch.GetAccountSummary(ctx, s.cfg.Underlying); err != nil {
		out.MarginError = "account summary: " + err.Error()
	} else {
		u := sum.MarginUsage()
		out.MarginUnit, out.IMPctNow, out.MMPctNow = u.Unit, u.IMPct(), u.MMPct()
		out.IMPctAfter, out.MMPctAfter = out.IMPctNow, out.MMPctNow
		if math.Abs(p.size) >= s.fh.kind.Dust(0) { // the spec is the loop's: any size open
			after, err := s.exch.SimulatePortfolio(ctx, s.cfg.Underlying, map[string]float64{s.perpName(): -p.size})
			if err != nil {
				out.MarginError = "simulate_portfolio: " + err.Error()
			} else {
				ua := after.MarginUsage()
				out.IMPctAfter, out.MMPctAfter = ua.IMPct(), ua.MMPct()
			}
		}
	}
	s.pub.mu.RLock()
	out.ShedNext = s.pub.hedge.ShedNow
	breakout := s.pub.hedge.Method == hedge.MethodBreakout
	s.pub.mu.RUnlock()
	unit := s.cfg.Underlying
	// Under breakout the shed already acts with the hedge on (#1046 review): switching off changes nothing for it.
	if out.ShedNext != "" && !breakout {
		out.Warnings = append(out.Warnings, fmt.Sprintf("The GEX shed is active on %s: once the hedge is off, the next cycle buys those legs back at market.", out.ShedNext))
	}
	if math.Abs(out.DeltaAfter) > 0 {
		worst := out.Scenarios[0]
		for _, sc := range out.Scenarios {
			if sc.PnLCoin < worst.PnLCoin {
				worst = sc
			}
		}
		if worst.PnLCoin < 0 {
			out.Warnings = append(out.Warnings, fmt.Sprintf("Without the hedge the options carry %+.4f %s of delta: a %+.0f %% move would cost about %.4f %s (%.0f USD).",
				out.DeltaAfter, unit, worst.MovePct, -worst.PnLCoin, unit, -worst.PnLUSD))
		}
	}
	if out.MarginError == "" && out.MMPctAfter >= out.MaxMMPct && out.MaxMMPct > 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf("Maintenance margin after the close would be %.1f %%, at or above the %.0f %% limit: the bot would cut positions at market.", out.MMPctAfter, out.MaxMMPct))
	}
	return out, nil
}
