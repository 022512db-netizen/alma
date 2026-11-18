//go:build !windows

package terminal

import (
	"strings"

	"golang.org/x/sys/unix"
)

// foreground is terminalManager.foreground over node-pty's pty.process:
// the terminal's foreground process group leader's name (pty_getproc: the
// kernel's p_comm on macOS, argv[0] from /proc/<pgrp>/cmdline on Linux),
// falling back to the spawned file when that cannot be read; busy when its
// basename is not the session's shell name. ok is false for a remote
// session (shellName "") or a terminal that cannot be asked.
//
// Like Node, the comparison is by name, not by process group: a shell file
// whose process reports another name (macOS's /bin/sh runs as "bash") is
// listed busy with that name even at its prompt.
func (p *unixProc) foreground(shellName string) (busy bool, name string, ok bool) {
	if shellName == "" || p.cmd.Process == nil {
		return false, "", false
	}
	rc, err := p.master.SyscallConn()
	if err != nil {
		return false, "", false
	}
	fg := ""
	pgid, ierr := 0, error(nil)
	if err := rc.Control(func(fd uintptr) { pgid, ierr = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP) }); err == nil && ierr == nil && pgid > 0 {
		fg = procName(pgid)
	}
	if fg == "" {
		fg = p.file
	}
	if fg == "" {
		return false, "", false
	}
	name = fg
	if i := strings.LastIndexAny(fg, `\/`); i >= 0 && i < len(fg)-1 {
		name = fg[i+1:]
	}
	if name == shellName {
		return false, "", true
	}
	return true, name, true
}
