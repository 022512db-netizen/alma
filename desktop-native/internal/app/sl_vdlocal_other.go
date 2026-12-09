//go:build !darwin

package app

import "github.com/yetone/alma/desktop-native/internal/herdr"

// The phone's display is macOS only (sl_vdlocal_darwin.go).
func slVDWatchLocal(func() (herdr.SlVirtualDisplayInfo, herdr.SlVDWindows, bool)) func() {
	return func() {}
}
