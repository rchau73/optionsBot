package tests

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/backup"
	"optionsbot/internal/security"
)

// The audit retention line of the weekly security digest (#1071): one test per
// ticket scenario. Counts only; nothing is deleted or rewritten.

var retentionNow = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func retention(t *testing.T, dir string, max int64) security.Retention {
	t.Helper()
	tr, err := security.ReadTrail(dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := security.BuildRetention(dir, tr, max, retentionNow)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Scenario: the digest counts the archives.
func TestSecurityRetention_CountsTheArchives(t *testing.T) {
	old := retentionNow.AddDate(0, 0, -40)
	dir := t.TempDir()
	for i, name := range []string{"audit.20261001T000000000Z.jsonl", "audit.20261010T000000000Z.jsonl", "audit.20261015T000000000Z.jsonl"} {
		body := secLine(old.AddDate(0, 0, i), "signed_in", `"username":"secretname","ip":"10.9.9.9"`)
		writeBackupFile(t, filepath.Join(dir, name), "{"+body+"}\n"+strings.Repeat("x", 1024*1024-len(body)-3)+"\n")
	}
	writeBackupFile(t, filepath.Join(dir, backup.AuditFile), strings.Repeat("y", 1024*1024))
	r := retention(t, dir, 4*1024*1024)
	if r.Archives != 3 || r.OldestDays != 40 || r.CurrentPct != 25 {
		t.Fatalf("retention %+v, want 3 archives, oldest 40 days, 25%%", r)
	}
	line := r.Line()
	for _, want := range []string{"3 archives", "3.0 MB", "40 days", "25%"} {
		if !strings.Contains(line, want) {
			t.Errorf("line %q lacks %q", line, want)
		}
	}
	for _, bad := range []string{"secretname", "signed_in", "audit.2026", dir, "10.9.9.9"} {
		if strings.Contains(line, bad) {
			t.Errorf("line %q holds %q", line, bad)
		}
	}
}

// Scenario: no archive yet — the oldest age comes from the current file.
func TestSecurityRetention_NoArchiveYet(t *testing.T) {
	dir := writeSecTrail(t, []string{
		secLine(retentionNow.AddDate(0, 0, -9), "signed_in", `"username":"root","ip":"10.0.0.1"`),
		secLine(retentionNow.AddDate(0, 0, -2), "signed_in", `"username":"root","ip":"10.0.0.1"`),
	})
	r := retention(t, dir, 0) // 0: the 20 MB default
	if r.Off || r.Archives != 0 || !r.HasOldest || r.OldestDays != 9 {
		t.Fatalf("retention %+v, want 0 archives, oldest 9 days", r)
	}
	if !strings.Contains(r.Line(), "0 archives") {
		t.Errorf("line %q lacks 0 archives", r.Line())
	}
}

// Scenario: the trail is off — nothing fails and the digest says so.
func TestSecurityRetention_TheTrailIsOff(t *testing.T) {
	dir := t.TempDir()
	r := retention(t, dir, 0)
	if !r.Off || !strings.Contains(r.Line(), "trail is off") {
		t.Fatalf("retention %+v line %q, want off", r, r.Line())
	}
	d := secDigest(t, dir)
	d.Retention = r
	if md := d.Markdown(); !strings.Contains(md, "trail is off") {
		t.Errorf("empty digest lacks the off line:\n%s", md)
	}
}

// The line is in a digest with data, and in its JSON, without a name.
func TestSecurityRetention_InTheDigest(t *testing.T) {
	dir := writeSecTrail(t, []string{secLine(retentionNow.AddDate(0, 0, -3), "signed_in", `"username":"root","ip":"10.0.0.1"`)})
	d := secDigest(t, dir)
	d.Retention = retention(t, dir, 0)
	if md := d.Markdown(); !strings.Contains(md, "Audit retention: 0 archives") {
		t.Errorf("digest lacks the retention line:\n%s", md)
	}
}
