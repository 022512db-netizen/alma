//go:build !darwin

package app

import "github.com/egoist/mygo"

// c2ScreenSaverLevel: Windows and Linux keep AlwaysOnTop's topmost,
// which already sits over the taskbar as Electron's 'screen-saver' does.
func c2ScreenSaverLevel(w *mygo.Window) {}
