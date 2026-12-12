package orders

import "time"

// Journal event names (the "event" field of every orders.log line).
const (
	EventSubmitted  = "submitted"
	EventAmended    = "amended"
	EventCancelled  = "cancelled"
	EventFilled     = "filled"
	EventClosed     = "closed"
	EventReconciled = "reconciled"
	EventSkipped    = "skipped"
	EventPnL        = "pnl"
	EventRisk       = "risk_limit"
	EventTrend      = "trend_changed"
	EventConfig     = "config_loaded" // startup: the effective settings and what changed since the last start (#256)
	EventKeyScope   = "key_scope"     // startup: what the API key may do, from Deribit's auth scope (#538)
	EventHedge      = "hedge"         // the futures hedge experiment: fills, closes, mode switches (#657)
)

// Futures hedge changes journaled as EventHedge (#657).
const (
	HedgeFill        = "hedge_fill"         // a perpetual trade filled (in part or whole)
	HedgeClosed      = "hedge_closed"       // the perpetual closed at market: switched off, or the kill switch (its own part)
	HedgeModeChanged = "hedge_mode_changed" // a person switched the experiment on or off
	HedgeRateLimited = "hedge_rate_limited" // a due hedge waits: 12 orders in the last hour
	HedgeFailed      = "hedge_failed"       // a hedge order failed or its outcome is unknown (cancelled by label)
	HedgeHalted      = "hedge_halted"       // a reason retrying cannot cure: no orders until it clears (#664)
	HedgePriceAway   = "hedge_price_away"   // live: a due hedge waits, the perpetual is too far from the index (#664)
	HedgeUnavailable = "hedge_unavailable"  // the hedge is not holding the delta: the GEX shed is back (#664)
	HedgeResumed     = "hedge_resumed"      // the hedge holds the delta again: the shed keeps its legs (#664)
	HedgeLeftOpen    = "perp_left_open"     // the kill switch left a perpetual beyond the bot's ledger alone (#667)
	HedgeStoodDown   = "hedge_stood_down"   // the book holds one side only: the perpetual closed, the GEX shed back (#813)
	HedgeBack        = "hedge_back"         // the book holds both sides again: the hedge holds its delta (#813)
	HedgeSignal      = "hedge_signal"       // breakout method: the daily signal's side, entry and emergency stop changed (breakout method)
)

// MethodSwitchDetailPrefix starts the detail of a hedge_mode_changed line that
// switched the method (delta ↔ breakout), so the evidence can tell a method
// switch from an on/off switch (#1045). It is a detail prefix, not a hedge
// `change` value, so its name does not start with Hedge (the explain test reads
// every Hedge* constant as a change).
const MethodSwitchDetailPrefix = "futures hedge method "

// HedgeRecord is one futures-hedge decision with the figures behind it.
// Deltas are in coin; amounts of the inverse perpetual are in USD.
type HedgeRecord struct {
	Timestamp  time.Time `json:"timestamp"`
	Event      string    `json:"event"` // always "hedge"
	StrategyID string    `json:"strategy_id"`
	Change     string    `json:"change"`
	Detail     string    `json:"detail"`
	Actor      *Actor    `json:"actor,omitempty"`
	Enabled    *bool     `json:"enabled,omitempty"` // hedge_mode_changed: the new state
	// OptionsOff is hedge only's new state on a hedge_mode_changed line that
	// switched it (#1059): true = no options from here, false = options again
	// (hedge only switched off, or ended by switching the hedge off). Absent on
	// every other line, and on lines written before #1061 (the evidence reads
	// their detail instead).
	OptionsOff *bool `json:"options_off,omitempty"`
	// Method is the hedge method in force when the line was written: delta |
	// breakout (the Overview chart shows only the breakout's trades). Lines
	// before it have none: PerpMethod reads their detail.
	Method     string  `json:"method,omitempty"`
	Instrument string  `json:"instrument,omitempty"`
	Side       string  `json:"side,omitempty"`
	AmountUSD  float64 `json:"amount_usd,omitempty"`
	FilledUSD  float64 `json:"filled_usd,omitempty"`
	Price      float64 `json:"price,omitempty"`
	// LedgerPrice is what the benchmark booked: the index on testnet (#664).
	LedgerPrice float64 `json:"ledger_price,omitempty"`
	FeeCoin     float64 `json:"fee_coin,omitempty"`
	OrderID     string  `json:"order_id,omitempty"`
	// The book around the trade: the options' delta, the perpetual's before
	// it, the band, and the realised P&L of a close (coin, net of the fee).
	OptionsDelta float64 `json:"options_delta"`
	PerpDelta    float64 `json:"perp_delta"`
	BandCoin     float64 `json:"band_coin,omitempty"`
	RealisedCoin float64 `json:"realised_coin,omitempty"`
	// FundingCoin is the perpetual's realised funding as Deribit reported it
	// on the read before this trade (coin, a running figure, not this trade's).
	FundingCoin float64 `json:"funding_coin,omitempty"`
	// A linear (USDC) perpetual's line (SOL, XRP, #836): AmountUnit is the
	// coin amount_usd/filled_usd are in ("SOL"), Unit the USDC the _coin
	// fields are in. Both empty for BTC/ETH, whose lines are unchanged.
	AmountUnit string         `json:"amount_unit,omitempty"`
	Unit       string         `json:"unit,omitempty"`
	Market     MarketSnapshot `json:"market"`
	Portfolio  MarketContext  `json:"portfolio"`
}

// TrendRecord is one change of the SMA trend with the levels behind it. It
// is journaled whatever the direction source (gex_direction): under bias the
// SMA trend is recorded for comparison. Levels of 0 are unknown.
type TrendRecord struct {
	Timestamp     time.Time `json:"timestamp"`
	Event         string    `json:"event"` // always "trend_changed"
	StrategyID    string    `json:"strategy_id"`
	Direction     string    `json:"direction"` // the source the rules use: sma | bias
	From          string    `json:"from"`      // bull | bear | neutral
	To            string    `json:"to"`
	Reason        string    `json:"reason"` // the condition that set To
	Detail        string    `json:"detail"`
	Spot          float64   `json:"spot"`
	SMA9          float64   `json:"sma9"`
	SMA21         float64   `json:"sma21"`
	SwingHigh     float64   `json:"swing_high"`
	SwingHighDate string    `json:"swing_high_date,omitempty"`
	SwingLow      float64   `json:"swing_low"`
	SwingLowDate  string    `json:"swing_low_date,omitempty"`
}

// Risk changes journaled as EventRisk.
const (
	RiskFrozen          = "frozen"                // a DVOL band or gamma regime change was seen; new risk blocked
	RiskUnfrozen        = "unfrozen"              // the change reverted before confirmation, or was confirmed
	RiskLimitChanged    = "limit_changed"         // a confirmed change moved the IM limit
	RiskRebalance       = "rebalance"             // the book is being resized toward the IM limit
	RiskRebalanceInBand = "rebalance_in_band"     // startup: IM within the band around the limit, the book is not resized (#123)
	RiskRegimeSeeded    = "regime_seeded"         // brand-new start: no regime history, the live regime taken as confirmed (#147)
	RiskRebalanceRetry  = "rebalance_retry"       // a complement fell short: the rebalance runs again after a cooldown
	RiskRebalanceManual = "rebalance_manual"      // a person asked for a rebalance (POST /api/rebalance)
	RiskMMBreach        = "mm_breach"             // maintenance margin above max_mm_pct: reducing now
	RiskIMOverLimit     = "im_over_limit"         // IM above the limit beyond the band, no rebalance due: alert only, no order (#166)
	RiskIMOverLimitDone = "im_over_limit_cleared" // IM back at or under the limit: the episode ends
	RiskIMUnderUse      = "im_under_use"          // entries allowed, IM under 60 % of the limit for the window: alert only, no order (#369)
	RiskIMUnderUseDone  = "im_under_use_cleared"  // IM back at or over 60 % of the limit, or entries no longer allowed: the episode ends
	RiskDVOLRejected    = "dvol_rejected"         // a DVOL reading failed the sanity gate: the last good value stays in use (#796)
)

// Causes of unused approved margin: the one vocabulary cmd/idlemargin
// (internal/idlemargin) attributes idle time to and the im_under_use alert
// names (#369). The alert names a vacant slot by its last skip reason (the
// strategy's Skip* constants, as idlemargin's slot rows do) or IdleNoSkip;
// the other values describe the book when no slot is vacant.
const (
	IdleSlotEmpty        = "slot_empty"                // some slot vacant (idlemargin's book state)
	IdleNoSkip           = "no_skip_logged"            // a slot vacant with no skip journaled since it became vacant
	IdleRebalanceWaiting = "rebalance_waiting"         // every slot occupied, a short top-up waiting for its retry
	IdleSizedSmall       = "sized_small_liquidity_cap" // every slot occupied, one sized down by the liquidity cap
	IdleAllFull          = "all_full"                  // every slot occupied, nothing capped or waiting
	IdleNotMeasured      = "not_measured"              // bot down or no margin data
)

// RiskRecord is one margin-policy decision with the figures behind it.
// Margin percentages are of Deribit's margin balance, in Unit (USD under
// cross collateral, otherwise the underlying).
type RiskRecord struct {
	Timestamp    time.Time `json:"timestamp"`
	Event        string    `json:"event"` // always "risk_limit"
	StrategyID   string    `json:"strategy_id"`
	Change       string    `json:"change"`
	Detail       string    `json:"detail"`
	Actor        *Actor    `json:"actor,omitempty"` // rebalance_manual: who asked
	LimitIMPct   float64   `json:"limit_im_pct"`
	BandLimitPct float64   `json:"band_limit_pct"`
	MaxMMPct     float64   `json:"max_mm_pct"`
	IMPct        float64   `json:"im_pct"`
	MMPct        float64   `json:"mm_pct"`
	Unit         string    `json:"unit,omitempty"`
	// MarginBalance is Deribit's margin balance behind IMPct (in Unit);
	// RefMarginBalance, on im_over_limit records only, the balance at the
	// last rebalance or confirmed limit change, so a reader sees whether it moved.
	MarginBalance    float64 `json:"margin_balance,omitempty"`
	RefMarginBalance float64 `json:"ref_margin_balance,omitempty"`
	// On im_under_use records only (#369): IM ÷ limit in %, how long it has
	// stayed under the target with entries allowed, and why (an Idle* value
	// or a strategy Skip* reason).
	UtilisationPct float64 `json:"utilisation_pct,omitempty"`
	Minutes        float64 `json:"minutes,omitempty"`
	Cause          string  `json:"cause,omitempty"`
	DVOL           float64 `json:"dvol"`
	IVPercentile   float64 `json:"iv_percentile"`
	Regime         string  `json:"regime"`
	Frozen         bool    `json:"frozen"`
}

// SlotRef identifies the (DTE, delta) strategy slot a record belongs to.
type SlotRef struct {
	DTE   int     `json:"dte"`
	Delta float64 `json:"delta"`
}

// MarketContext is the portfolio state at the moment of an event.
type MarketContext struct {
	Trend string `json:"trend,omitempty"` // bull | bear | neutral: the direction the rules used
	// SMATrend and Bias are both direction sources at the event, whichever
	// the rules used (gex_direction), so decisions can be compared later.
	SMATrend string  `json:"sma_trend,omitempty"` // bull | bear | neutral
	Bias     string  `json:"gex_bias,omitempty"`  // up | down | neutral
	NetDelta float64 `json:"net_delta"`
	NetGamma float64 `json:"net_gamma"`
	NetVega  float64 `json:"net_vega"`
	NetTheta float64 `json:"net_theta"`
}

// MarketSnapshot records the market conditions at the moment of a decision,
// so every P&L number can later be explained by the context it was made in.
// Prices of inverse options are in the underlying (BTC/ETH); "_usd" fields
// are dollars. Zero-valued optional fields mean "not known at that moment".
type MarketSnapshot struct {
	AsOf time.Time `json:"as_of"`
	Spot float64   `json:"spot"` // index price, USD

	// Volatility
	DVOL         float64 `json:"dvol"`          // Deribit volatility index, %
	IVPercentile float64 `json:"iv_percentile"` // today's DVOL vs the configured window, 0–100
	OptionIV     float64 `json:"option_iv"`     // this option's mark IV, fraction (0.55 = 55%)
	ATMIV        float64 `json:"atm_iv,omitempty"`
	Skew         float64 `json:"skew,omitempty"` // option IV − ATM IV of the same expiry

	// Moneyness
	Strike              float64 `json:"strike,omitempty"`
	DTE                 float64 `json:"dte,omitempty"`          // days, fractional
	Moneyness           string  `json:"moneyness,omitempty"`    // ITM | ATM | OTM
	DistanceToStrikePct float64 `json:"distance_to_strike_pct"` // positive = OTM, negative = ITM
	DistanceToStrikeSD  float64 `json:"distance_to_strike_sd"`  // same, in standard deviations of the expected move
	Delta               float64 `json:"delta"`

	// Option value, all in the underlying coin
	Bid       float64 `json:"bid"`
	Ask       float64 `json:"ask"`
	Mid       float64 `json:"mid"`
	SpreadPct float64 `json:"spread_pct"` // (ask − bid) / mid × 100
	Intrinsic float64 `json:"intrinsic"`
	Extrinsic float64 `json:"extrinsic"`

	// Open interest (from the GEX book-summary poll)
	InstrumentOI  float64   `json:"instrument_oi,omitempty"`
	StrikeOI      float64   `json:"strike_oi,omitempty"` // calls + puts at this strike and expiry
	ExpiryOI      float64   `json:"expiry_oi,omitempty"`
	StrikeOIRank  int       `json:"strike_oi_rank,omitempty"` // 1 = largest OI strike of the expiry
	MaxPainStrike float64   `json:"max_pain_strike,omitempty"`
	OIAsOf        time.Time `json:"oi_as_of,omitempty"`

	// Dealer positioning
	GEXRegime     string  `json:"gex_regime,omitempty"`
	GammaFlip     float64 `json:"gamma_flip,omitempty"`
	SpotToFlipPct float64 `json:"spot_to_flip_pct,omitempty"` // (spot − flip) / flip × 100
	// FlipBufferPct is the shed buffer around the flip at the event (sd ×
	// DVOL ÷ √365); a GEX shed's anchor is rebuilt from it after a restart.
	FlipBufferPct float64 `json:"flip_buffer_pct,omitempty"`
}

// EventContext is what every journal entry records besides the order itself.
type EventContext struct {
	StrategyID string
	// Detail says why, with the numbers (e.g. "stop-loss: loss 2.3× the
	// premium ≥ 2×"); journaled as "detail".
	Detail string
	Actor  *Actor // the person behind a manual action; journaled as "actor"
	// ExitStep is how a non-urgent exit bought back (#239): "mid" (its
	// resting limit at the mid) or "ask" (IOC at the ask); journaled as
	// "exit_step", empty for every other close.
	ExitStep  string
	Slot      *SlotRef
	Market    MarketSnapshot
	Portfolio MarketContext
}

// Actor is the person behind a manual action (close, rebalance), as the
// monitor signed them in (#171). Role is the monitor's: admin, manager or
// user; empty when the request named nobody (User is then "monitor").
type Actor struct {
	User string `json:"user"`
	Role string `json:"role,omitempty"`
}

// String is "bob (manager)", or the user alone without a role.
func (a Actor) String() string {
	if a.Role == "" {
		return a.User
	}
	return a.User + " (" + a.Role + ")"
}

// PendingOrderRecord describes an order at submission, amendment or cancel.
type PendingOrderRecord struct {
	OrderID       string
	Instrument    string
	OptionType    string // "call" or "put"
	Direction     string
	OrderType     string
	TriggerReason string
	Qty           float64
	LimitPrice    float64
	FilledQty     float64 // cancels: what filled before the cancel (of Qty)
	Greeks        Greeks
}

// OrderLog is one line of orders.log.
type OrderLog struct {
	Timestamp     time.Time `json:"timestamp"`
	Event         string    `json:"event"`
	Status        string    `json:"status"` // same as event; kept for existing log filters
	StrategyID    string    `json:"strategy_id,omitempty"`
	Slot          *SlotRef  `json:"slot,omitempty"`
	OrderID       string    `json:"order_id,omitempty"`
	Instrument    string    `json:"instrument,omitempty"`
	OptionType    string    `json:"option_type,omitempty"`
	Direction     string    `json:"direction,omitempty"`
	OrderType     string    `json:"order_type,omitempty"`
	TriggerReason string    `json:"trigger_reason,omitempty"`
	SkipReason    string    `json:"skip_reason,omitempty"`
	Detail        string    `json:"detail,omitempty"`    // why, with the numbers
	Actor         *Actor    `json:"actor,omitempty"`     // the person behind a manual action
	ExitStep      string    `json:"exit_step,omitempty"` // a non-urgent exit's buy-back: mid | ask (#239)
	Qty           float64   `json:"qty,omitempty"`
	// Fill realism of a limit sell (#86): an open records its fill (qty)
	// against the order's target_qty, fill_pct = qty ÷ target_qty × 100; a
	// cancel records the filled_qty of its qty (absent = nothing filled).
	TargetQty     float64 `json:"target_qty,omitempty"`
	FillPct       float64 `json:"fill_pct,omitempty"`
	FilledQty     float64 `json:"filled_qty,omitempty"`
	LimitPrice    float64 `json:"limit_price,omitempty"`
	PreviousPrice float64 `json:"previous_price,omitempty"` // amendments
	FillPrice     float64 `json:"fill_price,omitempty"`

	// Option greeks at the event (long-holder perspective, per contract)
	Delta float64 `json:"delta"`
	Gamma float64 `json:"gamma"`
	Theta float64 `json:"theta"`
	Vega  float64 `json:"vega"`
	Rho   float64 `json:"rho"`

	Market    MarketSnapshot `json:"market"`
	Portfolio MarketContext  `json:"portfolio"`

	// Unit is the currency of the line's prices, premium, fees and P&L when
	// it is not the underlying's coin: "USDC" for a SOL/XRP option, whose
	// _usd fields equal its amounts (#832). Absent on BTC/ETH lines.
	Unit string `json:"unit,omitempty"`

	// Closing records only
	CloseReason     string  `json:"close_reason,omitempty"`
	PremiumReceived float64 `json:"premium_received,omitempty"` // coin
	CloseCost       float64 `json:"close_cost,omitempty"`       // coin
	PnL             float64 `json:"pnl,omitempty"`              // coin, net of fees
	Fee             float64 `json:"fee,omitempty"`              // coin: what this fill was charged
	Fees            float64 `json:"fees,omitempty"`             // coin, closes: opening share + closing fee
	PnLUSD          float64 `json:"pnl_usd,omitempty"`          // PnL × spot at close
	PnLUSDFmt       string  `json:"pnl_usd_fmt,omitempty"`      // e.g. "-1,234.56"
	ROIPct          float64 `json:"roi_pct,omitempty"`
	ROIPctFmt       string  `json:"roi_pct_fmt,omitempty"` // e.g. "-7.1429%"
	HoldDays        int     `json:"hold_days,omitempty"`
	ROIAnnualized   float64 `json:"roi_annualized,omitempty"`
}

// PnLRecord is a periodic P&L line for one strategy slot, or for the whole
// strategy when Slot is nil. Realised P&L counts closes since the process
// started; the full history can be rebuilt from the "closed" records.
type PnLRecord struct {
	Timestamp     time.Time `json:"timestamp"`
	Event         string    `json:"event"` // always "pnl"
	StrategyID    string    `json:"strategy_id"`
	Slot          *SlotRef  `json:"slot,omitempty"`
	Retired       bool      `json:"retired,omitempty"` // Slot is not in the matrix (#108)
	Realised      float64   `json:"realised"`          // coin
	Unrealised    float64   `json:"unrealised"`        // coin, open legs marked to mid
	Total         float64   `json:"total"`             // coin
	RealisedUSD   float64   `json:"realised_usd"`
	UnrealisedUSD float64   `json:"unrealised_usd"`
	TotalUSD      float64   `json:"total_usd"`
	Spot          float64   `json:"spot"` // conversion price for the USD fields (not used when Unit is USDC)
	// Unit is "USDC" for a USDC-settled bot (#832): the coin fields are USDC
	// and equal the USD ones. Absent for BTC/ETH.
	Unit       string `json:"unit,omitempty"`
	OpenLegs   int    `json:"open_legs"`
	ClosedLegs int    `json:"closed_legs"`
}
