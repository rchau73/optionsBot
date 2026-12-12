package orders

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"strings"
	"time"
)

// The journal (orders.log) is the bot's history: every decision, fill and
// close is one JSON line, appended and never rewritten. On startup it is
// replayed so what the monitor shows — realised P&L, closes, event counts,
// the activity feed and the trade history — continues across restarts
// instead of starting again from zero.

// Trade is one open (an entry or repair fill) or close (a buy-back with its
// realised P&L) from the journal. Coin amounts are in the underlying.
type Trade struct {
	Seq        uint64    `json:"seq"` // the journal event's sequence number
	At         time.Time `json:"at"`
	Kind       string    `json:"kind"` // open | close
	StrategyID string    `json:"strategy_id,omitempty"`
	Slot       *SlotRef  `json:"slot,omitempty"`
	Instrument string    `json:"instrument"`
	OptionType string    `json:"option_type"`
	Qty        float64   `json:"qty"`
	Price      float64   `json:"price"`
	Reason     string    `json:"reason"`           // entry, or the close reason (stop_loss, roi_target, …)
	Detail     string    `json:"detail,omitempty"` // why, with the numbers
	Actor      *Actor    `json:"actor,omitempty"`  // manual closes: who asked (#171)
	// Per-option greeks at that moment (long-holder view, as Deribit quotes).
	Delta   float64 `json:"delta"`
	Gamma   float64 `json:"gamma"`
	Theta   float64 `json:"theta"`
	Vega    float64 `json:"vega"`
	Premium float64 `json:"premium"`
	OpenFee float64 `json:"open_fee,omitempty"` // opens only, coin: what the fill was charged
	// Unit is "USDC" when Premium, fees and P&L are USDC (a SOL/XRP option,
	// #832); absent when they are the underlying's coin.
	Unit string `json:"unit,omitempty"`
	// Closes only.
	PnL      float64 `json:"pnl,omitempty"`
	Fees     float64 `json:"fees,omitempty"` // coin: the opening share + the closing fee, already in PnL
	PnLUSD   float64 `json:"pnl_usd,omitempty"`
	ROIPct   float64 `json:"roi_pct,omitempty"`
	HoldDays int     `json:"hold_days,omitempty"`
	// Market at that moment.
	Spot      float64 `json:"spot"`
	DVOL      float64 `json:"dvol"`
	IVPct     float64 `json:"iv_percentile"`
	Moneyness string  `json:"moneyness,omitempty"`
	GEXRegime string  `json:"gex_regime,omitempty"`
	GammaFlip float64 `json:"gamma_flip,omitempty"`
	// FlipBufferPct is the shed buffer at the event (0 in records journaled
	// before 2026-10-14).
	FlipBufferPct float64 `json:"flip_buffer_pct,omitempty"`
}

// tradeOf turns a filled or closed journal record into a Trade.
// PerpFill is one filled trade of the futures hedge's perpetual, from the
// journal's hedge_fill and hedge_closed lines (#665): the income page rebuilds
// the perpetual's realised P&L from them.
type PerpFill struct {
	At          time.Time `json:"at"`
	Side        string    `json:"side"`
	FilledUSD   float64   `json:"filled_usd"`
	Price       float64   `json:"price"`
	FeeCoin     float64   `json:"fee_coin"`
	FundingCoin float64   `json:"funding_coin"` // the running reading, HedgeRecord.FundingCoin
	Spot        float64   `json:"spot"`
	// Change, Instrument and RealisedCoin are the line's own, for the
	// summary's last action (#794): RealisedCoin is a close's P&L net of the fee.
	Change       string  `json:"change"` // HedgeFill | HedgeClosed
	Method       string  `json:"method"` // the hedge method that traded it: delta | breakout (PerpMethod)
	Instrument   string  `json:"instrument,omitempty"`
	RealisedCoin float64 `json:"realised_coin,omitempty"`
}

// PerpMethod is the hedge method behind r: its own Method, else (a line
// written before the field) "breakout" when its detail is the breakout
// signal's, otherwise "delta", the only method before it.
func PerpMethod(r HedgeRecord) string {
	if r.Method != "" {
		return r.Method
	}
	if strings.HasPrefix(r.Detail, "breakout signal") {
		return "breakout"
	}
	return "delta"
}

// perpFillOf is r as a fill; ok is false for a line that moved nothing (a
// mode change, a failed order, an IOC that found no match).
func perpFillOf(r HedgeRecord) (PerpFill, bool) {
	if (r.Change != HedgeFill && r.Change != HedgeClosed) || r.FilledUSD <= 0 {
		return PerpFill{}, false
	}
	return PerpFill{At: r.Timestamp, Side: r.Side, FilledUSD: r.FilledUSD, Price: r.Price,
		FeeCoin: r.FeeCoin, FundingCoin: r.FundingCoin, Spot: r.Market.Spot,
		Change: r.Change, Method: PerpMethod(r), Instrument: r.Instrument, RealisedCoin: r.RealisedCoin}, true
}

func tradeOf(seq uint64, rec OrderLog) (Trade, bool) {
	t := Trade{
		Seq: seq, At: rec.Timestamp, StrategyID: rec.StrategyID, Slot: rec.Slot,
		Instrument: rec.Instrument, OptionType: rec.OptionType, Qty: rec.Qty, Price: rec.FillPrice,
		Premium: rec.PremiumReceived, Spot: rec.Market.Spot, DVOL: rec.Market.DVOL, IVPct: rec.Market.IVPercentile,
		Moneyness: rec.Market.Moneyness, GEXRegime: rec.Market.GEXRegime,
		GammaFlip: rec.Market.GammaFlip, FlipBufferPct: rec.Market.FlipBufferPct,
		Detail: rec.Detail, Actor: rec.Actor, Unit: rec.Unit, Delta: rec.Delta, Gamma: rec.Gamma, Theta: rec.Theta, Vega: rec.Vega,
	}
	switch rec.Event {
	case EventFilled:
		t.Kind, t.Reason, t.OpenFee = "open", rec.TriggerReason, rec.Fee
	case EventClosed:
		t.Kind, t.Reason = "close", rec.CloseReason
		if t.Reason == "" {
			t.Reason = rec.TriggerReason
		}
		t.PnL, t.Fees, t.PnLUSD, t.ROIPct, t.HoldDays = rec.PnL, rec.Fees, rec.PnLUSD, rec.ROIPct, rec.HoldDays
	default:
		return Trade{}, false
	}
	return t, true
}

// Replay is what a journal holds that the bot keeps in memory.
type Replay struct {
	Events   uint64              // journal events read (the next live event is Events+1)
	Counts   map[string]int      // events per type
	Recent   []RecentEvent       // the last keepRecent events, oldest first
	Trades   []Trade             // every open and close, oldest first
	Realised map[SlotRef]float64 // realised P&L per slot (zero SlotRef = unknown slot)
	Closed   map[SlotRef]int     // closes per slot
	FirstAt  time.Time           // time of the first event (zero for an empty journal)
	Skipped  int                 // unreadable lines (e.g. a torn write), ignored
	// PerpFills is every filled trade of the futures hedge's perpetual, oldest first.
	PerpFills []PerpFill
	// LastConfig is the last config_loaded line, undecoded (nil when the
	// journal has none): the next start compares its settings with it.
	LastConfig []byte
}

// SlotKey normalises a slot for map lookups (delta compared in hundredths),
// so a journal slot and a configured slot land on the same key.
func SlotKey(slot *SlotRef) SlotRef {
	if slot == nil {
		return SlotRef{}
	}
	return SlotRef{DTE: slot.DTE, Delta: math.Round(slot.Delta*100) / 100}
}

var (
	eventKey     = []byte(`"event":"`)
	timestampKey = []byte(`"timestamp":"`)
)

// field reads a top-level string field without decoding the whole line.
func field(line, key []byte) string {
	i := bytes.Index(line, key)
	if i < 0 {
		return ""
	}
	rest := line[i+len(key):]
	j := bytes.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return string(rest[:j])
}

// ReplayJournal reads journal lines from r. Only fills and closes are fully
// decoded; other lines are counted and kept for the activity feed, so a
// long journal replays quickly.
func ReplayJournal(r io.Reader, keepRecent int) (Replay, error) {
	rp := Replay{Counts: map[string]int{}, Realised: map[SlotRef]float64{}, Closed: map[SlotRef]int{}}
	ring := newRecentRing(keepRecent)
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		line = bytes.TrimSpace(line)
		if len(line) > 0 {
			rp.add(ring, line)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return rp, fmt.Errorf("read journal: %w", err)
		}
	}
	rp.Recent = ring.since(0, 0)
	return rp, nil
}

// decodeLine reads a line's event; fills and closes are decoded in full into
// rec. ok is false for an unreadable line (a torn write), which a replay
// skips without numbering it — so does JournalBack, to keep the same seqs.
func decodeLine(line []byte) (event string, rec OrderLog, ok bool) {
	event = field(line, eventKey)
	if event == "" || line[0] != '{' || line[len(line)-1] != '}' {
		return "", rec, false
	}
	if event == EventFilled || event == EventClosed {
		if err := json.Unmarshal(line, &rec); err != nil {
			return "", rec, false
		}
	}
	return event, rec, true
}

// add counts one line. Most lines (submits, skips, P&L ticks) only need
// their event and time, read without decoding; fills and closes — the P&L —
// are decoded in full, and a torn one is skipped rather than half-counted.
func (rp *Replay) add(ring *recentRing, line []byte) {
	event, rec, ok := decodeLine(line)
	if !ok {
		rp.Skipped++
		return
	}
	trade := event == EventFilled || event == EventClosed
	at, _ := time.Parse(time.RFC3339Nano, field(line, timestampKey))
	rp.Events++
	rp.Counts[event]++
	if rp.FirstAt.IsZero() && !at.IsZero() {
		rp.FirstAt = at
	}
	ring.addAt(event, line, rp.Events, at)
	if event == EventConfig {
		rp.LastConfig = append(rp.LastConfig[:0], line...)
	}
	if event == EventHedge {
		rp.addHedge(line)
	}
	if !trade {
		return
	}
	if t, ok := tradeOf(rp.Events, rec); ok {
		rp.Trades = append(rp.Trades, t)
	}
	if event == EventClosed {
		k := SlotKey(rec.Slot)
		rp.Realised[k] += rec.PnL
		rp.Closed[k]++
	}
}

// addHedge keeps a hedge line's fill; a torn line is skipped.
func (rp *Replay) addHedge(line []byte) {
	var r HedgeRecord
	if json.Unmarshal(line, &r) != nil {
		return
	}
	if f, ok := perpFillOf(r); ok {
		rp.PerpFills = append(rp.PerpFills, f)
	}
}

// ReplayFile replays the journal at path; a missing file is an empty history.
func ReplayFile(path string, keepRecent int) (Replay, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Replay{Counts: map[string]int{}, Realised: map[SlotRef]float64{}, Closed: map[SlotRef]int{}}, nil
	}
	if err != nil {
		return Replay{}, fmt.Errorf("open journal %s: %w", path, err)
	}
	defer f.Close()
	rp, err := ReplayJournal(f, keepRecent)
	if rp.Skipped > 0 {
		slog.Warn("journal replay: skipped unreadable lines", "path", path, "lines", rp.Skipped)
	}
	return rp, err
}
