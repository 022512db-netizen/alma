//go:build !darwin && !linux

package daemon

import (
	"context"
	"runtime"
)

func platformSupported() bool  { return false }
func platformConfigPath() string { return "" }

func platformStatus() Info {
	return Info{
		Supported: false,
		Platform:  runtime.GOOS,
	}
}

func platformWriteConfig(Spec) (string, error) { return "", ErrUnsupported }
func platformInstall(Spec) error               { return ErrUnsupported }
func platformUninstall() error                 { return ErrUnsupported }
func platformRestart(context.Context) error    { return ErrUnsupported }
