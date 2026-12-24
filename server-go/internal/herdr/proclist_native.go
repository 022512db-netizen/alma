package herdr

import (
	"slices"

	"github.com/yetone/alma/server-go/internal/macproc"
)

// nativeProcesses is `ps -A -ww -o pid=,ppid=,etime=,command=` asked of the
// kernel, on macOS: the list is read every few seconds while a terminal
// runs something that has to be looked for, and each ps was a fork of the
// server and 70 ms of CPU, nearly all of it reading the command lines of
// processes nobody asks about. A command line is read when it is wanted
// (Processes.At): the few processes under the terminals'.
func nativeProcesses() (*Processes, bool) {
	procs := &Processes{By: map[int]ProcessInfo{}, command: macproc.Command}
	if !macproc.Each(func(p macproc.Proc) {
		info := ProcessInfo{PPID: p.PPID, Start: p.Start}
		if p.Zombie {
			info.Command, info.read = "<defunct>", true
		}
		procs.set(p.PID, info)
	}) || len(procs.Order) == 0 {
		return nil, false
	}
	// The kernel's newest come first; ps goes by pid.
	slices.Sort(procs.Order)
	return procs, true
}
