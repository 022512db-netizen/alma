package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The App Icon choice outside the running process: syncBundleIcon
// (electron/services/bundleIcon.ts) writes it onto the macOS .app bundle so
// Launchpad / Finder / a quit Dock tile match, and syncDesktopEntryIcon
// (linuxDesktopIcon.ts) points an AppImage's user .desktop entries at it.

// appIconFile copies the chosen portrait's PNG into the data dir (an
// AppImage's resources vanish at quit) and returns its path, or "" for the
// default icon.
func appIconFile(key string) string {
	if key != "alt1" {
		return ""
	}
	dir := filepath.Join(filepath.Dir(recentPath()), "app-icon")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	p := filepath.Join(dir, "alma-alt1.png")
	if b, err := os.ReadFile(p); err == nil && string(b) == string(menusIconAlt1) {
		return p
	}
	if os.WriteFile(p, menusIconAlt1, 0o644) != nil {
		return ""
	}
	return p
}

// appIconSync is syncBundleIcon(force) + syncDesktopEntryIcon for key.
func appIconSync(key string, force bool) {
	appIconSyncOS(key, force) // app_icon_sync_{darwin,other}.go
	if p := os.Getenv("APPIMAGE"); p != "" {
		if n := appIconSyncDesktop(p, appIconFile(key), appUserApplicationsDir()); n > 0 {
			fmt.Fprintf(os.Stderr, "[AppIcon] Updated %d desktop entries\n", n)
		}
	}
}

// appIconBundleStamp is "<build>:<icon>": an update replaces the bundle
// (and the executable), which can keep the Icon\r marker while
// LaunchServices re-registers the default icon.
func appIconBundleStamp(key string) string {
	name := "alma"
	if key == "alt1" {
		name = "alma-alt1"
	}
	build := "0"
	if exe, err := os.Executable(); err == nil {
		if st, err := os.Stat(exe); err == nil {
			build = fmt.Sprint(st.ModTime().Unix(), "-", st.Size())
		}
	}
	return build + ":" + name
}

func appIconStampPath() string {
	return filepath.Join(filepath.Dir(recentPath()), "bundle-icon.json")
}

// appIconBundleNeedsApply is syncBundleIcon's non-forced check.
func appIconBundleNeedsApply(custom, hasMarker bool, applied, stamp string) bool {
	if !custom && !hasMarker {
		return false
	}
	return applied != stamp || custom != hasMarker
}

var appIconBundleDelay = 10 * time.Second

// ---- Linux AppImage .desktop entries (linuxDesktopIcon.ts) ----

const appIconOriginalKey = "X-Alma-Original-Icon"

func appUserApplicationsDir() string {
	if d := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); d != "" {
		return filepath.Join(d, "applications")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "share", "applications")
}

var appDesktopGroup = regexp.MustCompile(`^\s*\[.*\]\s*$`)

func appDesktopRange(lines []string) (int, int, bool) {
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "[Desktop Entry]" {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	end := start + 1
	for end < len(lines) && !appDesktopGroup.MatchString(lines[end]) {
		end++
	}
	return start + 1, end, true
}

func appDesktopIsKey(l, k string) bool { return strings.HasPrefix(strings.TrimLeft(l, " \t"), k+"=") }
func appDesktopValue(l string) string  { return strings.TrimSpace(l[strings.Index(l, "=")+1:]) }

// appDesktopLaunches is desktopEntryLaunches.
func appDesktopLaunches(content string, paths []string) bool {
	lines := strings.Split(content, "\n")
	s, e, ok := appDesktopRange(lines)
	if !ok {
		return false
	}
	for _, l := range lines[s:e] {
		if !appDesktopIsKey(l, "Exec") {
			continue
		}
		cmd := appDesktopValue(l)
		for _, p := range paths {
			at := strings.Index(cmd, p)
			if at < 0 {
				continue
			}
			if n := at + len(p); n == len(cmd) || strings.ContainsRune(" \"'", rune(cmd[n])) {
				return true
			}
		}
		return false
	}
	return false
}

func appDesktopAppend(g []string, line string) []string {
	at := len(g)
	for at > 0 && strings.TrimSpace(g[at-1]) == "" {
		at--
	}
	out := append(append(append([]string{}, g[:at]...), line), g[at:]...)
	return out
}

// appDesktopRewrite is rewriteDesktopIcon; ok is false when nothing changes.
func appDesktopRewrite(content, icon string, restore bool) (string, bool) {
	lines := strings.Split(content, "\n")
	s, e, ok := appDesktopRange(lines)
	if !ok {
		return "", false
	}
	group := lines[s:e]
	iconAt, origAt := -1, -1
	for i, l := range group {
		if iconAt < 0 && appDesktopIsKey(l, "Icon") {
			iconAt = i
		}
		if origAt < 0 && appDesktopIsKey(l, appIconOriginalKey) {
			origAt = i
		}
	}
	var next []string
	if restore {
		if origAt < 0 {
			return "", false
		}
		orig := appDesktopValue(group[origAt])
		for i, l := range group {
			if i == origAt || (orig == "" && i == iconAt) {
				continue
			}
			if i == iconAt {
				l = "Icon=" + orig
			}
			next = append(next, l)
		}
		if orig != "" && iconAt < 0 {
			next = appDesktopAppend(next, "Icon="+orig)
		}
	} else {
		if origAt >= 0 && iconAt >= 0 && appDesktopValue(group[iconAt]) == icon {
			return "", false
		}
		next = append([]string{}, group...)
		if origAt < 0 {
			was := ""
			if iconAt >= 0 {
				was = appDesktopValue(group[iconAt])
			}
			next = appDesktopAppend(next, appIconOriginalKey+"="+was)
		}
		if iconAt >= 0 {
			next[iconAt] = "Icon=" + icon
		} else {
			next = appDesktopAppend(next, "Icon="+icon)
		}
	}
	out := append(append(append([]string{}, lines[:s]...), next...), lines[e:]...)
	return strings.Join(out, "\n"), true
}

// appIconSyncDesktop is syncLinuxDesktopIcon: icon "" restores.
func appIconSyncDesktop(appImage, icon, dir string) int {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	paths := []string{appImage}
	if r, err := filepath.EvalSymlinks(appImage); err == nil && r != appImage {
		paths = append(paths, r)
	}
	n := 0
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".desktop") {
			continue
		}
		f := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(f)
		if err != nil || !appDesktopLaunches(string(b), paths) {
			continue
		}
		next, ok := appDesktopRewrite(string(b), icon, icon == "")
		if !ok {
			continue
		}
		if os.WriteFile(f, []byte(next), 0o644) == nil {
			n++
		}
	}
	return n
}
