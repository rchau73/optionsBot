package compare

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"
)

// CommandWaitDelay is how long a stopped command's pipes may stay open
// before Wait gives up on them (#982): a child that outlives its parent
// never holds the runner past it.
const CommandWaitDelay = 10 * time.Second

// CommandRunner is cmd/labrun's CompareFunc: it runs cmdLine (e.g. "go run
// ./cmd/compare") with the arguments in its own process group, bounded by
// timeout and by the caller's context. At either limit the whole group is
// killed — `go run`'s compiled child too, so a stopped pass never writes into
// the report afterwards (#982). A failure's reason is the last line the
// command wrote to its error output.
func CommandRunner(cmdLine string, timeout time.Duration, log *slog.Logger) CompareFunc {
	return func(ctx context.Context, args []string) (string, error) {
		parts := strings.Fields(cmdLine)
		if len(parts) == 0 {
			return "", errors.New("-compare-cmd is empty")
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		c := exec.CommandContext(ctx, parts[0], append(parts[1:], args...)...)
		killGroupOnCancel(c)
		c.WaitDelay = CommandWaitDelay
		var stdout, stderr bytes.Buffer
		c.Stdout, c.Stderr = &stdout, &stderr
		log.Info("lab run started", "component", "lab", "args", strings.Join(args, " "))
		err := c.Run()
		if ctx.Err() != nil {
			return "", fmt.Errorf("the comparison took longer than %s", timeout)
		}
		if err != nil {
			if line := lastLine(stderr.String()); line != "" {
				return "", errors.New(line)
			}
			return "", err
		}
		return stdout.String(), nil
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
