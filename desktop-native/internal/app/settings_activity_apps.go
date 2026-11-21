package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// Sensitive apps are bundle IDs, which nobody knows by heart: an app can be
// picked from /Applications or dropped from Finder instead, and its bundle
// ID is read from its Info.plist.

// activityAppBundleID is the CFBundleIdentifier of the .app at path, "" when
// it is not an app bundle. Info.plist is XML for most apps; plutil reads the
// binary ones too.
func activityAppBundleID(path string) string {
	if !strings.HasSuffix(strings.TrimRight(path, "/"), ".app") {
		return ""
	}
	plist := filepath.Join(path, "Contents", "Info.plist")
	b, err := os.ReadFile(plist)
	if err != nil {
		return ""
	}
	if id := strings.TrimSpace(asPlistString(string(b), "CFBundleIdentifier")); id != "" { // as_service.go
		return id
	}
	out, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", plist).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// activityAddApps appends the bundle IDs of the apps at paths to the
// sensitive-apps list, skipping ones already there; it reports whether any
// was added.
func (a *App) activityAddApps(st *activityState, paths []string) bool {
	have := map[string]bool{}
	cur := activityList(a.activityCfg(), "sensitiveApps")
	if a.activityCfg() == nil {
		cur = activityList(activityDefaults(), "sensitiveApps")
	}
	next := make([]any, 0, len(cur)+len(paths))
	for _, id := range cur {
		have[id] = true
		next = append(next, id)
	}
	added := false
	for _, p := range paths {
		if id := activityAppBundleID(p); id != "" && !have[id] {
			have[id] = true
			next = append(next, id)
			added = true
		}
	}
	if added {
		ids := make([]string, 0, len(next))
		for _, id := range next {
			ids = append(ids, id.(string))
		}
		st.apps = strings.Join(ids, "\n")
		a.activityUpdate(map[string]any{"sensitiveApps": next})
	}
	return added
}

// activityPickApps opens the app picker at /Applications. It blocks, so it
// runs off the UI goroutine.
func (a *App) activityPickApps(st *activityState) {
	if !mygo.App.IsReady() {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			DefaultPath: "/Applications",
			Multiple:    true,
			Filters:     []mygo.FileFilter{{Name: "Applications", Extensions: []string{"app"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.update(func() { a.activityAddApps(st, paths) })
	}()
}
