//go:build unix

package tests

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"optionsbot/internal/compare"
)

// cmd/labrun's runner (#982, review of #987): `go run ./cmd/compare` starts
// a compiled child that outlives `go` when only `go` is killed. At the time
// limit the whole process group is killed, so the runner returns at once and
// the child never writes into the report afterwards.
func TestLabCommandRunner_KillsChildThatOutlivesParent(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "compare.sh")
	// The child holds the pipes, as go run's compiled cmd/compare does.
	body := "#!/bin/sh\nsleep 30 &\necho $! > \"$1\"\nwait\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(dir, "child.pid")
	run := compare.CommandRunner("sh "+script, 300*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	start := time.Now()
	_, err := run(context.Background(), []string{pidFile})
	if err == nil || !strings.Contains(err.Error(), "took longer than 300ms") {
		t.Fatalf("err %v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the runner waited %s for the child", took)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	// Killed: gone once reaped (an orphan is reaped by init).
	deadline := time.Now().Add(5 * time.Second)
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the child %d outlived the runner", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A command that ends in time: its output, or its last error line.
func TestLabCommandRunner_OutputAndError(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	out, err := compare.CommandRunner("echo", time.Minute, log)(context.Background(), []string{"a", "b"})
	if err != nil || out != "a b\n" {
		t.Errorf("out %q, err %v", out, err)
	}
	_, err = compare.CommandRunner("sh -c", time.Minute, log)(context.Background(), []string{"echo first >&2; echo why >&2; exit 1"})
	if err == nil || err.Error() != "why" {
		t.Errorf("err %v", err)
	}
	if _, err := compare.CommandRunner("", time.Minute, log)(context.Background(), nil); err == nil {
		t.Error("an empty command: want an error")
	}
}
