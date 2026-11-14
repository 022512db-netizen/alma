package nodechild

import (
	"os/exec"
	"time"
)

func setProcAttr(*exec.Cmd) {}

// stopProcess waits for the child, whose stdin the caller has closed (its
// watchdog then exits), and kills it if it outlives timeout.
func stopProcess(cmd *exec.Cmd, timeout time.Duration, exited <-chan error) {
	select {
	case <-exited:
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		<-exited
	}
}
