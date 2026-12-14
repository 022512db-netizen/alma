//go:build windows

package feishubridge

import "os/exec"

func isolateConsumer(*exec.Cmd) {}
