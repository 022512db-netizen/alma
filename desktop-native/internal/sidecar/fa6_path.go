package sidecar

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Origin runs fix-path in its main process before the server starts
// (main.ts ensurePathFixed): an app started from Finder, the Dock or a
// desktop entry gets launchd's or the session's minimal PATH, without
// Homebrew, nvm, ~/.local/bin and the like, and the server, MCP servers,
// ACP agents and Bash tools inherit it. fa6FixPath does the same once per
// process, before the first server starts: PATH becomes the login shell's
// ($SHELL -ilc), followed by the entries only this process had.

var fa6PathOnce sync.Once

// fa6TimedOut is whether the last fa6ShellPath ran out of time.
var fa6TimedOut atomic.Bool

const fa6EnvMark = "_ALMA_SHELL_ENV_"

var fa6ANSI = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

// fa6FixPath merges the login shell's PATH into the process's (darwin and
// linux; ALMA_FA6_NO_FIXPATH=1 skips it).
func fa6FixPath() {
	if runtime.GOOS == "windows" || os.Getenv("ALMA_FA6_NO_FIXPATH") == "1" {
		return
	}
	fa6PathOnce.Do(func() {
		start := time.Now()
		shellPath := fa6ShellPath(10 * time.Second)
		if shellPath == "" && fa6TimedOut.Load() {
			// A profile can be slow only while the machine boots, the
			// first shell warming the caches the second one reads: one
			// longer wait still yields its PATH (T3Code #35033).
			shellPath = fa6ShellPath(20 * time.Second)
		}
		before := os.Getenv("PATH")
		merged := fa6MergePath(shellPath, before)
		if runtime.GOOS == "darwin" && shellPath == "" {
			// fix-path's fallback when the shell gives nothing.
			merged = fa6MergePath("/opt/homebrew/bin:/usr/local/bin", before)
		}
		if merged != before {
			os.Setenv("PATH", merged)
			log.Printf("PATH from the login shell in %v: %s", time.Since(start).Round(time.Millisecond), merged)
		}
	})
}

// fa6ShellPath is PATH in the environment of an interactive login shell,
// or "".
func fa6ShellPath(timeout time.Duration) string {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/sh"
		if runtime.GOOS == "darwin" {
			sh = "/bin/zsh"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, sh, "-ilc", "printf '%s' '"+fa6EnvMark+"'; env; printf '%s' '"+fa6EnvMark+"'; exit")
	// As shell-env: oh-my-zsh must not ask to update.
	cmd.Env = append(os.Environ(), "DISABLE_AUTO_UPDATE=true", "ZSH_TMUX_AUTOSTARTED=true", "ZSH_TMUX_AUTOSTART=false")
	cmd.WaitDelay = time.Second // a shell that leaves a child holding stdout
	fa6NoTerminal(cmd)
	out, err := cmd.Output()
	fa6TimedOut.Store(ctx.Err() == context.DeadlineExceeded)
	if err != nil && len(out) == 0 {
		log.Printf("login shell %s: %v", sh, err)
		return ""
	}
	return fa6ParseShellPath(string(out))
}

// fa6ParseShellPath finds PATH between the marks of fa6ShellPath's output.
func fa6ParseShellPath(out string) string {
	parts := strings.Split(out, fa6EnvMark)
	if len(parts) < 3 {
		return ""
	}
	for _, line := range strings.Split(fa6ANSI.ReplaceAllString(parts[1], ""), "\n") {
		if v, ok := strings.CutPrefix(line, "PATH="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// fa6MergePath is first's entries, then those of second it lacks.
func fa6MergePath(first, second string) string {
	seen := map[string]bool{}
	var out []string
	for _, list := range []string{first, second} {
		for _, d := range filepath.SplitList(list) {
			if d == "" || seen[d] {
				continue
			}
			seen[d] = true
			out = append(out, d)
		}
	}
	return strings.Join(out, string(os.PathListSeparator))
}
