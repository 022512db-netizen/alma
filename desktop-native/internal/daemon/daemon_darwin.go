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
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	target := launchdServiceTarget()
	domain := launchdDomain()

	// Tear down any previous registration so launchd loads the updated plist cleanly.
	_, _ = runLaunchctl(ctx, "bootout", target)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		pctx, pcancel := context.WithTimeout(ctx, time.Second)
		_, perr := runLaunchctl(pctx, "print", target)
		pcancel()
		if perr != nil {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}

	_, _ = runLaunchctl(ctx, "enable", target)
	out, err := runLaunchctl(ctx, "bootstrap", domain, cfgPath)
	if err != nil {
		// If launchd reports already bootstrapped, force a kickstart.
		if kout, kerr := runLaunchctl(ctx, "kickstart", "-k", target); kerr != nil {
			return fmt.Errorf("daemon: launchctl bootstrap failed: %v (%s); kickstart: %v (%s)",
				err, strings.TrimSpace(out), kerr, strings.TrimSpace(kout))
		}
	}
	return nil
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
