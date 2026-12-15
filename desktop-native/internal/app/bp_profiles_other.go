//go:build !darwin && !linux

package app

import "github.com/yetone/alma/desktop-native/internal/api"

// bpCatalog: cookie import is on macOS and Linux only (bp_cookies_other.go).
var bpCatalog []bpBrowser

func bpInstalled(string, string) bool { return false }

func bpScanExtraProfiles(string, func(string) bool) ([]api.BpProfile, []bpMissing) {
	return nil, nil
}
