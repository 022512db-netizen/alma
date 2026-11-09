//go:build darwin

package app

// slScreenAccess is systemPreferences.getMediaAccessStatus('screen') ===
// 'granted' (Screen Recording), known on macOS only.
func slScreenAccess() (granted, known bool) { return permScreenGranted(), true }

// slAXAccess is systemPreferences.isTrustedAccessibilityClient(false),
// known on macOS only.
func slAXAccess() (granted, known bool) { return permAccessibilityGranted(), true }
