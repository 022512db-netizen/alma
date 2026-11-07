//go:build !darwin

package app

// Trackpad haptics are macOS only (electron/haptics.ts: every call is a
// silent no-op elsewhere).
const c4HapticSupported = false

func c4HapticPulse(string) {}
