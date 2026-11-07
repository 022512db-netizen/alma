//go:build !windows

package app

// Fa6WindowsIdentity sets Electron's AppUserModelID on Windows
// (fa6_aumid_windows.go); elsewhere there is none.
func Fa6WindowsIdentity() {}

// Fa6ProcessAppUserModelID is "" off Windows.
func Fa6ProcessAppUserModelID() string { return "" }
