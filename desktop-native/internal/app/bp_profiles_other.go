//go:build !darwin

package app

import "github.com/yetone/alma/desktop-native/internal/api"

// bpListProfiles: cookie import is macOS-only (bp_cookies_other.go).
func bpListProfiles(string) []api.BpProfile { return []api.BpProfile{} }

type bpMissing struct {
	AppName string
	Why     bpMissingWhy
}

type bpMissingWhy int

const (
	bpNeverOpened bpMissingWhy = iota
	bpUnreadable
	bpNoCookies
)

func bpInstalled(string, string) bool { return false }

func bpScanProfiles(string, func(string) bool) ([]api.BpProfile, []bpMissing) {
	return []api.BpProfile{}, nil
}
