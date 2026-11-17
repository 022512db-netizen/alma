//go:build !windows

package terminal

import "golang.org/x/sys/unix"

// foreground reports what holds the terminal: busy when a process group
// other than the shell's is in the foreground (a running command, an
// editor, a server), with that group leader's name where the system
// gives it. ok is false when the terminal cannot be asked.
func (p *unixProc) foreground() (busy bool, name string, ok bool) {
	if p.cmd.Process == nil {
		return false, "", false
	}
	rc, err := p.master.SyscallConn()
	if err != nil {
		return false, "", false
	}
	pgid, ierr := 0, error(nil)
	if err := rc.Control(func(fd uintptr) { pgid, ierr = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP) }); err != nil || ierr != nil || pgid <= 0 {
		return false, "", false
	}
	if pgid == p.cmd.Process.Pid {
		return false, "", true
	}
	return true, procName(pgid), true
}
