//go:build linux

package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// platformLookupDaemonKey reads the generic secret stored by mygo.Secrets
// (org.freedesktop.Secret.Generic, attributes service + account) via
// secret-tool when libsecret-tools is available and a Secret Service runs.
func platformLookupDaemonKey(ctx context.Context, service, account string) (string, error) {
	bin, err := exec.LookPath("secret-tool")
	if err != nil {
		return "", errors.ErrUnsupported
	}
	cmd := exec.CommandContext(ctx, bin, "lookup", "service", service, "account", account)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 && len(strings.TrimSpace(string(ee.Stderr))) == 0 {
			return "", ErrDaemonKeyNotFound
		}
		return "", fmt.Errorf("secret-tool lookup %q/%q: %w", service, account, err)
	}
	val := strings.TrimSpace(string(out))
	if val == "" {
		return "", ErrDaemonKeyNotFound
	}
	return val, nil
}

// platformFallbackDaemonKey reads the 0600 mirrored key file written by
// desktop-native's ks_keyfile.go on Linux when the Secret Service keyring is
// locked or unavailable in a headless systemd user session.
func platformFallbackDaemonKey(dataDir string) (string, error) {
	for _, p := range mirroredKeyFilePaths(dataDir) {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if s := strings.TrimSpace(string(b)); s != "" {
			return s, nil
		}
	}
	return "", ErrDaemonKeyNotFound
}
