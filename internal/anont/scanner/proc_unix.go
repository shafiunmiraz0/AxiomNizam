//go:build unix

package scanner

import (
	"os/exec"
	"syscall"
	"time"
)

// configureProcess puts the child in its own process group and kills the
// whole group on cancellation/timeout, so BBOT's helper subprocesses do not
// outlive the scan.
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 10 * time.Second
}
