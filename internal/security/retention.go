package security

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"optionsbot/internal/backup"
)

// ParseAuditMaxBytes reads AUDIT_MAX_BYTES as the agents' host sees it (a
// positive whole number); anything else gives the monitor's 20 MB default.
func ParseAuditMaxBytes(raw string) int64 {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return DefaultAuditMaxBytes
	}
	return n
}

// DefaultAuditMaxBytes is the monitor's rotation size when AUDIT_MAX_BYTES is
// not set (frontend/lib/auth/audit.js DEFAULT_AUDIT_MAX_BYTES): 20 MB.
const DefaultAuditMaxBytes int64 = 20 * 1024 * 1024

// Retention is how much audit trail is kept (#1071): counts, sizes and an age
// only — no name, action or path. The app never deletes an archive, so this is
// the number the retention decision (docs/product/audit-retention.md) starts from.
type Retention struct {
	Off          bool    `json:"off"`           // no audit file at all: the trail is off (an in-memory user database) or never written
	Archives     int     `json:"archives"`      // audit.<UTC time>.jsonl files
	ArchiveBytes int64   `json:"archive_bytes"` // their total size
	OldestDays   int     `json:"oldest_days"`   // age of the oldest readable line, whole days (0 when none)
	HasOldest    bool    `json:"has_oldest"`    // false: no readable line to date
	CurrentPct   float64 `json:"current_pct"`   // audit.jsonl's size as a % of the rotation size
}

// BuildRetention reads file sizes in dir (stat only) and dates the oldest line
// from the trail t read from the same folder. A missing file is not an error.
func BuildRetention(dir string, t Trail, maxBytes int64, now time.Time) (Retention, error) {
	var r Retention
	if maxBytes <= 0 {
		maxBytes = DefaultAuditMaxBytes
	}
	files, err := backup.AuditTrailFiles(dir)
	if err != nil {
		return r, err
	}
	found := false
	for _, path := range files {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return r, fmt.Errorf("stat audit file: %w", err)
		}
		found = true
		if filepath.Base(path) == backup.AuditFile {
			r.CurrentPct = float64(info.Size()) * 100 / float64(maxBytes)
		} else {
			r.Archives++
			r.ArchiveBytes += info.Size()
		}
	}
	r.Off = !found
	for _, e := range t.Entries {
		if days := int(now.Sub(e.Time) / (24 * time.Hour)); !r.HasOldest || days > r.OldestDays {
			r.OldestDays, r.HasOldest = days, true
		}
	}
	if r.OldestDays < 0 {
		r.OldestDays = 0
	}
	return r, nil
}

// Line is the retention in one sentence of counts.
func (r Retention) Line() string {
	if r.Off {
		return "Audit retention: the trail is off (no audit file), nothing to count."
	}
	oldest := "no dated line yet"
	if r.HasOldest {
		oldest = fmt.Sprintf("oldest line %d days old", r.OldestDays)
	}
	return fmt.Sprintf("Audit retention: %d archives, %.1f MB, %s; the current file is %.0f%% of its size limit. The app never deletes an archive (docs/product/audit-retention.md).",
		r.Archives, float64(r.ArchiveBytes)/(1024*1024), oldest, r.CurrentPct)
}
