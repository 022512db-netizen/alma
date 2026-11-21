//go:build darwin

package app

// Profile discovery for "Reuse a browser login" (chromeProfileImporter.ts's
// listImportableProfiles). It runs here, in the app, because the cookies
// are read here too (bpReadChromiumCookies): asking the server listed the
// browsers of whatever Mac the server runs on, which is not this one when
// Alma is connected to a remote or cloud server.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// bpCatalog is MAC_CATALOG: source, app name, user data dir under
// ~/Library/Application Support.
var bpCatalog = [][3]string{
	{"chrome", "Google Chrome", "Google/Chrome"},
	{"chrome-beta", "Google Chrome Beta", "Google/Chrome Beta"},
	{"chrome-dev", "Google Chrome Dev", "Google/Chrome Dev"},
	{"chrome-canary", "Google Chrome Canary", "Google/Chrome Canary"},
	{"chromium", "Chromium", "Chromium"},
	{"edge", "Microsoft Edge", "Microsoft Edge"},
	{"brave", "Brave", "BraveSoftware/Brave-Browser"},
	{"arc", "Arc", "Arc/User Data"},
	{"vivaldi", "Vivaldi", "Vivaldi"},
}

var bpProfileDir = regexp.MustCompile(`^Profile \d+$`)

func bpHasCookies(profile string) bool {
	for _, p := range []string{filepath.Join(profile, "Network", "Cookies"), filepath.Join(profile, "Cookies")} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// bpMissing is a browser on this Mac the scan found nothing to import
// from, and why: the popover says so, rather than leaving it out without
// a word.
type bpMissing struct {
	AppName string
	Why     bpMissingWhy
}

type bpMissingWhy int

const (
	bpNeverOpened bpMissingWhy = iota // installed, no profile data yet
	bpUnreadable                      // its profile data can't be read
	bpNoCookies                       // profiles, none with a cookie database
)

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

// bpListProfiles lists the Chromium-family profiles under home that have a
// cookie database, in catalog order, Default before Profile 1, 2, ….
func bpListProfiles(home string) []api.BpProfile {
	out, _ := bpScanProfiles(home, func(string) bool { return false })
	return out
}

// bpScanProfiles is bpListProfiles, and the browsers that are on this Mac
// (installed says which apps are) but have no profile to import from.
func bpScanProfiles(home string, installed func(app string) bool) ([]api.BpProfile, []bpMissing) {
	out := []api.BpProfile{}
	var missing []bpMissing
	for _, e := range bpCatalog {
		root := filepath.Join(home, "Library", "Application Support", e[2])
		raw, err := os.ReadFile(filepath.Join(root, "Local State"))
		if errors.Is(err, fs.ErrNotExist) {
			if st, serr := os.Stat(root); serr == nil && st.IsDir() {
				raw, err = nil, nil // no Local State, profile directories all the same
			} else {
				if installed(e[1]) {
					missing = append(missing, bpMissing{e[1], bpNeverOpened})
				}
				continue
			}
		}
		if err != nil {
			// Unreadable, as chromeProfileImporter.ts: the profile
			// directories are still listed, only without their names.
			log.Printf("browser profiles: %s: %v", e[1], err)
		}
		var ls struct {
			Profile struct {
				InfoCache map[string]struct {
					Name     string `json:"name"`
					UserName string `json:"user_name"`
					GaiaName string `json:"gaia_name"`
				} `json:"info_cache"`
			} `json:"profile"`
		}
		_ = json.Unmarshal(raw, &ls) // a corrupt Local State still lists the directories
		dirs := map[string]bool{}
		for d := range ls.Profile.InfoCache {
			dirs[d] = true
		}
		ents, err := os.ReadDir(root)
		if err != nil {
			log.Printf("browser profiles: %s: %v", e[1], err)
			missing = append(missing, bpMissing{e[1], bpUnreadable})
			continue
		}
		for _, d := range ents {
			if d.IsDir() && (d.Name() == "Default" || bpProfileDir.MatchString(d.Name())) {
				dirs[d.Name()] = true
			}
		}
		found := false
		names := make([]string, 0, len(dirs))
		for d := range dirs {
			names = append(names, d)
		}
		sort.Slice(names, func(i, j int) bool { return bpDirLess(names[i], names[j]) })
		for _, d := range names {
			p := filepath.Join(root, d)
			if !bpHasCookies(p) {
				continue
			}
			found = true
			info := ls.Profile.InfoCache[d]
			name := info.Name
			if name == "" {
				name = d
			}
			out = append(out, api.BpProfile{
				ID: e[0] + ":" + d, Source: e[0], AppName: e[1],
				ProfileName: name, ProfileDirectoryName: d, ProfilePath: p, RootPath: root,
				HasCookies: true, GaiaName: info.GaiaName, UserName: info.UserName,
			})
		}
		if !found {
			log.Printf("browser profiles: %s: no profile with a cookie database under %s", e[1], root)
			missing = append(missing, bpMissing{e[1], bpNoCookies})
		}
	}
	return out, missing
}

// bpDirLess orders Default first, then Profile N by number, then the rest by name.
func bpDirLess(a, b string) bool {
	rank := func(s string) (int, int) {
		if s == "Default" {
			return 0, 0
		}
		var n int
		if bpProfileDir.MatchString(s) {
			for _, c := range s[len("Profile "):] {
				n = n*10 + int(c-'0')
			}
			return 1, n
		}
		return 2, 0
	}
	ra, na := rank(a)
	rb, nb := rank(b)
	if ra != rb {
		return ra < rb
	}
	if na != nb {
		return na < nb
	}
	return a < b
}
