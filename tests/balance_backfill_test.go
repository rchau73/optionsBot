package tests

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/account"
	"optionsbot/internal/api"
	"optionsbot/internal/exchange/deribit"
	"optionsbot/internal/history"
)

// The balance backfill (#1085): a bot that takes over an account with past
// trading shows the balance card from the exchange's transaction log, before
// its own history starts.

type fakeBalanceLog struct {
	lines []history.BalanceLine
	err   error
	calls []([2]time.Time)
}

func (f *fakeBalanceLog) BalanceLog(_ context.Context, _ string, from, to time.Time) ([]history.BalanceLine, error) {
	f.calls = append(f.calls, [2]time.Time{from, to})
	if f.err != nil {
		return nil, f.err
	}
	var out []history.BalanceLine
	for _, l := range f.lines {
		if !l.At.Before(from) && l.At.Before(to) {
			out = append(out, l)
		}
	}
	return out, nil
}

// logDays is a log of days lines, two a day (06:00 then 20:00), the
// balance after the second ending at last on the day before now.
func logDays(now time.Time, days int, first, step float64) []history.BalanceLine {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var out []history.BalanceLine
	for i := days; i >= 1; i-- {
		d := day.AddDate(0, 0, -i)
		v := first + float64(days-i)*step
		out = append(out,
			history.BalanceLine{At: d.Add(20 * time.Hour), ID: int64(2*(days-i) + 2), Balance: v},
			history.BalanceLine{At: d.Add(6 * time.Hour), ID: int64(2*(days-i) + 1), Balance: v - 0.5*step})
	}
	return out
}

func TestBalanceBackfill_EmptyHistoryShowsTheCardFromTheLog(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	src := &fakeBalanceLog{lines: logDays(now, 60, 1.0, 0.001)} // Oct 17 … Dec 15, +0.001 a day
	b, err := history.OpenBackfill(filepath.Join(t.TempDir(), "balance_backfill.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	n, err := b.Run(context.Background(), src, "BTC", "BTC", now, now)
	if err != nil || n != 60 {
		t.Fatalf("backfilled %d days, err %v; want 60", n, err)
	}
	pts := b.Points(now.Add(-history.BackfillLookback), now)
	if len(pts) != 60 || !pts[0].Backfilled || pts[0].Unit != "BTC" || pts[0].Cash == nil || pts[0].Equity != nil {
		t.Fatalf("points = %+v", pts[:1])
	}
	// Each day keeps its last line (20:00), not its first.
	if pts[59].T.Hour() != 20 || !balNear(*pts[59].Cash, 1.059) {
		t.Errorf("Dec 15 = %+v, want 20:00 at 1.059", pts[59])
	}

	asset := &account.Asset{Currency: "BTC", Balance: 1.06, Equity: 1.06}
	card := api.BuildBalance(api.BalanceInput{Unit: "BTC", Backfilled: pts, Asset: asset, AssetAt: now, Transfers: account.TransferStatus{Known: true}}, now)
	if !card.Known || card.Start == nil || !card.Start.Equal(pts[0].T) {
		t.Fatalf("start = %v, want the first backfilled day %v", card.Start, pts[0].T)
	}
	if card.ExchangeLogUntil == nil || !card.ExchangeLogUntil.Equal(pts[59].T) {
		t.Errorf("exchange_log_until = %v, want %v", card.ExchangeLogUntil, pts[59].T)
	}
	for key, want := range map[string]float64{"today": 1.06 - 1.059, "week": 1.06 - 1.052, "month": 1.06 - 1.044, "start": 1.06 - 1.0} {
		c := changeOf(t, card, key)
		if c.Partial || !balNear(c.Change, want) {
			t.Errorf("%s = %+v, want %.4f, whole", key, c, want)
		}
	}
	if len(card.Months) != 3 || card.Months[0].Month != "2026-10" || len(card.Series) != 61 {
		t.Errorf("months %+v, series %d points", card.Months, len(card.Series))
	}
}

func TestBalanceBackfill_HistoryThatCoversThePeriodIsNeverRewritten(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	historyStart := now.Add(-400 * 24 * time.Hour) // older than the lookback
	path := filepath.Join(t.TempDir(), "balance_backfill.jsonl")
	b, _ := history.OpenBackfill(path)
	src := &fakeBalanceLog{lines: logDays(now, 30, 1.0, 0.001)}
	n, err := b.Run(context.Background(), src, "BTC", "BTC", historyStart, now)
	if err != nil || n != 0 || len(src.calls) != 0 {
		t.Fatalf("added %d, err %v, calls %v: a history older than the lookback reads nothing", n, err, src.calls)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("nothing to backfill writes no file: %v", err)
	}

	// Backfilled days the history also covers are not used: its own readings win.
	pts := []history.Point{balPoint(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), 2.0), balPoint(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC), 2.1)}
	cash := func(d int, v float64) history.Point {
		return history.Point{T: time.Date(2026, 12, d, 20, 0, 0, 0, time.UTC), Cash: &v, Unit: "BTC", Backfilled: true}
	}
	backfilled := []history.Point{cash(8, 1.9), cash(9, 1.95), cash(10, 9.9), cash(12, 9.9)}
	card := api.BuildBalance(api.BalanceInput{Unit: "BTC", Points: pts, Backfilled: backfilled}, now)
	if len(card.Series) != 4 || !balNear(card.Series[2].Balance, 2.0) || !balNear(card.Series[3].Balance, 2.1) {
		t.Errorf("series = %+v: only Dec 8 and 9 come from the log", card.Series)
	}
	if card.ExchangeLogUntil == nil || card.ExchangeLogUntil.Day() != 9 {
		t.Errorf("exchange_log_until = %v, want Dec 9", card.ExchangeLogUntil)
	}
	// A cash reading never counts unless it is a backfilled point.
	stray := cash(5, 5)
	stray.Backfilled = false
	if c := api.BuildBalance(api.BalanceInput{Unit: "BTC", Points: pts, Backfilled: []history.Point{stray}}, now); c.ExchangeLogUntil != nil {
		t.Errorf("a cash point without the flag was used: %+v", c.Series)
	}
}

func TestBalanceBackfill_NeverDuplicatesADay(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "balance_backfill.jsonl")
	src := &fakeBalanceLog{lines: logDays(now.AddDate(0, 0, 3), 40, 1.0, 0.001)} // the log goes on after now
	b, _ := history.OpenBackfill(path)
	if n, err := b.Run(context.Background(), src, "BTC", "BTC", now, now); err != nil || n != 37 {
		t.Fatalf("first run added %d (err %v), want 37 days before today", n, err)
	}
	// A restart with the history still empty: the file holds up to yesterday, nothing to read.
	b, _ = history.OpenBackfill(path)
	if n, err := b.Run(context.Background(), src, "BTC", "BTC", now, now); err != nil || n != 0 || len(src.calls) != 1 {
		t.Fatalf("second run added %d (err %v, calls %d)", n, err, len(src.calls))
	}
	// Three days later, still no history of its own: only the three new days.
	later := now.AddDate(0, 0, 3)
	if n, err := b.Run(context.Background(), src, "BTC", "BTC", later, later); err != nil || n != 3 {
		t.Fatalf("later run added %d (err %v), want 3", n, err)
	}
	if from := src.calls[1][0]; !from.Equal(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the later read starts the day after the last backfilled day, got %v", from)
	}
	reloaded, _ := history.OpenBackfill(path)
	seen := map[string]bool{}
	for _, p := range reloaded.Points(time.Time{}, later) {
		d := p.T.Format("2006-01-02")
		if seen[d] {
			t.Errorf("day %s written twice", d)
		}
		seen[d] = true
	}
	if len(seen) != 40 {
		t.Errorf("%d days on file, want 40", len(seen))
	}
	// DailyBalances itself leaves out a day already held.
	have := map[string]bool{"2026-12-15": true}
	for _, p := range history.DailyBalances(src.lines, "BTC", now, have) {
		if p.T.Format("2006-01-02") == "2026-12-15" {
			t.Error("a held day came back")
		}
	}
}

func TestBalanceBackfill_FailedReadAddsNothing(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "balance_backfill.jsonl")
	b, _ := history.OpenBackfill(path)
	if n, err := b.Run(context.Background(), &fakeBalanceLog{err: errors.New("scope")}, "BTC", "BTC", now, now); err == nil || n != 0 {
		t.Fatalf("a failed read: added %d, err %v", n, err)
	}
	if len(b.Points(time.Time{}, now)) != 0 {
		t.Error("a failed read added points")
	}
}

func TestBalanceBackfill_FirstBalanceAt(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if _, ok := history.FirstBalanceAt(nil); ok {
		t.Error("an empty history has no first balance")
	}
	pts := []history.Point{{T: t0}, balPoint(t0.Add(time.Hour), 1)}
	if at, ok := history.FirstBalanceAt(pts); !ok || !at.Equal(t0.Add(time.Hour)) {
		t.Errorf("first balance at %v, %v", at, ok)
	}
}

func TestAccountSource_BalanceLogPagesTheTransactionLog(t *testing.T) {
	fc := &fakeCaller{replies: []fakeReply{
		{result: `{"logs":[{"id":21,"timestamp":1765000000000,"type":"trade","balance":0.91,"equity":0.95},{"id":22,"timestamp":1765000001000,"type":"settlement"}],"continuation":9}`},
		{result: `{"logs":[{"id":23,"timestamp":1765100000000,"type":"delivery","balance":0.93}],"continuation":null}`},
	}}
	from, to := time.UnixMilli(1764000000000), time.UnixMilli(1766000000000)
	got, err := deribit.NewAccountSource(fc).BalanceLog(context.Background(), "BTC", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != 21 || got[0].Balance != 0.91 || got[1].Balance != 0.93 {
		t.Fatalf("lines = %+v (a line without a balance is skipped)", got)
	}
	if len(fc.calls) != 2 || fc.calls[0].method != "private/get_transaction_log" || fc.calls[0].params["query"] != nil || fc.calls[1].params["continuation"] != int64(9) {
		t.Errorf("calls = %+v", fc.calls)
	}

	fc = &fakeCaller{replies: []fakeReply{{err: errors.New("scope")}}}
	if _, err := deribit.NewAccountSource(fc).BalanceLog(context.Background(), "BTC", from, to); err == nil {
		t.Error("a failed read is an error, never an empty log")
	}

	// A log longer than the page cap is refused whole, never cut at a page.
	var many []fakeReply
	for i := 0; i < 401; i++ {
		many = append(many, fakeReply{result: `{"logs":[{"id":1,"timestamp":1765000000000,"balance":1}],"continuation":5}`})
	}
	fc = &fakeCaller{replies: many}
	if _, err := deribit.NewAccountSource(fc).BalanceLog(context.Background(), "BTC", from, to); err == nil || !strings.Contains(err.Error(), "pages") {
		t.Errorf("an endless log: err %v", err)
	}
}
