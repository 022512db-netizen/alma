//go:build !windows

package system

import "context"

func runWindowsShell(context.Context, string) (string, bool) { return "", false }
