//go:build linux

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

func platformSupported() bool {
	_, err := exec.LookPath("systemctl")
	return err == nil
}

func platformConfigPath() string {
	if x := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); x != "" {
		return filepath.Join(x, "systemd", "user", SystemdUnitName)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "systemd", "user", SystemdUnitName)
}

// runSystemctl runs systemctl --user; tests may override it.
var runSystemctl = func(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func platformStatus() Info {
	cfgPath := platformConfigPath()
	info := Info{
		Supported:  platformSupported(),
		Platform:   "systemd",
		ConfigPath: cfgPath,
		LogPath:    LogPath(DefaultDataDir()),
	}
	if cfgPath != "" {
		if b, err := os.ReadFile(cfgPath); err == nil {
			info.Installed = true
			prog, port, dataDir, logPath := ParseSystemdUnit(string(b))
			info.Program = prog
			info.Port = port
			info.DataDir = dataDir
			if logPath != "" {
				info.LogPath = logPath
			}
		}
	}
	if !info.Supported {
		return info
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if out, err := runSystemctl(ctx, "show", "--property=ActiveState,SubState,MainPID,LoadState", SystemdUnitName); err == nil {
		info.Loaded, info.Running, info.PID = parseSystemctlShow(out)
	}
	return info
}

func platformWriteConfig(spec Spec) (string, error) {
	if !platformSupported() {
		return "", ErrUnsupported
	}
	cfgPath := platformConfigPath()
	if cfgPath == "" {
		return "", errors.New("daemon: cannot resolve ~/.config/systemd/user path")
	}
	home, _ := os.UserHomeDir()
	norm, err := normalizeSpec(spec, "linux", home)
	if err != nil {
		return "", err
	}
	unit, err := RenderSystemdUnit(norm)
	if err != nil {
		return "", err
	}
	if norm.LogPath != "" {
		if err := os.MkdirAll(filepath.Dir(norm.LogPath), 0o755); err != nil {
			return "", fmt.Errorf("daemon: create log directory: %w", err)
		}
	}
	if err := writeFileAtomic(cfgPath, []byte(unit), 0o644); err != nil {
		return "", fmt.Errorf("daemon: write systemd unit: %w", err)
	}
	return cfgPath, nil
}

func platformInstall(spec Spec) error {
	if _, err := platformWriteConfig(spec); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if out, err := runSystemctl(ctx, "daemon-reload"); err != nil {
		return fmt.Errorf("daemon: systemctl daemon-reload failed: %v (%s)", err, strings.TrimSpace(out))
	}
	if out, err := runSystemctl(ctx, "enable", SystemdUnitName); err != nil {
		return fmt.Errorf("daemon: systemctl enable failed: %v (%s)", err, strings.TrimSpace(out))
	}
	if out, err := runSystemctl(ctx, "restart", SystemdUnitName); err != nil {
		return fmt.Errorf("daemon: systemctl restart failed: %v (%s)", err, strings.TrimSpace(out))
	}
	return nil
}

func platformUninstall() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if platformSupported() {
		_, _ = runSystemctl(ctx, "disable", "--now", SystemdUnitName)
	}
	cfgPath := platformConfigPath()
	if cfgPath != "" {
		if err := os.Remove(cfgPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("daemon: remove systemd unit: %w", err)
		}
	}
	if platformSupported() {
		_, _ = runSystemctl(ctx, "daemon-reload")
	}
	return nil
}

func platformRestart(ctx context.Context) error {
	if !platformSupported() {
		return ErrUnsupported
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
	}
	_, _ = runSystemctl(ctx, "daemon-reload")
	if out, err := runSystemctl(ctx, "restart", SystemdUnitName); err != nil {
		return fmt.Errorf("daemon: systemctl restart failed: %v (%s)", err, strings.TrimSpace(out))
	}
	return nil
}
