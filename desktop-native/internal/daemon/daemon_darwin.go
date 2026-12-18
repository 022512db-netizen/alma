//go:build darwin

package daemon

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func platformSupported() bool { return true }

func platformConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Library", "LaunchAgents", LaunchdLabel+".plist")
}

func launchdDomain() string {
	return fmt.Sprintf("gui/%d", os.Getuid())
}

func launchdServiceTarget() string {
	return launchdDomain() + "/" + LaunchdLabel
}

// runLaunchctl runs launchctl; tests may override it.
var runLaunchctl = func(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "/bin/launchctl", args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func platformStatus() Info {
	cfgPath := platformConfigPath()
	info := Info{
		Supported:  true,
		Platform:   "launchd",
		ConfigPath: cfgPath,
		LogPath:    LogPath(DefaultDataDir()),
	}
	if cfgPath != "" {
		if b, err := os.ReadFile(cfgPath); err == nil {
			info.Installed = true
			prog, port, dataDir, logPath := ParseLaunchdPlist(b)
			info.Program = prog
			info.Port = port
			info.DataDir = dataDir
			if logPath != "" {
				info.LogPath = logPath
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if out, err := runLaunchctl(ctx, "print", launchdServiceTarget()); err == nil {
		info.Loaded, info.Running, info.PID = parseLaunchctlPrint(out)
	}
	return info
}

func platformWriteConfig(spec Spec) (string, error) {
	cfgPath := platformConfigPath()
	if cfgPath == "" {
		return "", errors.New("daemon: cannot resolve ~/Library/LaunchAgents path")
	}
	home, _ := os.UserHomeDir()
	norm, err := normalizeSpec(spec, "darwin", home)
	if err != nil {
		return "", err
	}
	plist, err := RenderLaunchdPlist(norm)
	if err != nil {
		return "", err
	}
	if norm.LogPath != "" {
		if err := os.MkdirAll(filepath.Dir(norm.LogPath), 0o755); err != nil {
			return "", fmt.Errorf("daemon: create log directory: %w", err)
		}
	}
	if err := writeFileAtomic(cfgPath, []byte(plist), 0o644); err != nil {
		return "", fmt.Errorf("daemon: write LaunchAgent plist: %w", err)
	}
	return cfgPath, nil
}

func platformInstall(spec Spec) error {
	cfgPath, err := platformWriteConfig(spec)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	target := launchdServiceTarget()
	domain := launchdDomain()

	// Tear down any previous registration so launchd loads the updated plist
	// cleanly. The old server can take several seconds to stop (it closes its
	// bots and the database first), and launchd keeps the job until it has.
	_, _ = runLaunchctl(ctx, "bootout", target)
	waitUnloaded(ctx, target, unloadWait)

	_, _ = runLaunchctl(ctx, "enable", target)
	return bootstrapWithRetry(ctx, domain, target, cfgPath)
}

// How long an install waits for the old job to leave launchd, and how long
// it waits between tries of a bootstrap that failed. Tests shorten them.
var (
	unloadWait     = 10 * time.Second
	bootstrapDelay = 300 * time.Millisecond
	sleepCtx       = func(ctx context.Context, d time.Duration) {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
)

// waitUnloaded polls launchctl print until launchd no longer knows target,
// for at most limit.
func waitUnloaded(ctx context.Context, target string, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		pctx, pcancel := context.WithTimeout(ctx, time.Second)
		_, perr := runLaunchctl(pctx, "print", target)
		pcancel()
		if perr != nil {
			return
		}
		sleepCtx(ctx, 150*time.Millisecond)
	}
}

// bootstrapWithRetry loads the plist, and keeps trying until ctx ends.
//
// A bootstrap that lands while launchd is still removing the old job fails
// with "5: Input/output error", and a kickstart straight after fails with 37
// because by then the job is gone. One try left the background service
// stopped after an update until the user turned it off and on again
// (Discord: Daniel). When a try fails and the job is loaded (already
// bootstrapped, or an old one that never left), it is restarted instead.
func bootstrapWithRetry(ctx context.Context, domain, target, cfgPath string) error {
	delay := bootstrapDelay
	var lastErr error
	for {
		out, err := runLaunchctl(ctx, "bootstrap", domain, cfgPath)
		if err == nil {
			return nil
		}
		lastErr = fmt.Errorf("daemon: launchctl bootstrap failed: %v (%s)", err, strings.TrimSpace(out))
		if _, perr := runLaunchctl(ctx, "print", target); perr == nil {
			kout, kerr := runLaunchctl(ctx, "kickstart", "-k", target)
			if kerr == nil {
				return nil
			}
			lastErr = fmt.Errorf("%w; kickstart: %v (%s)", lastErr, kerr, strings.TrimSpace(kout))
		}
		sleepCtx(ctx, delay)
		if ctx.Err() != nil {
			return lastErr
		}
		if delay *= 2; delay > 2*time.Second {
			delay = 2 * time.Second
		}
	}
}

func platformUninstall() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = runLaunchctl(ctx, "bootout", launchdServiceTarget())
	cfgPath := platformConfigPath()
	if cfgPath != "" {
		if err := os.Remove(cfgPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("daemon: remove LaunchAgent plist: %w", err)
		}
	}
	return nil
}

func platformRestart(ctx context.Context) error {
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
	}
	target := launchdServiceTarget()
	out, err := runLaunchctl(ctx, "kickstart", "-k", target)
	if err == nil {
		return nil
	}
	// If not loaded yet, bootstrap the installed plist.
	cfgPath := platformConfigPath()
	if cfgPath == "" {
		return fmt.Errorf("daemon: launchctl kickstart failed: %v (%s)", err, strings.TrimSpace(out))
	}
	if _, serr := os.Stat(cfgPath); serr != nil {
		return fmt.Errorf("daemon: service not installed (%s)", cfgPath)
	}
	_, _ = runLaunchctl(ctx, "enable", target)
	if bout, berr := runLaunchctl(ctx, "bootstrap", launchdDomain(), cfgPath); berr != nil {
		return fmt.Errorf("daemon: launchctl bootstrap failed: %v (%s)", berr, strings.TrimSpace(bout))
	}
	return nil
}
