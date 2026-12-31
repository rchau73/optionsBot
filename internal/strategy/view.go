package strategy

import (
	"sort"
	"sync"
	"time"

	"optionsbot/internal/orders"
	"optionsbot/internal/risk"
)

// View is a read-only picture of the strategy for the monitor API. It is
// assembled from snapshots and values the decision loop publishes, so
// building it never touches the exchange and never races the loop.
type View struct {
	AsOf        time.Time `json:"as_of"`
	StrategyID  string    `json:"strategy_id"`
	Underlying  string    `json:"underlying"`
	Environment string    `json:"environment"`
	Halted      bool      `json:"halted"`  // kill switch has fired
	LoopAt      time.Time `json:"loop_at"` // last completed decision cycle
	EvalEveryMS int       `json:"eval_interval_ms"`
	// LoopAgeSec is how old LoopAt is on the wall clock; LoopStale is true when
	// it is more than LoopLateCycles intervals old and the loop is not halted
	// (loopage.go, #593).
	LoopAgeSec int  `json:"loop_age_sec"`
	LoopStale  bool `json:"loop_stale"`
	// StopLossMultiple: a leg is bought back once its loss reaches this
	// multiple of its premium (stop_loss_multiplier), for the plain words.
	StopLossMultiple float64 `json:"stop_loss_multiple"`
	// DeltaExitThreshold and RepairCooldownHours: the delta exit and the wait
	// after a stop, for the "How it works" page (#322).
	DeltaExitThreshold  float64 `json:"delta_exit_threshold"`
	RepairCooldownHours int     `json:"repair_cooldown_hours"`

	Market        orders.MarketSnapshot `json:"market"`
	FlipBufferPct float64               `json:"flip_buffer_pct"` // the flip's ±1σ shed band, % of spot (0 = no DVOL / no buffer)
	MedianFlip    float64               `json:"median_flip"`     // the bias window's median flip under gex_direction bias (0 = not bias / none yet)
	GEXAsOf       *time.Time            `json:"gex_as_of"`       // when the GEX snapshot in Market was computed (null = none yet), for the monitor's freshness
	Trend         string                `json:"trend"`           // the direction the rules use (bull | bear | neutral)
	Direction     string                `json:"direction"`       // its source: sma | bias (gex_direction)
	SMATrend      string                `json:"sma_trend"`       // recorded for comparison whatever the source
	SMA           SMAView               `json:"sma"`             // the levels behind SMATrend, with the daily candles
	Bias          string                `json:"gex_bias"`        // up | down | neutral
	Account       AccountView           `json:"account"`
	Risk          RiskView              `json:"risk"`
	Greeks        orders.MarketContext  `json:"greeks"` // net portfolio greeks (short-signed)

	Strangles []StrangleView `json:"strangles"`
	Pending   []PendingView  `json:"pending"`
	// HeldLegs: each one-legged strangle's missing leg and what holds its repair.
	HeldLegs []HeldLegView `json:"held_legs"`
	PnL      []PnLView     `json:"pnl"` // per slot, last entry = strategy total
}

// AccountView is the last account summary the decision loop fetched, in
// the underlying currency.
type AccountView struct {
	Equity     float64   `json:"equity"`
	MarginUsed float64   `json:"margin_used"`
	AsOf       time.Time `json:"as_of"`
}

// RiskView is the margin policy's last decision and the Deribit margin it
// was measured against (percentages of margin balance, in Unit).
type RiskView struct {
	Status        risk.Status `json:"status"`
	IMPct         float64     `json:"im_pct"`
	MMPct         float64     `json:"mm_pct"`
	Unit          string      `json:"unit"`
	MarginBalance float64     `json:"margin_balance"`
	Equity        float64     `json:"equity,omitempty"` // Deribit's, in Unit; 0 = not reported (#277)
	Error         string      `json:"error,omitempty"`  // margin unknown this cycle
	AsOf          time.Time   `json:"as_of"`
	// IMOverLimit: IM is over the limit with no rebalance due (imalert.go,
	// #166), since IMOverLimitSince. Nothing is resized: a person decides.
	IMOverLimit      bool       `json:"im_over_limit"`
	IMOverLimitSince *time.Time `json:"im_over_limit_since,omitempty"`
	// IMUnderUse: entries allowed and IM under 60 % of the limit for the
	// window (underuse.go, #369), since IMUnderUseSince (when the under-use
	// began). Alert only: nothing is sent.
	IMUnderUse      bool       `json:"im_under_use"`
	IMUnderUseSince *time.Time `json:"im_under_use_since,omitempty"`
	// EntriesAllowed: nothing blocked entries this cycle (marginState.entriesAllowed).
	EntriesAllowed bool `json:"entries_allowed"`
}

// setIMOverLimit sets the episode fields from its start (zero: none).
func (rv *RiskView) setIMOverLimit(since time.Time) {
	rv.IMOverLimit, rv.IMOverLimitSince = !since.IsZero(), nil
	if rv.IMOverLimit {
		rv.IMOverLimitSince = &since
	}
}

// setIMUnderUse sets the under-use episode fields from its start (zero: none).
func (rv *RiskView) setIMUnderUse(since time.Time) {
	rv.IMUnderUse, rv.IMUnderUseSince = !since.IsZero(), nil
	if rv.IMUnderUse {
		rv.IMUnderUseSince = &since
	}
}

// StrangleView is one strangle and its open legs.
type StrangleView struct {
	ID       string         `json:"id"`
	Slot     orders.SlotRef `json:"slot"`
	OpenedAt time.Time      `json:"opened_at"`
	Legs     []LegView      `json:"legs"`
}

// LegView is one open short option.
type LegView struct {
	PositionID string    `json:"position_id"`
	Instrument string    `json:"instrument"`
	OptionType string    `json:"option_type"`
	Side       string    `json:"side"` // sell (short) or buy (long)
	Strike     float64   `json:"strike"`
	Expiry     time.Time `json:"expiry"`
	DTE        float64   `json:"dte"`
	Qty        float64   `json:"qty"`
	EntryPrice float64   `json:"entry_price"`
	Mark       float64   `json:"mark"`
	Bid        float64   `json:"bid"`
	Ask        float64   `json:"ask"`
	// MarkSource is "live" when mark and greeks come from the latest ticker,
	// or "last_cycle" when the instrument has no live data and the values are
	// the ones the decision loop stored at its last cycle.
	MarkSource      string        `json:"mark_source"`
	MarkAsOf        time.Time     `json:"mark_as_of"`
	PremiumReceived float64       `json:"premium_received"`
	UnrealisedPnL   float64       `json:"unrealised_pnl"`
	ROIPct          float64       `json:"roi_pct"`        // unrealised P&L as % of premium (shown as "P&L %")
	LossMultiple    float64       `json:"loss_multiple"`  // loss ÷ premium; stop-loss fires at stop_loss_multiplier
	StopLossMark    float64       `json:"stop_loss_mark"` // mark price at which the stop-loss fires
	Moneyness       string        `json:"moneyness"`
	DistancePct     float64       `json:"distance_to_strike_pct"`
	Greeks          orders.Greeks `json:"greeks"`
	// ManualClose: whether the monitor may close this leg by hand now.
	ManualClose ManualCloseView `json:"manual_close"`
}

// PendingView is an entry or repair order still working on the book.
type PendingView struct {
	ID          string           `json:"id"`
	Slot        orders.SlotRef   `json:"slot"`
	Repair      bool             `json:"repair"`
	SubmittedAt time.Time        `json:"submitted_at"`
	TimeoutAt   time.Time        `json:"timeout_at"` // cancelled (and fills booked) at this time if not filled
	Adjustments int              `json:"adjustments"`
	Legs        []PendingLegView `json:"legs"`
}

// PendingLegView is one working order.
type PendingLegView struct {
	OrderID    string  `json:"order_id"`
	Instrument string  `json:"instrument"`
	OptionType string  `json:"option_type"`
	Qty        float64 `json:"qty"`
	FilledQty  float64 `json:"filled_qty"`
	LimitPrice float64 `json:"limit_price"`
	Done       bool    `json:"done"`
}

// PnLView is PnLLine with JSON names; Slot is nil for the strategy total.
// Retired rows are slots no longer in the matrix (zero slot = no known slot);
// with them the rows add up to the total.
type PnLView struct {
	Slot       *orders.SlotRef `json:"slot"`
	Retired    bool            `json:"retired,omitempty"`
	Realised   float64         `json:"realised"`
	Unrealised float64         `json:"unrealised"`
	Total      float64         `json:"total"`
	OpenLegs   int             `json:"open_legs"`
	ClosedLegs int             `json:"closed_legs"`
}

// published holds what only the decision loop may compute (it mutates
// pending legs and the gamma monitor without locks); the loop copies it here
// at the end of every cycle for readers on other goroutines.
type published struct {
	mu     sync.RWMutex
	at     time.Time
	trend  string
	sma    string
	levels SMAView
	bias   string
	// medianFlip: the bias window's median flip (GammaMonitor.MedianFlip).
	medianFlip float64
	pending    []PendingView
	account    AccountView
	risk       RiskView
	usage      risk.Usage
	halted     bool
	held       []HeldLegView

	manualOn  bool   // manual closes enabled (SetManualClose)
	manualOff string // why not, shown on every leg

	hedge HedgeView // the futures hedge experiment (futureshedgeview.go)
}

// publish copies the loop-owned state for readers. Call on the Run goroutine.
func (s *Strategy) publish() {
	pending := make([]PendingView, 0)
	for _, ps := range s.pendingSnapshot() {
		pv := PendingView{
			ID: ps.id, Slot: *ps.slot(), Repair: ps.repairStrangleID != "",
			SubmittedAt: ps.submittedAt, Adjustments: ps.adjustments,
			TimeoutAt: ps.submittedAt.Add(time.Duration(s.cfg.OrderFillTimeoutSec) * time.Second),
		}
		for _, l := range ps.legs() {
			pv.Legs = append(pv.Legs, PendingLegView{
				OrderID: l.orderID, Instrument: l.instrument, OptionType: l.optionType,
				Qty: l.qty, FilledQty: l.filledQty, LimitPrice: l.limitPrice, Done: l.done,
			})
		}
		pending = append(pending, pv)
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].SubmittedAt.Before(pending[j].SubmittedAt) })
	trend, bias := s.gamma.Trend(), s.gamma.Bias()
	levels := SMAView{SMALevels: s.gamma.SMALevels(), Candles: s.gamma.Candles()}
	medianFlip := s.gamma.MedianFlip()
	hv := s.hedgeView(time.Now())

	s.pub.mu.Lock()
	defer s.pub.mu.Unlock()
	s.pub.at = time.Now()
	s.pub.trend, s.pub.sma, s.pub.levels, s.pub.bias = trend, levels.Trend, levels, bias
	s.pub.medianFlip = medianFlip
	s.pub.pending = pending
	s.pub.hedge = hv
}

// recordAccount stores the latest account summary for the view.
func (s *Strategy) recordAccount(equity, marginUsed float64) {
	s.pub.mu.Lock()
	defer s.pub.mu.Unlock()
	s.pub.account = AccountView{Equity: equity, MarginUsed: marginUsed, AsOf: time.Now()}
}

// recordRisk publishes the cycle's margin policy decision for the view.
func (s *Strategy) recordRisk(m marginState) {
	rv := RiskView{Status: m.status, AsOf: time.Now(), EntriesAllowed: m.entriesAllowed(s.stopsDeferred)}
	rv.setIMOverLimit(s.imOverSince)
	rv.setIMUnderUse(s.underUse.Since)
	if m.err != nil {
		rv.Error = m.err.Error()
	} else {
		rv.IMPct, rv.MMPct, rv.Unit, rv.MarginBalance = m.usage.IMPct(), m.usage.MMPct(), m.usage.Unit, m.usage.MarginBalance
		rv.Equity = m.usage.Equity
	}
	s.pub.mu.Lock()
	defer s.pub.mu.Unlock()
	s.pub.risk = rv
	if m.err == nil {
		s.pub.usage = m.usage
	}
}

func (s *Strategy) riskView() RiskView {
	s.pub.mu.RLock()
	defer s.pub.mu.RUnlock()
	return s.pub.risk
}

// lastUsage is the last known Deribit margin (zero before the first read).
func (s *Strategy) lastUsage() risk.Usage {
	s.pub.mu.RLock()
	defer s.pub.mu.RUnlock()
	return s.pub.usage
}

func (s *Strategy) setHalted() {
	s.pub.mu.Lock()
	defer s.pub.mu.Unlock()
	s.pub.halted = true
}

// View returns the current read-only picture of the strategy. Safe to call
// from any goroutine; it never calls the exchange.
func (s *Strategy) View() View {
	s.pub.mu.RLock()
	pub := published{at: s.pub.at, trend: s.pub.trend, sma: s.pub.sma, levels: s.pub.levels, bias: s.pub.bias, pending: s.pub.pending, account: s.pub.account, risk: s.pub.risk, halted: s.pub.halted, held: s.pub.held,
		manualOn: s.pub.manualOn, manualOff: s.pub.manualOff, medianFlip: s.pub.medianFlip}
	s.pub.mu.RUnlock()

	now := time.Now()
	gexSnap := s.gamma.CurrentGEXSnapshot()
	v := View{
		AsOf:                now,
		StrategyID:          s.strategyID(),
		Underlying:          s.cfg.Underlying,
		Environment:         s.cfg.Environment,
		Halted:              pub.halted,
		LoopAt:              pub.at,
		EvalEveryMS:         s.cfg.EvalIntervalMS,
		LoopAgeSec:          int(LoopAge(pub.at, now).Seconds()),
		LoopStale:           LoopLate(pub.at, pub.halted, now, time.Duration(s.cfg.EvalIntervalMS)*time.Millisecond),
		StopLossMultiple:    s.cfg.StopLossMultiplier,
		DeltaExitThreshold:  s.cfg.DeltaExitThreshold,
		RepairCooldownHours: s.cfg.RepairCooldownHours,
		Market: BuildMarketSnapshot(SnapshotInput{
			Now: now, Spot: s.md.UnderlyingPrice(), DVOL: s.md.DVOL(), IVPercentile: s.md.IVPercentile(),
			GEX: gexSnap,
		}),
		FlipBufferPct: s.gamma.FlipBuffer(),
		MedianFlip:    pub.medianFlip,
		GEXAsOf:       gexAsOf(gexSnap),
		Trend:         pub.trend,
		Direction:     s.cfg.GEXDirection,
		SMATrend:      pub.sma,
		SMA:           pub.levels,
		Bias:          pub.bias,
		Account:       pub.account,
		Risk:          pub.risk,
		Strangles:     s.strangleViews(now, &pub),
		Pending:       pub.pending,
		HeldLegs:      pub.held,
	}
	if v.HeldLegs == nil {
		v.HeldLegs = []HeldLegView{}
	}
	v.Greeks = netGreeks(v.Strangles, pub.trend)
	if v.Pending == nil {
		v.Pending = []PendingView{}
	}
	for _, l := range s.pnlWithMarks(liveMarks(v.Strangles)) {
		v.PnL = append(v.PnL, PnLView{
			Slot: l.Slot, Retired: l.Retired, Realised: l.Realised, Unrealised: l.Unrealised,
			Total: l.Realised + l.Unrealised, OpenLegs: l.OpenLegs, ClosedLegs: l.ClosedLegs,
		})
	}
	return v
}

func (s *Strategy) strangleViews(now time.Time, pub *published) []StrangleView {
	spot := s.md.UnderlyingPrice()
	out := make([]StrangleView, 0)
	for _, st := range s.state.AllStrangles() {
		sv := StrangleView{ID: st.ID, Slot: orders.SlotRef{DTE: st.TargetDTE, Delta: st.EntryDelta}, OpenedAt: st.OpenedAt}
		var live []*orders.Position
		for _, leg := range []*orders.Position{st.CallLeg, st.PutLeg} {
			if pos := s.livePosition(leg); pos != nil {
				live = append(live, pos)
			}
		}
		for _, pos := range live {
			lv := s.legView(pos, spot, now, pub.at)
			lv.ManualClose = s.manualCloseView(pos, len(live) == 1, pub)
			sv.Legs = append(sv.Legs, lv)
		}
		if len(sv.Legs) > 0 {
			out = append(out, sv)
		}
	}
	SortStrangleViews(out)
	return out
}

// SortStrangleViews orders the monitor's strangles by slot (DTE, then delta),
// then by when each was opened and its id. The book is a map, so two strangles
// in one slot (a top-up or a regrouped restart) need the last two keys, or they
// swap places from one poll to the next (2026-12-29, the Details page).
func SortStrangleViews(out []StrangleView) {
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Slot.DTE != b.Slot.DTE {
			return a.Slot.DTE < b.Slot.DTE
		}
		if a.Slot.Delta != b.Slot.Delta {
			return a.Slot.Delta < b.Slot.Delta
		}
		if !a.OpenedAt.Equal(b.OpenedAt) {
			return a.OpenedAt.Before(b.OpenedAt)
		}
		return a.ID < b.ID
	})
}

// legView describes one open leg, priced from the latest ticker when one is
// available so the monitor moves with the market between decision cycles.
func (s *Strategy) legView(pos *orders.Position, spot float64, now, loopAt time.Time) LegView {
	mark, greeks := pos.CurrentMid, pos.CurrentGreeks
	lv := LegView{MarkSource: "last_cycle", MarkAsOf: loopAt}
	if inst, ok := s.md.GetInstrument(pos.Instrument); ok && inst.HasQuote() && inst.Mid > 0 {
		mark, greeks = inst.Mid, toOrderGreeks(inst)
		lv.Bid, lv.Ask = inst.Bid, inst.Ask
		lv.MarkSource, lv.MarkAsOf = "live", inst.UpdatedAt
	}
	priced := *pos
	priced.CurrentMid, priced.CurrentGreeks = mark, greeks

	lv.PositionID, lv.Instrument, lv.OptionType = pos.ID, pos.Instrument, pos.OptionType
	lv.Side = pos.Side
	if lv.Side == "" {
		lv.Side = orders.DirectionSell // the strangle book only holds shorts
	}
	lv.Strike, lv.Expiry, lv.DTE = pos.Strike, pos.Expiry, maxf(pos.Expiry.Sub(now).Hours()/24, 0)
	lv.Qty, lv.EntryPrice, lv.Mark = pos.Qty, pos.EntryPrice, mark
	lv.PremiumReceived = pos.PremiumReceived
	lv.UnrealisedPnL = priced.NetPnL() // net of the fees paid to open
	if priced.PremiumReceived > 0 {
		lv.ROIPct = priced.NetPnL() / priced.PremiumReceived * 100
	}
	lv.LossMultiple = priced.LossPct()
	lv.Greeks = greeks
	if pos.Qty > 0 {
		// LossPct = (mark × qty − premium) / premium reaches the multiplier at this mark.
		lv.StopLossMark = pos.PremiumReceived * (1 + s.cfg.StopLossMultiplier) / pos.Qty
	}
	if spot > 0 && pos.Strike > 0 {
		lv.Moneyness, lv.DistancePct = Moneyness(pos.OptionType, spot, pos.Strike)
	}
	return lv
}

// liveMarks maps position IDs to the marks shown in the view.
func liveMarks(strangles []StrangleView) map[string]float64 {
	marks := map[string]float64{}
	for _, st := range strangles {
		for _, l := range st.Legs {
			marks[l.PositionID] = l.Mark
		}
	}
	return marks
}

// netGreeks sums the legs' greeks for a short book (each greek negated).
func netGreeks(strangles []StrangleView, trend string) orders.MarketContext {
	g := orders.MarketContext{Trend: trend}
	for _, st := range strangles {
		for _, l := range st.Legs {
			g.NetDelta -= l.Greeks.Delta * l.Qty
			g.NetGamma -= l.Greeks.Gamma * l.Qty
			g.NetVega -= l.Greeks.Vega * l.Qty
			g.NetTheta -= l.Greeks.Theta * l.Qty
		}
	}
	return g
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
