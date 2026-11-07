//go:build !darwin

package app

import (
	"errors"

	"github.com/egoist/mygo"
)

// gwcNativeGrab: only macOS has a native window grab with the system's
// own corners and shadow; elsewhere the capture is Window.CapturePage and
// the compose step draws the corners and shadow, as Electron does off mac.
func gwcNativeGrab(*mygo.Window) ([]byte, error) {
	return nil, errors.New("native window capture is macOS only")
}
