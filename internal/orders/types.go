package orders

import (
	"math"
	"time"

	"optionsbot/internal/marketdata"
	"optionsbot/internal/risk"
)

// Trigger reason constants.
const (
	TriggerEntry             = "entry"
	TriggerRepair            = "repair"           // re-sells the missing leg of a one-legged strangle
	TriggerRebalanceUpsize   = "rebalance_upsize" // complement strangle bringing a slot up to the IM limit
	TriggerCloseLong         = "close_long"       // a long on a traded instrument (the strategy only holds shorts) sold at the bid
	TriggerRollout19DTE      = "rollout_19dte"
	TriggerRolloutDelta      = "rollout_delta_drift"
	TriggerRolloutROI        = "rollout_roi"
	TriggerStopLoss200Pct    = "stop_loss_200pct"
	TriggerDeltaExit         = "delta_exit" // short leg's |delta| reached delta_exit_threshold — closed, held like a stop
	TriggerGammaClose        = "gamma_close"
	TriggerKillSwitch        = "kill_switch"
	TriggerManualClose       = "manual_close"        // closed by hand from the monitor (regime-side block only) — held like a stop
	TriggerReconciled        = "reconciled"          // position loaded from exchange on startup
	TriggerTimeout           = "order_timeout"       // limit order cancelled after fill-timeout elapsed
	TriggerRebalanceDownsize = "rebalance_downsize"  // position exceeds the confirmed IM limit — partial close
	TriggerMarginMM          = "margin_mm_limit"     // maintenance margin above max_mm_pct — immediate partial close
	TriggerRebalanceLegs     = "rebalance_legs"      // strangle legs of different sizes — excess of the larger leg bought back
	TriggerRiskFrozen        = "risk_frozen"         // working entry/top-up cancelled: new risk frozen or MM limit reached
	TriggerRegimeSide        = "regime_side"         // working sell cancelled: confirmed negative regime and the trend block its side (#243)
	TriggerFuturesHedge      = "futures_hedge"       // perpetual trade holding the book's delta near zero (#657, experiment)
	TriggerFuturesHedgeClose = "futures_hedge_close" // the perpetual closed at market: the experiment switched off (#657)
	TriggerHedgeOnly         = "hedge_only"          // option leg bought back at market, or a working sell cancelled: the futures hedge switched to hedge only (#1059)
)

// Order direction and type constants.
const (
	DirectionBuy  = "buy"
	DirectionSell = "sell"
	TypeLimit     = "limit"
	TypeMarket    = "market"
)

// Position represents an open short options leg.
type Position struct {
	ID         string
	Instrument string
	Underlying string
	Strike     float64
	Expiry     time.Time
	OptionType string
	// Side is how the leg was opened: DirectionSell (short, what the strangle
	// strategy holds) or DirectionBuy (long, e.g. a future iron-condor wing).
	Side            string
	Qty             float64
	EntryPrice      float64 // option premium received per unit (BTC)
	UnderlyingPrice float64 // spot price of BTC/ETH at time of entry
	EntryTime       time.Time
	PremiumReceived float64 // credit received (positive)
	// Fees is what Deribit charged to open the current Qty (coin). P&L shown
	// anywhere is net of it; the exit rules (stop-loss, take-profit) keep
	// using the gross premium, so their thresholds are unchanged.
	Fees          float64
	CurrentMid    float64
	CurrentGreeks Greeks
	// MarkLive is true once CurrentMid and CurrentGreeks come from a live
	// quote. Positions loaded from the exchange start with Deribit's mark and
	// greeks but no live quote; rules that need fresh data wait for one.
	MarkLive     bool
	LimitOrderID string // pending limit close, if any
	LimitPrice   float64
}

type Greeks struct {
	Delta float64 `json:"delta"`
	Gamma float64 `json:"gamma"`
	Theta float64 `json:"theta"`
	Vega  float64 `json:"vega"`
	Rho   float64 `json:"rho"`
	IV    float64 `json:"iv"`
}

// DTE returns whole calendar days to expiry from the current wall clock.
func (p *Position) DTE() int { return p.DTEAt(time.Now()) }

// DTEAt returns whole calendar days to expiry as of now (0 once expired).
// The backtest passes its simulated date.
func (p *Position) DTEAt(now time.Time) int {
	return marketdata.DaysToExpiry(p.Expiry, now) // the same rule entry uses
}

// MtMPnL returns mark-to-market PnL: premium received minus current close cost.
func (p *Position) MtMPnL() float64 {
	return p.PremiumReceived - p.CurrentMid*p.Qty
}

// NetPnL is the mark-to-market P&L after the fees paid to open: what the
// position would have earned if bought back at the mark, before the closing
// fee. Every P&L shown or journaled uses it.
func (p *Position) NetPnL() float64 {
	return p.MtMPnL() - p.Fees
}

// ClosedNetPnL is the realised P&L of a buy-back: closed is the closed part
// (its qty, premium and share of the opening fees), fill the buy-back with
// its own fee. Every realised P&L the bot books or journals is this.
func ClosedNetPnL(closed *Position, fill Fill) float64 {
	return closed.PremiumReceived - fill.FillPrice*closed.Qty - closed.Fees - fill.Fee
}

// ROIPct returns (premium_received - close_cost) / premium_received.
func (p *Position) ROIPct() float64 {
	if p.PremiumReceived == 0 {
		return 0
	}
	return (p.PremiumReceived - p.CurrentMid*p.Qty) / p.PremiumReceived
}

// LossPct returns current loss as a multiple of premium received (positive = loss).
func (p *Position) LossPct() float64 {
	if p.PremiumReceived == 0 {
		return 0
	}
	loss := p.CurrentMid*p.Qty - p.PremiumReceived
	return loss / p.PremiumReceived
}

// Strangle groups a call and put leg for a given expiry target.
type Strangle struct {
	ID         string
	TargetDTE  int
	EntryDelta float64 // the delta target used when this strangle was opened
	CallLeg    *Position
	PutLeg     *Position
	OpenedAt   time.Time
}

// MarginInfo holds the margin impact returned by private/get_margins.
type MarginInfo struct {
	InitialMargin     float64 `json:"initial_margin"`
	MaintenanceMargin float64 `json:"maintenance_margin"`
}

// OrderStateInfo holds the fill status returned by private/get_order_state.
type OrderStateInfo struct {
	OrderID      string  `json:"order_id"`
	State        string  `json:"order_state"` // open | filled | cancelled | rejected
	FilledAmount float64 `json:"filled_amount"`
	AvgPrice     float64 `json:"average_price"`
}

// AccountSummary holds the key account metrics returned by private/get_account_summary.
type AccountSummary struct {
	Currency          string  `json:"currency"`
	Equity            float64 `json:"equity"`
	Balance           float64 `json:"balance"`
	AvailableFunds    float64 `json:"available_funds"`
	InitialMargin     float64 `json:"initial_margin"`
	MaintenanceMargin float64 `json:"maintenance_margin"`
	MarginBalance     float64 `json:"margin_balance"`
	DeltaTotal        float64 `json:"delta_total"`
	OptionsPL         float64 `json:"options_pl"`
	OptionsValue      float64 `json:"options_value"`

	MarginModel               string  `json:"margin_model"`
	CrossCollateralEnabled    bool    `json:"cross_collateral_enabled"`
	TotalMarginBalanceUSD     float64 `json:"total_margin_balance_usd"`
	TotalInitialMarginUSD     float64 `json:"total_initial_margin_usd"`
	TotalMaintenanceMarginUSD float64 `json:"total_maintenance_margin_usd"`
	TotalEquityUSD            float64 `json:"total_equity_usd"`
}

// MarginUsage is the account's margin as the risk policy measures it: under
// cross collateral, Deribit's account-wide USD totals (every asset backs every
// position); otherwise this currency's own figures. Live summaries and
// simulate_portfolio results go through the same rule, so they compare.
// Equity follows the same rule (recorded only, never a policy input).
func (a AccountSummary) MarginUsage() risk.Usage {
	if a.CrossCollateralEnabled && a.TotalMarginBalanceUSD > 0 {
		return risk.Usage{IM: a.TotalInitialMarginUSD, MM: a.TotalMaintenanceMarginUSD, MarginBalance: a.TotalMarginBalanceUSD,
			Unit: "USD", Equity: a.TotalEquityUSD}
	}
	return risk.Usage{IM: a.InitialMargin, MM: a.MaintenanceMargin, MarginBalance: a.MarginBalance,
		Unit: a.Currency, Equity: a.Equity}
}

// RawPosition is the per-position record returned by private/get_positions.
type RawPosition struct {
	InstrumentName string  `json:"instrument_name"`
	Size           float64 `json:"size"`
	Direction      string  `json:"direction"`
	AveragePrice   float64 `json:"average_price"`
	MarkPrice      float64 `json:"mark_price"`
	IndexPrice     float64 `json:"index_price"` // underlying spot at snapshot time
	Delta          float64 `json:"delta"`
	Gamma          float64 `json:"gamma"`
	Theta          float64 `json:"theta"`
	Vega           float64 `json:"vega"`
	Rho            float64 `json:"rho"`
	Kind           string  `json:"kind"`
	FloatingPnL    float64 `json:"floating_profit_loss"`
	// Futures only (#657): Size is in the quote currency (USD for an
	// inverse future, USDC for a linear one), SizeCurrency in the coin;
	// Deribit's realised funding and realised P&L of the position, in coin.
	SizeCurrency    float64 `json:"size_currency"`
	RealizedFunding float64 `json:"realized_funding"`
	RealizedPnL     float64 `json:"realized_profit_loss"`
}

// InstrumentSpec is the part of public/get_instrument a futures order needs:
// an inverse future's amount is in USD, in multiples of ContractSize.
type InstrumentSpec struct {
	Name           string  `json:"instrument_name"`
	Kind           string  `json:"kind"`
	ContractSize   float64 `json:"contract_size"`
	MinTradeAmount float64 `json:"min_trade_amount"`
	TickSize       float64 `json:"tick_size"`
}

// Ticker is the part of public/ticker a hedge order is priced from.
type Ticker struct {
	Instrument string  `json:"instrument_name"`
	BestBid    float64 `json:"best_bid_price"`
	BestAsk    float64 `json:"best_ask_price"`
	Mark       float64 `json:"mark_price"`
	Index      float64 `json:"index_price"`
	State      string  `json:"state"` // open, or why not (locked, closed…)
}

// Fill represents an order execution result.
type Fill struct {
	OrderID   string
	FillPrice float64
	Qty       float64
	Fee       float64 // what Deribit charged for this fill (coin; a rebate is negative)
	Timestamp time.Time
	// TargetQty is the size the order asked for (entries, repairs, top-ups);
	// 0 = not known. The journal records Qty against it (#86).
	TargetQty float64
}

// OptionFee is Deribit's option fee for qty contracts: feePerContract (0.03 %
// of the underlying, in the option's price unit) capped at 12.5 % of the
// option price. The backtest uses it; the live bot books Deribit's own fees.
func OptionFee(feePerContract, optionPrice, qty float64) float64 {
	return math.Min(feePerContract, OptionFeeCap*optionPrice) * qty
}

// Deribit's option fee terms: a share of the underlying per unit, capped at a
// share of the option price. Inverse options charge it in the coin (0.0003
// BTC), linear USDC options in USDC on the index (#832).
const (
	OptionFeeRate = 0.0003 // 0.03 % of the underlying
	OptionFeeCap  = 0.125  // 12.5 % of the option price
)

// LinearOptionFee is Deribit's fee for qty units of a USDC-settled option
// (SOL, XRP: qty in the coin, price in USDC per coin), in USDC: 0.03 % of
// the USDC index per unit, capped at 12.5 % of the option price. Like
// OptionFee it is the model the backtest charges; the live bot books
// Deribit's own fee.
func LinearOptionFee(index, optionPrice, qty float64) float64 {
	return OptionFee(OptionFeeRate*index, optionPrice, qty)
}

// DailyClose holds the closing price for a single UTC day, with the day's
// open, high and low when known (0 = not known; the SMA trend reads only
// Close, the monitor's regime chart draws the candle, #394).
type DailyClose struct {
	Date  time.Time
	Close float64
	Open  float64
	High  float64
	Low   float64
}

// Order is an outbound order request.
type Order struct {
	Instrument string
	Direction  string
	OrderType  string
	Qty        float64
	LimitPrice float64
	TickSize   float64 // per-instrument tick size; 0 falls back to default 0.0001
	// TimeInForce is Deribit's time_in_force; empty means good_til_cancelled.
	// TimeInForceIOC fills what it can immediately and cancels the rest, so the
	// returned Fill is final and the caller never has to track a resting order.
	TimeInForce   string
	TriggerReason string
	// Label tags the order on Deribit with its strategy and slot (max 64
	// characters), so exchange-side fills can be attributed per strategy.
	Label string
	// ReduceOnly makes Deribit refuse any part that would open or grow a
	// position (the futures hedge's switch-off close and kill switch, #657).
	ReduceOnly bool
}

// MaxLabelLen is Deribit's limit for an order label.
const MaxLabelLen = 64

// TimeInForceIOC is Deribit's immediate_or_cancel time in force.
const TimeInForceIOC = "immediate_or_cancel"
