//go:build windows

package turns

import (
	"os"
	"syscall"
)

// Windows keeps Bash in Node (cmd/PowerShell quoting, taskkill trees).
const bashNativeSupported = false

func bashSysProcAttr() *syscall.SysProcAttr { return nil }

func bashKillTree(p *os.Process, _ syscall.Signal) { _ = p.Kill() }

func bashSignalName(*os.ProcessState) string { return "" }
