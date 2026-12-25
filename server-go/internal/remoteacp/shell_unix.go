//go:build !windows

package remoteacp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func resolveShell(shellOpt string) (string, string, error) {
	opt := strings.TrimSpace(shellOpt)
	if opt == "" {
		opt = "auto"
	}
	low := strings.ToLower(opt)

	switch low {
	case "auto", "bash", "git-bash":
		if p, err := exec.LookPath("bash"); err == nil && p != "" {
			return "bash", p, nil
		}
		if st, err := os.Stat("/bin/bash"); err == nil && !st.IsDir() {
			return "bash", "/bin/bash", nil
		}
		if low == "bash" || low == "git-bash" {
			return "", "", fmt.Errorf("未在本机找到 bash，请通过 --shell 指定完整路径")
		}
		if p, err := exec.LookPath("sh"); err == nil && p != "" {
			return "sh", p, nil
		}
		return "sh", "/bin/sh", nil
	case "sh":
		if p, err := exec.LookPath("sh"); err == nil && p != "" {
			return "sh", p, nil
		}
		return "sh", "/bin/sh", nil
	case "pwsh", "powershell":
		if p, err := exec.LookPath("pwsh"); err == nil && p != "" {
			return low, p, nil
		}
		if low == "powershell" {
			if p, err := exec.LookPath("powershell"); err == nil && p != "" {
				return low, p, nil
			}
		}
		return low, low, nil
	case "cmd":
		return "cmd", "", nil
	default:
		st, err := os.Stat(opt)
		if err != nil || st.IsDir() {
			return "", "", fmt.Errorf("指定的 shell 路径不存在：%s", opt)
		}
		base := strings.ToLower(filepath.Base(opt))
		switch {
		case strings.Contains(base, "bash"):
			return "bash", opt, nil
		case strings.Contains(base, "pwsh"), strings.Contains(base, "powershell"):
			return "powershell", opt, nil
		default:
			ext := filepath.Ext(base)
			label := strings.TrimSuffix(base, ext)
			if label == "" {
				label = "custom"
			}
			return label, opt, nil
		}
	}
}

func buildShellCommand(shellName, shellExe, command string) (string, []string) {
	switch shellName {
	case "powershell", "pwsh":
		exe := shellExe
		if exe == "" {
			exe = shellName
		}
		return exe, []string{"-NoProfile", "-Command", command}
	default:
		exe := shellExe
		if exe == "" {
			exe = "/bin/sh"
		}
		return exe, []string{"-c", command}
	}
}

func augmentShellEnv(env []string, shellName, _ string) []string {
	if shellName == "bash" || shellName == "sh" {
		env = setEnvKV(env, "LANG", "C.UTF-8")
		env = setEnvKV(env, "LC_ALL", "C.UTF-8")
	}
	return env
}
