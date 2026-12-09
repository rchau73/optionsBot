//go:build unix

package compare

import (
	"os/exec"
	"syscall"
)

// killGroupOnCancel starts c in a process group of its own and, when its
// context ends, kills that whole group rather than c alone.
func killGroupOnCancel(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		return syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
	}
}
