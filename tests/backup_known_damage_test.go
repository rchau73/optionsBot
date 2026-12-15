package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"optionsbot/internal/backup"
)

// #942: damage the live file already held — the same bytes, up to and
// including the damaged line, in the previous night's copy — is counted as
// known and does not fail the backup; new damage still fails.

func TestBackupCheckLinesSince_KnownDamagePasses(t *testing.T) {
	dir := t.TempDir()
	damaged := `{"kind":"answer","id":"a"}` + "\n" + `{"kind":"answer","id":"b","sources":["live:{"kind":"answer","id":"c"}` + "\n"
	prev := filepath.Join(dir, "prev.jsonl")
	writeBackupFile(t, prev, damaged)
	path := filepath.Join(dir, "assistant.jsonl")
	writeBackupFile(t, path, damaged+`{"kind":"flag","id":"a"}`+"\n")
	res, err := backup.CheckLinesSince(path, prev)
	if err != nil {
		t.Fatalf("damage the previous copy held failed the check: %v", err)
	}
	if res != (backup.LinesResult{Lines: 2, Known: 1}) {
		t.Fatalf("got %+v, want 2 lines and 1 known", res)
	}
	// Without the previous copy the same file fails, naming the line.
	if _, err := backup.CheckLinesSince(path, ""); err == nil || !strings.Contains(err.Error(), "line 2 is not JSON") {
		t.Fatalf("no previous copy: err = %v, want line 2 named", err)
	}
	// A previous copy that does not exist is none.
	if _, err := backup.CheckLinesSince(path, filepath.Join(dir, "missing.jsonl")); err == nil {
		t.Fatal("a missing previous copy let the damage through")
	}
}

func TestBackupCheckLinesSince_NewDamageFails(t *testing.T) {
	dir := t.TempDir()
	prev := filepath.Join(dir, "prev.jsonl")
	writeBackupFile(t, prev, `{"kind":"answer","id":"a"}`+"\n")
	path := filepath.Join(dir, "assistant.jsonl")
	writeBackupFile(t, path, `{"kind":"answer","id":"a"}`+"\nnot json\n"+`{"kind":"flag","id":"a"}`+"\n")
	if _, err := backup.CheckLinesSince(path, prev); err == nil {
		t.Fatal("damage new since the previous copy passed")
	}
	// The same bad bytes at another place are new damage too: a line before it changed.
	writeBackupFile(t, prev, `{"kind":"answer","id":"x"}`+"\nnot json\n")
	if _, err := backup.CheckLinesSince(path, prev); err == nil {
		t.Fatal("damage at a place the previous copy differs passed")
	}
	// Yesterday's torn last line is no reference: its newline was missing.
	writeBackupFile(t, prev, `{"kind":"answer","id":"a"}`+"\nnot json")
	if _, err := backup.CheckLinesSince(path, prev); err == nil {
		t.Fatal("a torn last line of the previous copy made the damage known")
	}
}

// unchainedAudit appends to the fixture's audit.jsonl the line a pre-chain
// monitor writes (2026-11-04's rollback) and returns it.
func unchainedAudit(t *testing.T, dir string) string {
	t.Helper()
	line := `{"time":"2026-11-04T13:18:07.241Z","action":"events_pruned","username":"system"}`
	appendAudit(t, filepath.Join(dir, backup.AuditFile), line+"\n")
	return line
}

func TestBackupCheckAuditChainSince_KnownBreakPasses(t *testing.T) {
	prev := copyAuditFixture(t)
	bad := unchainedAudit(t, prev)
	// Tonight: the same trail, and the chain goes on from the unchained line.
	dir := copyAuditFixture(t)
	unchainedAudit(t, dir)
	next := sealAuditLine(`"time":"2026-11-04T14:27:40.547Z","action":"events_pruned"`, sha256Text(bad))
	appendAudit(t, filepath.Join(dir, backup.AuditFile), next+"\n")

	got, err := backup.CheckAuditChainSince(dir, prev)
	if err != nil {
		t.Fatalf("a break the previous copy held failed the check: %v", err)
	}
	if got != (backup.ChainResult{Checked: 5, Known: 1}) {
		t.Fatalf("got %+v, want 5 checked and 1 known", got)
	}
	if _, err := backup.CheckAuditChain(dir); err == nil || !strings.Contains(err.Error(), "audit.jsonl line 3: unchained") {
		t.Fatalf("without the previous copy: err = %v, want the break named", err)
	}
	// After a rotation the break sits in an archive: still the previous copy's audit.jsonl.
	rotated := filepath.Join(dir, "audit.20261105T000000000Z.jsonl")
	if err := os.Rename(filepath.Join(dir, backup.AuditFile), rotated); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(rotated)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	after := sealAuditLine(`"time":"2026-11-05T00:00:01.000Z","action":"signed_in"`, sha256Text(lines[len(lines)-1]))
	writeBackupFile(t, filepath.Join(dir, backup.AuditFile), after+"\n")
	if got, err := backup.CheckAuditChainSince(dir, prev); err != nil || got.Known != 1 {
		t.Fatalf("after a rotation: %+v, %v; want the break known", got, err)
	}
}

func TestBackupCheckAuditChainSince_NewBreakFails(t *testing.T) {
	prev := copyAuditFixture(t)
	dir := copyAuditFixture(t)
	unchainedAudit(t, dir)
	if _, err := backup.CheckAuditChainSince(dir, prev); err == nil || !strings.Contains(err.Error(), "unchained") {
		t.Fatalf("a break new since the previous copy: err = %v, want it to fail", err)
	}
	// An edit of a line the previous copy held intact is new damage.
	dir = copyAuditFixture(t)
	editAudit(t, filepath.Join(dir, backup.AuditFile), `"username":"bob"`, `"username":"eve"`)
	if _, err := backup.CheckAuditChainSince(dir, prev); err == nil || !strings.Contains(err.Error(), "edited") {
		t.Fatalf("an edited line: err = %v, want it to fail", err)
	}
}
