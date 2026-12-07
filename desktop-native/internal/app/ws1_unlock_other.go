//go:build !windows

package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ws1UnlockRow: Windows only (ws1_unlock_windows.go). A Mac unlocks from
// the phone through its helper, with nothing to install.
func (a *App) ws1UnlockRow(*ui.Context, *theme.Palette) {}
