//go:build windows

package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// hookShellCommand matches hooksManager.ts (sh -c when sh is on PATH, e.g.
// Git Bash / MSYS2) and falls back to ComSpec (cmd.exe /d /s /c) when sh is
// unavailable on Windows.
func hookShellCommand(command string, env []string) *exec.Cmd {
	if sh := findWindowsSh(env); sh != "" {
		return exec.Command(sh, "-c", command)
	}
	shell := envValueFold(env, "ComSpec")
	if shell == "" {
		shell = os.Getenv("ComSpec")
	}
	if shell == "" {
		shell = "cmd.exe"
	}
	cmd := exec.Command(shell)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:    `"` + shell + `" /d /s /c "` + command + `"`,
		HideWindow: true,
	}
	return cmd
}

func findWindowsSh(env []string) string {
	if pathVal := envValueFold(env, "PATH"); pathVal != "" {
		for _, dir := range filepath.SplitList(pathVal) {
			if dir == "" {
				continue
			}
			for _, name := range []string{"sh.exe", "sh"} {
				p := filepath.Join(dir, name)
				if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
					return p
				}
			}
		}
	}
	if sh, err := exec.LookPath("sh"); err == nil {
		return sh
	}
	return ""
}

func envValueFold(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		k, v, ok := strings.Cut(env[i], "=")
		if ok && strings.EqualFold(k, key) {
			return v
		}
	}
	return ""
}

func isolateHookProc(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
}

func terminateHookProc(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Kill()
}

func killHookProc(p *os.Process) {
	if p != nil {
		_ = p.Kill()
	}
}
