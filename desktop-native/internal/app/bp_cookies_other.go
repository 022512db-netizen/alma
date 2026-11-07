//go:build !darwin

package app

import (
	"errors"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// bpReadChromiumCookies: the server only lists profiles on macOS
// (chromeProfileImporter.ts is darwin-only), so other platforms never
// get here.
func bpReadChromiumCookies(api.BpProfile) ([]mygo.Cookie, error) {
	return nil, errors.New("cookie import is only supported on macOS")
}
