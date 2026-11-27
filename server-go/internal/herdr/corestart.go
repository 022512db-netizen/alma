package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// CoreStartTimeout is startWith's 30 s per command.
const CoreStartTimeout = 30 * time.Second

// Run is core-setup.ts Run: one command, its stdout, an error carrying
// its last stderr line.
type Run func(ctx context.Context, file string, args []string, env []string, noTerminal bool) error

// StartCore is HerdrCoreSetup.startWith: `herdr-core server start` through
// the login shell (so it gets the user's PATH and variables), or straight
// when the shell fails; straight on Windows. env is Node's process.env.
func StartCore(ctx context.Context, bin string, env []string, goos string, run Run) error {
	if run == nil {
		run = runCommand
	}
	if goos == "windows" {
		return run(ctx, bin, []string{"server", "start"}, env, false)
	}
	shell := lookup(env, "SHELL")
	if !filepath.IsAbs(shell) {
		shell = "/bin/zsh"
	}
	quoted := "'" + strings.ReplaceAll(bin, "'", `'\''`) + "'"
	err := run(ctx, shell, []string{"-ilc", "exec " + quoted + " server start"}, env, true)
	if err == nil {
		return nil
	}
	// A login shell that fails (a broken rc file, no such shell) shouldn't keep herdr down.
	if run(ctx, bin, []string{"server", "start"}, env, false) == nil {
		return nil
	}
	return err
}

func lookup(env []string, k string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], k+"="); ok {
			return v
		}
	}
	return ""
}

// runCommand is core-setup.ts defaultRun: killed with SIGKILL at the
// timeout, in a session of its own with noTerminal (off Windows).
func runCommand(ctx context.Context, file string, args []string, env []string, noTerminal bool) error {
	ctx, cancel := context.WithTimeout(ctx, CoreStartTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, file, args...)
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	procAttr(cmd, noTerminal)
	err := cmd.Run()
	if err == nil {
		return nil
	}
	why := ""
	for _, l := range strings.Split(strings.TrimSpace(stderr.String()), "\n") {
		if l != "" {
			why = l
		}
	}
	if why == "" {
		why = err.Error()
	}
	return errors.New(readableError(why))
}

// readableError is core-setup.ts readableError: hc reports a failure as
// JSON, and the message is what the user reads.
func readableError(line string) string {
	var v struct {
		Error *struct {
			Message any `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(line), &v) == nil && v.Error != nil {
		if m, ok := v.Error.Message.(string); ok && m != "" {
			return m
		}
	}
	return line
}
