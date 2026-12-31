package strategy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/history"
	"optionsbot/internal/orders"
	"optionsbot/internal/risk"
	"optionsbot/internal/shadow"
)

// authBackoff is how long the strategy pauses after Deribit answers
// "forbidden" (bad credentials or missing API scopes), to avoid log spam.
const authBackoff = 60 * time.Second

// ErrKillSwitch is returned by Run after the kill switch has flattened the book.
var ErrKillSwitch = errors.New("kill switch activated")

// Strategy is the top-level coordinator that runs the short strangle loop.
//
// Goroutines: Run owns the decision loop; heartbeat runs alongside it and only
// reads. Everything that places orders runs on the Run goroutine, so trading
// decisions never race each other.
type Strategy struct {
	chart   chartCache // GET /api/chart's daily candles (chartcandles.go)
	cfg     *config.Config
	md      MarketData
	exch    Exchange  // wrapped in orderWatch: every order action drops sims
	sims    *SimCache // recent margin simulations (simcache.go, #888)
	state   *orders.StateManager
	journal TradeJournal
	hedge   HedgeReporter
	gamma   *GammaMonitor
	riskCfg risk.Config
	regimes RegimeHistory
	// directions records the SMA trend next to the GEX bias (optional);
	// lastDirection is the last recorded state, so only changes are written.
	directions    DirectionRecorder
	lastDirection string
	// lastSMATrend is the SMA trend last seen, so a change is journaled once
	// (trend.go; decision loop only).
	lastSMATrend string
	oi           OISource      // may be nil
	history      PnLRecorder   // may be nil
	futures      FuturesTrader // may be nil: no futures hedge (#657)
	candles      DailyCandles  // the breakout hedge's daily candles; nil = from exch
	fh           futuresHedge  // the futures hedge experiment (futureshedge.go; decision loop only)
	shadow       *shadow.Book  // may be nil: no shadow legs (shadowlegs.go, #676; decision loop only)
	pnl          *pnlBook

	lastSkip  map[slotKey]string // last skip reason journaled per slot (decision loop only)
	liqCapped map[slotKey]bool   // the slot's last entry or top-up was cut by the liquidity cap (decision loop only)
	noQuote   map[string]bool    // held instruments already warned about missing quotes (decision loop only)
	// Legs lost to a stop-loss, by strangle and type, and the last reason
	// their repair was held (decision loop only). In memory: after a restart
	// the freeze and regime conditions still apply, the cooldown does not.
	stopped map[string]time.Time
	// journalStops: stopped sides read from the journal (RestoreStops),
	// applied to the reconciled strangles at startup.
	journalStops map[StopSide]time.Time
	// journalSheds: GEX-shed sides read from the journal (RestoreStops),
	// anchored on the reconciled strangles at startup (applyJournalSheds).
	journalSheds map[StopSide]JournalShed
	// journalSlots: the slot that opened each held instrument, read from
	// the journal (RestoreStops); the startup regrouping prefers it.
	journalSlots OpenSlots
	repairHeld   map[string]string
	// Close-only exits (closeonly.go, #753), decision loop only: the strangle
	// sides not repaired (by stopKey, their expiry), the expiries held per
	// slot, and the journal's records applied at startup.
	closeOnlySides   map[string]time.Time
	closedExpiries   ClosedExpiries
	journalCloseOnly JournalCloseOnly
	// Legs shed by GEX, by strangle and type: the flip they were shed at
	// (shed.go). In memory like stopped, and rebuilt from the journal at
	// startup the same way (applyJournalSheds).
	shedAnchors map[string]*ShedAnchor
	// stopDefer: when each position's triggered stop-loss was first deferred
	// by the spread guard (stopguard.go); stopsDeferred: any this cycle.
	stopDefer     map[string]time.Time
	stopsDeferred bool
	// warmupHeld: the bias shed last journaled as held by the flip window's
	// warm-up (biaswarmup.go; decision loop only).
	warmupHeld GammaAction
	// Orders whose submit outcome is unknown, by label; position differences
	// seen per instrument; instruments to match to the exchange this cycle
	// (decision loop only). See orphans.go.
	unconfirmed map[string]unconfirmedOrder
	drift       map[string]int
	forceCheck  map[string]bool
	// Non-urgent exits resting at the mid, by position, and the positions
	// whose mid rest ran out, so their exit crosses at the ask (restingclose.go;
	// decision loop only).
	restingCloses map[string]*restingClose
	askStep       map[string]exitQuote
	// Market buy-backs whose reply filled less than asked, by order, still
	// read each cycle (lateclose.go, #999; decision loop only).
	lateCloses map[string]*lateClose
	// Legs an exit closed in part, by position: the last piece's time
	// (closinglegs.go; decision loop only).
	closing map[string]time.Time
	// Margin policy state, decision loop only: the last status (to journal
	// changes), the IM limit the book was last resized to (NaN: never) and,
	// after a complement fell short, the earliest time to rebalance again,
	// how many passes in a row filled nothing (RebalanceRetryWait) and the
	// outcome of the pass whose complements are working (rebalance.go).
	lastRisk         *risk.Status
	appliedLimit     float64
	startupPass      bool // the next rebalance is the first since startup: the band applies (#123)
	limitChanged     bool // a confirmed limit change waits for its pass: downsizes go to the exact target (#555)
	rebalanceRetryAt time.Time
	unfilledPasses   int
	pass             rebalancePass
	waitEntryNoted   bool      // a due rebalance waiting for a working entry was journaled (#97)
	imOverSince      time.Time // an im_over_limit episode is open since then (zero: none; imalert.go, #166)
	underUse         UnderUse  // the im_under_use window and episode (underuse.go, #369)
	refBalance       float64   // margin balance at the last rebalance or confirmed limit change (0: none yet)
	flattening       bool      // the kill switch is flattening: nothing re-arms the rebalance
	pub              published // loop-owned state copied for View()
	// Safety guards (safety.go), decision loop only: this cycle's exchange
	// positions, instruments bought back since start, and the churn breaker.
	exchSnap   *exchangeSnapshot
	boughtBack map[string]bool
	churn      map[slotKey]*churnLog
	churnUntil map[slotKey]time.Time

	killOnce     sync.Once
	killSwitchCh chan struct{}
	manualCh     chan manualReq    // manual closes from the monitor (manualclose.go)
	rebalanceCh  chan rebalanceReq // manual rebalances from the monitor (manualrebalance.go)
	hedgeCh      chan hedgeReq     // futures hedge switches from the monitor (futureshedge.go)

	manualRebMu   sync.Mutex // guards lastManualReb (set by the loop, read by RequestRebalance)
	lastManualReb time.Time
	lastDryRun    time.Time // loop goroutine only

	mu          sync.Mutex // guards lastAuthErr (written by heartbeat and loop)
	lastAuthErr time.Time

	pendingMu        sync.Mutex
	pendingStrangles map[string]*pendingStrangle
}

// New builds a Strategy. Call Run to start it.
func New(cfg *config.Config, d Deps) *Strategy {
	gamma := NewGammaMonitor(cfg.GammaTrendLookbackDays, cfg.SwingPivotN)
	if d.GEX != nil {
		gamma.SetGEXSource(d.GEX)
	}
	gamma.SetFlipBuffer(cfg.GammaFlipBufferSD, d.Market.DVOL)
	gamma.SetShedConfirm(cfg.GEXShedConfirmSnapshots)
	gamma.SetSMA9Band(cfg.SMA9BandSD)
	gamma.SetDirection(cfg.GEXDirection)
	gamma.SetBiasFlipWindow(time.Duration(max(cfg.GEXBiasFlipWindowMinutes, 0)) * time.Minute)
	regimes := d.Regimes
	if regimes == nil {
		regimes, _ = history.OpenRegimes("") // in memory only; cannot fail
	}
	sims := NewSimCache(SimReuse)
	s := &Strategy{
		cfg:              cfg,
		md:               d.Market,
		exch:             orderWatch{Exchange: d.Exchange, sims: sims},
		sims:             sims,
		state:            d.State,
		journal:          d.Journal,
		hedge:            d.Hedge,
		gamma:            gamma,
		riskCfg:          IVPolicy(cfg.RiskPolicy(d.GEX != nil), d.Market.IVSource(), config.FixedChainIVMinDays),
		regimes:          regimes,
		directions:       d.Directions,
		appliedLimit:     math.NaN(),
		startupPass:      true,
		oi:               d.OI,
		history:          d.History,
		pnl:              newPnLBook(),
		lastSkip:         make(map[slotKey]string),
		liqCapped:        make(map[slotKey]bool),
		noQuote:          make(map[string]bool),
		stopped:          make(map[string]time.Time),
		repairHeld:       make(map[string]string),
		closeOnlySides:   make(map[string]time.Time),
		closedExpiries:   ClosedExpiries{},
		shedAnchors:      make(map[string]*ShedAnchor),
		stopDefer:        make(map[string]time.Time),
		unconfirmed:      make(map[string]unconfirmedOrder),
		drift:            make(map[string]int),
		forceCheck:       make(map[string]bool),
		restingCloses:    make(map[string]*restingClose),
		askStep:          make(map[string]exitQuote),
		lateCloses:       make(map[string]*lateClose),
		closing:          make(map[string]time.Time),
		boughtBack:       make(map[string]bool),
		churn:            make(map[slotKey]*churnLog),
		churnUntil:       make(map[slotKey]time.Time),
		killSwitchCh:     make(chan struct{}),
		manualCh:         make(chan manualReq, 1),
		rebalanceCh:      make(chan rebalanceReq, 1),
		hedgeCh:          make(chan hedgeReq, 1),
		futures:          d.Futures,
		candles:          d.Candles,
		shadow:           d.ShadowLegs,
		pendingStrangles: make(map[string]*pendingStrangle),
	}
	s.loadHedgeMode(d.HedgeModePath)
	s.fh.recheck = cmp.Or(d.HedgeRecheck, config.FixedFuturesHedgeRecheckMinutes*time.Minute)
	return s
}

// Run restores state from the exchange and then evaluates the book every
// eval_interval_ms until ctx is cancelled or the kill switch fires.
func (s *Strategy) Run(ctx context.Context) error {
	s.markStarted()
	go s.heartbeat(ctx)

	s.loadGammaPriceHistory(ctx)
	s.logStartupState(ctx)
	s.noteFirstStart() // a SOL/XRP bot's hedge switched on at its first start (#836)
	s.reconcilePositions(ctx)
	s.applyJournalStops()
	s.applyJournalSheds()
	s.applyJournalCloseOnly()
	s.trackPositions(ctx)
	s.waitForTickerData(ctx, 30*time.Second)

	// Startup applies the margin policy like any cycle: the first confirmed
	// limit resizes the book (rebalance), then vacant slots are entered.
	gammaDec := s.gamma.Evaluate()
	m := s.marginNow(ctx, gammaDec)
	s.applyMarginPolicy(ctx, m)
	if err := s.maybeOpenStrangles(ctx, gammaDec, m); err != nil {
		slog.Error("initial strangle open failed", "err", err)
	}
	s.noteIMUnderUse(m, time.Now())
	s.publish()

	evalInterval := time.Duration(s.cfg.EvalIntervalMS) * time.Millisecond
	slog.Info("strategy loop started", "eval_interval", evalInterval)
	ticker := time.NewTicker(evalInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.settleRestingCloses(ctx)
			return ctx.Err()
		case <-s.killSwitchCh:
			return s.killSwitch(ctx)
		case <-ticker.C:
			s.evaluate(ctx)
		case req := <-s.manualCh:
			s.runManualClose(ctx, req)
		case req := <-s.rebalanceCh:
			s.runManualRebalance(ctx, req)
		case req := <-s.hedgeCh:
			s.runHedgeSwitch(ctx, req)
		}
	}
}

// KillSwitch asks Run to flatten every position at market and stop trading.
// Safe to call more than once and from any goroutine (e.g. a signal handler).
func (s *Strategy) KillSwitch() {
	s.killOnce.Do(func() { close(s.killSwitchCh) })
}

// evaluate is one decision cycle. Order matters: refresh marks, then
// lifecycle of pending orders, then risk exits (GEX, rollout rules), then
// repairs, and only then new entries.
func (s *Strategy) evaluate(ctx context.Context) {
	defer s.publish() // refresh what View() serves, every cycle
	underlyingPrice := s.md.UnderlyingPrice()
	if underlyingPrice == 0 {
		slog.Debug("evaluate: no underlying price yet, skipping")
		return
	}
	if s.authBackoffActive() {
		return
	}

	s.trackPositions(ctx)
	s.refreshMarks()
	s.gamma.PushPrice(underlyingPrice)
	s.noteTrendChange(s.gamma.SMALevels()) // journaled once per change

	gammaDec := s.gamma.Evaluate()
	s.recordDirection(gammaDec) // the SMA trend next to the GEX bias, on change
	slog.Debug("gex check",
		"net_portfolio_gamma", fmt.Sprintf("%.8f", s.state.NetGamma()),
		"gex_regime", gammaDec.Regime,
		"gex_score", gammaDec.RegimeScore,
		"gamma_flip", gammaDec.GammaFlip,
		"gamma_flip_found", gammaDec.GammaFlipFound,
		"trend", gammaDec.Trend,
		"action", actionLabel(gammaDec.Action),
		"swing_high", gammaDec.SwingHigh,
		"swing_low", gammaDec.SwingLow,
		"sma9", gammaDec.SMA9,
		"sma21", gammaDec.SMA21,
		"open_positions", len(s.state.AllPositions()),
	)

	// Order lifecycle first: fills here change what the rules below see.
	s.checkPendingOrders(ctx)
	s.checkRestingCloses(ctx)
	s.checkLateCloses(ctx)
	// Then make sure the book is the exchange's: cancel orders whose submit
	// outcome is unknown, and adopt any position the book does not match.
	s.resolveUnconfirmed(ctx)
	s.checkPositions(ctx)
	s.flattenLongs(ctx)

	s.fh.shedSide = gammaDec.Shed
	if gammaDec.Shed != GammaActionNone {
		s.handleGammaAction(ctx, gammaDec)
	}
	s.noteBiasWarmup(gammaDec)

	deferred := map[string]bool{}
	for _, pos := range s.state.AllPositions() {
		decision := s.evaluateLeg(pos)
		if !RestsAtMid(decision.Action) {
			delete(s.askStep, pos.ID) // the next non-urgent exit rests at the mid again
		}
		if decision.Action == ActionStopLoss && s.deferStop(pos, time.Now()) {
			deferred[pos.ID] = true
			continue
		}
		if decision.Action != ActionNone {
			s.handleRollout(ctx, decision)
		}
	}
	for id := range s.stopDefer { // the stop no longer applies (or fired)
		if !deferred[id] {
			delete(s.stopDefer, id)
		}
	}
	s.stopsDeferred = len(deferred) > 0

	// Margin policy after exits (they free margin) and before anything that
	// adds risk: MM breach reduces at once, a confirmed limit change resizes.
	m := s.marginNow(ctx, gammaDec)
	s.applyMarginPolicy(ctx, m)
	// A side the confirmed regime and the trend block now: withdraw the
	// sells of that side still working from before the block (#243).
	s.cancelRegimeBlockedSides(ctx, gammaDec, m.status)

	// Uneven strangles (partial fills, a double fill) carry an unintended
	// directional bet: trim the larger leg. Risk-reducing, so not frozen.
	s.balanceStrangles(ctx)

	// The futures hedge experiment (#657): the perpetual holds the book's
	// delta near zero while the mode is on (risk-reducing, so not frozen);
	// off, the paper hedge runs for the benchmark.
	s.stepFuturesHedge(ctx, m, time.Now())

	// Repair skips a leg only when GEX is actively shedding that leg type,
	// using the same GammaDecision as entry, so the two never disagree.
	// It restores a structure already held, so a freeze does not stop it;
	// a maintenance-margin breach does.
	// A stop-loss waiting for the spread means a flash move: no new risk.
	// Without a fresh GEX snapshot the side to avoid is unknown: wait.
	if !m.mmBreached() && !s.stopsDeferred && m.gexWait == "" && m.optionsOff == "" {
		s.repairIncompleteStrangles(ctx, gammaDec, m)
	}
	held := s.recordHeldLegs(gammaDec, m) // what holds each missing leg, for the monitor
	s.stepShadowLegs(held, time.Now())    // records only, never an order (#676)

	s.hedge.MaybeReport(s.state.TotalNetDelta(), underlyingPrice, s.suggestedHedgeInst())

	if err := s.maybeOpenStrangles(ctx, gammaDec, m); err != nil {
		slog.Warn("maybeOpenStrangles error", "err", err)
	}
	// Alert only, after this cycle's skips are known (underuse.go, #369).
	s.noteIMUnderUse(m, time.Now())
}

// trackPositions makes sure every held instrument has a ticker, whatever
// its expiry. Positions loaded at startup can sit in expiries the strategy
// would not open today.
func (s *Strategy) trackPositions(ctx context.Context) {
	positions := s.state.AllPositions()
	names := make([]string, 0, len(positions))
	for _, pos := range positions {
		names = append(names, pos.Instrument)
	}
	names = append(names, s.counterfactualInstruments()...) // the benchmark follows shed legs (#657)
	names = append(names, s.shadowInstruments()...)         // the shadow legs follow held legs (#676)
	if err := s.md.Track(ctx, names); err != nil {
		slog.Warn("cannot subscribe to held instruments", "err", err)
	}
}

// refreshMarks copies the latest mid and greeks onto every open position.
// An instrument without a live quote is skipped: its empty mid and greeks
// would zero the mark, blinding the stop-loss and firing delta drift. The
// position keeps its last known mark, flagged not live (see EvaluateLeg).
func (s *Strategy) refreshMarks() {
	for _, pos := range s.state.AllPositions() {
		inst, ok := s.md.GetInstrument(pos.Instrument)
		if ok && inst.HasQuote() {
			s.state.UpdatePositionMid(pos.ID, inst.Mid, toOrderGreeks(inst))
			delete(s.noQuote, pos.Instrument)
			continue
		}
		if !s.noQuote[pos.Instrument] {
			s.noQuote[pos.Instrument] = true
			slog.Warn("no live quote for a held position: keeping its last known mark",
				"instrument", pos.Instrument, "mark", pos.CurrentMid, "mark_live", pos.MarkLive)
		}
	}
}

// heartbeat logs account state and writes the P&L journal lines every
// report_interval_sec (default 60 s).
func (s *Strategy) heartbeat(ctx context.Context) {
	every := time.Duration(s.cfg.ReportIntervalSec) * time.Second
	if every <= 0 {
		every = 60 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.logHeartbeat(ctx)
			s.logPnL()
		}
	}
}

func (s *Strategy) logHeartbeat(ctx context.Context) {
	sum, err := s.fetchAccount(ctx)
	if err != nil {
		slog.Warn("heartbeat: account summary fetch failed", "err", err)
		return
	}
	u := sum.MarginUsage()
	rv := s.riskView()
	unit := strings.ToLower(s.cfg.Underlying)
	slog.Info("heartbeat",
		"open_positions", len(s.state.AllPositions()),
		"open_strangles", len(s.state.AllStrangles()),
		"equity_"+unit, fmt.Sprintf("%.6f", sum.Equity),
		"iv_percentile", fmt.Sprintf("%.1f", s.md.IVPercentile()),
		"margin_unit", u.Unit,
		"im_pct", fmt.Sprintf("%.2f", u.IMPct()),
		"mm_pct", fmt.Sprintf("%.2f", u.MMPct()),
		"limit_im_pct", rv.Status.LimitIMPct,
		"max_mm_pct", rv.Status.MaxMMPct,
		"limit_reason", rv.Status.Reason,
		"frozen", rv.Status.Frozen,
	)
	for _, pos := range s.state.AllPositions() {
		slog.Debug("position status",
			"instrument", pos.Instrument,
			"type", pos.OptionType,
			"strike", pos.Strike,
			"expiry", pos.Expiry.Format("2006-01-02"),
			"dte", pos.DTE(),
			"delta", fmt.Sprintf("%.4f", pos.CurrentGreeks.Delta),
			"iv", fmt.Sprintf("%.4f", pos.CurrentGreeks.IV),
			"entry_price", fmt.Sprintf("%.4f", pos.EntryPrice),
			"current_mid", fmt.Sprintf("%.4f", pos.CurrentMid),
			"pnl", fmt.Sprintf("%.4f", pos.NetPnL()),
		)
	}
}

// fetchAccount reads Deribit's account summary for the underlying.
func (s *Strategy) fetchAccount(ctx context.Context) (orders.AccountSummary, error) {
	sum, err := s.exch.GetAccountSummary(ctx, s.cfg.Underlying)
	if err != nil {
		if errors.Is(err, orders.ErrForbidden) {
			s.noteAuthError()
		}
		return orders.AccountSummary{}, fmt.Errorf("account summary: %w", err)
	}
	s.clearAuthError()
	s.recordAccount(sum.Equity, sum.InitialMargin)
	return sum, nil
}

func (s *Strategy) noteAuthError() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastAuthErr = time.Now()
}

func (s *Strategy) clearAuthError() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastAuthErr = time.Time{}
}

func (s *Strategy) authBackoffActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.lastAuthErr.IsZero() && time.Since(s.lastAuthErr) < authBackoff
}

// marketContext snapshots the current portfolio Greeks and market trend.
func (s *Strategy) marketContext() orders.MarketContext {
	return orders.MarketContext{
		Trend:    s.gamma.Trend(),
		SMATrend: s.gamma.SMATrend(),
		Bias:     s.gamma.Bias(),
		NetDelta: s.state.TotalNetDelta(),
		NetGamma: s.state.NetGamma(),
		NetVega:  s.state.NetVega(),
		NetTheta: s.state.NetTheta(),
	}
}

// suggestedHedgeInst is the underlying's perpetual future, named by the
// exchange (#786): the hedge report, the futures hedge and the daily closes.
func (s *Strategy) suggestedHedgeInst() string {
	return s.exch.PerpetualName(s.cfg.Underlying)
}

// loadGammaPriceHistory seeds the gamma monitor with recent daily closes so
// trend and swing decisions work from the first cycle instead of after weeks.
func (s *Strategy) loadGammaPriceHistory(ctx context.Context) {
	days := s.cfg.GammaTrendLookbackDays + s.cfg.SwingPivotN + 2
	instrument := s.suggestedHedgeInst()
	rawCloses, err := s.exch.GetDailyCloses(ctx, instrument, days)
	if err != nil {
		slog.Warn("gamma history load failed, starting without history", "instrument", instrument, "err", err)
		return
	}
	s.gamma.SeedDailyCloses(time.Now(), rawCloses)
	slog.Info("gamma price history seeded", "instrument", instrument, "days", len(rawCloses))
}

// evaluateLeg runs the exit rules (EvaluateLeg) on pos with today's config.
func (s *Strategy) evaluateLeg(pos *orders.Position) RolloutDecision {
	return EvaluateLeg(pos, time.Now(),
		s.cfg.RolloutDTE,
		s.cfg.DeltaDriftThreshold,
		s.cfg.ROITakeProfit,
		s.cfg.StopLossMultiplier,
		s.cfg.DeltaExitThreshold,
		s.cfg.CloseOnlyBelowDTE,
	)
}
