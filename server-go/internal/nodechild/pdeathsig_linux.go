package nodechild

import "syscall"

// On Linux the kernel also kills the child when the Go server dies.
func setPdeathsig(a *syscall.SysProcAttr) { a.Pdeathsig = syscall.SIGKILL }
