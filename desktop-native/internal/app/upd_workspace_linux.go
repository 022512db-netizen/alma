//go:build linux

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func updOSWorkspaceSupportsPlatform(backend string) bool {
	switch backend {
	case "hyprland":
		return strings.TrimSpace(os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")) != ""
	case "sway":
		return strings.TrimSpace(os.Getenv("SWAYSOCK")) != ""
	case "niri":
		return strings.TrimSpace(os.Getenv("NIRI_SOCKET")) != ""
	case "x11":
		return strings.TrimSpace(os.Getenv("DISPLAY")) != ""
	default:
		return false
	}
}

func updLinuxResolveTool(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range []string{"/usr/bin", "/usr/local/bin", "/bin"} {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return name
}

func updLinuxReadParentPID(pid int) int {
	if pid <= 1 {
		return 0
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	return updParseProcStatPPID(string(b))
}

func updLinuxRunCmd(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, updLinuxResolveTool(name), args...)
	cmd.WaitDelay = 200 * time.Millisecond
	out, err := cmd.Output()
	return string(out), err
}

func updLinuxPlatformEnv() updLinuxEnv {
	return updLinuxEnv{
		Getenv:       os.Getenv,
		PID:          os.Getpid,
		ParentPID:    updLinuxReadParentPID,
		Run:          updLinuxRunCmd,
		PollInterval: updOSWorkspacePollInterval,
	}
}

func updCaptureOSWorkspacePlatform(ctx context.Context, _ uintptr) *updOSWorkspace {
	return updLinuxCaptureWith(ctx, updLinuxPlatformEnv())
}

func updRestoreOSWorkspacePlatform(ctx context.Context, target *updOSWorkspace, _ uintptr) bool {
	return updLinuxRestoreWith(ctx, updLinuxPlatformEnv(), target)
}
