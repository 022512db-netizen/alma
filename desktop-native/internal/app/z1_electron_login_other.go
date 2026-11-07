//go:build !windows

package app

// z1ElectronLoginItem: macOS keeps the login item of the same bundle
// (Alma.app, com.yetone.alma) across the update; Electron has none on
// Linux.
func z1ElectronLoginItem() bool { return false }
