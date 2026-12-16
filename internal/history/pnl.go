// Package history keeps the P&L history of one bot on disk, so the monitor
// can chart minutes to months and the line survives restarts.
//
// Storage is an append-only JSON-lines file (one point per line). On start
// the file is reloaded; a torn or corrupt line (e.g. a crash mid-write) is
// skipped, never fatal. The last maxAge of points is kept in memory for
// queries. On Open the file itself is trimmed to the same retention (#1084):
// lines older than maxAge are thinned to one per UTC day (the day's last),
// so a long track record survives at daily resolution while the file stops
// growing a line a minute forever.
package history

import (
	"bufio"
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

// Point is the strategy's total P&L at one moment. Coin amounts are in the
// underlying (BTC/ETH); USD amounts use Spot at that moment.
type Point struct {
	T           time.Time `json:"t"`
	Realised    float64   `json:"realised"`   // cumulative across restarts
	Unrealised  float64   `json:"unrealised"` // open legs marked to mid
	Total       float64   `json:"total"`
	Spot        float64   `json:"spot"`
	RealisedUSD float64   `json:"realised_usd"`
	TotalUSD    float64   `json:"total_usd"`
	// The margin the policy saw that cycle (#174). Nil on lines written
	// before it was recorded and on points taken before the first margin
	// read: Utilisation skips them.
	IMPct          *float64 `json:"im_pct,omitempty"`       // Deribit IM ÷ margin balance, %
	IMLimitPct     *float64 `json:"im_limit_pct,omitempty"` // the policy's IM limit, %
	MMPct          *float64 `json:"mm_pct,omitempty"`
	EntriesAllowed *bool    `json:"entries_allowed,omitempty"` // false while frozen, MM-blocked, GEX-stale, stop-deferred or margin unknown
	// The account's balance that cycle (#277), Deribit's figures in Unit
	// (USD under cross collateral, else the coin): absent when margin was
	// unknown, and on lines written before they were recorded.
	MarginBalance *float64 `json:"margin_balance,omitempty"`
	Equity        *float64 `json:"equity,omitempty"`
	Unit          string   `json:"unit,omitempty"`
	// PnLUnit is "USDC" when the P&L amounts are USDC (a SOL/XRP bot, #832):
	// the USD fields then equal them and Spot is the coin's, for the hold
	// benchmark only. Absent when they are the underlying's coin.
	PnLUnit string `json:"pnl_unit,omitempty"`
	// Cash and Backfilled are set only on a day backfilled from the
	// exchange's transaction log (#1085, backfill.go): the cash balance in
	// Unit after that day's last line, not the equity. Never in the P&L file.
	Cash       *float64 `json:"cash,omitempty"`
	Backfilled bool     `json:"backfilled,omitempty"`
}

// LinearPnLUnit is the P&L unit of a USDC-settled bot.
const LinearPnLUnit = "USDC"

// USDPerUnit is what one unit of p's P&L is worth in dollars: 1 for USDC,
// else the coin's spot.
func (p Point) USDPerUnit() float64 {
	if p.PnLUnit == LinearPnLUnit {
		return 1
	}
	return p.Spot
}

// Margin is the margin view recorded with a P&L point. Known is false when
// the margin read failed that cycle: IM, MM, the balance and the equity are
// then left out. Equity ≤ 0 (not reported) is left out too.
type Margin struct {
	Known                    bool
	IMPct, IMLimitPct, MMPct float64
	EntriesAllowed           bool
	MarginBalance, Equity    float64
	Unit                     string
}

// Store is the P&L history of one bot. Safe for concurrent use.
type Store struct {
	mu     sync.RWMutex
	file   *os.File
	points []Point // ordered by time
	maxAge time.Duration
	unit   string // PnLUnit of every new point; "" = the coin
}

// SetPnLUnit names the unit of the P&L this store records: LinearPnLUnit for
// a USDC-settled bot (#832), whose amounts are then not converted at spot.
func (s *Store) SetPnLUnit(unit string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unit = unit
}

// Open loads the history at path (creating the file and its directory if
// needed) and keeps the last maxAge of points in memory. When the file holds
// more than one line on a UTC day older than maxAge, it is first rewritten
// with only the retained lines and the last line of each older day
// (TrimFile); a failed trim is logged and the file is loaded as it is.
func Open(path string, maxAge time.Duration, now time.Time) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("pnl history dir: %w", err)
	}
	if _, err := TrimFile(path, maxAge, now); err != nil {
		slog.Error("pnl history trim failed; loading the file as it is", "path", path, "err", err)
	}
	s := &Store{maxAge: maxAge}
	if err := s.load(path, now); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open pnl history %s: %w", path, err)
	}
	s.file = f
	slog.Info("pnl history loaded", "path", path, "points", len(s.points))
	return s, nil
}

func (s *Store) load(path string, now time.Time) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read pnl history %s: %w", path, err)
	}
	defer f.Close()

	cutoff := now.Add(-s.maxAge)
	skipped := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var p Point
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil || p.T.IsZero() {
			skipped++
			continue
		}
		if p.T.After(cutoff) {
			s.points = append(s.points, p)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("read pnl history %s: %w", path, err)
	}
	if skipped > 0 {
		slog.Warn("pnl history: skipped unreadable lines", "path", path, "lines", skipped)
	}
	sort.SliceStable(s.points, func(i, j int) bool { return s.points[i].T.Before(s.points[j].T) })
	return nil
}

// RecordPnL appends a point. realised is cumulative: the bot restores it
// from the journal at startup, so the store adds nothing of its own (it once
// carried its last point forward — two sources that could disagree).
// margin is the policy's view that cycle; nil before the first margin read.
func (s *Store) RecordPnL(t time.Time, realised, unrealised, spot float64, margin *Margin) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := realised
	p := Point{
		T: t, Realised: r, Unrealised: unrealised, Total: r + unrealised,
		Spot: spot, PnLUnit: s.unit,
	}
	usd := p.USDPerUnit()
	p.RealisedUSD, p.TotalUSD = r*usd, (r+unrealised)*usd
	if margin != nil {
		m := *margin
		p.IMLimitPct, p.EntriesAllowed = &m.IMLimitPct, &m.EntriesAllowed
		if m.Known {
			p.IMPct, p.MMPct = &m.IMPct, &m.MMPct
			if m.Unit != "" {
				p.MarginBalance, p.Unit = &m.MarginBalance, m.Unit
				if m.Equity > 0 {
					p.Equity = &m.Equity
				}
			}
		}
	}
	if data, err := json.Marshal(p); err == nil && s.file != nil {
		if _, err := s.file.Write(append(data, '\n')); err != nil {
			slog.Error("pnl history write failed", "err", err)
		}
	}
	s.points = append(s.points, p)
	cutoff := t.Add(-s.maxAge)
	trim := 0
	for trim < len(s.points) && s.points[trim].T.Before(cutoff) {
		trim++
	}
	if trim > 0 {
		s.points = append(s.points[:0], s.points[trim:]...)
	}
}

// Range returns the points in [from, to] reduced to at most `buckets` points:
// time is split into equal buckets aligned to the clock (so several bots'
// histories line up) and each bucket keeps its last point — P&L is a level,
// so the latest value is the honest one to show.
func (s *Store) Range(from, to time.Time, buckets int) []Point {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Bucket(s.points, from, to, buckets)
}

// Utilisation is the margin utilisation over [from, to] (the pure
// Utilisation function on the points held in memory).
func (s *Store) Utilisation(from, to time.Time) UtilisationStats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Utilisation(s.points, from, to)
}

// Points returns a copy of the raw points in [from, to], oldest first: the
// performance summary needs every point, not one per bucket.
func (s *Store) Points(from, to time.Time) []Point {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []Point{}
	for _, p := range s.points {
		if !p.T.Before(from) && !p.T.After(to) {
			out = append(out, p)
		}
	}
	return out
}

// Bucket is the pure reduction used by Range.
func Bucket(points []Point, from, to time.Time, buckets int) []Point {
	out := []Point{}
	if buckets <= 0 || !to.After(from) {
		return out
	}
	width := BucketWidth(to.Sub(from), buckets)
	var cur Point
	var curKey int64
	have := false
	for _, p := range points {
		if p.T.Before(from) || p.T.After(to) {
			continue
		}
		key := p.T.UnixNano() / int64(width)
		if have && key != curKey {
			out = append(out, cur)
		}
		cur, curKey, have = p, key, true
		cur.T = time.Unix(0, key*int64(width)).UTC()
	}
	if have {
		out = append(out, cur)
	}
	return out
}

// BucketWidth is span/buckets rounded up to a whole second (at least 1 s).
func BucketWidth(span time.Duration, buckets int) time.Duration {
	n := time.Duration(buckets)
	w := (span + n - 1) / n                               // ceil(span / buckets)
	w = (w + time.Second - 1) / time.Second * time.Second // up to a whole second
	if w < time.Second {
		return time.Second
	}
	return w
}

// Close closes the file.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

// Archive moves the existing files among paths into dir (created if needed)
// and returns where each went. Nothing is deleted: a reset history can be
// brought back by moving the files again.
func Archive(paths []string, dir string) ([]string, error) {
	var moved []string
	for _, p := range paths {
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return moved, fmt.Errorf("archive dir: %w", err)
		}
		dst := filepath.Join(dir, filepath.Base(p))
		if err := os.Rename(p, dst); err != nil {
			return moved, fmt.Errorf("archive %s: %w", p, err)
		}
		moved = append(moved, dst)
	}
	return moved, nil
}
