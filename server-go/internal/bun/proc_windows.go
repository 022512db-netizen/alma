package bun

import (
	"os"
	"os/exec"
	"sync"

	"golang.org/x/sys/windows"
)

const (
	sigTerm = "SIGTERM"
	sigKill = "SIGKILL"
)

func setProcAttr(*exec.Cmd) {}

// procTree is a Job Object holding bun and what it starts, so a kill
// reaches the whole tree (TerminateProcess alone would leave the script's
// children running).
type procTree struct {
	mu   sync.Mutex
	job  windows.Handle
	proc *os.Process
	sig  string // the last signal sent: libuv reports it as the exit's signal
}

func newProcTree(cmd *exec.Cmd) *procTree {
	t := &procTree{proc: cmd.Process}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return t
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return t
	}
	defer windows.CloseHandle(h)
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		_ = windows.CloseHandle(job)
		return t
	}
	t.job = job
	return t
}

// kill ends the tree (Windows has no SIGTERM); true when it was sent.
func (t *procTree) kill(sig string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	var err error
	if t.job != 0 {
		err = windows.TerminateJobObject(t.job, 1)
	} else {
		err = t.proc.Kill()
	}
	if err != nil {
		return false
	}
	t.sig = sig
	return true
}

func (t *procTree) exitStatus(ps *os.ProcessState) (int, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sig != "" {
		return -1, t.sig
	}
	if ps == nil {
		return -1, ""
	}
	return ps.ExitCode(), ""
}

// release closes the job; processes still in it keep running, as Node
// leaves a finished script's children alone.
func (t *procTree) release() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job != 0 {
		_ = windows.CloseHandle(t.job)
		t.job = 0
	}
}
