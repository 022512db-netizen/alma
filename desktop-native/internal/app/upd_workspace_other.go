//go:build !linux && !windows && !darwin

package app

import "context"

func updOSWorkspaceSupportsPlatform(string) bool                                   { return false }
func updCaptureOSWorkspacePlatform(context.Context, uintptr) *updOSWorkspace       { return nil }
func updRestoreOSWorkspacePlatform(context.Context, *updOSWorkspace, uintptr) bool { return false }
