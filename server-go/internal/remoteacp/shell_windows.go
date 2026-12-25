//go:build windows

package remoteacp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func isWSLBashShim(pathStr string) bool {
	norm := strings.ToLower(strings.ReplaceAll(pathStr, "/", "\\"))
	return strings.HasSuffix(norm, "\\system32\\bash.exe") ||
		strings.HasSuffix(norm, "\\sysnative\\bash.exe") ||
		strings.Contains(norm, "\\windowsapps\\")
}

// FindWindowsGitBash 按优先级查找本机真实 Git Bash 可执行文件并排除 WSL shim。
func FindWindowsGitBash() string {
	var candidates []string

	if gitExe, err := exec.LookPath("git"); err == nil && gitExe != "" {
		if abs, err := filepath.Abs(gitExe); err == nil {
			p1 := filepath.Dir(filepath.Dir(abs))
			p2 := filepath.Dir(p1)
			for _, parent := range []string{p1, p2} {
				candidates = append(candidates,
					filepath.Join(parent, "usr", "bin", "bash.exe"),
					filepath.Join(parent, "bin", "bash.exe"),
				)
			}
		}
	}

	if bashExe, err := exec.LookPath("bash"); err == nil && bashExe != "" && !isWSLBashShim(bashExe) {
		candidates = append(candidates, bashExe)
	}

	var roots []string
	for _, k := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			roots = append(roots, filepath.Join(v, "Git"))
		}
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		roots = append(roots, filepath.Join(localApp, "Programs", "Git"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		roots = append(roots, filepath.Join(home, "scoop", "apps", "git", "current"))
	}
	for _, drive := range []string{"C:", "D:", "E:", "F:"} {
		roots = append(roots,
			drive+"\\Program Files\\Git",
			drive+"\\Program Files (x86)\\Git",
			drive+"\\Git",
			drive+"\\msys64",
		)
	}
	for _, r := range roots {
		candidates = append(candidates,
			filepath.Join(r, "usr", "bin", "bash.exe"),
			filepath.Join(r, "bin", "bash.exe"),
		)
	}

	seen := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		key := strings.ToLower(filepath.Clean(c))
		if seen[key] {
			continue
		}
		seen[key] = true
		if isWSLBashShim(c) {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func resolveShell(shellOpt string) (string, string, error) {
	opt := strings.TrimSpace(shellOpt)
	if opt == "" {
		opt = "auto"
	}
	low := strings.ToLower(opt)

	switch low {
	case "cmd":
		return "cmd", "", nil
	case "powershell", "pwsh":
		if low == "pwsh" {
			if p, err := exec.LookPath("pwsh"); err == nil && p != "" {
				return "pwsh", p, nil
			}
			return "pwsh", "pwsh", nil
		}
		if p, err := exec.LookPath("powershell"); err == nil && p != "" {
			return "powershell", p, nil
		}
		if p, err := exec.LookPath("pwsh"); err == nil && p != "" {
			return "powershell", p, nil
		}
		return "powershell", "powershell", nil
	case "sh":
		if p, err := exec.LookPath("sh"); err == nil && p != "" {
			return "sh", p, nil
		}
		return "sh", "sh", nil
	case "auto", "bash", "git-bash":
		if found := FindWindowsGitBash(); found != "" {
			return "git-bash", found, nil
		}
		if low == "bash" || low == "git-bash" {
			return "", "", fmt.Errorf("未在本机找到 Git Bash（bash.exe），请安装 Git for Windows 或通过 --shell 指定完整路径")
		}
		return "cmd", "", nil
	default:
		st, err := os.Stat(opt)
		if err != nil || st.IsDir() {
			return "", "", fmt.Errorf("指定的 shell 路径不存在：%s", opt)
		}
		base := strings.ToLower(filepath.Base(opt))
		switch {
		case strings.Contains(base, "bash"):
			return "git-bash", opt, nil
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
	case "git-bash", "bash", "sh":
		if shellExe != "" {
			return shellExe, []string{"-c", command}
		}
	case "powershell", "pwsh":
		if shellExe != "" {
			return shellExe, []string{"-NoProfile", "-Command", command}
		}
	}
	comspec := strings.TrimSpace(os.Getenv("COMSPEC"))
	if comspec == "" {
		comspec = "cmd.exe"
	}
	return comspec, []string{"/c", command}
}

func augmentShellEnv(env []string, shellName, shellExe string) []string {
	if shellName != "git-bash" && shellName != "bash" {
		return env
	}
	env = setEnvKV(env, "LANG", "C.UTF-8")
	env = setEnvKV(env, "LC_ALL", "C.UTF-8")
	env = setEnvKV(env, "MSYS_NO_PATHCONV", "1")
	env = setEnvKV(env, "MSYS2_ARG_CONV_EXCL", "*")
	if shellExe == "" {
		return env
	}
	absExe, err := filepath.Abs(shellExe)
	if err != nil {
		absExe = shellExe
	}
	binDir := filepath.Dir(absExe)
	parentDir := filepath.Dir(binDir)
	gitRoot := parentDir
	if strings.EqualFold(filepath.Base(binDir), "bin") && strings.EqualFold(filepath.Base(parentDir), "usr") {
		gitRoot = filepath.Dir(parentDir)
	}
	extraDirs := []string{binDir}
	for _, sub := range []string{
		filepath.Join(gitRoot, "usr", "bin"),
		filepath.Join(gitRoot, "mingw64", "bin"),
		filepath.Join(gitRoot, "cmd"),
	} {
		if st, err := os.Stat(sub); err == nil && st.IsDir() {
			extraDirs = append(extraDirs, sub)
		}
	}

	curPath, _ := envLookup(env, "PATH")
	var curParts []string
	seen := make(map[string]bool)
	if curPath != "" {
		for _, p := range filepath.SplitList(curPath) {
			if p != "" {
				curParts = append(curParts, p)
				seen[strings.ToLower(filepath.Clean(p))] = true
			}
		}
	}
	var prepend []string
	for _, d := range extraDirs {
		key := strings.ToLower(filepath.Clean(d))
		if !seen[key] {
			seen[key] = true
			prepend = append(prepend, d)
		}
	}
	if len(prepend) > 0 {
		joined := strings.Join(append(prepend, curParts...), string(os.PathListSeparator))
		env = setEnvKV(env, "PATH", joined)
	}
	return env
}
