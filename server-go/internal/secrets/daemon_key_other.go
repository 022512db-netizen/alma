//go:build !darwin && !linux && !windows

package secrets

import (
	"context"
	"errors"
)

func platformLookupDaemonKey(context.Context, string, string) (string, error) {
	return "", errors.ErrUnsupported
}

func platformFallbackDaemonKey(string) (string, error) {
	return "", ErrDaemonKeyNotFound
}
