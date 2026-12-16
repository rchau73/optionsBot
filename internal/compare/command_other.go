//go:build !unix

package compare

import "os/exec"

// killGroupOnCancel: no process groups here; the context kills c alone and
// CommandWaitDelay bounds the wait for its children.
func killGroupOnCancel(*exec.Cmd) {}
