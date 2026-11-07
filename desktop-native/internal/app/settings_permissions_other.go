//go:build !darwin

package app

import "runtime"

// permProbeOS is getPlatformPermissions() off macOS: no permission story,
// so the page says none are needed.
func permProbeOS() permPlatform {
	return permPlatform{platform: permNodePlatform(runtime.GOOS), supported: false}
}

func permRequestOS(string) {}

// permNodePlatform is process.platform for GOOS.
func permNodePlatform(goos string) string {
	if goos == "windows" {
		return "win32"
	}
	return goos
}
