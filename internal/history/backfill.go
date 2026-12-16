package history

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// The balance backfill (#1085): a bot that takes over an account with past
// trading has no P&L history before its first day, so the balance card would
// say "since <deploy day>" for weeks. The exchange's transaction log carries
// the cash balance after each line; each UTC day before the history starts
// gets one point, that day's last line's balance, kept in its own file
// (data/balance_backfill.jsonl) so the P&L charts never see it.
//
// Known limit: the log gives the cash balance, not the equity with open
// positions at market, so backfilled days are cash only (Point.Cash).

// BalanceLine is one transaction-log line: the cash balance after it.
type BalanceLine struct {
	At      time.Time
	ID      int64
	Balance float64
}

// BalanceLogSource reads currency's transaction log between from and to
// (deribit.AccountSource: private/get_transaction_log).
type BalanceLogSource interface {
	BalanceLog(ctx context.Context, currency string, from, to time.Time) ([]BalanceLine, error)
}

// BackfillLookback is how far back the backfill reads: the history's span.
const BackfillLookback = 366 * 24 * time.Hour

// utcDay is t's UTC midnight.
func utcDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// DailyBalances is one point per UTC day before before's UTC day: the day's
// last line (the highest ID on a tie), its balance as Cash in unit, marked
// Backfilled. Days in have (keyed "2006-01-02") are left out, so a day is
// never written twice. Oldest first. Pure.
func DailyBalances(lines []BalanceLine, unit string, before time.Time, have map[string]bool) []Point {
	end := utcDay(before)
	last := map[string]BalanceLine{}
	for _, l := range lines {
		if !l.At.UTC().Before(end) {
			continue
		}
		key := l.At.UTC().Format("2006-01-02")
		if have[key] {
			continue
		}
		cur, ok := last[key]
		if !ok || l.At.After(cur.At) || (l.At.Equal(cur.At) && l.ID > cur.ID) {
			last[key] = l
		}
	}
	out := make([]Point, 0, len(last))
	for _, l := range last {
		cash := l.Balance
		out = append(out, Point{T: l.At.UTC(), Cash: &cash, Unit: unit, Backfilled: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].T.Before(out[j].T) })
	return out
}

// FirstBalanceAt is the time of the first point holding a balance (equity or
// margin balance); false when none does.
func FirstBalanceAt(points []Point) (time.Time, bool) {
	for _, p := range points {
		if p.Equity != nil || p.MarginBalance != nil {
			return p.T, true
		}
	}
	return time.Time{}, false
}

// Backfill holds the backfilled daily balances. Safe for concurrent use.
type Backfill struct {
	path string

	mu     sync.RWMutex
	points []Point // ordered by time
}

// OpenBackfill loads the backfill at path; a missing file is an empty
// backfill, a torn line is skipped.
func OpenBackfill(path string) (*Backfill, error) {
	b := &Backfill{path: path}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read balance backfill %s: %w", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var p Point
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil || p.T.IsZero() || p.Cash == nil {
			continue
		}
		p.Backfilled = true
		b.points = append(b.points, p)
	}
	sort.SliceStable(b.points, func(i, j int) bool { return b.points[i].T.Before(b.points[j].T) })
	return b, sc.Err()
}

// Points returns a copy of the backfilled points in [from, to], oldest first.
func (b *Backfill) Points(from, to time.Time) []Point {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := []Point{}
	for _, p := range b.points {
		if !p.T.Before(from) && !p.T.After(to) {
			out = append(out, p)
		}
	}
	return out
}

// Run backfills the days before historyStart (the first recorded balance;
// now when the history holds none) that the file does not hold yet, from at
// most BackfillLookback ago. It reads the log only for days after the last
// backfilled one, so a backfill that already reaches the history reads
// nothing, and it appends: a day already written is never rewritten. It
// returns how many days it added.
func (b *Backfill) Run(ctx context.Context, src BalanceLogSource, currency, unit string, historyStart, now time.Time) (int, error) {
	from := now.Add(-BackfillLookback)
	to := utcDay(historyStart)
	have := map[string]bool{}
	b.mu.RLock()
	for _, p := range b.points {
		have[p.T.UTC().Format("2006-01-02")] = true
	}
	if n := len(b.points); n > 0 {
		if next := utcDay(b.points[n-1].T).Add(24 * time.Hour); next.After(from) {
			from = next
		}
	}
	b.mu.RUnlock()
	if !from.Before(to) {
		return 0, nil
	}
	lines, err := src.BalanceLog(ctx, currency, from, to)
	if err != nil {
		return 0, err
	}
	pts := DailyBalances(lines, unit, to, have)
	if len(pts) == 0 {
		return 0, nil
	}
	if err := b.append(pts); err != nil {
		return 0, err
	}
	return len(pts), nil
}

// append writes pts to the file and then to memory.
func (b *Backfill) append(pts []Point) error {
	if err := os.MkdirAll(filepath.Dir(b.path), 0o755); err != nil {
		return fmt.Errorf("balance backfill dir: %w", err)
	}
	f, err := os.OpenFile(b.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open balance backfill %s: %w", b.path, err)
	}
	w := bufio.NewWriter(f)
	for _, p := range pts {
		line, err := json.Marshal(p)
		if err != nil {
			f.Close()
			return err
		}
		w.Write(append(line, '\n'))
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return fmt.Errorf("write balance backfill: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close balance backfill: %w", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.points = append(b.points, pts...)
	sort.SliceStable(b.points, func(i, j int) bool { return b.points[i].T.Before(b.points[j].T) })
	return nil
}

// RunBackfillOnce runs b at startup in the background and logs the outcome:
// a failure leaves the card as it was, from the bot's own history.
func RunBackfillOnce(ctx context.Context, b *Backfill, src BalanceLogSource, currency, unit string, historyStart, now time.Time) {
	go func() {
		n, err := b.Run(ctx, src, currency, unit, historyStart, now)
		if err != nil {
			slog.Warn("balance backfill from the transaction log failed; the balance card starts at the bot's history", "currency", currency, "err", err)
			return
		}
		if n > 0 {
			slog.Info("balance backfilled from the transaction log", "currency", currency, "days", n, "before", utcDay(historyStart).Format("2006-01-02"))
		}
	}()
}
