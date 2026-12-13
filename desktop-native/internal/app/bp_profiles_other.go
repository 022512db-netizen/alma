//go:build !darwin && !linux

package app

// bpCatalog: cookie import is on macOS and Linux only (bp_cookies_other.go).
var bpCatalog []bpBrowser

func bpInstalled(string, string) bool { return false }
