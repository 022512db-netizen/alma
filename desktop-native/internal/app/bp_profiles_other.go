//go:build !darwin

package app

import "github.com/yetone/alma/desktop-native/internal/api"

// bpListProfiles: cookie import is macOS-only (bp_cookies_other.go).
func bpListProfiles(string) []api.BpProfile { return []api.BpProfile{} }
