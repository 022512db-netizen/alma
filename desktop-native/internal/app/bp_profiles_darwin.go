//go:build darwin

package app

import (
	"os"
	"path/filepath"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// bpCatalog is chromeProfileImporter.ts's MAC_CATALOG.
var bpCatalog = []bpBrowser{
	{Source: "chrome", App: "Google Chrome", Dirs: []string{"Library/Application Support/Google/Chrome"}},
	{Source: "chrome-beta", App: "Google Chrome Beta", Dirs: []string{"Library/Application Support/Google/Chrome Beta"}},
	{Source: "chrome-dev", App: "Google Chrome Dev", Dirs: []string{"Library/Application Support/Google/Chrome Dev"}},
	{Source: "chrome-canary", App: "Google Chrome Canary", Dirs: []string{"Library/Application Support/Google/Chrome Canary"}},
	{Source: "chromium", App: "Chromium", Dirs: []string{"Library/Application Support/Chromium"}},
	{Source: "edge", App: "Microsoft Edge", Dirs: []string{"Library/Application Support/Microsoft Edge"}},
	{Source: "brave", App: "Brave", Dirs: []string{"Library/Application Support/BraveSoftware/Brave-Browser"}},
	{Source: "arc", App: "Arc", Dirs: []string{"Library/Application Support/Arc/User Data"}},
	{Source: "vivaldi", App: "Vivaldi", Dirs: []string{"Library/Application Support/Vivaldi"}},
}

// bpInstalled reports whether the browser's app is installed on this Mac.
func bpInstalled(home, app string) bool {
	dirs := []string{
		"/Applications",
		filepath.Join(home, "Applications"),
		"/System/Applications",
		"/System/Volumes/Preboot/Cryptexes/App/System/Applications",
	}
	for _, d := range dirs {
		if st, err := os.Stat(filepath.Join(d, app+".app")); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

// bpScanExtraProfiles discovers non-Chromium browsers on macOS (Safari).
func bpScanExtraProfiles(home string, installed func(app string) bool) ([]api.BpProfile, []bpMissing) {
	return bpScanSafari(home, installed)
}
