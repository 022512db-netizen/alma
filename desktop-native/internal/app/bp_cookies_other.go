//go:build !darwin && !linux

package app

import (
	"errors"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// bpReadChromiumCookies: profiles are only listed on macOS and Linux
// (bp_profiles_other.go), so other platforms never get here.
func bpReadChromiumCookies(api.BpProfile) ([]mygo.Cookie, error) {
	return nil, errors.New("cookie import is only supported on macOS and Linux")
}
