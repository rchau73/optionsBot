package tests

import (
	"os"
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

// Scenario: the brief is complete.
func TestSecurityRetention_TheBriefIsComplete(t *testing.T) {
	raw, err := os.ReadFile("../docs/product/audit-retention.md")
	if err != nil {
		t.Fatal(err)
	}
	brief := string(raw)
	for _, want := range []string{
		"### A. Keep everything",
		"### B. Archive, then delete archives older than N years",
		"### C. Keep the chain, pseudonymise a deleted person",
		"## Recommendation",
		"Needs legal review (LGPD/GDPR retention and erasure)",
		"No retention period is decided",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("brief lacks %q", want)
		}
	}
	// Options B and C each say how the chain stays verifiable: a signed checkpoint.
	b := strings.Index(brief, "### B.")
	c := strings.Index(brief, "### C.")
	r := strings.Index(brief, "## Recommendation")
	if b < 0 || c < b || r < c {
		t.Fatal("options B, C and the recommendation are not in order")
	}
	for name, section := range map[string]string{"B": brief[b:c], "C": brief[c:r]} {
		if !strings.Contains(section, "signed checkpoint") {
			t.Errorf("option %s lacks the signed checkpoint", name)
		}
	}
	if !strings.Contains(brief[strings.Index(brief, "### A."):b], "Chain:") {
		t.Error("option A does not say how the chain stays verifiable")
	}
}

// AUDIT_MAX_BYTES as the agents' host reads it: a positive whole number, else 20 MB.
func TestSecurityRetention_ParseAuditMaxBytes(t *testing.T) {
	for raw, want := range map[string]int64{
		"": security.DefaultAuditMaxBytes, "abc": security.DefaultAuditMaxBytes,
		"-5": security.DefaultAuditMaxBytes, "0": security.DefaultAuditMaxBytes,
		"4194304": 4194304,
	} {
		if got := security.ParseAuditMaxBytes(raw); got != want {
			t.Errorf("ParseAuditMaxBytes(%q) = %d, want %d", raw, got, want)
		}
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
