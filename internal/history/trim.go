package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// TrimResult is what TrimFile did. Trimmed is false when the file needed no
// rewrite (or did not exist); the line counts are then those of the file.
type TrimResult struct {
	Trimmed        bool
	LinesBefore    int // every line of the file, unreadable ones included
	LinesAfter     int
	OlderDaysKept  int // days older than the retention kept as one line each
	UnreadableLeft int // unreadable lines dropped by the rewrite
}

// TrimTempPath is the temporary file TrimFile writes before renaming it over
// path. One left behind by a crash is never read: the next trim replaces it.
func TrimTempPath(path string) string { return path + ".trim.tmp" }

// TrimFile rewrites the P&L history at path to the retention (#1084): every
// line newer than now − maxAge is kept as it is, and each older UTC day keeps
// only its last point. It rewrites only when some older day holds more than
// one line, so a trimmed file is left alone on the next start.
//
// The rewrite is atomic: the kept lines go to TrimTempPath(path), which is
// fsynced and then renamed over path. A crash before the rename leaves the
// original file untouched. Unreadable lines (a torn write) are dropped by a
// rewrite; Open skips them anyway.
func TrimFile(path string, maxAge time.Duration, now time.Time) (TrimResult, error) {
	tmp := TrimTempPath(path)
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return TrimResult{}, fmt.Errorf("remove stale %s: %w", tmp, err)
	}
	cutoff := now.Add(-maxAge)

	// Pass 1: find each older day's last line, and whether any day has more.
	type dayLast struct {
		line int
		t    time.Time
	}
	last := map[string]dayLast{}
	var res TrimResult
	olderLines := 0
	err := scanLines(path, func(i int, p Point, ok bool) error {
		res.LinesBefore++
		if !ok || p.T.After(cutoff) {
			return nil
		}
		olderLines++
		day := p.T.UTC().Format(time.DateOnly)
		if prev, seen := last[day]; !seen || !p.T.Before(prev.t) {
			last[day] = dayLast{line: i, t: p.T}
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return TrimResult{}, nil
	}
	if err != nil {
		return TrimResult{}, err
	}
	if olderLines <= len(last) {
		res.LinesAfter = res.LinesBefore
		return res, nil
	}
	keep := make(map[int]bool, len(last))
	for _, d := range last {
		keep[d.line] = true
	}

	// Pass 2: write the kept lines, in file order, to the temp file.
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return TrimResult{}, fmt.Errorf("create %s: %w", tmp, err)
	}
	w := bufio.NewWriter(out)
	err = scanLinesRaw(path, func(i int, raw []byte, p Point, ok bool) error {
		if !ok {
			res.UnreadableLeft++
			return nil
		}
		if !p.T.After(cutoff) && !keep[i] {
			return nil
		}
		res.LinesAfter++
		if _, err := w.Write(raw); err != nil {
			return err
		}
		return w.WriteByte('\n')
	})
	if err == nil {
		err = w.Flush()
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return TrimResult{}, fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return TrimResult{}, fmt.Errorf("rename %s: %w", tmp, err)
	}
	syncDir(filepath.Dir(path))
	res.Trimmed, res.OlderDaysKept = true, len(last)
	slog.Info("pnl history trimmed", "path", path, "lines_before", res.LinesBefore, "lines_after", res.LinesAfter,
		"older_days_kept", res.OlderDaysKept, "unreadable_dropped", res.UnreadableLeft, "retention", maxAge, "cutoff", cutoff)
	return res, nil
}

// scanLines calls fn for every line of path with its index and parsed point
// (ok false for an unreadable line).
func scanLines(path string, fn func(i int, p Point, ok bool) error) error {
	return scanLinesRaw(path, func(i int, _ []byte, p Point, ok bool) error { return fn(i, p, ok) })
}

func scanLinesRaw(path string, fn func(i int, raw []byte, p Point, ok bool) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for i := 0; sc.Scan(); i++ {
		var p Point
		ok := json.Unmarshal(sc.Bytes(), &p) == nil && !p.T.IsZero()
		if err := fn(i, sc.Bytes(), p, ok); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("read pnl history %s: %w", path, err)
	}
	return nil
}

// syncDir makes the rename durable; best effort (not every platform allows
// fsync on a directory).
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}
