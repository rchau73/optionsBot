package config

// Settings fixed in code (2026-10-14). They were YAML keys that were never
// tuned after their study, so they only added things to manage; each keeps
// the value both shipped configs had. A config file that still sets one
// fails to load (fixedKeys), so nobody believes a changed value is in force.
// To make one tunable again, give its field back its yaml tag and drop it
// from ApplyFixed and fixedKeys. cmd/stress keeps flags for the rules, so a
// fixed value can still be simulated before it is changed.
const (
	// GEX
	FixedGEXMethod                = "script" // the reference script's rules (tests/gex_parity_test.go)
	FixedGEXStrikeRangePct        = 0.15     // strikes within ±15 % of each expiry's future, as the script
	FixedGammaRegimeBandPct       = 0.025    // nearest_flip method only
	FixedGEXConfirmSnapshots      = 2        // a shed, and a shed leg's repair, hold on 2 consecutive snapshots
	FixedGEXRepairReleaseHours    = 24       // …or the live regime non-negative this long
	FixedGEXBiasRepairCooldownHrs = 24       // bias: a shed leg waits this long (24 h beat 4 h, stress 2026-10-12)
	FixedGEXBiasFlipWindowMinutes = 60       // bias: median flip window (pre-expiry flip jumps, 2026-10-14)
	FixedGammaTrendLookbackDays   = 120      // SMA trend: daily closes kept
	FixedSwingPivotN              = 5        // SMA trend: bars on each side of a swing pivot
	FixedSMA9BandSD               = 0.10     // SMA trend: price changes side of SMA9 only past ±0.10 daily σ (#243: 40-second flaps let puts through)
	FixedIVPercentileWindow       = 252      // DVOL days the IV percentile ranks against
	FixedIVBandConfirmDays        = 2        // margin band / regime changes confirmed on 2 daily closes
	FixedStopSpreadGuardPct       = 20       // a stop waits while the ask is > 20 % above mid…
	FixedStopSpreadMaxWaitMinutes = 5        // …at most 5 minutes
	FixedChurnMaxRoundTrips       = 3        // churn breaker: 3 buy-back/re-sell round trips…
	FixedChurnWindowMinutes       = 60       // …within 60 minutes pause the slot
	FixedRebalanceRetryMinutes    = 15       // a short rebalance complement retries after this…
	FixedRebalanceBackoffAfter    = 3        // …doubled from the 3rd unfilled rebalance pass in a row…
	FixedRebalanceRetryMaxMinutes = 60       // …up to 60 minutes (2026-10-14 BTC: 12 unfilled top-up orders in 1.5 h)
	FixedRebalanceStartupBandPct  = 1.5      // startup: no resize while IM is within ±1.5 pp of the limit (#123: deploys round-tripped BTC)
	FixedIMUnderUseWindowMinutes  = 360      // im_under_use alert: 6 h under 60 % of the limit with entries allowed (#369; alert only)
	FixedLiquidityCapOIPct        = 10       // an entry/top-up order is at most 10 % of its strike's mainnet OI (#103: mvp's 2–12 % filled whole)
	FixedOrderFillTimeoutSec      = 90       // a resting sell is cancelled after this
	FixedOrderSlippagePct         = 0.05     // re-price up when the ask drifts this far above the limit
	FixedOrderMaxAdjustments      = 3        // at most this many re-prices up
	FixedEntryPriceFloor          = "mid"    // entries and top-ups step down to mid
	FixedRepairPriceFloor         = "bid"    // repairs cross to the bid (restore the hedge)
	FixedMaxDTEDeviation          = 10       // an expiry may be this many days from the slot's DTE
	FixedExpiryStretch            = 1.5      // or the nearest free one up to DTE × this
	FixedDeltaSlippage            = 0.03     // strike delta at most this far from the entry delta
	FixedCloseOnlyBelowDTE        = 25       // under 25 DTE, drift and take-profit buy the leg back only: no re-sale on that expiry (#753; cmd/stress -closeonly, 0 = off)
	FixedStrikeIVMaxRatio         = 1.5      // a strike's mark IV within ATM IV ÷/× 1.5, or it is not picked (#553: 88 % vs 38 % ATM gave a far wing Δ 0.15)
	FixedMinTradeAmount           = 0.1      // order lot when an instrument has no minimum (Deribit's is read per option)
	FixedEvalIntervalMS           = 40000    // decision loop period
	FixedReportIntervalSec        = 60       // heartbeat and P&L line period
	FixedMarketRecordMinutes      = 60       // market history recording period
	FixedSpreadAlertThreshold     = 0.05     // journal warns on spreads above 5 %
	FixedHedgeReportThreshold     = 0.05     // hedge_report.json from this |net delta|
	// A rule constant, never a YAML key (no Config field): the backtest fills
	// whole, so there is no partial exit for cmd/stress to study.
	FixedClosingHoldMinutes = 30 // a leg an exit closed in part stays "closing" this long after its last piece once the rule stops (#554)
	// The futures hedge experiment (#657), rule constants too: it is off
	// by default and switched from the monitor, never from the YAML. No
	// cmd/stress flag: the backtest has no perpetual, funding or re-hedge
	// fills to model them with, so they are studied live by the hedge-vs-shed
	// benchmark (a change of value would be a code change on its numbers).
	FixedFuturesHedgeBandPct    = 5      // re-hedge when |net delta| ≥ 5 % of the margin balance (coin)
	FixedFuturesHedgeMaxPerHour = 12     // at most 12 hedge orders in a rolling hour; the 13th waits (hedge_rate_limited)
	FixedFuturesHedgeFeeRate    = 0.0005 // the perpetual's taker fee assumed by the preview and the paper hedge (verify on Deribit)
	// A hedge that cannot trade gives the shed back (#664).
	FixedFuturesHedgeUnfilledCycles = 3  // cycles in a row with a hedge due and no fill: the shed is back (hedge_unavailable)
	FixedFuturesHedgeRecheckMinutes = 10 // a halted hedge looks again this often (hedge_halted)
	FixedFuturesHedgeMaxIndexGapPct = 1  // live: no hedge order priced more than this % from the index (hedge_price_away)
	// The breakout method of the futures hedge (the product owner's go, 2026-12-08), rule constants too:
	// always one side, flipped on an opposite swing breakout of the daily candles (mainnet perpetual) or at an emergency
	// stop; studied on TradingView and in Python on Binance 1D 2017–2026 (Calmar 1.02, worst trade −25 %).
	FixedBreakoutSwingBars = 5 // a swing high/low beats this many daily highs/lows on each side (also with the trend)
	// BTC's swings are confirmed by FixedBreakoutBTCSwingRightBars days after
	// them, the FixedBreakoutSwingBars before (5:3, the user's call 2026-12-29):
	// Deribit 1D 2020–2026, coin +670 % vs +294 % for 5:5, better every year
	// 2020–2025, 2026 equal, DD −25 % vs −27 %; ETH's rule set stays 5:5 (5:3
	// +226 % vs +718 %). In-sample, no funding.
	FixedBreakoutBTCSwingRightBars = 3
	FixedBreakoutHedgeSharePct     = 50   // the perpetual's notional: this % of the margin balance, long or short
	FixedBreakoutEmergencyPct      = 25   // a trade this % against its entry flips at once (10–20 % whipsawed)
	FixedBreakoutHistoryDays       = 500  // daily candles read to rebuild the signal (pure, so restarts need no state)
	FixedBreakoutRefreshMinutes    = 15   // the candles are read again this often
	FixedBreakoutConfirmUp         = true // an upside breakout needs the next day to close above the breakout day's high
	FixedBreakoutConfirmDown       = false
	// ETH's rule set (#1040, ETH grid of 200 configurations: CAGR÷DD 1.10 vs 0.50 for the flip): both breakouts
	// confirmed, a stop at the opposite swing capped at this % from the entry and trailed to each new swing in favour,
	// an exit at the close of the 2nd new swing in favour, flat between trades; no emergency flip.
	FixedBreakoutETHConfirmDown = true
	FixedBreakoutETHStopCapPct  = 15
	FixedBreakoutETHExitSwings  = 2
	// A rule constant, never a YAML key (no Config field, so BTC's and ETH's
	// effective settings are unchanged): a coin without DVOL (SOL, XRP) reads
	// its chain's 30-day ATM IV, and while that has fewer daily closes than
	// this the IM limit is the lowest band (#834; cmd/stress -chainivdays).
	FixedChainIVMinDays = 90
)

// fixedKeys are the YAML keys of the settings above, with their value as the
// load error shows it.
var fixedKeys = map[string]string{
	"target_dte":                     "use dte_delta_matrix",
	"entry_delta":                    "use dte_delta_matrix",
	"gex_method":                     "script",
	"gex_strike_range_pct":           "0.15",
	"gamma_regime_band_pct":          "0.025, nearest_flip only",
	"gex_shed_confirm_snapshots":     "2",
	"gex_repair_confirm_snapshots":   "2",
	"gex_repair_release_hours":       "24",
	"gex_bias_repair_cooldown_hours": "24",
	"gex_bias_flip_window_minutes":   "60",
	"gamma_trend_lookback_days":      "120",
	"swing_pivot_n":                  "5",
	"sma9_band_sd":                   "0.10",
	"iv_percentile_window":           "252",
	"iv_band_confirm_days":           "2",
	"stop_spread_guard_pct":          "20",
	"stop_spread_max_wait_minutes":   "5",
	"churn_max_round_trips":          "3",
	"churn_window_minutes":           "60",
	"rebalance_retry_minutes":        "15",
	"liquidity_cap_oi_pct":           "10",
	"order_fill_timeout_sec":         "90",
	"order_slippage_pct":             "0.05",
	"order_max_adjustments":          "3",
	"entry_price_floor":              "mid",
	"repair_price_floor":             "bid",
	"max_dte_deviation":              "10",
	"expiry_stretch":                 "1.5",
	"delta_slippage":                 "0.03",
	"min_trade_amount":               "0.1, Deribit's minimum is read per option",
	"eval_interval_ms":               "40000",
	"report_interval_sec":            "60",
	"market_record_minutes":          "60",
	"spread_alert_threshold":         "0.05",
	"hedge_report_threshold":         "0.05",
}

// ApplyFixed sets the settings fixed in code. Load calls it; a Config built
// in code (tests, sweeps) may call it too and then change what it studies.
func (c *Config) ApplyFixed() {
	c.TargetDTE, c.EntryDelta = nil, 0
	c.GEXMethod = FixedGEXMethod
	c.GEXStrikeRangePct = FixedGEXStrikeRangePct
	c.GammaRegimeBandPct = FixedGammaRegimeBandPct
	c.GEXShedConfirmSnapshots = FixedGEXConfirmSnapshots
	c.GEXRepairConfirmSnapshots = FixedGEXConfirmSnapshots
	c.GEXRepairReleaseHours = FixedGEXRepairReleaseHours
	c.GEXBiasRepairCooldownHours = FixedGEXBiasRepairCooldownHrs
	c.GEXBiasFlipWindowMinutes = FixedGEXBiasFlipWindowMinutes
	c.GammaTrendLookbackDays = FixedGammaTrendLookbackDays
	c.SwingPivotN = FixedSwingPivotN
	c.SMA9BandSD = FixedSMA9BandSD
	c.IVPercentileWindow = FixedIVPercentileWindow
	c.IVBandConfirmDays = FixedIVBandConfirmDays
	c.StopSpreadGuardPct = FixedStopSpreadGuardPct
	c.StopSpreadMaxWaitMin = FixedStopSpreadMaxWaitMinutes
	c.ChurnMaxRoundTrips = FixedChurnMaxRoundTrips
	c.ChurnWindowMinutes = FixedChurnWindowMinutes
	c.RebalanceRetryMinutes = FixedRebalanceRetryMinutes
	c.RebalanceBackoffAfter = FixedRebalanceBackoffAfter
	c.RebalanceRetryMaxMinutes = FixedRebalanceRetryMaxMinutes
	c.RebalanceStartupBandPct = FixedRebalanceStartupBandPct
	c.IMUnderUseWindowMinutes = FixedIMUnderUseWindowMinutes
	c.LiquidityCapOIPct = FixedLiquidityCapOIPct
	c.OrderFillTimeoutSec = FixedOrderFillTimeoutSec
	c.OrderSlippagePct = FixedOrderSlippagePct
	c.OrderMaxAdjustments = FixedOrderMaxAdjustments
	c.EntryPriceFloor = FixedEntryPriceFloor
	c.RepairPriceFloor = FixedRepairPriceFloor
	c.MaxDTEDeviation = FixedMaxDTEDeviation
	c.ExpiryStretch = FixedExpiryStretch
	c.DeltaSlippage = FixedDeltaSlippage
	c.StrikeIVMaxRatio = FixedStrikeIVMaxRatio
	c.CloseOnlyBelowDTE = FixedCloseOnlyBelowDTE
	c.MinTradeAmount = FixedMinTradeAmount
	c.EvalIntervalMS = FixedEvalIntervalMS
	c.ReportIntervalSec = FixedReportIntervalSec
	c.MarketRecordMinutes = FixedMarketRecordMinutes
	c.SpreadAlertThreshold = FixedSpreadAlertThreshold
	c.HedgeReportThreshold = FixedHedgeReportThreshold
}
