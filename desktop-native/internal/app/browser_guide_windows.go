//go:build windows

package app

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// bgdInstalled asks App Paths, where a browser's installer names its
// program, for the user and then for the computer.
func bgdInstalled(home string) []bgdBrowser {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		local = filepath.Join(home, "AppData", "Local")
	}
	var l []bgdBrowser
	for _, e := range []struct{ id, app, exe, data string }{
		{"chrome", "Google Chrome", "chrome.exe", `Google\Chrome\User Data`},
		{"edge", "Microsoft Edge", "msedge.exe", `Microsoft\Edge\User Data`},
		{"brave", "Brave", "brave.exe", `BraveSoftware\Brave-Browser\User Data`},
		{"vivaldi", "Vivaldi", "vivaldi.exe", `Vivaldi\User Data`},
	} {
		run := bgdAppPath(e.exe)
		if run == "" {
			continue
		}
		l = append(l, bgdBrowser{ID: e.id, Name: bgdName(e.app), Page: bgdPage(e.id), run: run, used: bgdUsed(filepath.Join(local, e.data))})
	}
	return l
}

func bgdAppPath(exe string) string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("")
		k.Close()
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if err != nil || v == "" {
			continue
		}
		if _, err := os.Stat(v); err == nil {
			return v
		}
	}
	return ""
}
