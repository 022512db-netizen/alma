//go:build !windows

package attachments

import "os/exec"

func hideWindow(*exec.Cmd) {}
