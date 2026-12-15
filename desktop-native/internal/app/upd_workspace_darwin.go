//go:build darwin

package app

import "context"

// macOS exposes no public API for moving a window to an arbitrary Mission Control Space.
func updOSWorkspaceSupportsPlatform(string) bool                                   { return false }
func updCaptureOSWorkspacePlatform(context.Context, uintptr) *updOSWorkspace       { return nil }
func updRestoreOSWorkspacePlatform(context.Context, *updOSWorkspace, uintptr) bool { return false }
