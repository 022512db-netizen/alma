//go:build linux

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// bpCatalog is where Chromium-family browsers keep their profiles on
// Linux: ~/.config, then the Flatpak and Snap sandboxes.
var bpCatalog = bpLinuxCatalog

// bpInstalled reports whether one of the browser's commands is on PATH,
// or it is installed as a Flatpak.
func bpInstalled(home, app string) bool {
	for _, e := range bpCatalog {
		if e.App != app {
			continue
		}
		for _, b := range e.Bins {
			if _, err := exec.LookPath(b); err == nil {
				return true
			}
		}
		for _, d := range e.Dirs {
			// .var/app/<id>/… exists once a Flatpak has been installed and run.
			if parts := strings.Split(d, "/"); len(parts) > 2 && parts[0] == ".var" && parts[1] == "app" {
				id := parts[2]
				for _, fp := range []string{"/var/lib/flatpak/app/" + id, filepath.Join(home, ".local/share/flatpak/app", id)} {
					if _, err := os.Stat(fp); err == nil {
						return true
					}
				}
			}
		}
	}
	return false
}

func bpScanExtraProfiles(string, func(string) bool) ([]api.BpProfile, []bpMissing) {
	return nil, nil
}
