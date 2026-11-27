//go:build windows

package herdr

import (
	"context"
	"errors"
	"time"
)

// loginShellRun: Node reads no login shell on Windows.
func loginShellRun(context.Context, string, []string, time.Duration) (string, error) {
	return "", errors.New("no login shell on Windows")
}
