//go:build unix

package bun

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	sigTerm = "SIGTERM"
	sigKill = "SIGKILL"
)

// setProcAttr puts bun in its own process group, so a timeout or a cancel
// reaches what the script spawned too.
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// procTree is bun's process group.
type procTree struct{ pgid int }

func newProcTree(cmd *exec.Cmd) *procTree { return &procTree{pgid: cmd.Process.Pid} }

// kill signals the group; true when the signal was sent (child.killed).
func (t *procTree) kill(sig string) bool {
	if t == nil || t.pgid <= 1 || t.pgid == syscall.Getpgrp() {
		return false
	}
	s := syscall.SIGTERM
	if sig == sigKill {
		s = syscall.SIGKILL
	}
	return syscall.Kill(-t.pgid, s) == nil
}

// exitStatus is the 'exit' event's (code, signal); signal "" is null.
func (t *procTree) exitStatus(ps *os.ProcessState) (int, string) {
	if ps == nil {
		return -1, ""
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return -1, unix.SignalName(ws.Signal())
	}
	return ps.ExitCode(), ""
}

func (t *procTree) release() {}
