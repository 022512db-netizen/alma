//go:build darwin

package app

import (
	"os"
	"path/filepath"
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

// bpInstalled reports whether the browser's app is in /Applications or
// ~/Applications.
func bpInstalled(home, app string) bool {
	for _, d := range []string{"/Applications", filepath.Join(home, "Applications")} {
		if st, err := os.Stat(filepath.Join(d, app+".app")); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}
