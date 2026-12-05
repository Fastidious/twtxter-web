//go:build unix

package pod

import (
	"os/exec"
	"syscall"
)

// isolate runs the hook in its own session, as twtxter does: no
// controlling terminal, so ssh and git fail fast instead of waiting on a
// prompt nobody sees, and a timeout kills the whole process group, so
// nothing it started outlives it.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
