package marketdata

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/exchange/transport"
	"optionsbot/internal/gateway"
)

// Manager keeps the latest option chain snapshot, index price and DVOL for
// one underlying, fed by Deribit subscription pushes. Readers get copies.
type Manager struct {
	cfg             *config.Config
	gw              transport.Streamer
	chain           ChainSource
	dvol            *DVOLTracker
	ivHistory       *IVHistory // a coin without DVOL: its chain IV's daily closes (UseIVHistory)
	mu              sync.RWMutex
	instruments     map[string]*Instrument
	underlyingPrice float64

	dvolMu       sync.Mutex // the DVOL gate and its queued rejections
	dvolGate     DVOLGate
	dvolRejected []DVOLRejection

	subMu      sync.Mutex      // serialises Track calls
	subscribed map[string]bool // instruments with a ticker subscription
}

// New builds a manager fed by gw's pushes; chain names their channels and
// reads the chain and the volatility history.
func New(cfg *config.Config, gw transport.Streamer, chain ChainSource) *Manager {
	return &Manager{
		cfg:         cfg,
		gw:          gw,
		chain:       chain,
		dvol:        NewDVOLTracker(cfg.IVPercentileWindow),
		instruments: make(map[string]*Instrument),
		subscribed:  make(map[string]bool),
	}
}

// Start loads the option chain, seeds DVOL history and subscribes to the
// index, DVOL and the tickers of the expiries the strategy can trade.
// The notification consumer runs until ctx is cancelled.
func (m *Manager) Start(ctx context.Context) error {
	slog.Info("marketdata starting", "underlying", m.cfg.Underlying)
	if err := m.fetchOptionsChain(ctx); err != nil {
		return fmt.Errorf("fetch options chain: %w", err)
	}
	if HasVolIndex(m.cfg.Underlying) {
		if err := m.seedDVOLHistory(ctx, time.Now()); err != nil {
			slog.Warn("DVOL history seed failed; IV percentile starts at 50", "err", err)
		}
	} else {
		m.seedChainIVHistory()
		go m.sampleChainIV(ctx)
	}

	channels := m.subscriptionChannels(time.Now())
	slog.Info("subscribing to market data", "channels", len(channels), "total_instruments", m.instrumentCount())

	// Start the consumer before subscribing so ticker data arriving during the
	// subscription batches is drained immediately rather than dropped.
	go m.processNotifications(ctx)

	if err := m.gw.Subscribe(ctx, channels); err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	m.subMu.Lock()
	for _, ch := range channels {
		if name, ok := m.chain.TickerInstrument(ch); ok {
			m.subscribed[name] = true
		}
	}
	m.subMu.Unlock()
	go m.refreshChainLoop(ctx) // new strikes and expiries without a restart (#1001)
	return nil
}

// Track subscribes to the tickers of instruments that have none yet, e.g.
// a position loaded from the exchange in an expiry the strategy would not
// open today. Without a ticker such a position would have no live mark at
// all. Already-tracked and unknown names are skipped; it is cheap to call
// every cycle.
func (m *Manager) Track(ctx context.Context, instruments []string) error {
	m.subMu.Lock()
	defer m.subMu.Unlock()
	var channels, names []string
	for _, name := range instruments {
		if m.subscribed[name] {
			continue
		}
		if _, known := m.GetInstrument(name); !known {
			continue
		}
		names = append(names, name)
		channels = append(channels, m.chain.TickerChannel(name))
	}
	if len(channels) == 0 {
		return nil
	}
	if err := m.gw.Subscribe(ctx, channels); err != nil {
		return fmt.Errorf("track %v: %w", names, err)
	}
	for _, name := range names {
		m.subscribed[name] = true
	}
	slog.Info("subscribed to tickers of held instruments", "instruments", names)
	return nil
}

// subscriptionChannels lists the index and DVOL channels plus one ticker per
// instrument of a relevant expiry. Subscribing to the whole chain (1,000+
// instruments) hits testnet subscription limits and starves the expiries
// the strategy actually needs.
func (m *Manager) subscriptionChannels(now time.Time) []string {
	var channels []string
	if HasVolIndex(m.cfg.Underlying) { // SOL and XRP have no DVOL channel (#834)
		channels = append(channels, m.chain.VolIndexChannel(m.cfg.Underlying))
	}
	// The index price is reliable even when options have no quotes (testnet).
	channels = append(channels, m.chain.IndexChannel(m.cfg.Underlying))
	relevant := m.selectRelevantExpiries(now)
	slog.Info("relevant expiries for subscription", "count", len(relevant), "slots", len(m.cfg.Slots()))

	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make([]string, 0, len(m.instruments))
	for name, inst := range m.instruments {
		if relevant[inst.Expiry] {
			names = append(names, name)
		}
	}
	sort.Strings(names) // deterministic order for logs and tests
	for _, name := range names {
		channels = append(channels, m.chain.TickerChannel(name))
	}
	return channels
}

func (m *Manager) fetchOptionsChain(ctx context.Context) error {
	instruments, err := m.chain.Instruments(ctx, m.cfg.Underlying)
	if err != nil {
		return err
	}
	m.mergeInstruments(instruments)
	slog.Info("options chain loaded", "underlying", m.cfg.Underlying, "instruments", len(instruments))
	return nil
}

// mergeInstruments adds the instruments the manager does not know yet and
// returns their names, sorted. A known instrument keeps its entry — and so
// its quotes, greeks and mark — untouched.
func (m *Manager) mergeInstruments(instruments []*Instrument) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var added []string
	for _, inst := range instruments {
		if _, known := m.instruments[inst.Name]; known {
			continue
		}
		m.instruments[inst.Name] = inst
		added = append(added, inst.Name)
	}
	sort.Strings(added)
	return added
}

// Chain refresh (#1001): the exchange lists new strikes after a large move
// and new expiries over time; the chain read once at startup missed them
// until a restart.
const (
	// ChainRefreshEvery is the longest the chain goes without a refresh.
	ChainRefreshEvery = 15 * time.Minute
	// ChainRefreshMove is the index move since the last refresh (a fraction:
	// 0.03 = 3 %) that refreshes it at once.
	ChainRefreshMove = 0.03
	// chainRefreshCheck is how often the loop asks ChainRefreshDue.
	chainRefreshCheck = time.Minute
)

// ChainRefreshDue says whether the chain should be read again at now: once
// ChainRefreshEvery has passed since the last read (at lastAt, the index then
// lastSpot), or as soon as the index has moved ChainRefreshMove or more from
// lastSpot. A zero spot (no index yet) only counts the time.
func ChainRefreshDue(now, lastAt time.Time, lastSpot, spot float64) bool {
	if now.Sub(lastAt) >= ChainRefreshEvery {
		return true
	}
	if lastSpot <= 0 || spot <= 0 {
		return false
	}
	move := spot/lastSpot - 1
	return move >= ChainRefreshMove || move <= -ChainRefreshMove
}

// ChainRefresh is what one refresh did: the instruments new to the manager
// and the tickers it subscribed (new instruments of tradable expiries, and
// any instrument of an expiry that entered the tradable range since).
type ChainRefresh struct {
	Added      []string
	Subscribed []string
}

// RefreshChain reads the option chain again, adds the instruments it did not
// know and subscribes the tickers of every instrument of a tradable expiry
// that has none yet. A failed read keeps the chain and its quotes as they
// are; a failed subscription is retried by the next refresh.
func (m *Manager) RefreshChain(ctx context.Context, now time.Time) (ChainRefresh, error) {
	instruments, err := m.chain.Instruments(ctx, m.cfg.Underlying)
	if err != nil {
		slog.Warn("options chain refresh failed; keeping the previous chain",
			"underlying", m.cfg.Underlying, "known", m.instrumentCount(), "err", err)
		return ChainRefresh{}, fmt.Errorf("refresh options chain: %w", err)
	}
	added := m.mergeInstruments(instruments)
	subscribed, err := m.subscribeTradable(ctx, now)
	if err != nil {
		slog.Warn("options chain refreshed but its ticker subscription failed; retried next refresh",
			"underlying", m.cfg.Underlying, "listed", len(instruments), "added", len(added),
			"not_subscribed", len(subscribed), "added_names", added, "err", err)
		return ChainRefresh{Added: added}, fmt.Errorf("subscribe after chain refresh: %w", err)
	}
	slog.Info("options chain refreshed", "underlying", m.cfg.Underlying,
		"listed", len(instruments), "added", len(added), "subscribed", len(subscribed),
		"known", m.instrumentCount(), "added_names", added)
	return ChainRefresh{Added: added, Subscribed: subscribed}, nil
}

// subscribeTradable subscribes the tickers of the instruments of tradable
// expiries (selectRelevantExpiries) that have no subscription yet.
func (m *Manager) subscribeTradable(ctx context.Context, now time.Time) ([]string, error) {
	relevant := m.selectRelevantExpiries(now)
	m.subMu.Lock()
	defer m.subMu.Unlock()
	var names []string
	for _, inst := range m.AllInstruments() {
		if relevant[inst.Expiry] && !m.subscribed[inst.Name] {
			names = append(names, inst.Name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	sort.Strings(names)
	channels := make([]string, len(names))
	for i, name := range names {
		channels[i] = m.chain.TickerChannel(name)
	}
	if err := m.gw.Subscribe(ctx, channels); err != nil {
		return names, err
	}
	for _, name := range names {
		m.subscribed[name] = true
	}
	return names, nil
}

// refreshChainLoop refreshes the chain whenever ChainRefreshDue says so,
// until ctx ends.
func (m *Manager) refreshChainLoop(ctx context.Context) {
	lastAt, lastSpot := time.Now(), m.UnderlyingPrice()
	t := time.NewTicker(chainRefreshCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			spot := m.UnderlyingPrice()
			if lastSpot <= 0 {
				lastSpot = spot // the index arrived after the startup read
			}
			if !ChainRefreshDue(now, lastAt, lastSpot, spot) {
				continue
			}
			// The next refresh is timed from this attempt, failed or not:
			// a failing exchange is asked again in ChainRefreshEvery, not
			// every minute.
			lastAt, lastSpot = now, spot
			_, _ = m.RefreshChain(ctx, now) // logged inside
		}
	}
}

// seedDVOLHistory loads one daily DVOL close per day for the percentile
// window, so the IV percentile is meaningful from the first minute instead
// of after a year of uptime.
func (m *Manager) seedDVOLHistory(ctx context.Context, now time.Time) error {
	if m.cfg.IVPercentileWindow <= 0 {
		return nil
	}
	days := m.cfg.IVPercentileWindow + DVOLHistoryExtraDays
	closes, err := m.chain.VolHistory(ctx, m.cfg.Underlying, now.AddDate(0, 0, -days-1), now)
	if err != nil {
		return err
	}
	for _, c := range closes {
		m.dvol.RecordDay(VolCandleDay(c.At, now), c.Close)
	}
	slog.Info("DVOL history seeded", "days", len(closes), "iv_percentile", m.dvol.Percentile())
	return nil
}

// chainIVEvery is how often a coin without DVOL reads its chain IV.
const chainIVEvery = time.Minute

// UseIVHistory gives a coin without DVOL (HasVolIndex false) the file its
// chain IV's daily closes are kept in; call it before Start. Without one
// they are kept in memory and a restart starts the 90 days again.
func (m *Manager) UseIVHistory(h *IVHistory) { m.ivHistory = h }

// seedChainIVHistory loads the recorded daily chain-IV closes, as
// seedDVOLHistory loads Deribit's DVOL history.
func (m *Manager) seedChainIVHistory() {
	if m.ivHistory == nil {
		m.ivHistory, _ = OpenIVHistory("") // in memory; cannot fail
	}
	days := m.ivHistory.Daily()
	for _, d := range days {
		m.dvol.RecordDay(d.At, d.Close)
	}
	slog.Info("chain IV history seeded", "source", ChainIVSource, "days", len(days), "iv_percentile", m.dvol.Percentile())
}

// sampleChainIV reads the chain's 30-day ATM IV every chainIVEvery into the
// tracker DVOL would feed, and into the daily history, until ctx ends.
func (m *Manager) sampleChainIV(ctx context.Context) {
	t := time.NewTicker(chainIVEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			m.ReadChainIV(now)
		}
	}
}

// ReadChainIV records the chain IV at now, when the chain gives one
// (sampleChainIV calls it every chainIVEvery; tests call it directly).
func (m *Manager) ReadChainIV(now time.Time) {
	iv, ok := ChainATMIV30(m.AllInstruments(), m.UnderlyingPrice(), now)
	if !ok {
		slog.Debug("chain IV: no ATM call and put quoted yet", "underlying", m.cfg.Underlying)
		return
	}
	m.dvol.Record(now, iv)
	m.ivHistory.Record(now, iv)
}

// selectRelevantExpiries returns the expiries the strategy may trade: for
// each target DTE every expiry PickExpiry could choose — its window and the
// stretch beyond it used when another slot holds its own expiry — plus the
// next three expiries beyond the largest target for rollouts.
func (m *Manager) selectRelevantExpiries(now time.Time) map[time.Time]bool {
	all := m.AllInstruments()
	result := make(map[time.Time]bool)

	maxTarget := 0
	for _, slot := range m.cfg.Slots() {
		lo, _ := ExpiryWindow(slot.TargetDTE, m.cfg.MaxDTEDeviation, m.cfg.RolloutDTE)
		hi := StretchHi(slot.TargetDTE, m.cfg.MaxDTEDeviation, m.cfg.ExpiryStretch)
		for _, inst := range all {
			if d := DaysToExpiry(inst.Expiry, now); d >= lo && d <= hi {
				result[inst.Expiry] = true
			}
		}
		maxTarget = max(maxTarget, slot.TargetDTE)
	}

	var beyond []time.Time
	seen := make(map[time.Time]bool)
	for _, inst := range all {
		if !seen[inst.Expiry] && DaysToExpiry(inst.Expiry, now) > maxTarget {
			seen[inst.Expiry] = true
			beyond = append(beyond, inst.Expiry)
		}
	}
	sort.Slice(beyond, func(i, j int) bool { return beyond[i].Before(beyond[j]) })
	for i := 0; i < len(beyond) && i < 3; i++ {
		result[beyond[i]] = true
	}
	return result
}

func (m *Manager) processNotifications(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case notif := <-m.gw.Notifications():
			m.handleNotification(notif, time.Now())
		}
	}
}

func (m *Manager) handleNotification(notif gateway.JSONRPCResponse, now time.Time) {
	if notif.Params == nil {
		return
	}
	ch, data := notif.Params.Channel, []byte(notif.Params.Data)

	switch m.chain.ChannelKind(ch) {
	case ChannelVolIndex:
		var d struct {
			Volatility float64 `json:"volatility"`
		}
		if err := json.Unmarshal(data, &d); err == nil && d.Volatility > 0 {
			m.recordDVOL(now, d.Volatility)
		}

	case ChannelIndex:
		var d struct {
			Price float64 `json:"price"`
		}
		if err := json.Unmarshal(data, &d); err == nil && d.Price > 0 {
			m.mu.Lock()
			m.underlyingPrice = d.Price
			m.mu.Unlock()
		}

	case ChannelTicker:
		m.handleTicker(ch, data, now)
	}
}

// recordDVOL passes a live DVOL reading through the sanity gate (#796) and
// records it only when accepted — or the marks' ATM IV once a marks episode
// fell back (#932); a rejection or a fallback is logged and queued for the
// strategy to journal (TakeDVOLRejections).
func (m *Manager) recordDVOL(now time.Time, value float64) {
	m.mu.RLock()
	spot := m.underlyingPrice
	insts := make([]*Instrument, 0, len(m.instruments))
	for _, inst := range m.instruments {
		insts = append(insts, inst)
	}
	atm := ATMMarkIV(insts, spot, now) // read under the lock: no copies, once a second
	m.mu.RUnlock()

	m.dvolMu.Lock()
	defer m.dvolMu.Unlock()
	use, rej := m.dvolGate.CheckDVOL(DVOLReading{At: now, Value: value, Spot: spot, ATMIV: atm}, m.dvol.Current())
	if use > 0 {
		m.dvol.Record(now, use) // the reading, or the marks' ATM IV in a fallback (#932)
	}
	if rej != nil {
		msg := "DVOL reading rejected"
		if rej.Reason == DVOLReasonMarksFallback {
			msg = "DVOL off the option marks too long: using their ATM IV"
		}
		slog.Warn(msg, "underlying", m.cfg.Underlying, "dvol", rej.Value, "kept", rej.Kept,
			"spot", rej.Spot, "atm_mark_iv", rej.ATMIV, "reason", rej.Reason)
		if len(m.dvolRejected) < maxQueuedDVOLRejections {
			m.dvolRejected = append(m.dvolRejected, *rej)
		}
	}
}

// maxQueuedDVOLRejections bounds the queue when nothing drains it (no strategy).
const maxQueuedDVOLRejections = 100

// TakeDVOLRejections returns the DVOL rejections since the last call and
// clears them; the strategy journals each as dvol_rejected.
func (m *Manager) TakeDVOLRejections() []DVOLRejection {
	m.dvolMu.Lock()
	defer m.dvolMu.Unlock()
	out := m.dvolRejected
	m.dvolRejected = nil
	return out
}

// QuoteMid is the mid the bot reads from a ticker: (bid + ask) / 2 when both
// sides quote, else Deribit's mark. A one-sided book is no price: half a stale
// ask read as the mid made a 1.6 USDC SOL put look 5× lost and fired its stop,
// bought back at that ask (2026-10-30 recorded book, −40 % of the balance in a
// replay). The mark is always computed (testnet options often have no quotes);
// without one the old half-sum stays.
func QuoteMid(bid, ask, mark float64) float64 {
	if (bid <= 0 || ask <= 0) && mark > 0 {
		return mark
	}
	return (bid + ask) / 2
}

// tickerData is the subset of a ticker push we use.
type tickerData struct {
	InstrumentName  string  `json:"instrument_name"`
	BestBidPrice    float64 `json:"best_bid_price"`
	BestAskPrice    float64 `json:"best_ask_price"`
	MarkPrice       float64 `json:"mark_price"`
	UnderlyingPrice float64 `json:"underlying_price"`
	Greeks          Greeks  `json:"greeks"`
	MarkIV          float64 `json:"mark_iv"` // percent, e.g. 55.2
}

func (m *Manager) handleTicker(channel string, data []byte, now time.Time) {
	var t tickerData
	if err := json.Unmarshal(data, &t); err != nil {
		slog.Warn("ticker parse error", "channel", channel, "err", err)
		return
	}

	mid := QuoteMid(t.BestBidPrice, t.BestAskPrice, t.MarkPrice)
	greeks := t.Greeks
	greeks.IV = t.MarkIV / 100

	m.mu.Lock()
	defer m.mu.Unlock()
	inst, ok := m.instruments[t.InstrumentName]
	if !ok {
		return
	}
	inst.Bid = t.BestBidPrice
	inst.Ask = t.BestAskPrice
	inst.Mid = mid
	// Per-option underlying_price can be a stale synthetic value on testnet;
	// the authoritative spot comes from the index channel above.
	inst.UnderlyingPrice = t.UnderlyingPrice
	inst.Greeks = greeks
	inst.DVOLIndex = m.dvol.Current()
	inst.IVPercentile = m.dvol.Percentile()
	inst.UpdatedAt = now
}

// GetInstrument returns a snapshot of one instrument.
func (m *Manager) GetInstrument(name string) (*Instrument, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	inst, ok := m.instruments[name]
	if !ok {
		return nil, false
	}
	snap := *inst
	return &snap, true
}

// AllInstruments returns snapshots of all tracked instruments.
func (m *Manager) AllInstruments() []*Instrument {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Instrument, 0, len(m.instruments))
	for _, inst := range m.instruments {
		snap := *inst
		out = append(out, &snap)
	}
	return out
}

func (m *Manager) instrumentCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.instruments)
}

// DVOL returns the latest Deribit volatility index value (%), 0 if unknown.
func (m *Manager) DVOL() float64 {
	return m.dvol.Current()
}

// IVPercentile ranks today's DVOL against the configured window of days.
func (m *Manager) IVPercentile() float64 {
	return m.dvol.Percentile()
}

// DVOLDaily returns recent daily DVOL closes and today, each with its percentile.
func (m *Manager) DVOLDaily() ([]DayIV, DayIV) {
	return m.dvol.Daily()
}

// IVSource names the reading DVOL(), IVPercentile() and DVOLDaily() carry:
// DVOLSource, or ChainIVSource for a coin without DVOL (#834).
func (m *Manager) IVSource() string { return VolSource(m.cfg.Underlying) }

// IVCloses counts the completed daily closes of that reading before now.
func (m *Manager) IVCloses(now time.Time) int { return m.dvol.Closes(now) }

// UnderlyingPrice returns the latest index price, or 0 before the first push.
func (m *Manager) UnderlyingPrice() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.underlyingPrice
}
