//go:build darwin

package secrets

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// platformLookupDaemonKey reads the generic password stored by mygo.Secrets
// in the user's login Keychain via /usr/bin/security.
func platformLookupDaemonKey(ctx context.Context, service, account string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-w", "-s", service, "-a", account)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 44 { // errSecItemNotFound
			return "", ErrDaemonKeyNotFound
		}
		return "", fmt.Errorf("keychain lookup %q/%q: %w", service, account, err)
	}
	val := strings.TrimSpace(string(out))
	if val == "" {
		return "", ErrDaemonKeyNotFound
	}
	return val, nil
}

func platformFallbackDaemonKey(string) (string, error) {
	return "", ErrDaemonKeyNotFound
}
