package strategy

import (
	"fmt"
	"math"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/hedge"
	"optionsbot/internal/marketdata"
	"optionsbot/internal/orders"
)

// The breakout method of the futures hedge (the product owner's go,
// 2026-12-08): the perpetual is always held one way, long or short, by the
// daily candles' swing breakouts, and flipped at an emergency stop.
//
//   - A swing high is a day whose high beats the SwingBars days before it
//     (an equal high before does not disqualify it) and after it (an equal
//     one does); a swing low the same with lows. While the trend is up the
//     swing highs use the trend's bars, while it is down the swing lows.
//   - A breakout is a daily close beyond the newest unbroken swing line.
//     An upside one may need confirmation: the next day must close above the
//     breakout day's high, else it is dropped and the line stays.
//   - The first breakout opens the hedge on its side at its close; an
//     opposite breakout flips it at its close; a trade EmergencyPct against
//     its entry flips at the stop (the open when it gaps past it).
//   - There is no target and no trailing stop: the hedge only changes side.
//   - ETH's rule set (#1040, ExitSwings > 0) instead stops each trade at the
//     opposite swing capped StopCapPct from its entry, trails that stop to
//     each new swing in favour, exits at the close of the ExitSwings-th new
//     swing in favour and still flips on an opposite breakout; after a stop
//     or an exit the hedge holds nothing until the next breakout.
//
// BreakoutHedgeState is pure and replays the whole candle history each
// time, so a restart rebuilds the same side with no stored state. It is the
// Pine script's logic (TradingView "Swing Breakout Signals"), checked against
// its trade list.

// BreakoutParams are the signal's rules.
type BreakoutParams struct {
	HighLeft, HighRight, LowLeft, LowRight int
	TrendLeft, TrendRight                  int
	ConfirmUp, ConfirmDown                 bool
	EmergencyPct                           float64 // 0 = no emergency stop
	// ExitSwings > 0: the swing-exit rule set (ETH) — a stop at the opposite
	// swing capped StopCapPct % from the entry and trailed, an exit after
	// ExitSwings new swings in favour, flat between trades.
	ExitSwings int
	StopCapPct float64
}

// DefaultBreakoutParams are the flip rule set (config's fixed values): flip
// on an opposite breakout, the emergency stop, swings 5 days each side — the
// Pine script's. BTC runs it with 3 days to the right (BreakoutParamsFor).
func DefaultBreakoutParams() BreakoutParams {
	n := config.FixedBreakoutSwingBars
	return BreakoutParams{HighLeft: n, HighRight: n, LowLeft: n, LowRight: n, TrendLeft: n, TrendRight: n,
		ConfirmUp: config.FixedBreakoutConfirmUp, ConfirmDown: config.FixedBreakoutConfirmDown,
		EmergencyPct: config.FixedBreakoutEmergencyPct}
}

// BreakoutParamsFor is the coin's rule set (#1040): ETH exits on the 2nd new
// swing in favour with a capped, trailed stop; every other coin flips. BTC's
// swings are confirmed FixedBreakoutBTCSwingRightBars (3) days after them,
// ETH's 5.
func BreakoutParamsFor(underlying string) BreakoutParams {
	p := DefaultBreakoutParams()
	if underlying == "BTC" {
		r := config.FixedBreakoutBTCSwingRightBars
		p.HighRight, p.LowRight, p.TrendRight = r, r, r
	}
	if underlying == "ETH" {
		p.ConfirmDown = config.FixedBreakoutETHConfirmDown
		p.EmergencyPct = 0
		p.ExitSwings, p.StopCapPct = config.FixedBreakoutETHExitSwings, config.FixedBreakoutETHStopCapPct
	}
	return p
}

// JoinStopPct is a late join's own stop (% against the join): the emergency
// stop's distance, else the swing stop's cap.
func (p BreakoutParams) JoinStopPct() float64 {
	if p.EmergencyPct > 0 {
		return p.EmergencyPct
	}
	return p.StopCapPct
}

// Breakout events (BreakoutState.Event).
const (
	BreakoutOpen      = "open"      // the first breakout opened the hedge
	BreakoutFlip      = "flip"      // an opposite breakout flipped it
	BreakoutEmergency = "emergency" // the emergency stop flipped it
	BreakoutStop      = "stop"      // the swing stop closed it (ETH): flat
	BreakoutTarget    = "target"    // the last swing in favour closed it (ETH): flat
)

// BreakoutState is the signal after the last candle.
type BreakoutState struct {
	Side        int       `json:"side"` // +1 long, −1 short, 0 none yet
	EntryPx     float64   `json:"entry_price,omitempty"`
	EmergencyPx float64   `json:"emergency_price,omitempty"` // the price that flips it, 0 = none
	Since       time.Time `json:"since,omitempty"`           // the day it took this side (the candle's date)
	Event       string    `json:"event,omitempty"`
	Resistance  float64   `json:"resistance,omitempty"` // the active swing high (0 = none)
	Support     float64   `json:"support,omitempty"`    // the active swing low (0 = none)
	Days        int       `json:"days"`                 // completed candles read
	Live        bool      `json:"live,omitempty"`       // today's candle took it there (an emergency stop before the close)
	// ConfirmHigh: an upside breakout closed on the last completed day and
	// waits for the next close above this (that day's high); 0 = none waiting.
	ConfirmHigh float64 `json:"confirm_high,omitempty"`
	// Signals: every change of side in the replay, oldest first (the chart's
	// markers, #1036; the same changes hedge_signal journals live).
	Signals []BreakoutSignal `json:"signals,omitempty"`
	// The swing-exit rule set (ETH, #1040): the trade's stop (the opposite
	// swing capped StopCapPct % from the entry, trailed), the new swings in
	// favour so far and how many close it. A flat state after a stop or an
	// exit keeps Since and Event (BreakoutStop, BreakoutTarget).
	StopPx     float64 `json:"stop_price,omitempty"`
	InFavour   int     `json:"swings_in_favour,omitempty"`
	ExitSwings int     `json:"exit_swings,omitempty"`
	StopCapPct float64 `json:"stop_cap_pct,omitempty"`
}

// BreakoutFlat is a signal that closed the side with none to open.
const BreakoutFlat = "flat"

// BreakoutSignal is one change of the signal: the day, the side taken (0 =
// flat), why (BreakoutOpen, BreakoutFlip, BreakoutEmergency, BreakoutFlat)
// and the price. Stop is the stop the side started with (the chart's short
// dotted line): BTC's emergency flip, ETH's opposite swing capped; 0 when
// flat or none.
type BreakoutSignal struct {
	Date  time.Time `json:"date"`
	Side  int       `json:"side"`
	Event string    `json:"event"`
	Price float64   `json:"price"`
	Stop  float64   `json:"stop,omitempty"`
}

// Detail is the state in plain words, for the journal.
func (b BreakoutState) Detail() string {
	when := b.Since.Format("2006-01-02")
	if b.Live {
		when += " (today, before the close)"
	}
	if b.Side == 0 {
		why := map[string]string{
			BreakoutStop:   "its stop",
			BreakoutTarget: fmt.Sprintf("the %d new swings in favour", b.ExitSwings),
			BreakoutFlat:   "an opposite breakout with no side to open",
		}[b.Event]
		if why == "" || b.Since.IsZero() {
			return fmt.Sprintf("no breakout yet in %d daily candles: no hedge", b.Days)
		}
		px := 0.0
		if n := len(b.Signals); n > 0 {
			px = b.Signals[n-1].Price
		}
		return fmt.Sprintf("flat since %s at %.2f (%s): no hedge until the next breakout", when, px, why)
	}
	side := "long"
	if b.Side < 0 {
		side = "short"
	}
	why := map[string]string{
		BreakoutOpen:      "the first breakout",
		BreakoutFlip:      "an opposite breakout",
		BreakoutEmergency: fmt.Sprintf("the %d %% emergency stop", config.FixedBreakoutEmergencyPct),
	}[b.Event]
	if b.Event == BreakoutOpen && b.StopPx > 0 {
		why = "a breakout" // the swing-exit rule set opens again after each stop or exit
	}
	out := fmt.Sprintf("%s since %s at %.2f (%s)", side, when, b.EntryPx, why)
	if b.EmergencyPx > 0 {
		out += fmt.Sprintf("; emergency flip at %.2f", b.EmergencyPx)
	}
	if b.StopPx > 0 {
		out += fmt.Sprintf("; stop at %.2f (the opposite swing, at most %.0f %% from the entry, trailed); %d of %d new swings in favour",
			b.StopPx, b.StopCapPct, b.InFavour, b.ExitSwings)
	}
	return out
}

// pivotAt is ta.pivothigh/ta.pivotlow at bar i: vals[i−right] when it beats
// the left bars before it (ties allowed) and the right bars after it (ties
// not), else NaN.
func pivotAt(vals []float64, i, left, right int, high bool) float64 {
	c := i - right
	if c-left < 0 || c < 0 {
		return math.NaN()
	}
	v := vals[c]
	for k := c - left; k < c; k++ {
		if (high && vals[k] > v) || (!high && vals[k] < v) {
			return math.NaN()
		}
	}
	for k := c + 1; k <= i; k++ {
		if (high && vals[k] >= v) || (!high && vals[k] <= v) {
			return math.NaN()
		}
	}
	return v
}

// BreakoutHedgeState replays the completed daily candles (oldest first, one
// per day; a day without a high or low counts at its close) and then today's
// live candle for the emergency stop only (breakouts are judged at a daily
// close). Pure.
func BreakoutHedgeState(days []orders.DailyClose, live orders.DailyClose, p BreakoutParams) BreakoutState {
	n := len(days)
	o, h, l, c := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	for i, d := range days {
		c[i] = d.Close
		o[i], h[i], l[i] = d.Open, d.High, d.Low
		if o[i] <= 0 {
			o[i] = d.Close
		}
		if h[i] <= 0 {
			h[i] = d.Close
		}
		if l[i] <= 0 {
			l[i] = d.Close
		}
	}
	nan := math.NaN()
	trend := 0
	res, sup, lastHigh, lastLow := nan, nan, nan, nan
	pendUp, pendDn := false, false
	pendUpHigh, pendDnLow, pendUpLevel, pendDnLevel := nan, nan, nan, nan
	st := BreakoutState{Days: n}
	swingExit := p.ExitSwings > 0
	// The swing-exit rule set's trade: its entry day, the new swings in favour
	// counted (and the last one), the stop's cap.
	entryBar, favour, favourRef := 0, 0, nan
	capStop := func(swing float64, side int, ref float64) float64 {
		if p.StopCapPct <= 0 {
			return swing
		}
		lim := ref * (1 - float64(side)*p.StopCapPct/100)
		switch {
		case math.IsNaN(swing):
			return lim
		case side == 1:
			return math.Max(swing, lim)
		}
		return math.Min(swing, lim)
	}
	// closeFlat ends the trade with no side (a stop or an exit): the state
	// keeps the day and why, the signal list the price.
	closeFlat := func(px float64, day time.Time, event string) {
		st = BreakoutState{Days: n, Since: day, Event: event,
			Signals: append(st.Signals, BreakoutSignal{Date: day, Event: event, Price: px})}
	}
	emergency := func(side int, entry float64) float64 {
		if p.EmergencyPct <= 0 {
			return 0
		}
		return entry * (1 - float64(side)*p.EmergencyPct/100)
	}
	take := func(side int, px float64, day time.Time, event string) {
		st.Side, st.EntryPx, st.Since, st.Event = side, px, day, event
		st.EmergencyPx = emergency(side, px)
		st.Signals = append(st.Signals, BreakoutSignal{Date: day, Side: side, Event: event, Price: px, Stop: st.EmergencyPx})
	}
	for i := 0; i < n; i++ {
		phB, plB := pivotAt(h, i, p.HighLeft, p.HighRight, true), pivotAt(l, i, p.LowLeft, p.LowRight, false)
		phT, plT := pivotAt(h, i, p.TrendLeft, p.TrendRight, true), pivotAt(l, i, p.TrendLeft, p.TrendRight, false)
		newHigh, newLow := phB, plB
		hiOff, loOff := p.HighRight, p.LowRight // the new swing's day is i − this
		if trend == 1 {
			newHigh, hiOff = phT, p.TrendRight
		}
		if trend == -1 {
			newLow, loOff = plT, p.TrendRight
		}
		if !math.IsNaN(newHigh) {
			res, lastHigh = newHigh, newHigh
		}
		if !math.IsNaN(newLow) {
			sup, lastLow = newLow, newLow
		}
		// Breakouts at the close (a pending one resolved by this close first).
		boUp, boDown := false, false
		upLevel, downLevel := nan, nan
		if pendUp {
			if c[i] > pendUpHigh {
				boUp, upLevel = true, pendUpLevel
			}
			pendUp = false
		}
		if pendDn {
			if c[i] < pendDnLow {
				boDown, downLevel = true, pendDnLevel
			}
			pendDn = false
		}
		if !boUp && !math.IsNaN(res) && c[i] > res {
			if p.ConfirmUp {
				pendUp, pendUpHigh, pendUpLevel = true, h[i], res
			} else {
				boUp, upLevel = true, res
			}
		}
		if !boDown && !math.IsNaN(sup) && c[i] < sup {
			if p.ConfirmDown {
				pendDn, pendDnLow, pendDnLevel = true, l[i], sup
			} else {
				boDown, downLevel = true, sup
			}
		}
		if boUp {
			trend = 1
			if res == upLevel {
				res = nan
			}
			pendUp = false
		}
		if boDown {
			trend = -1
			if sup == downLevel {
				sup = nan
			}
			pendDn = false
		}
		// The hedge: an emergency stop touched during the day flips at it; else
		// an opposite breakout closes the side and the entry below opens the other.
		flat := st.Side == 0
		if swingExit && st.Side != 0 {
			// The swing-exit rule set: the stop during the day, else the stop
			// trailed and the swings in favour counted at the close; the last
			// one exits, an opposite breakout flips (below).
			side, stop := st.Side, st.StopPx
			switch {
			case side == 1 && l[i] <= stop:
				closeFlat(math.Min(o[i], stop), days[i].Date, BreakoutStop)
			case side == -1 && h[i] >= stop:
				closeFlat(math.Max(o[i], stop), days[i].Date, BreakoutStop)
			default:
				if side == 1 && !math.IsNaN(newLow) && newLow > stop && newLow < c[i] {
					st.StopPx = newLow
				}
				if side == -1 && !math.IsNaN(newHigh) && newHigh < stop && newHigh > c[i] {
					st.StopPx = newHigh
				}
				if side == 1 && !math.IsNaN(newHigh) && i-hiOff > entryBar && newHigh > st.EntryPx && (favour == 0 || newHigh > favourRef) {
					favour, favourRef = favour+1, newHigh
				}
				if side == -1 && !math.IsNaN(newLow) && i-loOff > entryBar && newLow < st.EntryPx && (favour == 0 || newLow < favourRef) {
					favour, favourRef = favour+1, newLow
				}
				st.InFavour = favour
				switch {
				case favour >= p.ExitSwings:
					closeFlat(c[i], days[i].Date, BreakoutTarget)
				case (side == 1 && boDown) || (side == -1 && boUp):
					flat = true
				}
			}
			if st.Side == 0 {
				flat = true
			}
		} else if st.Side != 0 {
			es := st.EmergencyPx
			switch {
			case es > 0 && st.Side == 1 && l[i] <= es:
				take(-1, math.Min(o[i], es), days[i].Date, BreakoutEmergency)
			case es > 0 && st.Side == -1 && h[i] >= es:
				take(1, math.Max(o[i], es), days[i].Date, BreakoutEmergency)
			case (st.Side == 1 && boDown) || (st.Side == -1 && boUp):
				flat = true
			}
		}
		if flat && boUp != boDown {
			event := BreakoutOpen
			if st.Side != 0 {
				event = BreakoutFlip
			}
			switch {
			case boUp && !math.IsNaN(lastLow) && lastLow < c[i]:
				take(1, c[i], days[i].Date, event)
			case boDown && !math.IsNaN(lastHigh) && lastHigh > c[i]:
				take(-1, c[i], days[i].Date, event)
			default:
				if st.Side != 0 { // closed by the breakout, no side to open: flat
					closeFlat(c[i], days[i].Date, BreakoutFlat)
				}
			}
			if swingExit && st.Side != 0 && st.Since.Equal(days[i].Date) {
				opp := lastLow
				if st.Side < 0 {
					opp = lastHigh
				}
				st.StopPx = capStop(opp, st.Side, c[i])
				st.Signals[len(st.Signals)-1].Stop = st.StopPx
				entryBar, favour, favourRef = i, 0, nan
				st.InFavour = 0
			}
		}
	}
	if swingExit {
		st.ExitSwings, st.StopCapPct = p.ExitSwings, p.StopCapPct
	}
	if !math.IsNaN(res) {
		st.Resistance = res
	}
	if !math.IsNaN(sup) {
		st.Support = sup
	}
	if pendUp {
		st.ConfirmHigh = pendUpHigh
	}
	// Today's candle so far: only a stop acts before the close.
	if st.Side != 0 && st.StopPx > 0 && live.Close > 0 && (n == 0 || live.Date.After(days[n-1].Date)) {
		hi, lo := math.Max(live.High, live.Close), live.Low
		if lo <= 0 {
			lo = live.Close
		}
		open := live.Open
		if open <= 0 {
			open = live.Close
		}
		switch {
		case st.Side == 1 && lo <= st.StopPx:
			closeFlat(math.Min(open, st.StopPx), live.Date, BreakoutStop)
			st.Live = true
		case st.Side == -1 && hi >= st.StopPx:
			closeFlat(math.Max(open, st.StopPx), live.Date, BreakoutStop)
			st.Live = true
		}
		if st.Live {
			st.ExitSwings, st.StopCapPct = p.ExitSwings, p.StopCapPct
		}
	}
	if st.Side != 0 && st.EmergencyPx > 0 && live.Close > 0 && (n == 0 || live.Date.After(days[n-1].Date)) {
		hi, lo := math.Max(live.High, live.Close), live.Low
		if lo <= 0 {
			lo = live.Close
		}
		open := live.Open
		if open <= 0 {
			open = live.Close
		}
		switch {
		case st.Side == 1 && lo <= st.EmergencyPx:
			take(-1, math.Min(open, st.EmergencyPx), live.Date, BreakoutEmergency)
			st.Live = true
		case st.Side == -1 && hi >= st.EmergencyPx:
			take(1, math.Max(open, st.EmergencyPx), live.Date, BreakoutEmergency)
			st.Live = true
		}
	}
	return st
}

// BreakoutJoinFor is the bot's trade for the signal st (pure): nil without a
// side; prev when it is the same signal (side and since day); otherwise a new
// join at spot, now. The join is late when now's trading day is after the day
// following the breakout's close (st.Since is that candle's day, seen at the
// next day's first cycle): a start or a switch mid-trade. A late join gets
// its own stop pct % against its price (the signal's emergency is measured
// from the signal's entry, which a late joiner did not get).
func BreakoutJoinFor(prev *hedge.BreakoutJoin, st BreakoutState, spot float64, now time.Time, pct float64) *hedge.BreakoutJoin {
	if st.Side == 0 || spot <= 0 {
		return nil
	}
	if prev != nil && prev.Side == st.Side && prev.Since.Equal(st.Since) {
		return prev
	}
	today := marketdata.TradingDay(now)
	late := today.After(st.Since.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1))
	j := &hedge.BreakoutJoin{Side: st.Side, Since: st.Since, Price: spot, At: now, Late: late}
	if late && pct > 0 {
		j.Stop = spot * (1 - float64(st.Side)*pct/100)
	}
	return j
}

// BreakoutJoinHit says a late join's own stop is reached at spot (pure).
func BreakoutJoinHit(j *hedge.BreakoutJoin, spot float64) bool {
	if j == nil || !j.Late || j.Stopped || j.Stop <= 0 || spot <= 0 {
		return false
	}
	if j.Side > 0 {
		return spot <= j.Stop
	}
	return spot >= j.Stop
}

// BreakoutTargetUSD is the perpetual's target (USD, signed: negative short):
// side × share of the margin balance in USD. Pure.
func BreakoutTargetUSD(side int, marginBalance float64, balanceInUSD bool, spot, sharePct float64) float64 {
	if side == 0 || marginBalance <= 0 || spot <= 0 {
		return 0
	}
	usd := marginBalance
	if !balanceInUSD {
		usd *= spot
	}
	return float64(side) * usd * sharePct / 100
}

// BreakoutOrder is the perpetual trade that brings perpUSD to targetUSD in
// whole contracts, when the gap is at least bandUSD; ("", 0) otherwise. Pure.
func BreakoutOrder(targetUSD, perpUSD, bandUSD, contractUSD float64) (side string, usd float64) {
	gap := targetUSD - perpUSD
	if contractUSD <= 0 || math.Abs(gap) < bandUSD || math.Abs(gap) < contractUSD {
		return "", 0
	}
	usd = math.Floor(math.Abs(gap)/contractUSD) * contractUSD
	if gap > 0 {
		return "buy", usd
	}
	return "sell", usd
}
