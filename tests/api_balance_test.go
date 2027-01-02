package tests

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"optionsbot/internal/account"
	"optionsbot/internal/api"
	"optionsbot/internal/exchange/deribit"
	"optionsbot/internal/history"
	"optionsbot/internal/strategy"
)

// The account balance in coin (#1082): /api/balance's figures from the
// account poll, the P&L history and the transfer log.

func balPoint(t time.Time, equity float64) history.Point {
	e := equity
	return history.Point{T: t, Equity: &e, Unit: "BTC"}
}

func balNear(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func changeOf(t *testing.T, b api.Balance, key string) api.BalanceChange {
	t.Helper()
	for _, c := range b.Changes {
		if c.Key == key {
			return c
		}
	}
	t.Fatalf("no %s change in %+v", key, b.Changes)
	return api.BalanceChange{}
}

func TestBalance_ChangesNetOfTransfers(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	pts := []history.Point{
		balPoint(time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC), 0.70),
		balPoint(time.Date(2026, 10, 31, 23, 0, 0, 0, time.UTC), 0.72),
		balPoint(time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC), 0.73),
		balPoint(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), 0.935),
		balPoint(time.Date(2026, 12, 14, 23, 0, 0, 0, time.UTC), 0.938),
		balPoint(time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC), 0.939),
	}
	asset := &account.Asset{Currency: "BTC", Balance: 0.93, Equity: 0.94}
	tr := account.TransferStatus{Known: true, Transfers: []account.Transfer{{At: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Amount: 0.2, Kind: "deposit"}}}
	b := api.BuildBalance(api.BalanceInput{Unit: "BTC", Points: pts, Asset: asset, AssetAt: now, Transfers: tr, ToCollect: 0.006, Spot: 90000, USDPer: 90000}, now)

	if !b.Known || b.Source != "account" || !balNear(*b.Now, 0.94) || !balNear(*b.Cash, 0.93) || !balNear(*b.Open, 0.01) {
		t.Fatalf("now/cash/open = %+v", b)
	}
	if !balNear(*b.NowUSD, 0.94*90000) || b.ToCollect != 0.006 {
		t.Errorf("usd %v, to collect %v", *b.NowUSD, b.ToCollect)
	}
	today := changeOf(t, b, "today")
	if !balNear(today.Base, 0.938) || !balNear(today.Change, 0.002) || today.Transfers != 0 || today.Partial {
		t.Errorf("today = %+v", today)
	}
	// The month: from Nov 30's 0.73 to 0.94, of which 0.2 deposited → +0.01;
	// the deposit counts for 306 of the period's 355 hours (#1087):
	// 0.01 ÷ (0.73 + 0.2 × 306/355) = 1.11 %.
	month := changeOf(t, b, "month")
	if !balNear(month.Change, 0.01) || !balNear(month.Transfers, 0.2) || month.Pct == nil || *month.Pct != 1.11 {
		t.Errorf("month = %+v", month)
	}
	start := changeOf(t, b, "start")
	if !balNear(start.Change, 0.04) || start.Partial || !start.From.Equal(pts[0].T) {
		t.Errorf("start = %+v", start)
	}
	if len(b.Transfers) != 1 || !b.TransfersKnown {
		t.Errorf("transfers = %+v", b.Transfers)
	}
	// Months: Oct +0.02 (partial: history began Oct 1 12:00), Nov +0.01, Dec +0.01 net (not over).
	if len(b.Months) != 3 {
		t.Fatalf("months = %+v", b.Months)
	}
	want := []struct {
		m       string
		change  float64
		partial bool
	}{{"2026-10", 0.02, true}, {"2026-11", 0.01, false}, {"2026-12", 0.01, true}}
	for i, w := range want {
		got := b.Months[i]
		if got.Month != w.m || !balNear(got.Change, w.change) || got.Partial != w.partial {
			t.Errorf("month %d = %+v, want %+v", i, got, w)
		}
	}
	// One point per UTC day, the live reading last.
	last := b.Series[len(b.Series)-1]
	if len(b.Series) != 6 || !balNear(last.Balance, 0.94) || !last.T.Equal(now) {
		t.Errorf("series = %+v", b.Series)
	}
}

// A deposit after the start must not inflate the percentage (#1087): the gain
// is divided by the money that was in the account, each transfer weighted by
// the share of the period it was there (Modified Dietz).
func TestBalance_PercentWeightsDepositsByTimeInTheAccount(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start.Add(28 * 24 * time.Hour)
	pts := []history.Point{balPoint(start, 0.10), balPoint(start.Add(20*24*time.Hour), 1.00)}
	asset := &account.Asset{Currency: "BTC", Balance: 1.01, Equity: 1.01}
	at := func(days int, amount float64) account.TransferStatus {
		return account.TransferStatus{Known: true, Transfers: []account.Transfer{{At: start.Add(time.Duration(days) * 24 * time.Hour), Amount: amount, Kind: "deposit"}}}
	}
	pctOf := func(tr account.TransferStatus, equity float64) *float64 {
		a := *asset
		a.Equity, a.Balance = equity, equity
		b := api.BuildBalance(api.BalanceInput{Unit: "BTC", Points: pts, Asset: &a, AssetAt: now, Transfers: tr}, now)
		return changeOf(t, b, "start").Pct
	}
	// 0.10 BTC, 0.90 deposited half-way, 0.01 earned: 0.01 ÷ (0.10 + 0.90 × ½) = 1.82 %, not 10 %.
	if p := pctOf(at(14, 0.90), 1.01); p == nil || *p != 1.82 {
		t.Errorf("deposit half-way: pct %v, want 1.82", p)
	}
	// A deposit on the last day barely counts: 0.01 ÷ (0.10 + 0.90 × 1/28) = 7.57 %.
	if p := pctOf(at(27, 0.90), 1.01); p == nil || *p != 7.57 {
		t.Errorf("deposit on the last day: pct %v, want 7.57", *p)
	}
	// One just after the first reading counts almost fully: 0.01 ÷ ~1.00 ≈ 1 %.
	early := account.TransferStatus{Known: true, Transfers: []account.Transfer{{At: start.Add(time.Minute), Amount: 0.90, Kind: "deposit"}}}
	if p := pctOf(early, 1.01); p == nil || *p != 1.0 {
		t.Errorf("deposit at the start: pct %v, want 1", p)
	}
	// Everything withdrawn just after the start: no capital to measure on, so no percentage.
	gone := account.TransferStatus{Known: true, Transfers: []account.Transfer{{At: start.Add(time.Minute), Amount: -0.10, Kind: "withdrawal"}}}
	if p := pctOf(gone, 0.0001); p != nil {
		t.Errorf("all withdrawn: pct %v, want none", *p)
	}
	// No transfers: the plain change over the starting balance, as before.
	if p := pctOf(account.TransferStatus{Known: true}, 0.11); p == nil || *p != 10 {
		t.Errorf("no transfers: pct %v, want 10", p)
	}
}

func TestBalance_PartialPeriodAndHistoryFallback(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	pts := []history.Point{
		balPoint(time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC), 1.00),
		balPoint(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC), 1.01),
		balPoint(time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC), 0.99),
	}
	b := api.BuildBalance(api.BalanceInput{Unit: "BTC", Points: pts}, now)
	if !b.Known || b.Source != "history" || !balNear(*b.Now, 0.99) || b.Cash != nil || b.Open != nil || b.NowUSD != nil {
		t.Fatalf("history fallback = %+v", b)
	}
	week := changeOf(t, b, "week")
	if !week.Partial || !balNear(week.Change, -0.01) || *week.Pct != -1 {
		t.Errorf("a week the history does not cover is partial, from its first reading: %+v", week)
	}
	if b.TransfersKnown || len(b.Series) != 1 {
		t.Errorf("transfers known %v, series %+v", b.TransfersKnown, b.Series)
	}
}

func TestBalance_UnknownAndOtherUnits(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	usd := 50000.0
	other := history.Point{T: now.Add(-time.Hour), Equity: &usd, Unit: "USD"} // cross collateral: not the coin
	b := api.BuildBalance(api.BalanceInput{Unit: "BTC", Points: []history.Point{other}}, now)
	if b.Known || b.Reason == "" || b.Now != nil || len(b.Changes) != 0 {
		t.Fatalf("no balance in the coin = %+v", b)
	}
	mb := 5000.0
	usdc := history.Point{T: now.Add(-time.Hour), MarginBalance: &mb, Unit: "USDC"} // a SOL bot: margin balance only
	b = api.BuildBalance(api.BalanceInput{Unit: "USDC", Points: []history.Point{usdc}, USDPer: 1}, now)
	if !b.Known || !balNear(*b.Now, 5000) || !balNear(*b.NowUSD, 5000) {
		t.Errorf("USDC bot = %+v", b)
	}
}

func TestBalanceOfView_PremiumLeftInShorts(t *testing.T) {
	v := strategy.View{Strangles: []strategy.StrangleView{{Legs: []strategy.LegView{
		{Side: "sell", Mark: 0.004, Qty: 1.5},
		{Side: "sell", Mark: 0.002, Qty: 1.5},
		{Side: "buy", Mark: 0.01, Qty: 1},
	}}}}
	if got := api.BalanceOfView(v); !balNear(got, 0.009) {
		t.Errorf("to collect = %v, want 0.009", got)
	}
}

type fakeTransfers struct {
	list []account.Transfer
	err  error
}

func (f *fakeTransfers) Transfers(context.Context, string, time.Time, time.Time) ([]account.Transfer, error) {
	return f.list, f.err
}

func TestTransferLog_KeepsTheLastListOnAFailedRead(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	src := &fakeTransfers{list: []account.Transfer{
		{At: now.Add(-time.Hour), Amount: -0.1, Kind: "withdrawal", ID: 2},
		{At: now.Add(-2 * time.Hour), Amount: 0.5, Kind: "deposit", ID: 1},
		{At: now.Add(-2 * time.Hour), Amount: 0.5, Kind: "transfer", ID: 1},
		{At: now, Amount: 0, Kind: "transfer", ID: 3},
	}}
	l := account.NewTransferLog(src, "BTC")
	if st := l.Status(); st.Known || len(st.Transfers) != 0 {
		t.Fatalf("before a read = %+v", st)
	}
	l.Refresh(context.Background(), now)
	st := l.Status()
	if !st.Known || len(st.Transfers) != 2 || st.Transfers[0].ID != 1 || st.Transfers[1].ID != 2 {
		t.Fatalf("sorted, a repeated id and a zero amount dropped: %+v", st.Transfers)
	}
	src.err = errors.New("timeout")
	l.Refresh(context.Background(), now.Add(time.Minute))
	st = l.Status()
	if !st.Known || len(st.Transfers) != 2 || st.Error != "timeout" {
		t.Errorf("a failed read keeps the list and says why: %+v", st)
	}
}

func TestAccountSource_TransfersFromTheTransactionLog(t *testing.T) {
	fc := &fakeCaller{replies: []fakeReply{
		{result: `{"logs":[{"id":11,"timestamp":1765000000000,"type":"deposit","change":0.25,"amount":0.25}],"continuation":7}`},
		{result: `{"logs":[{"id":12,"timestamp":1765100000000,"type":"deposit","change":0.05}],"continuation":null}`},
		{result: `{"logs":[{"id":13,"timestamp":1765200000000,"type":"withdrawal","change":0,"amount":0.1}],"continuation":null}`},
		{result: `{"logs":[],"continuation":null}`},
		{result: `{"logs":[]}`},
	}}
	src := deribit.NewAccountSource(fc)
	from, to := time.UnixMilli(1764000000000), time.UnixMilli(1766000000000)
	got, err := src.Transfers(context.Background(), "BTC", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Amount != 0.25 || got[1].Amount != 0.05 || got[2].Amount != -0.1 || got[2].Kind != "withdrawal" {
		t.Fatalf("transfers = %+v", got)
	}
	if len(fc.calls) != 5 || fc.calls[0].method != "private/get_transaction_log" || fc.calls[0].params["query"] != "deposit" || fc.calls[3].params["query"] != "transfer" || fc.calls[4].params["query"] != "spot" {
		t.Errorf("calls = %+v", fc.calls)
	}
	if fc.calls[1].params["continuation"] != int64(7) {
		t.Errorf("the second page asks for the continuation: %+v", fc.calls[1].params)
	}

	fc = &fakeCaller{replies: []fakeReply{{err: errors.New("scope")}}}
	if _, err := deribit.NewAccountSource(fc).Transfers(context.Background(), "BTC", from, to); err == nil {
		t.Error("a failed read is an error, never an empty list")
	}
}

// 2026-12-18 stable BTC: 0.5 BTC bought with USDC on the spot market and sent
// to a new sub-account within the minute. The transfer alone read as 0.5 BTC
// withdrawn from a balance that never fell (December −0.0963 BTC shown as
// +0.4037): the spot buy is money moved in, so the two cancel.
func TestAccountSource_SpotTradeIsMoneyMovedNotAResult(t *testing.T) {
	fc := &fakeCaller{replies: []fakeReply{
		{result: `{"logs":[]}`},
		{result: `{"logs":[]}`},
		{result: `{"logs":[{"id":21,"timestamp":1766060536369,"type":"transfer","change":-0.5}]}`},
		{result: `{"logs":[` +
			`{"id":20,"timestamp":1766060500000,"type":"trade","instrument_name":"BTC_USDC","change":0.5,"amount":22250},` +
			`{"id":22,"timestamp":1766060600000,"type":"trade","instrument_name":"BTC-PERPETUAL","change":-0.001,"amount":100},` +
			`{"id":23,"timestamp":1766060700000,"type":"settlement","instrument_name":"BTC_USDC","change":0.2},` +
			`{"id":24,"timestamp":1766060800000,"type":"trade","instrument_name":"BTC_USDC","change":0,"amount":500}` +
			`]}`},
	}}
	got, err := deribit.NewAccountSource(fc).Transfers(context.Background(), "BTC", time.UnixMilli(1766000000000), time.UnixMilli(1766100000000))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != 20 || got[0].Amount != 0.5 || got[0].Kind != deribit.SpotKind || got[1].ID != 21 || got[1].Amount != -0.5 {
		t.Fatalf("only the spot pair's trade counts, with its change (never the cash amount): %+v", got)
	}
	var net float64
	for _, tr := range got {
		net += tr.Amount
	}
	if net != 0 {
		t.Errorf("bought and sent on: nothing moved in or out net, got %v", net)
	}
}
