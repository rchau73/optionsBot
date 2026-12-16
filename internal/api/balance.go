package api

import (
	"math"
	"sort"
	"time"

	"optionsbot/internal/account"
	"optionsbot/internal/history"
	"optionsbot/internal/strategy"
)

// The account balance in coin (/api/balance, #1082): what the account is
// worth now in its settlement currency (Deribit's equity: cash plus the
// options and the hedge at market) and whether it is growing — today, the last
// 7 days, this month, since the first recorded balance — with deposits,
// withdrawals and transfers taken out, so money moved in is never shown as a
// gain. Every figure is Deribit's or the P&L history's; nothing is modelled.

// Balance is the /api/balance payload. Amounts are in Unit.
type Balance struct {
	AsOf  time.Time `json:"as_of"`
	Unit  string    `json:"unit"`
	Known bool      `json:"known"` // false: no balance read yet (Reason says why)
	// Reason says why Known is false.
	Reason string `json:"reason,omitempty"`

	Now    *float64  `json:"now"`    // equity now
	NowAt  time.Time `json:"now_at"` // when it was read
	Source string    `json:"source"` // account (the live poll) | history (its last line)
	// Cash is Deribit's balance (settled cash), Open the rest of the equity:
	// the options and the hedge at market. Null when only history is known.
	Cash *float64 `json:"cash"`
	Open *float64 `json:"open"`
	// ToCollect is the premium left in the short options held: what the
	// account still gains if every one expires worthless. Not a forecast.
	ToCollect float64  `json:"to_collect"`
	Spot      float64  `json:"spot"`
	NowUSD    *float64 `json:"now_usd"`

	Start   *time.Time      `json:"start"` // the first recorded balance
	Changes []BalanceChange `json:"changes"`
	Series  []BalancePoint  `json:"series"` // one point per UTC day (its last reading), then now
	Months  []BalanceMonth  `json:"months"`

	Transfers      []account.Transfer `json:"transfers"` // since Start
	TransfersKnown bool               `json:"transfers_known"`
	TransfersError string             `json:"transfers_error,omitempty"`

	// ExchangeLogUntil is the last day read from the exchange's transaction
	// log (#1085): the readings up to it are the cash balance after each
	// day's last line, not the equity. Null when nothing was backfilled.
	ExchangeLogUntil *time.Time `json:"exchange_log_until"`
}

// BalanceChange is the change of the balance since a period's start, net of
// the transfers in that time.
type BalanceChange struct {
	Key       string    `json:"key"`  // today | week | month | start
	From      time.Time `json:"from"` // the reading it is measured from
	Base      float64   `json:"base"`
	Change    float64   `json:"change"`
	Pct       *float64  `json:"pct"`
	Transfers float64   `json:"transfers"` // moved in (+) or out (−) since From, not in Change
	// Partial: the history starts after the period's start, so the change
	// covers less than the period (From says from when).
	Partial bool `json:"partial"`
}

// BalancePoint is the balance at one moment.
type BalancePoint struct {
	T       time.Time `json:"t"`
	Balance float64   `json:"balance"`
}

// BalanceMonth is one UTC month's change net of its transfers.
type BalanceMonth struct {
	Month     string  `json:"month"` // 2026-12
	Change    float64 `json:"change"`
	Transfers float64 `json:"transfers"`
	Partial   bool    `json:"partial"` // starts after the month's start, or the month is not over
}

// BalanceInput is what BuildBalance reads.
type BalanceInput struct {
	Unit   string
	Points []history.Point
	// Backfilled are the daily cash balances read from the transaction log
	// (history.Backfill, #1085); only the days before the history's first
	// balance are used, so a day the history covers is never counted twice.
	Backfilled []history.Point
	Asset      *account.Asset // the live poll's asset for Unit; nil when unknown
	AssetAt    time.Time
	Transfers  account.TransferStatus
	ToCollect  float64
	Spot       float64
	USDPer     float64 // dollars per unit (spot for a coin, 1 for USDC)
}

// BalanceOfView is the premium left in the short options of v, in its
// settlement currency.
func BalanceOfView(v strategy.View) float64 {
	sum := 0.0
	for _, s := range v.Strangles {
		for _, l := range s.Legs {
			if l.Side == "buy" || l.Mark <= 0 {
				continue
			}
			sum += l.Mark * l.Qty
		}
	}
	return sum
}

// balanceOf is a history point's balance in unit: Deribit's equity, else
// its margin balance; false when the point holds neither or another unit.
func balanceOf(p history.Point, unit string) (float64, bool) {
	if p.Unit != "" && p.Unit != unit {
		return 0, false
	}
	switch {
	case p.Equity != nil && *p.Equity > 0:
		return *p.Equity, true
	case p.MarginBalance != nil && *p.MarginBalance > 0:
		return *p.MarginBalance, true
	case p.Backfilled && p.Cash != nil && *p.Cash > 0:
		return *p.Cash, true
	}
	return 0, false
}

// BuildBalance is the /api/balance payload at now. Pure.
func BuildBalance(in BalanceInput, now time.Time) Balance {
	now = now.UTC()
	b := Balance{AsOf: now, Unit: in.Unit, ToCollect: in.ToCollect, Spot: in.Spot,
		Changes: []BalanceChange{}, Series: []BalancePoint{}, Months: []BalanceMonth{}, Transfers: []account.Transfer{},
		TransfersKnown: in.Transfers.Known, TransfersError: in.Transfers.Error}

	var pts []BalancePoint
	for _, p := range in.Points {
		if v, ok := balanceOf(p, in.Unit); ok && !p.T.After(now) {
			pts = append(pts, BalancePoint{T: p.T.UTC(), Balance: v})
		}
	}
	pts, b.ExchangeLogUntil = withBackfill(pts, in.Backfilled, in.Unit, now)
	switch {
	case in.Asset != nil && in.Asset.Equity > 0:
		eq, cash := in.Asset.Equity, in.Asset.Balance
		open := eq - cash
		b.Now, b.Cash, b.Open, b.NowAt, b.Source = &eq, &cash, &open, in.AssetAt.UTC(), "account"
	case len(pts) > 0:
		last := pts[len(pts)-1]
		b.Now, b.NowAt, b.Source = &last.Balance, last.T, "history"
	default:
		b.Reason = "no balance read yet: the account has not answered and the history holds no balance"
		return b
	}
	b.Known = true
	if in.USDPer > 0 {
		usd := *b.Now * in.USDPer
		b.NowUSD = &usd
	}
	cur := BalancePoint{T: b.NowAt, Balance: *b.Now}
	if len(pts) == 0 || cur.T.Before(pts[0].T) {
		cur.T = now
	}
	if len(pts) == 0 || pts[len(pts)-1].T.Before(cur.T) {
		pts = append(pts, cur)
	} else {
		pts[len(pts)-1].Balance = cur.Balance // the live reading wins over an equal-time line
	}
	start := pts[0].T
	b.Start = &start
	for _, t := range in.Transfers.Transfers {
		if t.At.After(start) && !t.At.After(now) {
			b.Transfers = append(b.Transfers, t)
		}
	}

	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, p := range []struct {
		key  string
		from time.Time
	}{{"today", day}, {"week", now.Add(-7 * 24 * time.Hour)}, {"month", month}, {"start", start}} {
		base, partial := balanceAt(pts, p.from)
		c := BalanceChange{Key: p.key, From: base.T, Base: base.Balance, Partial: partial && p.key != "start"}
		c.Transfers = transfersIn(b.Transfers, base.T, cur.T)
		c.Change = cur.Balance - base.Balance - c.Transfers
		c.Pct = growthPct(c.Change, base, cur.T, b.Transfers)
		b.Changes = append(b.Changes, c)
	}

	b.Series = dailySeries(pts)
	for m := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(now); m = m.AddDate(0, 1, 0) {
		next := m.AddDate(0, 1, 0)
		base, partial := balanceAt(pts, m)
		end := cur
		if next.Before(cur.T) {
			end, _ = balanceAt(pts, next)
		}
		tr := transfersIn(b.Transfers, base.T, end.T)
		b.Months = append(b.Months, BalanceMonth{Month: m.Format("2006-01"), Change: end.Balance - base.Balance - tr, Transfers: tr,
			Partial: partial || !next.Before(now)})
	}
	return b
}

// withBackfill puts the backfilled readings of the UTC days before the
// history's first reading (every day before now when it has none) in front of
// pts, and returns the last backfilled reading's time (nil when none is used).
func withBackfill(pts []BalancePoint, backfilled []history.Point, unit string, now time.Time) ([]BalancePoint, *time.Time) {
	end := now
	if len(pts) > 0 {
		end = pts[0].T
	}
	end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	var before []BalancePoint
	for _, p := range backfilled {
		if v, ok := balanceOf(p, unit); ok && p.Backfilled && p.T.Before(end) {
			before = append(before, BalancePoint{T: p.T.UTC(), Balance: v})
		}
	}
	if len(before) == 0 {
		return pts, nil
	}
	sort.SliceStable(before, func(i, j int) bool { return before[i].T.Before(before[j].T) })
	until := before[len(before)-1].T
	return append(before, pts...), &until
}

// growthPct is change as a percentage of the money in the account over the
// period from base to end (Modified Dietz, #1087): the starting balance plus
// each transfer weighted by the share of the period it was in the account, so
// a deposit counts only for the time it could earn. Nil when that capital is
// under 1 % of the money put in (base plus deposits) — everything withdrawn,
// where any figure would be noise — or the period has no length with
// transfers in it.
func growthPct(change float64, base BalancePoint, end time.Time, list []account.Transfer) *float64 {
	capital, putIn := base.Balance, base.Balance
	span := end.Sub(base.T)
	for _, t := range list {
		if !t.At.After(base.T) || t.At.After(end) {
			continue
		}
		if span <= 0 {
			return nil
		}
		capital += t.Amount * float64(end.Sub(t.At)) / float64(span)
		putIn += math.Max(t.Amount, 0)
	}
	if capital <= 0 || capital < putIn/100 {
		return nil
	}
	pct := round2(change / capital * 100)
	return &pct
}

// balanceAt is the last reading at or before t; when the history starts after
// t, its first reading, partial.
func balanceAt(pts []BalancePoint, t time.Time) (BalancePoint, bool) {
	at := -1
	for i, p := range pts {
		if p.T.After(t) {
			break
		}
		at = i
	}
	if at < 0 {
		return pts[0], true
	}
	return pts[at], false
}

// transfersIn sums the transfers after from and at or before to.
func transfersIn(list []account.Transfer, from, to time.Time) float64 {
	sum := 0.0
	for _, t := range list {
		if t.At.After(from) && !t.At.After(to) {
			sum += t.Amount
		}
	}
	return sum
}

// dailySeries keeps each UTC day's last reading.
func dailySeries(pts []BalancePoint) []BalancePoint {
	out := []BalancePoint{}
	for i, p := range pts {
		if i+1 < len(pts) && sameUTCDay(p.T, pts[i+1].T) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func sameUTCDay(a, b time.Time) bool {
	ay, am, ad := a.UTC().Date()
	by, bm, bd := b.UTC().Date()
	return ay == by && am == bm && ad == bd
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
