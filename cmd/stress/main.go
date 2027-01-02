// Command stress replays the live book through a scripted market shock and
// reports, day by day, what the bot's rules would do. It starts from the
// bot's own snapshot (positions, account, DVOL history and daily closes —
// see scripts/stress_inputs.sh), optionally runs calm days with DVOL sliding
// to its lows (-calm), then a two-week crash or rally (-shock), or normal
// random paths. Decisions use the bot's real pure rules (EvaluateLeg with the
// delta exit, ResolveGammaAction with the flip buffer, risk.Evaluate,
// RepairBlockReason, SelectStrike, MMKeepQty, Slot/EntryShare); prices,
// margin, volume and fills are modelled (Black–Scholes on a DVOL smile, fees
// 0.03 % per contract) — lines marked MODEL. Research tooling: it never
// connects to Deribit and places no orders. Flags default to today's bot;
// -condor and its sub-flags test the squeeze-protection condor proposal that
// was rejected (kept for re-tests). See README "Stress test".
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"time"

	"optionsbot/internal/config"
	"optionsbot/internal/history"
	"optionsbot/internal/marketdata"
	"optionsbot/internal/orders"
	"optionsbot/internal/replay"
	"optionsbot/internal/risk"
	"optionsbot/internal/strategy"
)

const (
	rolloutDTE       = 15
	stopMult, minPre = 2.0, 0.001
	feePerBTC        = 0.0003 // Deribit: 0.03 % of the underlying per contract
	cooldown         = 72 * time.Hour
	// Proposed condor rules (squeeze-protection research request).
	squeezeDays    = 10   // consecutive low-band DVOL closes
	wingDelta      = 0.05 // wing at least this far out (|Δ| ≤ 0.05) …
	wingBudgetFrac = 0.30 // … and all wings ≤ 30 % of the credit still to earn
)

// drift and roiTP are the delta-drift roll and take-profit thresholds
// (-drift, -tp; default = the bot's config).
var drift, roiTP = 0.10, 0.50

// underlying is the coin of the simulated book (-currency); lot is its
// minimum trade (Deribit: 0.1 BTC, 1 ETH).
var (
	underlying = "BTC"
	lot        = 0.1
)

// strikeStep is a Deribit-like strike spacing near spot: about 1 % of it,
// rounded to 1, 2.5 or 5 × a power of ten (BTC ~85k → 1,000; ETH ~2.7k → 25).
func strikeStep(spot float64) float64 {
	raw := spot / 100
	pow := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2.5, 5, 10} {
		if raw <= m*pow*1.5 {
			return m * pow
		}
	}
	return 10 * pow
}

type slot struct {
	dte   int
	delta float64
}

var slots = []slot{{25, 0.16}, {50, 0.16}} // BTC's matrix; ETH runs -slots 30,50

type leg = orders.Position

type strangle struct {
	slot              slot
	call, put         *leg
	callWing, putWing *leg
	stopped           map[string]time.Time
	shed              map[string]time.Time // GEX-shed legs: when
	shedFlip          map[string]float64   // the flip when that leg was shed (anchored repair)
	shedBuf           map[string]float64   // the buffer (%) then
	shedCross         map[string]int       // consecutive steps spot has been back past the anchor
	capped            map[string]capOrder  // PROPOSED -stopcap: resting buy-back limit per leg type
	closeOnly         map[string]bool      // legs closed under the close-only floor: not repaired (#753)
	deferSince        map[string]time.Time // -stopslip: when the leg's stop was first deferred (the bot's spread guard)
}

// capOrder is a stop that buys back with a limit instead of at market.
type capOrder struct {
	limit float64 // per option
	since time.Time
}

// capLeg buys l back with a limit at lim (per option): filled at the ask when
// the ask is at or under it, otherwise left resting on s. Returns the P&L and
// whether it filled.
// A negative lim is the spread guard (-stopslip): filled at the ask once the
// half-spread is at most stopSlip.
func (b *book) capLeg(s *strangle, l *leg, lim float64, m market) (float64, bool) {
	mid, _ := m.mark(l)
	h := halfSpread(m.dvol)
	if os.Getenv("STRESS_TRACE") != "" {
		fmt.Fprintf(os.Stderr, "TRACE %s %s spot %.0f premium %.4f mid %.4f bid %.4f ask %.4f spread ±%.0f%%\n", m.now.Format("15:04"), short(l), m.spot, l.PremiumReceived/l.Qty, mid, mid*(1-h), mid*(1+h), h*100)
	}
	if (lim >= 0 && mid*(1+h) <= lim) || (lim < 0 && h <= stopSlip) {
		delete(s.capped, l.OptionType)
		return b.closeAll(l, m), true
	}
	if s.capped == nil {
		s.capped = map[string]capOrder{}
	}
	if _, ok := s.capped[l.OptionType]; !ok {
		s.capped[l.OptionType] = capOrder{limit: lim, since: m.now}
	}
	return 0, false
}

// anchorShed stores the flip and buffer at the moment a leg is shed.
func anchorShed(s *strangle, typ string, flip, buf float64) {
	if s.shedFlip == nil {
		s.shedFlip, s.shedBuf, s.shedCross = map[string]float64{}, map[string]float64{}, map[string]int{}
	}
	s.shedFlip[typ], s.shedBuf[typ], s.shedCross[typ] = flip, buf, 0
}

// shedRepairAllowed is the re-entry rule for a GEX-shed leg under test:
//   - live: as soon as the live signal stops shedding (today's bot);
//   - cross: spot back past the LIVE flip ± buffer, after a cooldown;
//   - anchored: spot back past the flip ± buffer stored at the shed for
//     crossSteps decisions in a row, or the live regime non-negative for
//     release (the valve when price never returns).
func shedRepairAllowed(mode string, s *strangle, typ string, m market, flip, buf float64, shedAt time.Time,
	cooldown time.Duration, crossSteps int, release time.Duration, nonNegSince time.Time, mirrorCalls bool) bool {
	// Both sides wait for spot back above the flip + buffer: positive-gamma
	// territory, where the shed was about. (Mirroring it for calls — spot
	// below flip − buffer — scored the same within noise, 2026-10-08.)
	past := func(level, b float64) bool { return m.spot > level*(1+b/100) }
	if mirrorCalls && typ == "call" { // -direction bias: a call shed on "bias up" waits for spot back below the flip − buffer
		past = func(level, b float64) bool { return m.spot < level*(1-b/100) }
	}
	switch mode {
	case "cross":
		return m.now.Sub(shedAt) >= cooldown && past(flip, buf)
	case "anchored":
		if past(s.shedFlip[typ], s.shedBuf[typ]) {
			s.shedCross[typ]++
		} else {
			s.shedCross[typ] = 0
		}
		if s.shedCross[typ] >= crossSteps {
			return true
		}
		return release > 0 && !nonNegSince.IsZero() && m.now.Sub(nonNegSince) >= release
	}
	return true
}

func markShed(s *strangle, typ string, at time.Time) {
	if s.shed == nil {
		s.shed = map[string]time.Time{}
	}
	s.shed[typ] = at
}

// botTrend is the bot's own SMA trend (strategy.SMALevelsOf, what
// detectTrend runs): swing breakouts first, then SMA9 vs SMA21 with the price
// beyond SMA9, over the daily closes the bot keeps, read at price (the live
// spot, or the last close), with the band of bandPct % around SMA9 and the
// side of SMA9 the previous decision left (strategy.SMALevelsBand); it
// returns the trend and the side for the next decision.
func botTrend(closes []orders.DailyClose, price, bandPct float64, prevSide int) (int, int) {
	l := strategy.SMALevelsBand(botCloses(closes), price, config.FixedSwingPivotN, bandPct, prevSide)
	return l.TrendDir, l.SMA9Side
}

// botCloses is the tail of closes the bot's gamma monitor keeps (lookback +
// pivot neighbours + the days it seeds beyond them).
func botCloses(closes []orders.DailyClose) []orders.DailyClose {
	keep := config.FixedGammaTrendLookbackDays + config.FixedSwingPivotN + 2
	return closes[max(0, len(closes)-keep):]
}

type day struct {
	ret, dvol float64
	negative  bool
	volRatio  float64 // MODEL: 7-day / 20-day volume (BTC perp + options)
}

// MODEL: 14 calm days — tiny moves, DVOL 36 → 27, volume drying up.
var squeeze = []day{
	{+0.4, 34, false, 1.00}, {-0.3, 33, false, 0.97}, {+0.2, 33, false, 0.93}, {-0.5, 32, false, 0.90}, {+0.3, 31, false, 0.86},
	{+0.1, 31, false, 0.83}, {-0.2, 30, false, 0.80}, {+0.4, 30, false, 0.78}, {-0.1, 29, false, 0.76}, {+0.2, 29, false, 0.75},
	{-0.3, 28, false, 0.74}, {+0.1, 28, false, 0.73}, {0.0, 28, false, 0.72}, {+0.2, 27, false, 0.72},
}

// MODEL: the same two-week shocks as the earlier stress test (volume surges).
var shocks = map[string][]day{
	// MODEL: the squeeze signal was a false alarm — two more quiet weeks.
	"quiet": {
		{+0.5, 27, false, 0.72}, {-0.6, 27, false, 0.73}, {+0.3, 26, false, 0.74}, {-0.4, 26, false, 0.75}, {+0.8, 27, false, 0.78},
		{-0.5, 27, false, 0.80}, {+0.2, 26, false, 0.80}, {-0.7, 27, false, 0.82}, {+0.6, 28, false, 0.85}, {-0.3, 28, false, 0.86},
		{+0.4, 27, false, 0.88}, {-0.2, 27, false, 0.90}, {+0.5, 28, false, 0.92}, {-0.4, 28, false, 0.94},
	},
	"crash40": {
		{-8, 55, true, 2.5}, {-12, 80, true, 3.5}, {-10, 95, true, 3.8}, {-9, 105, true, 3.5}, {-10, 110, true, 3.2},
		{+5, 100, true, 2.6}, {-3, 95, true, 2.2}, {+2, 88, true, 1.9}, {+1, 82, true, 1.7}, {-2, 78, true, 1.6},
		{+3, 74, false, 1.4}, {0, 70, false, 1.3}, {+1, 67, false, 1.2}, {-1, 64, false, 1.1},
	},
	// MODEL (#1000): a three-day crash with DVOL near doubling (as 2026-12-04),
	// then a rally that takes back most of it — the path where a held call
	// stop meets a real reversal.
	"crashrally": {
		{-8, 55, true, 2.5}, {-12, 80, true, 3.5}, {-6, 95, true, 3.2}, {+6, 90, true, 2.8}, {+8, 85, true, 2.6},
		{+7, 75, true, 2.2}, {+5, 68, false, 1.9}, {+4, 62, false, 1.7}, {+3, 58, false, 1.5}, {+2, 55, false, 1.4},
		{+1, 52, false, 1.3}, {0, 50, false, 1.2}, {+1, 48, false, 1.1}, {-1, 46, false, 1.1},
	},
	"rally40": {
		{+7, 45, false, 2.2}, {+9, 60, true, 3.0}, {+8, 70, true, 3.2}, {+7, 75, true, 3.0}, {+5, 78, true, 2.8},
		{-4, 74, true, 2.3}, {+2, 70, true, 2.0}, {-2, 66, true, 1.8}, {+1, 63, false, 1.6}, {+1, 60, false, 1.4},
		{-1, 58, false, 1.3}, {+2, 56, false, 1.2}, {0, 55, false, 1.1}, {+1, 54, false, 1.1},
	},
	// MODEL: two weeks of violent back-and-forth, no trend — where a
	// defensive roll can lose by rolling right before a reversal.
	"chop": {
		{+5, 45, false, 1.5}, {-5, 50, false, 1.6}, {+6, 52, true, 1.7}, {-6, 55, true, 1.8}, {+4, 52, false, 1.5},
		{-4, 50, false, 1.4}, {+5, 52, true, 1.6}, {-5, 53, true, 1.6}, {+3, 50, false, 1.4}, {-3, 48, false, 1.3},
		{+4, 48, false, 1.3}, {-4, 47, false, 1.2}, {+2, 45, false, 1.1}, {-2, 44, false, 1.1},
	},
	"crash": {
		{-4, 44, true, 1.6}, {-6, 56, true, 2.2}, {-3, 60, true, 2.3}, {+2, 57, true, 2.0}, {-5, 64, true, 2.1}, {-4, 70, true, 2.0}, {-2, 72, true, 1.8},
		{+3, 66, true, 1.6}, {-3, 69, true, 1.6}, {-4, 74, true, 1.7}, {-1, 72, true, 1.5}, {+2, 68, true, 1.4}, {-2, 65, false, 1.3}, {-1, 63, false, 1.2},
	},
	// MODEL: 2025-10-10 — a quiet evening, then (day 2, 21:00 UTC) a wick
	// of -wick % that recovers within -wickmin minutes (see wickAt), then a
	// slide at normal speed. The daily returns here are the candle bodies;
	// day 2's DVOL barely moves (DVOL is interpolated across the day, and
	// the surprise was the wick): the spike is the wick's (-wickdvol), and
	// DVOL stays high from day 3.
	"flash": {
		{+0.3, 27, false, 0.72},
		{-3, 31, true, 2.5}, {-2, 48, true, 2.0}, {-1.5, 46, true, 1.7}, {+1, 44, true, 1.5}, {-2, 45, true, 1.5}, {-1.5, 44, true, 1.4},
		{+0.5, 42, false, 1.3}, {-1, 41, false, 1.2}, {-0.5, 40, false, 1.1}, {+0.5, 39, false, 1.1}, {0, 38, false, 1.0}, {+0.3, 38, false, 1.0}, {-0.2, 37, false, 1.0},
	},
	"rally": {
		{+4, 40, false, 1.5}, {+6, 48, true, 2.0}, {+3, 52, true, 2.1}, {-2, 50, true, 1.8}, {+5, 55, true, 1.9}, {+4, 60, true, 1.9}, {+2, 61, true, 1.7},
		{-3, 57, true, 1.5}, {+3, 59, true, 1.5}, {+4, 63, true, 1.6}, {+1, 62, false, 1.4}, {-2, 58, false, 1.3}, {+2, 56, false, 1.2}, {+1, 54, false, 1.1},
	},
}

// ivJumpShocks are the implied-volatility jump's paths (#1024). Their DVOL
// is % of the DVOL they start from (the captured market's, or the calm
// days' last), so the book is not repriced by a DVOL the market never had:
// the spike is in the option prices (replay.IVJump), not in DVOL.
var ivJumpShocks = map[string][]day{
	// MODEL: a slow fall away from the calls, then on day 2 (21:00 UTC)
	// every option's price jumps ×-ivjump at the same delta for -ivjumphours
	// (as 2026-12-04), then back to the model and two quiet weeks: the spike reverts.
	"ivjump": {
		{-0.5, 100, false, 1.2}, {-1, 104, false, 1.4}, {+0.5, 102, false, 1.2}, {+0.3, 100, false, 1.1}, {-0.2, 99, false, 1.0},
		{+0.4, 98, false, 1.0}, {-0.3, 97, false, 1.0}, {+0.2, 96, false, 1.0}, {-0.4, 96, false, 1.0}, {+0.3, 95, false, 1.0},
		{+0.1, 95, false, 1.0}, {-0.2, 94, false, 1.0}, {+0.3, 94, false, 1.0}, {0, 93, false, 1.0},
	},
	// MODEL: the same fall and spike, then a rally of about +45 % over
	// twelve days with DVOL up a third — through a 0.16-delta call's strike
	// 50 days out (the IVJUMP line says whether it passed the book's call).
	"ivjumprally": {
		{-0.5, 100, false, 1.2}, {-1, 104, false, 1.4}, {+4, 108, false, 1.8}, {+5, 115, false, 2.2}, {+6, 125, false, 2.6},
		{+5, 130, false, 2.6}, {+5, 133, false, 2.4}, {+4, 133, false, 2.2}, {+3, 130, false, 2.0}, {+3, 127, false, 1.8},
		{+2, 125, false, 1.6}, {+2, 122, false, 1.4}, {+1, 120, false, 1.3}, {0, 118, false, 1.2},
	},
}

// wickAt is how far down a V-shaped wick is at now (1 at the bottom, 0
// outside it): it falls from bottom − dur/2 and recovers by bottom + dur/2.
func wickAt(now, bottom time.Time, dur time.Duration) float64 {
	dt := now.Sub(bottom)
	if dt < 0 {
		dt = -dt
	}
	if dt == 0 {
		return 1
	}
	if dur <= 0 || dt >= dur/2 {
		return 0
	}
	return 1 - float64(dt)/float64(dur/2)
}

func normCDF(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }

// MODEL: Black-Scholes on spot, inverse price in coin, IV = DVOL with a skew
// calibrated to today's chain.
func iv(k, s, dvol float64) float64 {
	base := dvol / 100
	if k < s {
		return base * (1 + 0.8*math.Log(s/k))
	}
	return base * (1 + 0.37*math.Log(k/s))
}

// priceJump multiplies every unexpired option's price, its delta unchanged,
// while -shock ivjump's spike is on (replay.IVJump; 1 otherwise).
var priceJump = 1.0

func price(typ string, k, s, t, sig float64) (float64, float64) {
	if t <= 0 {
		if typ == "call" {
			return math.Max(s-k, 0) / s, 0
		}
		return math.Max(k-s, 0) / s, 0
	}
	sq := sig * math.Sqrt(t)
	d1 := (math.Log(s/k) + 0.5*sig*sig*t) / sq
	d2 := d1 - sq
	if typ == "call" {
		return (s*normCDF(d1) - k*normCDF(d2)) / s * priceJump, normCDF(d1)
	}
	return (k*normCDF(-d2) - s*normCDF(-d1)) / s * priceJump, normCDF(d1) - 1
}

func years(exp, now time.Time) float64 { return exp.Sub(now).Hours() / 24 / 365 }

type market struct {
	now        time.Time
	spot, dvol float64
}

func (m market) mark(l *leg) (float64, float64) {
	return price(l.OptionType, l.Strike, m.spot, years(l.Expiry, m.now), iv(l.Strike, m.spot, m.dvol))
}

// stopSlip is the PROPOSED -stopslip spread guard (0 = off).
var stopSlip float64

// liquidityGap is the half-spread while a flash wick empties the book
// (0 otherwise): a market order then pays the larger of the two.
var liquidityGap float64

// MODEL: half-spread paid when trading at market, widening with DVOL.
func halfSpread(dvol float64) float64 {
	if liquidityGap > 0 {
		return math.Max(liquidityGap, normalHalfSpread(dvol))
	}
	return normalHalfSpread(dvol)
}

func normalHalfSpread(dvol float64) float64 {
	switch {
	case dvol < 50:
		return 0.04
	case dvol < 65:
		return 0.08
	}
	return 0.12
}

func sign(l *leg) float64 { // value of the book: shorts owe, longs own
	if l.Side == orders.DirectionBuy {
		return 1
	}
	return -1
}

// MODEL: portfolio margin ≈ worst loss over spot ±16 % × vol −20 %/+30 %
// shocks, scaled so day 0 equals the real account IM; MM = IM × real ratio.
func rawIM(legs []*leg, m market) float64 {
	worst := 0.0
	for _, sm := range []float64{0.84, 0.88, 0.92, 0.96, 1, 1.04, 1.08, 1.12, 1.16} {
		for _, vm := range []float64{0.8, 1, 1.3} {
			s2, loss := m.spot*sm, 0.0
			for _, l := range legs {
				p0, _ := m.mark(l)
				p1, _ := price(l.OptionType, l.Strike, s2, years(l.Expiry, m.now), iv(l.Strike, s2, m.dvol*vm))
				loss -= sign(l) * l.Qty * (p1 - p0)
			}
			worst = math.Max(worst, loss)
		}
	}
	return worst
}

type book struct {
	strangles                []*strangle
	mb0, u0                  float64
	realised, fees, wingCost float64
	imScale, mmRatio         float64
	appliedLimit             float64
	stops, gex, rolls, wings int
	closeOnly                int                     // drifts and take-profits closed only under the floor (#753)
	closed                   strategy.ClosedExpiries // their expiries, held per slot
	stopHeld                 map[string]bool         // legs whose stop the -stopvariant rule held (#1000)
	stopsHeld                int
}

func (st *strangle) all() []*leg {
	var out []*leg
	for _, l := range []*leg{st.call, st.put, st.callWing, st.putWing} {
		if l != nil && l.Qty > 1e-9 {
			out = append(out, l)
		}
	}
	return out
}

func (b *book) legs() []*leg {
	var out []*leg
	for _, st := range b.strangles {
		out = append(out, st.all()...)
	}
	return out
}

// unrealised: shorts = premium − value; longs = value − cost (PremiumReceived
// holds the cost paid for a long, as a positive number).
func unrealised(legs []*leg) float64 {
	u := 0.0
	for _, l := range legs {
		if l.Side == orders.DirectionBuy {
			u += l.CurrentMid*l.Qty - l.PremiumReceived
		} else {
			u += l.PremiumReceived - l.CurrentMid*l.Qty
		}
	}
	return u
}

func (b *book) marginBalance() float64 { return b.mb0 - b.u0 + b.realised + unrealised(b.legs()) }

// defaultMMRatio is MM ÷ IM when the captured account holds no margin to
// measure it from: Deribit's ratio on stable's BTC book (IM 12.2 %, MM 9.7 %
// of the balance, 2026-12-18).
const defaultMMRatio = 0.8

// marginCalibration scales the model's IM to the account's and reads its
// MM ÷ IM. A book with no options (a hedge-only bot, #1061) has no IM to
// scale from: the model stands as it is, at defaultMMRatio, rather than
// 0 ÷ 0 — NaN in every margin figure and in cmd/evidence's JSON (2026-W52 mvp).
func marginCalibration(accountIM, accountMM, modelIM float64) (imScale, mmRatio float64) {
	imScale, mmRatio = 1, defaultMMRatio
	if accountIM > 0 && modelIM > 0 {
		imScale = accountIM / modelIM
	}
	if accountIM > 0 {
		mmRatio = accountMM / accountIM
	}
	return imScale, mmRatio
}

func (b *book) usage(m market) risk.Usage {
	im := rawIM(b.legs(), m) * b.imScale
	return risk.Usage{IM: im, MM: im * b.mmRatio, MarginBalance: b.marginBalance(), Unit: underlying}
}

// trade closes qty of l at market: buy back a short at the ask, sell a long at the bid.
func (b *book) trade(l *leg, qty float64, m market) float64 {
	qty = math.Min(qty, l.Qty)
	mid, _ := m.mark(l)
	h := halfSpread(m.dvol)
	fee := feePerBTC * qty
	basis := l.PremiumReceived * qty / l.Qty
	var pnl float64
	if l.Side == orders.DirectionBuy {
		pnl = mid*(1-h)*qty - basis - fee
	} else {
		pnl = basis - mid*(1+h)*qty - fee
	}
	b.realised += pnl
	b.fees += fee
	l.PremiumReceived -= basis
	l.Qty -= qty
	return pnl
}

func (b *book) closeAll(l *leg, m market) float64 {
	if l == nil || l.Qty < 1e-9 {
		return 0
	}
	return b.trade(l, l.Qty, m)
}

func (b *book) prune() {
	var keep []*strangle
	for _, st := range b.strangles {
		for _, p := range []**leg{&st.call, &st.put, &st.callWing, &st.putWing} {
			if *p != nil && (*p).Qty < 1e-9 {
				*p = nil
			}
		}
		if st.call == nil && st.callWing != nil { // a wing alone protects nothing: sell it
			st.callWing = nil
		}
		if st.put == nil && st.putWing != nil {
			st.putWing = nil
		}
		if st.call != nil || st.put != nil {
			keep = append(keep, st)
		}
	}
	b.strangles = keep
}

func chain(m market) []*marketdata.Instrument {
	var out []*marketdata.Instrument
	first := m.now.Truncate(24 * time.Hour)
	for first.Weekday() != time.Friday {
		first = first.AddDate(0, 0, 1)
	}
	for w := 0; w < 56; w++ {
		exp := first.AddDate(0, 0, 7*w).Add(8 * time.Hour)
		if !exp.After(m.now) {
			continue
		}
		if realExpiries && !listed(exp, m.now) {
			continue
		}
		step := strikeStep(m.spot)
		for k := math.Round(m.spot*0.35/step) * step; k <= m.spot*2.8; k += step {
			for _, typ := range []string{"call", "put"} {
				p, d := price(typ, k, m.spot, years(exp, m.now), iv(k, m.spot, m.dvol))
				out = append(out, &marketdata.Instrument{
					Name:       fmt.Sprintf("%s-%s-%.0f-%s", underlying, strings.ToUpper(exp.Format("2Jan06")), k, strings.ToUpper(typ[:1])),
					Underlying: underlying, Strike: k, Expiry: exp, OptionType: typ, MinTradeAmount: lot,
					Mid: p, Bid: p * 0.96, Ask: p * 1.04, Greeks: marketdata.Greeks{Delta: d}, UpdatedAt: m.now,
				})
			}
		}
	}
	return out
}

var realExpiries bool

// listed: Deribit lists the next ~4 Fridays, the last Friday of the next ~4
// months, and the last Friday of each quarter-end month up to a year out.
func listed(exp, now time.Time) bool {
	days := exp.Sub(now).Hours() / 24
	lastFriday := exp.AddDate(0, 0, 7).Month() != exp.Month()
	switch {
	case days <= 29:
		return true
	case days <= 125:
		return lastFriday
	case days <= 370:
		return lastFriday && exp.Month()%3 == 0
	}
	return false
}

func newLeg(typ string, k float64, exp time.Time, qty float64, side string, m market) *leg {
	mid, d := price(typ, k, m.spot, years(exp, m.now), iv(k, m.spot, m.dvol))
	fill := mid // sells fill at mid (the bot quotes the ask; testnet rarely fills)
	if side == orders.DirectionBuy {
		fill = mid * (1 + halfSpread(m.dvol)) // wings are bought at the ask
	}
	return &leg{
		ID: fmt.Sprintf("%s-%.0f-%s", exp.Format("Jan02"), k, typ), Instrument: fmt.Sprintf("%.0f%s", k, typ), Underlying: underlying,
		Strike: k, Expiry: exp, OptionType: typ, Side: side, Qty: qty, EntryPrice: fill, EntryTime: m.now, UnderlyingPrice: m.spot,
		PremiumReceived: fill * qty, CurrentMid: mid, CurrentGreeks: orders.Greeks{Delta: d}, MarkLive: true,
	}
}

func short(l *leg) string {
	tag := map[string]string{"call": "kC", "put": "kP"}[l.OptionType]
	if l.Side == orders.DirectionBuy {
		tag += "(long)"
	}
	return fmt.Sprintf("%s %.0f%s×%.1f", l.Expiry.Format("Jan02"), l.Strike/1000, tag, l.Qty)
}

// trend MODEL: SMA9 vs SMA21 with price on the same side.
func trend(closes []float64) int {
	n := len(closes)
	sma := func(k int) float64 {
		s := 0.0
		for _, c := range closes[n-k:] {
			s += c
		}
		return s / float64(k)
	}
	s9, s21, c := sma(9), sma(21), closes[n-1]
	switch {
	case s9 < s21 && c < s21:
		return -1
	case s9 > s21 && c > s21:
		return 1
	}
	return 0
}

// realisedVol is the annualised stdev of the last k daily log returns.
func realisedVol(closes []float64, k int) float64 {
	n := len(closes)
	var rs []float64
	for i := n - k; i < n; i++ {
		rs = append(rs, math.Log(closes[i]/closes[i-1]))
	}
	mean := 0.0
	for _, r := range rs {
		mean += r
	}
	mean /= float64(len(rs))
	v := 0.0
	for _, r := range rs {
		v += (r - mean) * (r - mean)
	}
	return math.Sqrt(v/float64(len(rs)-1)) * math.Sqrt(365)
}

// wingStrike: the first strike beyond the short by one expected move, and at
// |Δ| ≤ wingDelta — whichever is further out.
var wingDeltaMax, wingNeedEM = wingDelta, true

func wingStrike(short *leg, m market, insts []*marketdata.Instrument) (*marketdata.Instrument, bool) {
	em := m.spot * (m.dvol / 100) * math.Sqrt(years(short.Expiry, m.now))
	if !wingNeedEM {
		em = 1 // any strike beyond the short
	}
	var best *marketdata.Instrument
	for _, in := range insts {
		if !in.Expiry.Equal(short.Expiry) || in.OptionType != short.OptionType {
			continue
		}
		far := (short.OptionType == "call" && in.Strike >= short.Strike+em) || (short.OptionType == "put" && in.Strike <= short.Strike-em)
		if !far || math.Abs(in.Greeks.Delta) > wingDeltaMax {
			continue
		}
		if best == nil || math.Abs(in.Strike-short.Strike) < math.Abs(best.Strike-short.Strike) {
			best = in
		}
	}
	return best, best != nil && best.Mid >= 0.0001
}

func main() {
	name := flag.String("shock", "crash", "path after the calm days: crash | rally | crash40 | rally40 | crashrally | chop | quiet | flash | ivjump | ivjumprally | normalN | longN (N = random seed)")
	ivJumpMult := flag.Float64("ivjump", replay.IVJumpDefaultMultiple, "STUDY (#1024), -shock ivjump|ivjumprally only: every option's price × this at the same delta during the spike (MODEL of 2026-12-04's implied-volatility jump)")
	ivJumpHours := flag.Float64("ivjumphours", replay.IVJumpDefaultHours, "STUDY (#1024), -shock ivjump|ivjumprally only: hours the spike lasts, from day 2 21:00 UTC")
	stopVariantFlag := flag.String("stopvariant", "today", "STUDY (#1000): the stop-loss rule — today (the bot: stop_loss_multiplier for every leg) | deltagate:M (no premium stop while |Δ| < the slot's entry delta + M; the delta exit still acts) | fallcall:K (a call's stop at K× while spot is below its sale's spot; K above the stop multiple, 2); also with -replay")
	replayStopVariants := flag.String("stopvariants", "", "STUDY, with -replay: replay once per stop-loss rule in this list (all = today,deltagate:0.05,deltagate:0.1,deltagate:0.14,fallcall:3,fallcall:4, #1000) and print one table — net, worst week, drawdown, peak IM, max MM, stops and their cost against the mid a day later, stops held, delta exits, MM cuts, re-entries")
	flag.Float64Var(&roiTP, "tp", 0.50, "take-profit: roll a leg once this share of its premium is earned (roi_take_profit; 1 = off)")
	flag.Float64Var(&drift, "drift", 0.10, "delta drift: roll a leg whose |delta| falls below this (delta_drift_threshold; 0 = off)")
	pairStrikes := flag.Bool("pairstrikes", true, "entries pick the call and put as a pair (SelectStrikePair, the bot); false = each leg alone at the target delta")
	currency := flag.String("currency", "BTC", "coin of the book in -dir (BTC or ETH; use -volscale for ETH-like moves)")
	condor := flag.Bool("condor", false, "apply the PROPOSED squeeze-protection condor rules")
	letWings := flag.Bool("letwings", false, "with -condor: winged spreads keep their defined risk (no spread stop, no GEX shed) until the DTE roll")
	dir := flag.String("dir", ".", "folder with market.json, positions.json, account.json")
	quiet := flag.Bool("quiet", false, "summary only")
	calm := flag.Int("calm", 0, "calm days before the shock")
	capMult := flag.Float64("cap", 2, "max_leg_size_multiple (0 = no cap)")
	flag.Float64("liqcap", 10, "with -replay: liquidity_cap_oi_pct — an entry leg is at most this % of its strike's recorded open interest (the bot: 10, #103; 0 = off). The modelled paths have no open interest and ignore it")
	flag.Float64("strikeivratio", config.FixedStrikeIVMaxRatio, "with -replay: a strike whose mark IV is more than this many times (or under 1/this of) its expiry's ATM IV is not picked (the bot: 1.5, #553; 0 = off). The modelled paths price every strike at one IV and ignore it")
	steps := flag.Int("steps", 6, "decisions per day (6 = every 4 hours)")
	breach := flag.Float64("breach", 0.30, "delta exit: close a short leg when its |delta| reaches this, as the bot (delta_exit_threshold; 0 = off)")
	vrpFlag := flag.Float64("vrp", 0.85, "normal scenarios: realised vol as a fraction of implied (DVOL)")
	breachHold := flag.Bool("breachhold", true, "treat a delta breach like a stop: exit early, re-sell only once calm (repair hold)")
	wingD := flag.Float64("wingdelta", 0.05, "with -condor: wing at |Δ| ≤ this (closest such strike)")
	wingEM := flag.Bool("wingem", true, "with -condor: wing also at least one expected move beyond the short (the original far wing)")
	always := flag.Bool("always", false, "with -condor: every entry/repair is a condor, not only while the squeeze trigger is on")
	matched := flag.Bool("matched", false, "with -condor: exits judged on the spread (TP on net credit, drift, stop at a fraction of max loss)")
	sizeAsStrangle := flag.Bool("sizeasstrangle", false, "with -condor: size a condor by its strangle's margin (same lots), so only the wings differ")
	spreadBreach := flag.Bool("spreadbreach", true, "with -matched: the delta exit also applies to winged spreads (false = the wing is the protection)")
	spreadStop := flag.Float64("spreadstop", 0.5, "with -matched: close the spread when its loss reaches this fraction of max loss (≥1 = never)")
	stickyFlip := flag.Bool("stickyflip", false, "MODEL: the flip follows spot with a lag (half-life ~4 days) and the regime is NEGATIVE whenever spot is below it")
	flipStart := flag.Float64("flipstart", 0.6, "with -stickyflip: the flip starts this % above spot")
	volScale := flag.Float64("volscale", 1, "MODEL: scale implied vol (DVOL, its history) and moves — 1 BTC-like, 1.4 ETH-like, 2.2 SOL-like")
	flipBufSD := flag.Float64("flipbufsd", 1.5, "shed only when spot is more than this many daily standard deviations (DVOL/√365) beyond the flip (the bot: 1.5 since 2026-10-14, 1 before); overrides -flipbuf")
	flipBuf := flag.Float64("flipbuf", 0, "shed a leg only when spot is more than this % below the flip")
	shedHold := flag.Float64("shedhold", 0, "hours repair waits before re-selling a GEX-shed leg")
	flipRatio := flag.Float64("flipratio", 0.965, "MODEL: the flip starts at spot × this (BTC on 2026-10-05: 0.965); it then moves with √spot")
	flipJumps := flag.Float64("flipjumps", 0, "MODEL: flip jumps per day (the script's lowest-crossing flip on real OI: ETH ~2/day of ±8–10 %, BTC ~0); 40 % revert within an hour")
	jumpSize := flag.Float64("jumpsize", 9, "MODEL: size of a flip jump, %")
	wickDepth := flag.Float64("wick", 0, "flash: depth of the wick, % (0 = 40 for BTC, 80 for ETH — 2025-10-10 as on the worst venues)")
	wickMin := flag.Float64("wickmin", 10, "flash: minutes from the wick's start to its full recovery (V-shaped, bottom in the middle)")
	wickSpread := flag.Float64("wickspread", 0.5, "flash: half-spread paid at market at the bottom of the wick (0.5 = 50 %: the book is empty)")
	wickDvol := flag.Float64("wickdvol", 2.5, "flash: DVOL multiple at the bottom of the wick")
	wickKeep := flag.Float64("wickkeep", 0, "flash: fraction of the drop that stays after the wick (0 = full recovery, 1 = a crash that does not come back)")
	velGuard := flag.Float64("velguard", 0, "PROPOSED: a move of this many daily σ (DVOL ÷ √365) within -velwindow minutes is a shock (0 = off)")
	velWindow := flag.Float64("velwindow", 15, "PROPOSED: with -velguard, minutes the move is measured over")
	velPause := flag.Float64("velpause", 30, "PROPOSED: with -velguard, minutes after the last shock with no stop, delta exit or roll at market (an MM breach still cuts)")
	shockFreeze := flag.Float64("shockfreeze", 0, "PROPOSED: with -velguard, hours after the last shock with no entries or repairs")
	stopCap := flag.Float64("stopcap", 0, "PROPOSED: the stop-loss buys back with a limit at this multiple of the premium instead of at market; unfilled, it rests until the ask comes down to it, and entries and repairs wait meanwhile (0 = market, the bot)")
	flag.Float64Var(&stopSlip, "stopslip", 0.20, "stop_spread_guard_pct as a fraction (the bot: 0.20): a stop-loss waits while the ask is more than this above the mid, re-checked each decision — it fires once the spread is normal if it still applies — for at most -stopslipwait minutes; entries and repairs wait meanwhile (0 = off: at market)")
	stopSlipWait := flag.Float64("stopslipwait", 5, "stop_spread_max_wait_minutes: with -stopslip, the longest a stop waits before buying at market")
	stopSlipMM := flag.Bool("stopslipmm", false, "with -stopslip: the MM cut waits for the spread too")
	stopCapDelta := flag.Bool("stopcapdelta", false, "with -stopcap: the delta exit is capped the same way")
	stopCapWait := flag.Float64("stopcapwait", 0, "with -stopcap: minutes after which a resting capped buy-back goes to market (0 = never)")
	stopCapLoss := flag.Float64("stopcaploss", 0, "with -stopcap: a resting capped buy-back goes to market once the mark reaches this multiple of the premium (0 = never)")
	shedRepair := flag.String("shedrepair", "anchored", "re-selling a GEX-shed leg: live (before 2026-10-08: once the live signal stops shedding) | cross (spot back above the LIVE flip + buffer, after -shedcooldown) | anchored (today's bot: spot back above the flip + buffer stored at the shed, for -shedcross steps, or the live regime non-negative for -shedrelease hours)")
	shedCooldown := flag.Float64("shedcooldown", 5, "with -shedrepair cross: minutes to wait after the shed")
	shedCrossSteps := flag.Int("shedcross", 2, "with -shedrepair anchored: consecutive decisions spot must stay past the anchor")
	shedRelease := flag.Float64("shedrelease", 24, "with -shedrepair anchored: hours of non-negative live regime that also release the hold (0 = never)")
	negRelease := flag.String("negrelease", "none", "PROPOSED: none (today's bot) | aboveflip | aboveflip-put (puts only: the side the script's ACCELERATION BIAS UP calls safe): once spot has held above flip × (1 + buffer) for -negreleasecross decisions, the confirmed negative regime no longer blocks a side (regime-side rule, entries and repairs) nor holds a stopped leg's repair; freeze and cooldown still apply")
	negReleaseCross := flag.Int("negreleasecross", 2, "with -negrelease aboveflip: consecutive decisions spot must stay above flip × (1 + buffer)")
	startNeg := flag.Int("startneg", 0, "MODEL: start in a CONFIRMED negative gamma regime (as the bots on 2026-10-11) that lasts this many path days (0 = a confirmed positive regime at the start)")
	direction := flag.String("direction", "sma", "PROPOSED: side to avoid in a negative regime — sma (today's bot: SMA trend) | bias (the script's ACCELERATION BIAS: spot above flip + buffer → calls, below flip − buffer → puts; sheds and blocks) | biasblock (bias for the regime-side block only; the shed keeps the SMA trend)")
	biasRepair := flag.String("biasrepair", "anchored", "with -direction bias: re-selling a shed leg — anchored (spot back past the shed flip ∓ buffer, 2026-10-12 study) | clear (after -biascooldown hours, once the bias has not pointed at that side for -shedcross decisions)")
	biasFlipWindow := flag.Float64("biasflipwindow", 60, "with -direction bias: the bias holds only against both the live flip and the median flip of this many minutes (gex_bias_flip_window_minutes, the bot: 60; 0 = live flip alone) — needs -steps fine enough to see minutes")
	biasEnter := flag.Float64("biasenter", 1, "PROPOSED, with -direction bias: the bias turns on only beyond this multiple of the buffer (the bot: 1)")
	biasExit := flag.Float64("biasexit", 1, "PROPOSED, with -direction bias: once on, the bias stays on until spot is back inside this multiple of the buffer (the bot: 1 = no hysteresis)")
	biasCooldown := flag.Float64("biascooldown", 24, "with -biasrepair clear: hours after a shed before the bias is evaluated again for the re-sell")
	negEntry := flag.String("negentry", "trend", "new strangles while the CONFIRMED gamma regime is negative: trend (today's bot: no new puts in a bear trend, no new calls in a bull trend — entries and repairs) | open (both sides, at the lowest IM band; the bot before 2026-10-09) | block (no entries; rolls and their repairs continue)")
	regimeRun := flag.Float64("regimerun", 0, "MODEL, ordinary paths: negative regimes last this many days on average and a >1σ down day starts one (0 = each day independently 20 % negative)")
	regimeShare := flag.Float64("regimeshare", 0.3, "with -regimerun: share of days in a negative regime, before selloffs add more")
	shedPersist := flag.Int("shedpersist", 2, "decisions in a row the shed signal must hold before shedding (today's bot: 2 snapshots; 1 = shed at once)")
	botTrendFlag := flag.Bool("bottrend", true, "trend as the bot (strategy.SMALevelsOf, detectTrend's own rule): bull on a break above the last swing high or SMA9 > SMA21 with price > SMA9, bear on the mirror; false = the old model (SMA9 vs SMA21 with the close beyond SMA21, no swings)")
	sma9Band := flag.Float64("sma9band", config.FixedSMA9BandSD, "with -bottrend (and -replay): the price changes side of SMA9 only once it is past a band of this many daily σ (DVOL ÷ √365) around it (sma9_band_sd, the bot: 0.10 since #243; 0 = none, before)")
	liveTrend := flag.Bool("livetrend", true, "with -bottrend: the live spot against the daily SMAs, as the bot (detectTrend's lastTickPrice); false = the last daily close (before 2026-10-09)")
	intraNoise := flag.Float64("intranoise", 0, "MODEL: intraday wiggle around the path, in daily σ (DVOL ÷ √365) — a Brownian bridge that still closes each day on the path (0 = smooth)")
	sideHold := flag.Float64("sidehold", 0, "REJECTED (2026-10-09: within ±2.5 % at 4–8 h, 12–24 h cost BTC up to 16 %), -negentry trend: a side blocked by the trend stays blocked until the trend has not pointed that way for this many hours (0 = today's bot: released on the first non-bear/non-bull reading)")
	slotsFlag := flag.String("slots", "", "comma-separated slot DTEs (e.g. 45,60,90); empty = BTC's 25/50 (ETH: 30,50)")
	slotDelta := flag.Float64("slotdelta", 0.16, "with -slots: entry delta of every slot")
	scaled := flag.Bool("scaled", false, "drift and delta-exit thresholds scale with each slot's entry delta (today's ratios: 0.10 and 0.30 at 0.16)")
	closeOnlyDTE := flag.Int("closeonly", config.FixedCloseOnlyBelowDTE, "under this DTE, delta drift and take-profit buy the leg back without re-selling it on that expiry, and the slot re-enters on another (the bot: 25, #753; 0 = the rule before: the roll from 25 DTE, nothing under it)")
	closeOnlyEntry := flag.String("closeonlyentry", "held", "with -closeonly: how the slot re-enters after a close-only exit — held (the bot: that expiry counts as held for the slot until it expires) | floor (STUDY, #753's alternative: while the slot holds one, its window starts at the close-only floor instead)")
	distinct := flag.String("distinct", "farther-wait", "expiry per slot: farther-wait (the bot: nearest free expiry up to -stretch × target, else wait) | farther-share | wait | off")
	stretch := flag.Float64("stretch", config.FixedExpiryStretch, "STUDY (#1003): expiry_stretch — a slot whose own expiry is held (by another slot, or closed under the close-only floor) may take the nearest free one up to target DTE × this, else it waits (the bot: 1.5); also with -replay")
	replayStretches := flag.String("stretches", "", "STUDY, with -replay: replay once per expiry_stretch in this list (all = 1.5,2.2, #1003) and print one table — net, worst week, drawdown, IM, return on margin, slot-hours and days waiting for a free expiry (no_free_expiry), empty slot-hours; the bot's stretch stays 1.5")
	flat := flag.Bool("flat", false, "start with no positions (same equity)")
	days := flag.Int("days", 28, "length of normal paths")
	warm := flag.Int("warm", 0, "ordinary days (seed 99) before the shock")
	bandsFlag := flag.String("bands", "", "IM limits (% of margin balance) of the low,mid,high DVOL bands — IV percentile <30, 30–70, ≥70 (e.g. 15,30,50); empty = the bot's 20,35,50; a confirmed negative regime uses the low one")
	realExp := flag.Bool("realexp", true, "Deribit's expiry calendar (weeklies ~4 weeks, month-ends ~4 months, quarter-ends ~1 year) instead of every Friday")
	replayDir := flag.String("replay", "", "REPLAY: folder of recorded mainnet books (data/market/*.csv.gz); runs the bot's rules hour by hour on them instead of a modelled path (see README \"Replay\")")
	replayFrom := flag.String("from", "", "with -replay: first day traded (YYYY-MM-DD); earlier recordings warm up GEX, DVOL and the regime")
	replayTo := flag.String("to", "", "with -replay: last day (YYYY-MM-DD, included; empty = the last recording)")
	replayConfig := flag.String("config", "", "with -replay: the bot's config (default config_<currency>.yaml); stress flags given on the command line change the rule they name")
	replayEquity := flag.Float64("equity", 0, "with -replay: starting margin balance in the coin (0 = account.json in -dir, else 1)")
	replayJournal := flag.String("journal", "", "with -replay: the bot's orders.log — prints its own P&L over the same window next to the replay's, and is the book for -start journal")
	replayStart := flag.String("start", "empty", "with -replay: empty | journal (the journal's open book at -from)")
	replayTrace := flag.Bool("trace", false, "with -replay: print every action as it happens")
	replayGEX := flag.String("gex", "", "with -replay: folder of minute GEX records (data/market_gex/*.jsonl.gz, #122) — the GEX side then decides each minute on the last hourly book's prices; empty = market_gex next to the -replay folder if it has any; none = hourly only")
	replayLiqCaps := flag.String("liqcaps", "", "STUDY, with -replay: replay once per liquidity_cap_oi_pct in this list (e.g. 5,10,20, #487) and print one table — IM as % of the limit, cycles under 60 % of it with entries allowed, entries and lots cut, worst week; the bot's cap stays 10")
	replayRegimeHold := flag.String("regimehold", "confirmed", "STUDY, with -replay (#550): the regime-side rule — confirmed (the bot: no puts in a bear trend or a down SMA structure, no calls in a bull trend or an up structure, under a CONFIRMED negative regime) | live (also while the LIVE regime is negative, before confirmation) | trend (the rule before #550's fix: the trend alone)")
	replayRegimeHolds := flag.String("regimeholds", "", "STUDY, with -replay: replay once per regime-side rule in this list (confirmed,live,trend, #550) and print one table — net P&L, entries opened without the held side, side holds, legs sold into a live negative regime on the trend's side, worst week")
	replayRebalance := flag.String("rebalance", "off", "STUDY, with -replay (#638): the rebalance model — off (as before) | prorata (the bot: a confirmed limit change and its retries cut every strangle to its slot share, top-ups below it) | cheapest | winners (the downsize cuts whole strangles, least cost per IM freed or biggest winners first)")
	replayRebalances := flag.String("rebalances", "", "STUDY, with -replay: replay once per downsize rule in this list (prorata,cheapest,winners, #638) and print one table — downsize cost, IM freed, cost per pp, IM and slot balance after the cut, top-ups, net; with -journal the bot's downsizes beside the replayed pro-rata ones")
	replayLimits := flag.String("limits", "replay", "with -replay (#638): the IM limit, freeze and restarts — replay (rebuilt from the recorded DVOL and the replay's regime closes) | journal (the bot's own risk_limit lines in -journal, its starts as startup passes, its margin balance at -from)")
	replayPnLHistory := flag.String("pnlhistory", "", "with -replay -journal (#638): the bot's data/pnl_history.jsonl, read with the journal's risk_limit lines for its margin balance at -from (the replay's starting balance unless -equity); default data/pnl_history.jsonl beside -journal")
	replayShed := flag.String("shed", "today", "STUDY, with -replay (#637): what a GEX shed does — today (the bot: buy the whole side back) | none | partial:K (cut to the slot target × K) | delta:D (only legs with |Δ| ≥ D) | hedge (keep the legs, short/long the perpetual for the side's delta)")
	replaySheds := flag.String("sheds", "", "STUDY, with -replay: replay once per shed variant in this list (all = today,none,partial:0.5,partial:0,delta:0.20,delta:0.25,hedge, #637) at each -costs multiple and print one table — net (coin, USD), named windows, worst day/week, max MM, −20 % gap loss, stops, MM cuts, verdict")
	replayDaysOut := flag.String("daysout", "", "STUDY, with -fullstrangle: write each row's days (spot, DVOL, regime, limit and IM, margin balance, P&L) as <rules>_x<cost>.csv in this folder, to add a hedge studied outside the replay (docs/studies/breakout-hedge.md)")
	replayFullStrangle := flag.String("fullstrangle", "", "STUDY, with -replay: replay once per rule set in this list (today,hedged,full; hedged:H = a stopped leg waits H hours, #677; full = hedged's rules without the perpetual) at each -costs multiple and print one table — net (coin, USD), legs missing, perpetual traded and fees, named windows, worst day/week, max MM, −20 % gap loss, stops, MM cuts, verdict")
	replayHedgeModes := flag.String("hedgemodes", "", "STUDY, with -replay: replay once per futures-hedge mode in this list (off,bot,onesided,trend, each optionally +after; all = off,bot,onesided,trend and the three +after, #812) at each -costs multiple and print one table — net (coin, USD), hedge and options P&L, perpetual orders, traded and fees, worst day/week, max MM, −20 % gap loss, stops, delta exits, verdict against bot")
	replayDeltaExits := flag.String("deltaexits", "", "STUDY, with -replay: replay once per delta_exit_threshold in this list (e.g. 0.25,0.30,0.35,off; all = those four, #769; off = the 2× stop alone) and print one table — net, return on margin, worst week, delta exits and stops with their P&L as % of premium, MM cuts, re-entries; the bot's threshold stays 0.30")
	replayCosts := flag.String("costs", "1,2", "with -sheds, -fullstrangle or -hedgemodes: cost multiples — every spread widened around its mid and every fee multiplied (1 = as recorded)")
	replayChainIVDays := flag.Int("chainivdays", config.FixedChainIVMinDays, "with -replay on a coin without DVOL (SOL, XRP; its book's chain ATM IV 30d stands in, #834): daily chain-IV closes before the IV-percentile bands apply, the lowest band until then (the bot: 90; 0 = bands from the first percentile)")
	replayPerpFunding := flag.Float64("perpfunding", 10, "with -shed hedge, -fullstrangle or -hedgemodes: yearly funding the perp hedge pays, % of its notional (MODEL: funding is not recorded)")
	flag.Parse()
	if *stretch < 1 { // before -replay: its run reads -stretch too
		fmt.Fprintln(os.Stderr, "-stretch: want 1 or more (a multiple of the slot DTE)")
		os.Exit(2)
	}
	if *replayDir != "" {
		set := map[string]string{}
		flag.Visit(func(f *flag.Flag) { set[f.Name] = f.Value.String() })
		cfgPath := *replayConfig
		if cfgPath == "" {
			cfgPath = "config_" + strings.ToLower(*currency) + ".yaml"
		}
		if *replayFrom == "" {
			fmt.Fprintln(os.Stderr, "-replay needs -from YYYY-MM-DD")
			os.Exit(2)
		}
		err := runReplay(replayOpts{dir: *replayDir, from: *replayFrom, to: *replayTo, configPath: cfgPath,
			journal: *replayJournal, start: *replayStart, inputs: *dir, gexDir: *replayGEX, equity: *replayEquity,
			flipWindowMin: *biasFlipWindow, quiet: *quiet, trace: *replayTrace, liqCaps: *replayLiqCaps,
			regimeHold: *replayRegimeHold, regimeHolds: *replayRegimeHolds, shed: *replayShed, sheds: *replaySheds,
			fullStrangle: *replayFullStrangle, daysOut: *replayDaysOut, hedgeModes: *replayHedgeModes, deltaExits: *replayDeltaExits, costs: *replayCosts, perpFundingPct: *replayPerpFunding,
			rebalance: *replayRebalance, rebalances: *replayRebalances, limits: *replayLimits, pnlHistory: *replayPnLHistory,
			chainIVDays: *replayChainIVDays, stopVariant: *stopVariantFlag, stopVariants: *replayStopVariants, stretches: *replayStretches, set: set})
		if err != nil {
			fmt.Fprintln(os.Stderr, "replay:", err)
			os.Exit(1)
		}
		return
	}
	if *replayStopVariants != "" {
		fmt.Fprintln(os.Stderr, "-stopvariants needs -replay; on a modelled path run one -stopvariant per run")
		os.Exit(2)
	}
	if *replayStretches != "" {
		fmt.Fprintln(os.Stderr, "-stretches needs -replay; on a modelled path run one -stretch per run")
		os.Exit(2)
	}
	stopVariant, err := replay.ParseStopVariant(*stopVariantFlag)
	if err == nil {
		err = stopVariant.Check(stopMult)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	underlying = *currency
	if underlying != "BTC" {
		lot = 1
	}
	realExpiries = *realExp
	if *slotsFlag != "" {
		slots = nil
		for _, f := range strings.Split(*slotsFlag, ",") {
			d, dl := 0, *slotDelta
			if i := strings.Index(f, ":"); i > 0 { // "45:0.20" = DTE 45 at delta 0.20
				fmt.Sscanf(f[i+1:], "%g", &dl)
				f = f[:i]
			}
			fmt.Sscanf(f, "%d", &d)
			slots = append(slots, slot{d, dl})
		}
	}
	gen := func(seed int64, n int) []day { // MODEL: ordinary days, realised vol = vrp × DVOL
		rng := rand.New(rand.NewSource(seed))
		var p []day
		dvol := 38.0
		for i := 0; i < n; i++ {
			dvol = math.Max(30, math.Min(50, dvol+rng.NormFloat64()*1.5))
			v := dvol * *volScale
			daily := *vrpFlag * v / math.Sqrt(365)
			p = append(p, day{ret: rng.NormFloat64() * daily, dvol: v, negative: rng.Float64() < 0.2, volRatio: 1})
		}
		if *regimeRun > 0 { // MODEL: regimes that persist, and selloffs that start one (same prices)
			rr := rand.New(rand.NewSource(seed + 7))
			stay := 1 - 1 / *regimeRun
			enter := *regimeShare / (1 - *regimeShare) / *regimeRun
			neg := false
			for i := range p {
				sd := *vrpFlag * p[i].dvol / math.Sqrt(365)
				switch {
				case p[i].ret < -sd: // a down day of more than 1σ: dealers short gamma
					neg = true
				case neg:
					neg = rr.Float64() < stay
				default:
					neg = rr.Float64() < enter
				}
				p[i].negative = neg
			}
		}
		return p
	}
	if strings.HasPrefix(*name, "long") {
		var seed int64
		fmt.Sscanf(strings.TrimPrefix(*name, "long"), "%d", &seed)
		shocks[*name] = gen(seed, *days)
	}
	_, isIVJump := ivJumpShocks[*name]
	if isIVJump {
		shocks[*name] = append([]day{}, ivJumpShocks[*name]...)
	}
	if *volScale != 1 && !strings.HasPrefix(*name, "long") { // scripted shocks: bigger moves, higher vol
		var scaled []day
		for _, d := range shocks[*name] {
			d.ret *= *volScale
			if !isIVJump { // its DVOL is % of the start's, already scaled
				d.dvol *= *volScale
			}
			scaled = append(scaled, d)
		}
		shocks[*name] = scaled
	}
	if *warm > 0 {
		shocks[*name] = append(gen(99, *warm), shocks[*name]...)
	}
	if strings.HasPrefix(*name, "normal") { // MODEL: 28 ordinary days, ~2.3 %/day, DVOL ~40
		var seed int64
		fmt.Sscanf(strings.TrimPrefix(*name, "normal"), "%d", &seed)
		rng := rand.New(rand.NewSource(seed))
		vrp := *vrpFlag
		var p []day
		dvol := 38.0
		for i := 0; i < 28; i++ {
			dvol = math.Max(30, math.Min(50, dvol+rng.NormFloat64()*1.5))
			// realised vol = vrp × implied (DVOL): the variance risk premium
			// short options harvest. 0.85 is typical; 1.0 means no edge.
			daily := vrp * dvol / math.Sqrt(365)
			p = append(p, day{ret: rng.NormFloat64() * daily, dvol: dvol, negative: rng.Float64() < 0.2, volRatio: 1})
		}
		shocks[*name] = p
	}
	path := append(append([]day{}, squeeze[:*calm]...), shocks[*name]...)
	for i := 0; i < *startNeg && i < len(path); i++ {
		path[i].negative = true
	}

	read := func(f string, v any) {
		data, err := os.ReadFile(*dir + "/" + f)
		if err != nil {
			panic(err)
		}
		if err := json.Unmarshal(data, v); err != nil {
			panic(err)
		}
	}
	var mk struct {
		Dvol   [][2]float64 `json:"dvol"`
		Closes [][2]float64 `json:"closes"`
		Spot   float64      `json:"spot"`
	}
	read("market.json", &mk)
	var pos struct {
		Strangles []struct {
			Slot struct {
				DTE   int     `json:"dte"`
				Delta float64 `json:"delta"`
			} `json:"slot"`
			Legs []struct {
				OptionType string    `json:"option_type"`
				Strike     float64   `json:"strike"`
				Expiry     time.Time `json:"expiry"`
				Qty        float64   `json:"qty"`
				Entry      float64   `json:"entry_price"`
			} `json:"legs"`
		} `json:"strangles"`
	}
	read("positions.json", &pos)
	var acct struct {
		Snapshot struct {
			Assets []struct {
				Currency      string  `json:"currency"`
				MarginBalance float64 `json:"margin_balance"`
				IM            float64 `json:"initial_margin"`
				MM            float64 `json:"maintenance_margin"`
			} `json:"assets"`
		} `json:"snapshot"`
	}
	read("account.json", &acct)

	start := marketdata.TradingDayStart(marketdata.TradingDay(time.Now())) // a day starts at 08:00 UTC, as live
	m := market{now: start, spot: mk.Spot, dvol: mk.Dvol[len(mk.Dvol)-1][1]}
	s0 := m.spot
	flip0 := s0 * *flipRatio // MODEL: the flip starts this far from spot
	jumpRng := rand.New(rand.NewSource(7))
	jump, jumpUntil := 0.0, time.Time{} // MODEL: current flip jump and when it ends
	b := &book{appliedLimit: math.NaN(), closed: strategy.ClosedExpiries{}}
	for _, st := range pos.Strangles {
		s := &strangle{slot: slot{st.Slot.DTE, st.Slot.Delta}}
		for _, l := range st.Legs {
			p := &leg{ID: fmt.Sprintf("%s-%.0f", l.Expiry.Format("Jan02"), l.Strike), Underlying: underlying, Strike: l.Strike, Expiry: l.Expiry,
				OptionType: l.OptionType, Side: orders.DirectionSell, Qty: l.Qty, EntryPrice: l.Entry, PremiumReceived: l.Entry * l.Qty, MarkLive: true,
				UnderlyingPrice: m.spot} // the sale's spot is not in positions.json: today's stands in
			p.CurrentMid, p.CurrentGreeks.Delta = m.mark(p)
			if l.OptionType == "call" {
				s.call = p
			} else {
				s.put = p
			}
		}
		b.strangles = append(b.strangles, s)
	}
	for _, a := range acct.Snapshot.Assets {
		if a.Currency == underlying {
			b.mb0 = a.MarginBalance
			b.imScale, b.mmRatio = marginCalibration(a.IM, a.MM, rawIM(b.legs(), m))
		}
	}
	if *flat {
		b.strangles = nil
	}
	b.u0 = unrealised(b.legs())
	bookCallStrike := 0.0 // the captured book's nearest short call (0 = none): -shock ivjumprally reports whether spot passed it
	for _, l := range b.legs() {
		if l.OptionType == "call" && (bookCallStrike == 0 || l.Strike < bookCallStrike) {
			bookCallStrike = l.Strike
		}
	}

	dv := marketdata.NewDVOLTracker(252)
	for _, d := range mk.Dvol {
		dv.Record(time.UnixMilli(int64(d[0])), d[1]**volScale)
	}
	m.dvol *= *volScale
	if isIVJump { // its DVOL is % of the DVOL it starts from
		from, base := *calm+*warm, m.dvol
		if from > 0 {
			base = path[from-1].dvol
		}
		for i := from; i < len(path); i++ {
			path[i].dvol *= base / 100
		}
	}
	regimes, _ := history.OpenRegimes("")
	startRegime := "POSITIVE/PINNING" // MODEL: a confirmed regime at the start
	if *startNeg > 0 {
		startRegime = "NEGATIVE/ACCELERATION"
	}
	regimes.Record(start.AddDate(0, 0, -2).Add(12*time.Hour), startRegime)
	regimes.Record(start.AddDate(0, 0, -1).Add(12*time.Hour), startRegime)
	var closes []float64
	var dated []orders.DailyClose // the same closes with their days, for the bot's trend
	for _, c := range mk.Closes {
		closes = append(closes, c[1])
		dated = append(dated, orders.DailyClose{Date: time.UnixMilli(int64(c[0])).UTC().Truncate(24 * time.Hour), Close: c[1]})
	}
	policy := (&config.Config{}).RiskPolicy(true)
	if *bandsFlag != "" {
		var lo, mid, hi float64
		if n, _ := fmt.Sscanf(*bandsFlag, "%g,%g,%g", &lo, &mid, &hi); n != 3 {
			fmt.Fprintln(os.Stderr, "-bands wants three numbers: low,mid,high")
			os.Exit(2)
		}
		policy.Bands = []risk.Band{{MinIVPct: 70, MaxIMPct: hi}, {MinIVPct: 30, MaxIMPct: mid}, {MinIVPct: 0, MaxIMPct: lo}}
	}

	wingDeltaMax, wingNeedEM = *wingD, *wingEM
	mode := "TODAY'S BOT"
	if *condor {
		mode = "TODAY'S BOT + PROPOSED SQUEEZE CONDOR"
	}
	if *condor && *letWings {
		mode += " (wings kept, no stop)"
	}
	if *breach > 0 {
		mode += fmt.Sprintf(", defensive roll at |Δ| %.2f", *breach)
	}
	if !*quiet {
		fmt.Printf("### %s — %s, %d decisions/day\n\n", mode, *name, *steps)
		fmt.Println("| Day | Date | " + underlying + " | Δ | DVOL (pct) | Squeeze (low-band days · vol 7/20 · RV 10/20) | GEX live/conf | Limit | Entries | IM / MM % | Equity " + underlying + " | P&L USD | vs holding " + underlying + " / USD | Actions |")
		fmt.Println("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|")
	}
	eq0USD := b.mb0 * s0
	// Results are judged against simply holding the coin: in coin that is
	// equity − starting equity; in USD the same coin difference at today's
	// price (eq·S − eq0·S0 − eq0·(S − S0) = (eq − eq0)·S).
	worstUSD, worstDay, maxIM, maxMM := 0.0, "", 0.0, 0.0
	worstVsHold, worstVsDay := 0.0, ""
	sumAbsDelta, nDays := 0.0, 0 // book net delta at each day's end (coin)
	triggerDays := 0

	var actions []string
	act := func(f string, a ...any) { actions = append(actions, fmt.Sprintf(f, a...)) }
	dayStartSpot, prevDvol := m.spot, m.dvol
	worstMM, breaches, worstEq := 0.0, 0, 0.0
	stickyF, sheds, resells := 0.0, 0, 0
	lastAct, actRun, nonNegSince := strategy.GammaActionNone, 0, time.Time{}
	sumIM, nIM, nEntries := 0.0, 0, 0
	shared, held := 0, 0
	// The wick's bottom is on a decision (day 2, 21:00 UTC), so even coarse
	// steps see it; with -steps 1440 the bot sees it minute by minute.
	var wickBottom time.Time
	if *name == "flash" {
		if *wickDepth == 0 {
			*wickDepth = 40
			if underlying == "ETH" {
				*wickDepth = 80
			}
		}
		wickBottom = start.Add(time.Duration(*calm+*warm+1)*24*time.Hour + time.Duration(math.Round(21*float64(*steps)/24))*24*time.Hour/time.Duration(*steps))
	}
	// The implied-volatility jump (#1024) starts on a decision too (day 2,
	// 21:00 UTC with -steps 24 or finer; the nearest decision before it otherwise).
	var ivJump replay.IVJump
	if isIVJump {
		ivJump = replay.IVJump{Multiple: *ivJumpMult, Length: time.Duration(*ivJumpHours * float64(time.Hour)),
			Start: start.Add(time.Duration(*calm+*warm+1)*24*time.Hour + time.Duration(21**steps/24)*24*time.Hour/time.Duration(*steps))}
		if err := ivJump.Check(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	jumpOn, peakSpot := false, m.spot
	wickBase := 0.0 // spot before the wick at the last step (restored on the next)
	wickKept := false
	type spotAt struct {
		t time.Time
		s float64
	}
	var recent []spotAt     // spot over the last -velwindow minutes
	var lastShock time.Time // last -velguard trigger
	noiseRng := rand.New(rand.NewSource(11))
	bridge := 0.0 // -intranoise: log offset of spot from the path
	var sideBlockedAt = map[string]time.Time{}
	clearRun := map[string]int{}  // -biasrepair clear: decisions in a row the bias has not pointed at each side
	biasState := 0                // -biasenter/-biasexit: the bias on the last decision
	var biasFlips []flipAt        // -biasflipwindow: decisions' flips within the window
	sma9Side := 0                 // -sma9band: the side of SMA9 the last decision read the price on
	aboveRun, negReleases := 0, 0 // -negrelease: decisions in a row spot is above flip + buffer; decisions released
	for i := 0; i <= len(path)**steps; i++ {
		d := (i + *steps - 1) / *steps
		dayEnd := i%*steps == 0
		chg, regime, volRatio := 0.0, "POSITIVE/PINNING", 1.0
		if wickBase > 0 {
			m.spot, wickBase = wickBase, 0
		}
		if i > 0 {
			p := path[d-1]
			k := (i-1)%*steps + 1
			volRatio = p.volRatio
			m.spot /= math.Exp(bridge)
			m.spot *= math.Pow(1+p.ret/100, 1/float64(*steps))
			if *intraNoise > 0 { // Brownian bridge: 0 at each day's start and close
				left := float64(*steps - k)
				sd := *intraNoise * prevDvol / 100 / math.Sqrt(365) / math.Sqrt(float64(*steps))
				bridge = bridge*left/(left+1) + math.Sqrt(left/(left+1))*sd*noiseRng.NormFloat64()
				m.spot *= math.Exp(bridge)
			}
			m.dvol = prevDvol + (p.dvol-prevDvol)*float64(k)/float64(*steps)
			if dayEnd {
				prevDvol = p.dvol
			}
			if p.negative {
				regime = "NEGATIVE/ACCELERATION"
			}
			chg = (m.spot/dayStartSpot - 1) * 100
		}
		m.now = start.Add(time.Duration(i) * 24 * time.Hour / time.Duration(*steps))
		liquidityGap = 0
		if !wickBottom.IsZero() {
			dur := time.Duration(*wickMin * float64(time.Minute))
			if f := wickAt(m.now, wickBottom, dur); f > 0 {
				if m.now.After(wickBottom) { // the recovery stops at the kept part
					f = *wickKeep + (1-*wickKeep)*f
				}
				wickBase = m.spot
				m.spot *= 1 - *wickDepth/100*f
				m.dvol *= 1 + (*wickDvol-1)*f
				liquidityGap = *wickSpread * f
				act("FLASH WICK %.0f%% of the way down: spot %.0f (from %.0f), DVOL %.0f", f*100, m.spot, wickBase, m.dvol)
			} else if !wickKept && m.now.After(wickBottom) && *wickKeep > 0 {
				m.spot *= 1 - *wickDepth/100**wickKeep // the kept part of the drop stays
				wickKept = true
			}
		}
		priceJump = ivJump.PriceMultiple(m.now)
		if on := priceJump != 1; on != jumpOn {
			jumpOn = on
			if on {
				act("IV JUMP (MODEL): every option's price ×%.1f at the same delta for %g h", priceJump, ivJump.Length.Hours())
			} else {
				act("IV JUMP over: prices back to the model")
			}
		}
		peakSpot = math.Max(peakSpot, m.spot)
		if *velGuard > 0 { // PROPOSED: velocity guard on the index (uses the pre-move DVOL, as live)
			window := time.Duration(*velWindow * float64(time.Minute))
			for len(recent) > 0 && m.now.Sub(recent[0].t) > window {
				recent = recent[1:]
			}
			sd := prevDvol / math.Sqrt(365) / 100
			for _, p := range recent {
				if math.Abs(math.Log(m.spot/p.s)) >= *velGuard*sd {
					if lastShock.IsZero() || m.now.Sub(lastShock) > time.Duration(*velPause*float64(time.Minute)) {
						act("SHOCK: spot %.0f → %.0f within %.0f min (≥ %.1fσ)", p.s, m.spot, *velWindow, *velGuard)
					}
					lastShock = m.now
					break
				}
			}
			recent = append(recent, spotAt{m.now, m.spot})
		}
		inPause := !lastShock.IsZero() && m.now.Sub(lastShock) < time.Duration(*velPause*float64(time.Minute))
		shockFrozen := !lastShock.IsZero() && m.now.Sub(lastShock) < time.Duration(*shockFreeze*float64(time.Hour))
		if dayEnd {
			closes = append(closes, m.spot)
			dated = append(dated, orders.DailyClose{Date: marketdata.TradingDay(m.now.Add(-time.Nanosecond)), Close: m.spot})
		}
		dv.Record(m.now, m.dvol)
		regimes.Record(m.now, regime)
		flip := flip0 * math.Sqrt(m.spot/s0)
		if *flipJumps > 0 && i > 0 { // MODEL: the lowest-crossing flip jumps when open interest shifts
			if jump != 0 && !m.now.Before(jumpUntil) {
				jump = 0
			}
			if jump == 0 && jumpRng.Float64() < *flipJumps/float64(*steps) {
				jump = *jumpSize / 100
				if jumpRng.Float64() < 0.5 {
					jump = -jump
				}
				dur := 24 * time.Hour        // persists until the day's OI is rebuilt …
				if jumpRng.Float64() < 0.4 { // … or reverts within the hour
					dur = time.Duration(5+jumpRng.Intn(55)) * time.Minute
				}
				jumpUntil = m.now.Add(dur)
			}
			flip *= 1 + jump
		}
		if *stickyFlip {
			if i == 0 {
				stickyF = m.spot * (1 + *flipStart/100)
			} else {
				stickyF += (m.spot - stickyF) * (1 - math.Pow(0.5, 1/(4*float64(*steps)))) // half-life 4 days
			}
			flip = stickyF
			regime = "POSITIVE/PINNING"
			if m.spot < flip {
				regime = "NEGATIVE/ACCELERATION"
			}
			regimes.Record(m.now, regime)
		}
		for _, l := range b.legs() {
			l.CurrentMid, l.CurrentGreeks.Delta = m.mark(l)
		}

		// Margin policy, as live (daily closes, today excluded).
		ivCloses, ivToday := dv.Daily()
		today := marketdata.TradingDay(m.now)
		byDay := map[time.Time]*risk.Day{}
		get := func(t time.Time) *risk.Day {
			if byDay[t] == nil {
				byDay[t] = &risk.Day{Date: t}
			}
			return byDay[t]
		}
		for _, c := range ivCloses {
			if c.Day.Before(today) {
				x := get(c.Day)
				x.IVPct, x.IVKnown = c.Percentile, c.Known
			}
		}
		for _, r := range regimes.Daily() {
			if r.Day.Before(today) {
				x := get(r.Day)
				x.Negative, x.RegimeKnown = strings.HasPrefix(r.Regime, "NEGATIVE"), true
			}
		}
		var rd []risk.Day
		for _, x := range byDay {
			rd = append(rd, *x)
		}
		sort.Slice(rd, func(i, j int) bool { return rd[i].Date.Before(rd[j].Date) })
		st := risk.Evaluate(policy, rd, risk.Day{Date: today, IVPct: ivToday.Percentile, IVKnown: ivToday.Known,
			Negative: strings.HasPrefix(regime, "NEGATIVE"), RegimeKnown: true})

		// Squeeze trigger (PROPOSED): low band confirmed for ≥ squeezeDays
		// closes, volume and realised vol both falling.
		low := 0
		for i := len(ivCloses) - 1; i >= 0 && ivCloses[i].Day.Before(today); i-- {
			if !ivCloses[i].Known || ivCloses[i].Percentile >= 30 {
				break
			}
			low++
		}
		rvRatio := realisedVol(closes, 10) / realisedVol(closes, 20)
		squeezeOn := st.Band != nil && st.Band.MinIVPct == 0 && low >= squeezeDays && volRatio < 1 && rvRatio < 1
		if squeezeOn {
			triggerDays++
		}
		insts := chain(m)

		// PROPOSED: add wings to live strangles while the squeeze is on.
		if *condor && (squeezeOn || *always) {
			credit := 0.0
			for _, s := range b.strangles {
				for _, l := range []*leg{s.call, s.put} {
					if l != nil {
						credit += l.CurrentMid * l.Qty
					}
				}
			}
			var plan []func()
			cost := 0.0
			for _, s := range b.strangles {
				s := s
				for _, pair := range []struct {
					short *leg
					wing  **leg
				}{{s.call, &s.callWing}, {s.put, &s.putWing}} {
					if pair.short == nil || *pair.wing != nil || pair.short.DTEAt(m.now) <= rolloutDTE {
						continue
					}
					in, ok := wingStrike(pair.short, m, insts)
					if !ok {
						continue
					}
					w := newLeg(in.OptionType, in.Strike, in.Expiry, pair.short.Qty, orders.DirectionBuy, m)
					cost += w.PremiumReceived
					wp, l := pair.wing, w
					plan = append(plan, func() { *wp = l })
				}
			}
			switch {
			case len(plan) == 0:
			case cost <= wingBudgetFrac*credit:
				for _, f := range plan {
					f()
				}
				b.wingCost += cost
				for _, s := range b.strangles {
					for _, w := range []*leg{s.callWing, s.putWing} {
						if w != nil && w.EntryTime.Equal(m.now) {
							b.realised -= feePerBTC * w.Qty
							b.fees += feePerBTC * w.Qty
							b.wings++
							act("BUY wing %s", short(w))
						}
					}
				}
			default:
				act("wings skipped: cost %.4f > %.0f%% of credit %.4f", cost, wingBudgetFrac*100, credit)
			}
		}

		// GEX shedding (real rule). A shed short takes its wing with it.
		tr := trend(closes)
		if *botTrendFlag {
			price := closes[len(closes)-1]
			if *liveTrend {
				price = m.spot
			}
			tr, sma9Side = botTrend(dated, price, strategy.FlipBufferPct(*sma9Band, m.dvol), sma9Side)
		}
		// The buffer: the rule sees a flip lowered by flipbuf %, so a leg is
		// shed only when spot is that far below the real flip.
		buf := *flipBuf
		if *flipBufSD > 0 {
			buf = *flipBufSD * m.dvol / math.Sqrt(365)
		}
		gexAct := strategy.ResolveGammaAction(regime, true, m.spot, flip, tr, buf)
		if *direction != "sma" { // PROPOSED: the script's bias instead of the SMA trend
			biasFlips = append(biasFlips, flipAt{m.now, flip})
			for len(biasFlips) > 1 && !biasFlips[0].at.After(m.now.Add(-time.Duration(*biasFlipWindow*float64(time.Minute)))) {
				biasFlips = biasFlips[1:]
			}
			median := 0.0
			if *biasFlipWindow > 0 {
				median = medianFlip(biasFlips)
			}
			// PROPOSED hysteresis: on beyond -biasenter σ, off only inside -biasexit σ.
			stable := func(k float64) int { return strategy.StableBiasDir(regime, true, m.spot, flip, median, buf*k) }
			bias := biasState
			if biasState == 0 || stable(*biasExit) != biasState {
				bias = stable(*biasEnter)
			}
			biasState = bias
			if *direction == "bias" {
				gexAct = map[int]strategy.GammaAction{1: strategy.GammaActionCloseCalls, -1: strategy.GammaActionClosePuts, 0: strategy.GammaActionNone}[bias]
			}
			tr = bias // the regime-side block (trendBlocks) reads tr
			for typ, against := range map[string]int{"put": -1, "call": 1} {
				if bias != against {
					clearRun[typ]++
				} else {
					clearRun[typ] = 0
				}
			}
		}
		if gexAct != strategy.GammaActionNone && gexAct == lastAct {
			actRun++
		} else if gexAct != strategy.GammaActionNone {
			actRun = 1
		} else {
			actRun = 0
		}
		lastAct = gexAct
		// -negentry trend (the bot, regimeside.go): in a confirmed negative regime, no new
		// short on the side the trend runs toward.
		for _, typ := range []string{"put", "call"} {
			switch {
			case !st.RegimeNegative:
				delete(sideBlockedAt, typ)
			case (typ == "put" && tr < 0) || (typ == "call" && tr > 0):
				sideBlockedAt[typ] = m.now
			}
		}
		if m.spot > flip*(1+buf/100) {
			aboveRun++
		} else {
			aboveRun = 0
		}
		negReleased := strings.HasPrefix(*negRelease, "aboveflip") && st.RegimeNegative && aboveRun >= *negReleaseCross
		if negReleased {
			negReleases++
		}
		releases := func(typ string) bool { return negReleased && (*negRelease == "aboveflip" || typ == "put") }
		trendBlocks := func(typ string) bool {
			if *negEntry != "trend" || !st.RegimeNegative || releases(typ) {
				return false
			}
			at, ok := sideBlockedAt[typ]
			return ok && m.now.Sub(at) < time.Duration(*sideHold*float64(time.Hour))+time.Nanosecond
		}
		if strings.HasPrefix(regime, "NEGATIVE") {
			nonNegSince = time.Time{}
		} else if nonNegSince.IsZero() {
			nonNegSince = m.now
		}
		shedAct := gexAct
		if actRun < *shedPersist {
			shedAct = strategy.GammaActionNone // the signal has not held long enough
		}
		for _, s := range b.strangles {
			if *letWings && shedAct == strategy.GammaActionClosePuts && s.putWing != nil {
				continue // defined risk already
			}
			if *letWings && shedAct == strategy.GammaActionCloseCalls && s.callWing != nil {
				continue
			}
			if shedAct == strategy.GammaActionClosePuts && s.put != nil {
				markShed(s, "put", m.now)
				anchorShed(s, "put", flip, buf)
				sheds++
				act("GEX shed %s (%+.4f)", short(s.put), b.closeAll(s.put, m)+b.closeAll(s.putWing, m))
				b.gex++
			}
			if shedAct == strategy.GammaActionCloseCalls && s.call != nil {
				markShed(s, "call", m.now)
				anchorShed(s, "call", flip, buf)
				sheds++
				act("GEX shed %s (%+.4f)", short(s.call), b.closeAll(s.call, m)+b.closeAll(s.callWing, m))
				b.gex++
			}
		}
		b.prune()

		// Exit rules. With a wing (PROPOSED) the stop is judged on the spread:
		// spread loss ≥ stopMult × its net credit; the short-leg stop is off.
		capResting := false
		capLimit := func(l *leg) float64 { return *stopCap * l.PremiumReceived / l.Qty }
		for _, s := range b.strangles {
			if inPause { // PROPOSED: no market exits into a shock
				continue
			}
			for typ, o := range s.capped { // PROPOSED -stopcap: resting buy-backs
				l := map[string]*leg{"call": s.call, "put": s.put}[typ]
				if l == nil || l.Qty < 1e-9 {
					delete(s.capped, typ)
					continue
				}
				mid, _ := m.mark(l)
				per := l.PremiumReceived / l.Qty
				switch {
				case l.DTEAt(m.now) <= rolloutDTE,
					*stopCapWait > 0 && m.now.Sub(o.since) >= time.Duration(*stopCapWait*float64(time.Minute)),
					*stopCapLoss > 0 && mid >= *stopCapLoss*per:
					delete(s.capped, typ)
					name := short(l)
					act("CAPPED STOP to market %s (%+.4f)", name, b.closeAll(l, m))
				default:
					name := short(l)
					if pnl, ok := b.capLeg(s, l, o.limit, m); ok {
						act("CAPPED STOP filled %s (%+.4f)", name, pnl)
					}
				}
			}
			if len(s.capped) > 0 {
				capResting = true
			}
			for _, pair := range []struct {
				short *leg
				wing  *leg
			}{{s.call, s.callWing}, {s.put, s.putWing}} {
				l := pair.short
				if l == nil || l.Qty < 1e-9 {
					continue
				}
				if _, resting := s.capped[l.OptionType]; resting {
					continue
				}
				stop := stopMult
				if pair.wing != nil && *matched {
					w := pair.wing
					credit := l.PremiumReceived - w.PremiumReceived
					value := l.CurrentMid*l.Qty - w.CurrentMid*w.Qty
					maxLoss := math.Abs(w.Strike-l.Strike)/m.spot*l.Qty - credit
					dte := l.DTEAt(m.now)
					why := ""
					switch {
					case dte <= rolloutDTE:
						// the DTE roll below closes the whole structure
					case *spreadStop < 1 && maxLoss > 0 && value-credit >= *spreadStop*maxLoss:
						why = "SPREAD STOP"
						b.stops++
					case *spreadBreach && *breach > 0 && math.Abs(l.CurrentGreeks.Delta) >= *breach:
						why = "DELTA EXIT spread"
						breaches++
					case credit > 0 && credit-value >= roiTP*credit && dte >= 25:
						why = "spread take-profit"
					case math.Abs(l.CurrentGreeks.Delta) < drift && dte >= 25:
						why = "spread drift"
					}
					if why != "" {
						if why != "spread take-profit" && why != "spread drift" {
							if s.stopped == nil {
								s.stopped = map[string]time.Time{}
							}
							s.stopped[l.OptionType] = m.now
						}
						act("%s %s (%+.4f)", why, short(l), b.closeAll(l, m)+b.closeAll(w, m))
						b.rolls++
						continue
					}
					if dte > rolloutDTE {
						continue
					}
				}
				if pair.wing != nil {
					stop = 1e9
					credit := l.PremiumReceived - pair.wing.PremiumReceived
					value := l.CurrentMid*l.Qty - pair.wing.CurrentMid*pair.wing.Qty
					if !*letWings && credit > 0 && value-credit >= stopMult*credit {
						if s.stopped == nil {
							s.stopped = map[string]time.Time{}
						}
						s.stopped[l.OptionType] = m.now
						act("SPREAD STOP %s (%+.4f)", short(l), b.closeAll(l, m)+b.closeAll(pair.wing, m))
						b.stops++
						continue
					}
				}
				legDrift, legBreach := drift, *breach
				if *scaled {
					legDrift, legBreach = s.slot.delta*0.10/0.16, s.slot.delta*0.30/0.16
				}
				if pair.wing == nil { // the stop-loss study's rule (#1000); today = stopMult
					stop = replay.StopMultiple(stopVariant, l, s.slot.delta, stop, m.spot)
					if stop > stopMult && l.LossPct() >= stopMult && l.LossPct() < stop && !b.stopHeld[l.ID] {
						if b.stopHeld == nil {
							b.stopHeld = map[string]bool{}
						}
						b.stopHeld[l.ID] = true
						b.stopsHeld++
						act("STOP held (%s) %s: loss %.2f× Δ%.2f", stopVariant, short(l), l.LossPct(), l.CurrentGreeks.Delta)
					}
				}
				dec := strategy.EvaluateLeg(l, m.now, rolloutDTE, legDrift, roiTP, stop, legBreach, *closeOnlyDTE)
				if dec.Action != strategy.ActionStopLoss {
					delete(s.deferSince, l.OptionType) // the stop no longer applies
				}
				switch dec.Action {
				case strategy.ActionDeltaExit:
					if *stopCap > 0 && *stopCapDelta && pair.wing == nil {
						if s.stopped == nil {
							s.stopped = map[string]time.Time{}
						}
						s.stopped[l.OptionType] = m.now
						breaches++
						name, d := short(l), l.CurrentGreeks.Delta
						if pnl, ok := b.capLeg(s, l, capLimit(l), m); ok {
							act("DELTA exit %s Δ%.2f (%+.4f)", name, d, pnl)
							b.rolls++
						} else {
							act("DELTA exit %s Δ%.2f: capped buy-back resting at %.4f", short(l), l.CurrentGreeks.Delta, s.capped[l.OptionType].limit)
							capResting = true
						}
						continue
					}
					act("DELTA exit %s Δ%.2f (%+.4f)", short(l), l.CurrentGreeks.Delta, b.closeAll(l, m)+b.closeAll(pair.wing, m))
					b.rolls++
					breaches++
					if *breachHold { // like a stop: re-sold only once calm
						if s.stopped == nil {
							s.stopped = map[string]time.Time{}
						}
						s.stopped[l.OptionType] = m.now
					}
				case strategy.ActionStopLoss:
					if s.stopped == nil {
						s.stopped = map[string]time.Time{}
					}
					s.stopped[l.OptionType] = m.now
					b.stops++
					if stopSlip > 0 && pair.wing == nil { // the bot's spread guard
						since := s.deferSince[l.OptionType]
						if halfSpread(m.dvol) > stopSlip && (since.IsZero() || m.now.Sub(since) < time.Duration(*stopSlipWait*float64(time.Minute))) {
							if since.IsZero() {
								if s.deferSince == nil {
									s.deferSince = map[string]time.Time{}
								}
								s.deferSince[l.OptionType] = m.now
								act("STOP %s deferred: spread ±%.0f%%", short(l), halfSpread(m.dvol)*100)
							}
							b.stops--
							delete(s.stopped, l.OptionType)
							capResting = true
							break
						}
						delete(s.deferSince, l.OptionType)
					}
					if *stopCap > 0 && pair.wing == nil {
						name := short(l)
						if pnl, ok := b.capLeg(s, l, capLimit(l), m); ok {
							act("STOP %s (%+.4f)", name, pnl)
						} else {
							act("STOP %s: capped buy-back resting at %.4f", short(l), s.capped[l.OptionType].limit)
							capResting = true
						}
						break
					}
					if os.Getenv("STRESS_TRACE") != "" {
						mid, _ := m.mark(l)
						h := halfSpread(m.dvol)
						fmt.Fprintf(os.Stderr, "TRACE %s STOP at market %s spot %.0f premium %.4f mid %.4f bid %.4f ask %.4f spread ±%.0f%%\n", m.now.Format("15:04"), short(l), m.spot, l.PremiumReceived/l.Qty, mid, mid*(1-h), mid*(1+h), h*100)
					}
					act("STOP %s (%+.4f)", short(l), b.closeAll(l, m))
				case strategy.ActionRollNextMonth:
					pnl := 0.0
					for _, x := range s.all() {
						pnl += b.closeAll(x, m)
					}
					act("DTE roll %s expiry (%+.4f)", l.Expiry.Format("Jan02"), pnl)
					b.rolls++
				case strategy.ActionRollSameLeg:
					act("%s %s (%+.4f)", map[string]string{orders.TriggerRolloutDelta: "drift roll", orders.TriggerRolloutROI: "take-profit"}[dec.Reason], short(l), b.closeAll(l, m)+b.closeAll(pair.wing, m))
					b.rolls++
				case strategy.ActionClose: // under the close-only floor: no repair, the slot re-enters elsewhere (#753)
					if s.closeOnly == nil {
						s.closeOnly = map[string]bool{}
					}
					s.closeOnly[l.OptionType] = true
					b.closed.Hold(s.slot.dte, s.slot.delta, l.Expiry)
					act("%s %s close only (%+.4f)", map[string]string{orders.TriggerRolloutDelta: "drift", orders.TriggerRolloutROI: "take-profit"}[dec.Reason], short(l), b.closeAll(l, m)+b.closeAll(pair.wing, m))
					b.rolls++
					b.closeOnly++
				}
			}
		}
		b.prune()

		// Margin policy.
		u := b.usage(m)
		mmBreach := u.MMPct() >= st.MaxMMPct
		switch {
		case mmBreach && *stopSlipMM && halfSpread(m.dvol) > stopSlip:
			act("MM %.0f%%: cut waits for the spread", u.MMPct())
		case mmBreach:
			for _, l := range b.legs() {
				if l.Side == orders.DirectionBuy {
					continue
				}
				keep := strategy.MMKeepQty(l.Qty, lot, u.MMPct(), st.MaxMMPct)
				if l.Qty-keep > 1e-9 {
					act("MM cut %s→%.1f (%+.4f)", short(l), keep, b.trade(l, l.Qty-keep, m))
				}
			}
			b.prune()
		case !st.Frozen && st.CanRebalance && st.LimitIMPct != b.appliedLimit:
			if !math.IsNaN(b.appliedLimit) {
				act("limit %.0f%%→%.0f%%", b.appliedLimit, st.LimitIMPct)
			}
			b.appliedLimit = st.LimitIMPct
		}

		// Repair (real hold rule for stopped legs). PROPOSED: with the squeeze
		// on, a repaired short gets its wing too.
		if !mmBreach && !shockFrozen && !capResting {
			for _, s := range b.strangles {
				present, missing := s.call, "put"
				if s.call == nil {
					present, missing = s.put, "call"
				} else if s.put != nil {
					continue
				}
				if (missing == "put" && gexAct == strategy.GammaActionClosePuts) || (missing == "call" && gexAct == strategy.GammaActionCloseCalls) {
					continue
				}
				if s.closeOnly[missing] {
					continue // closed under the close-only floor: not re-sold on this expiry (#753)
				}
				if trendBlocks(missing) {
					continue
				}
				shedAt, wasShed := s.shed[missing]
				if wasShed && m.now.Sub(shedAt) < time.Duration(*shedHold*float64(time.Hour)) {
					continue // re-sell hold after a GEX shed
				}
				if wasShed && *direction == "bias" && *biasRepair == "clear" {
					if m.now.Sub(shedAt) < time.Duration(*biasCooldown*float64(time.Hour)) || clearRun[missing] < *shedCrossSteps {
						continue // cooldown, then the bias must have left this side
					}
				} else if wasShed && !shedRepairAllowed(*shedRepair, s, missing, m, flip, buf, shedAt,
					time.Duration(*shedCooldown*float64(time.Minute)), *shedCrossSteps,
					time.Duration(*shedRelease*float64(time.Hour)), nonNegSince, *direction == "bias") {
					continue
				}
				if wasShed {
					delete(s.shed, missing)
					resells++
				}
				if present.DTEAt(m.now) <= rolloutDTE {
					continue
				}
				if at, ok := s.stopped[missing]; ok {
					rst := st
					if releases(missing) {
						rst.RegimeNegative = false // -negrelease: only the regime part of the hold is lifted
					}
					if strategy.RepairBlockReason(at, m.now, cooldown, rst) != "" {
						continue
					}
					delete(s.stopped, missing)
				}
				in, err := strategy.SelectStrike(insts, present.Expiry, missing, s.slot.delta, 0.03, config.FixedStrikeIVMaxRatio)
				if err != nil || in.Mid < minPre {
					continue
				}
				l := newLeg(missing, in.Strike, in.Expiry, present.Qty, orders.DirectionSell, m)
				b.realised -= feePerBTC * l.Qty
				b.fees += feePerBTC * l.Qty
				desc := "repair: sell " + short(l)
				if missing == "put" {
					s.put = l
				} else {
					s.call = l
				}
				if *condor && (squeezeOn || *always) {
					if w, ok := wingStrike(l, m, insts); ok {
						wl := newLeg(missing, w.Strike, w.Expiry, l.Qty, orders.DirectionBuy, m)
						if missing == "put" {
							s.putWing = wl
						} else {
							s.callWing = wl
						}
						b.wingCost += wl.PremiumReceived
						b.wings++
						desc += " + wing " + short(wl)
					}
				}
				act("%s", desc)
			}
		}

		// Entries (frozen → none); PROPOSED: open as condors while the squeeze is on.
		entries := "open"
		switch {
		case st.Frozen:
			entries = "FROZEN"
		case shockFrozen:
			entries = "SHOCK"
		case capResting:
			entries = "CAPPED STOP"
		case *negEntry == "block" && st.RegimeNegative:
			entries = "NEG REGIME"
		case mmBreach:
			entries = "MM breach"
		default:
			occupied := map[slot]bool{}
			for _, s := range b.strangles {
				occupied[s.slot] = true
			}
			vacant := 0
			for _, sl := range slots {
				if !occupied[sl] {
					vacant++
				}
			}
			for _, sl := range slots {
				if occupied[sl] {
					continue
				}
				u := b.usage(m)
				share := strategy.EntryShare(u.Headroom(st.LimitIMPct), strategy.SlotShare(st.LimitIMPct, u.MarginBalance, len(slots)), vacant)
				b.closed.Prune(m.now)
				lowRoll := rolloutDTE
				if *closeOnlyEntry == "floor" && b.closed.HasAny(sl.dte, sl.delta) {
					lowRoll = max(rolloutDTE, *closeOnlyDTE-1) // the window starts at the floor
				}
				exp, ok := strategy.SelectExpiry(insts, m.now, sl.dte, 10, lowRoll)
				heldClosed := *closeOnlyEntry != "floor" // with floor, the window alone guards the re-entry
				if *distinct == "off" && ok && heldClosed && b.closed.Held(sl.dte, sl.delta, exp) {
					ok = false // the slot's close-only expiry: wait (#753)
				}
				if *distinct != "off" {
					held := map[time.Time]bool{}
					for _, o := range b.strangles {
						for _, l := range []*leg{o.call, o.put} {
							if l != nil {
								held[l.Expiry] = true
							}
						}
					}
					if heldClosed {
						held = b.closed.WithHeld(held, insts, sl.dte, sl.delta) // the slot's close-only expiries (#753)
					}
					if ok && held[exp] {
						alt, found := time.Time{}, false
						if *distinct != "wait" { // the nearest later free expiry, up to -stretch × the target DTE (the bot: 1.5)
							lo, _ := marketdata.ExpiryWindow(sl.dte, 10, lowRoll)
							alt, found = marketdata.NearestExpiry(insts, m.now, lo, marketdata.StretchHi(sl.dte, 10, *stretch), held)
						}
						switch {
						case found:
							exp = alt
						case *distinct == "farther-share":
							// keep the shared expiry
						default:
							ok = false // wait for a free expiry
						}
					}
				}
				if !ok || share <= 0 {
					continue
				}
				ci, e1 := strategy.SelectStrike(insts, exp, "call", sl.delta, 0.03, config.FixedStrikeIVMaxRatio)
				pi, e2 := strategy.SelectStrike(insts, exp, "put", sl.delta, 0.03, config.FixedStrikeIVMaxRatio)
				if *pairStrikes {
					ci, pi, e1 = strategy.SelectStrikePair(insts, exp, sl.delta, 0.03, config.FixedStrikeIVMaxRatio)
				}
				if e1 != nil || e2 != nil || ci.Mid < minPre || pi.Mid < minPre {
					continue
				}
				s := &strangle{slot: sl}
				if gexAct != strategy.GammaActionCloseCalls && !trendBlocks("call") {
					s.call = newLeg("call", ci.Strike, exp, lot, orders.DirectionSell, m)
				}
				if gexAct != strategy.GammaActionClosePuts && !trendBlocks("put") {
					s.put = newLeg("put", pi.Strike, exp, lot, orders.DirectionSell, m)
				}
				if s.call == nil && s.put == nil {
					continue
				}
				if *condor && (squeezeOn || *always) {
					for _, pair := range []struct {
						short *leg
						wing  **leg
					}{{s.call, &s.callWing}, {s.put, &s.putWing}} {
						if pair.short == nil {
							continue
						}
						if w, ok := wingStrike(pair.short, m, insts); ok {
							*pair.wing = newLeg(w.OptionType, w.Strike, w.Expiry, lot, orders.DirectionBuy, m)
						}
					}
				}
				cw, pw := s.callWing, s.putWing
				if *sizeAsStrangle {
					s.callWing, s.putWing = nil, nil
				}
				b.strangles = append(b.strangles, s)
				perLot := b.usage(m).IM - u.IM
				lots := strategy.EntryLots(share, perLot)
				alone := rawIM(s.all(), m) * b.imScale
				s.callWing, s.putWing = cw, pw
				normal := strategy.TargetLots(strategy.SlotShare(st.LimitIMPct, u.MarginBalance, len(slots)), alone)
				if capped, bound := strategy.CapLots(lots, normal, *capMult); bound {
					act("size cap: %d → %d lots (normal %d)", lots, capped, normal)
					lots = capped
				}
				if lots < 1 {
					b.strangles = b.strangles[:len(b.strangles)-1]
					continue
				}
				// Like the live sizeEntry: confirm the post-trade IM/MM fit the
				// limits at the final size, shrinking up to three times.
				fits := false
				for attempt := 0; attempt < 3 && lots >= 1; attempt++ {
					for _, l := range s.all() {
						l.Qty = float64(lots) * lot
					}
					post := b.usage(m)
					if risk.Fits(post, st.LimitIMPct, st.MaxMMPct) {
						fits = true
						break
					}
					over := math.Max(post.IMPct()/st.LimitIMPct, post.MMPct()/st.MaxMMPct)
					lots = min(lots-1, int(math.Floor(float64(lots)/over)))
				}
				if !fits {
					b.strangles = b.strangles[:len(b.strangles)-1]
					continue
				}
				var names []string
				for _, l := range s.all() {
					l.Qty = float64(lots) * lot
					l.PremiumReceived = l.EntryPrice * l.Qty
					b.realised -= feePerBTC * l.Qty
					b.fees += feePerBTC * l.Qty
					if l.Side == orders.DirectionBuy {
						b.wingCost += l.PremiumReceived
						b.wings++
					}
					names = append(names, short(l))
				}
				kind := "strangle"
				if s.callWing != nil || s.putWing != nil {
					kind = "CONDOR"
				}
				act("entry %dd %s: %s", sl.dte, kind, strings.Join(names, " + "))
				nEntries++
			}
		}

		u = b.usage(m)
		maxIM = math.Max(maxIM, u.IMPct())
		maxMM = math.Max(maxMM, u.MMPct())
		worstEq = math.Min(worstEq, (u.MarginBalance/b.mb0-1)*100)
		sumIM += u.IMPct()
		nIM++
		cnt := map[time.Time]int{}
		for _, o := range b.strangles {
			if l := o.call; l != nil {
				cnt[l.Expiry]++
			} else if l := o.put; l != nil {
				cnt[l.Expiry]++
			}
		}
		for _, c := range cnt {
			if c > 1 {
				shared += c
			}
		}
		held += len(b.strangles)
		worstMM = math.Max(worstMM, u.MMPct())
		if !dayEnd {
			continue
		}
		dayStartSpot = m.spot
		eq := u.MarginBalance
		pnl := eq*m.spot - eq0USD
		if pnl < worstUSD {
			worstUSD, worstDay = pnl, m.now.Format("Jan 2")
		}
		vsHold := (eq - b.mb0) * m.spot
		netDelta := 0.0
		for _, l := range b.legs() {
			netDelta += sign(l) * l.CurrentGreeks.Delta * l.Qty
		}
		sumAbsDelta += math.Abs(netDelta)
		nDays++
		if vsHold < worstVsHold {
			worstVsHold, worstVsDay = vsHold, m.now.Format("Jan 2")
		}
		if len(actions) == 0 {
			actions = []string{"—"}
		}
		gexCell := map[bool]string{true: "NEG", false: "POS"}[strings.HasPrefix(regime, "NEGATIVE")] + "/" + map[bool]string{true: "NEG", false: "POS"}[st.RegimeNegative]
		sq := fmt.Sprintf("%d · %.2f · %.2f", low, volRatio, rvRatio)
		if squeezeOn {
			sq += " **ON**"
		}
		if *quiet {
			actions = nil
		}
		if !*quiet {
			fmt.Printf("| %d | %s | %.0f | %+.1f%% | %.0f (%.0f) | %s | %s | %.0f%% | %s | %.1f / %.1f | %.4f | %+.0f | %+.4f / %+.0f | %s |\n",
				d, m.now.Format("Jan 2"), m.spot, chg, m.dvol, ivToday.Percentile, sq, gexCell, st.LimitIMPct, entries,
				u.IMPct(), u.MMPct(), eq, pnl, eq-b.mb0, vsHold, strings.Join(actions, "; "))
			actions = nil
		}
	}
	eq := b.marginBalance()
	if *breachHold {
		*name += "+hold"
	}
	// cmd/evidence reads this line (evidence.ParseStressResult): keep the fields in order.
	fmt.Printf("RESULT\t%s\t%.2f\t%.4f\t%.2f\t%.0f\t%.0f\t%d\t%d\t%d\t%.4f\t%.1f\t%.2f\t%d\t%.4f\t%d\t%.4f\t%.0f\n", *name, *breach, eq, (eq/b.mb0-1)*100,
		eq*m.spot-eq0USD, b.mb0*(m.spot-s0), b.stops, breaches, b.rolls, b.realised, worstMM, worstEq, b.wings, b.wingCost, triggerDays,
		eq-b.mb0, (eq-b.mb0)*m.spot)
	fmt.Printf("DTE\t%.2f\t%.4f\t%d\t%.1f\t%.1f\t%.2f\t%d\t%d\t%d\n", (eq/b.mb0-1)*100, b.fees, nEntries, sumIM/float64(max(nIM, 1)),
		100*float64(shared)/float64(max(held, 1)), float64(held)/float64(max(nIM, 1)), sheds, resells, negReleases)
	u := underlying
	usd0, usd1, hold1 := eq0USD, eq*m.spot, b.mb0*m.spot
	fmt.Printf("\n**%s, %s:** **vs holding the coin: %+.4f %s · $%+.0f** (worst %s $%+.0f) · %s: %.4f → %.4f (%+.1f%%) · USD: $%.0f → $%.0f (%+.1f%%), holding → $%.0f (%+.1f%%) · %s %.0f → %.0f (%+.1f%%) · realised %+.4f %s net (fees paid %.4f) · wings bought %d (cost %.4f %s) · stops %d · GEX sheds %d · rolls %d · avg |net Δ| %.2f %s · max IM %.1f%% · max MM %.1f%% · worst day $%+.0f on %s · squeeze trigger on %d days · close-only exits %d · delta exits %d · stop rule %s, stops held %d\n",
		mode, *name, eq-b.mb0, u, (eq-b.mb0)*m.spot, worstVsDay, worstVsHold,
		u, b.mb0, eq, (eq/b.mb0-1)*100, usd0, usd1, (usd1/usd0-1)*100, hold1, (hold1/usd0-1)*100,
		u, s0, m.spot, (m.spot/s0-1)*100,
		b.realised, u, b.fees, b.wings, b.wingCost, u, b.stops, b.gex, b.rolls, sumAbsDelta/float64(max(nDays, 1)), u, maxIM, maxMM, worstUSD, worstDay, triggerDays, b.closeOnly, breaches, stopVariant, b.stopsHeld)
	if ivJump.Multiple > 0 { // #1024: the spike and whether spot reached the captured book's calls
		fmt.Printf("IVJUMP\t%.2f\t%.1f\t%.0f\t%.0f\t%s\n", ivJump.Multiple, ivJump.Length.Hours(), peakSpot, bookCallStrike, map[bool]string{true: "through", false: "below"}[bookCallStrike > 0 && peakSpot > bookCallStrike])
	}
}

type flipAt struct {
	at   time.Time
	flip float64
}

func medianFlip(fs []flipAt) float64 {
	if len(fs) == 0 {
		return 0
	}
	v := make([]float64, len(fs))
	for i, f := range fs {
		v[i] = f.flip
	}
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}
