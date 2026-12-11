//go:build !windows

package ghstatus

import (
	"os"
	"os/exec"
)

func notDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func hideWindow(*exec.Cmd) {}
