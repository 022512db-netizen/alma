package app

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// bgdBrowser is a browser on this computer the extension goes into.
type bgdBrowser struct {
	ID   string
	Name string
	Page string // its extensions page
	run  string // the app's name on macOS, the program elsewhere
	used time.Time
}

// bgdName is the browser's everyday name.
func bgdName(app string) string {
	return strings.TrimPrefix(strings.TrimPrefix(app, "Google "), "Microsoft ")
}

func bgdPage(id string) string {
	switch {
	case strings.HasPrefix(id, "edge"):
		return "edge://extensions"
	case id == "brave":
		return "brave://extensions"
	case id == "vivaldi":
		return "vivaldi://extensions"
	}
	return "chrome://extensions"
}

// bgdFind lists the browsers here built on Chromium, the most recently used
// first: a browser writes its Local State all the time it runs. Tests
// replace it.
var bgdFind = func() []bgdBrowser {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return bgdSort(bgdInstalled(home))
}

func bgdSort(l []bgdBrowser) []bgdBrowser {
	slices.SortStableFunc(l, func(a, b bgdBrowser) int { return b.used.Compare(a.used) })
	return l[:min(len(l), 4)]
}

// bgdUsed is when the browser last wrote its state under root.
func bgdUsed(root string) time.Time {
	st, err := os.Stat(filepath.Join(root, "Local State"))
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}

// bgdOpensPages is whether a browser can be told to open its extensions
// page. On macOS an app is handed the address and opens it; given it on the
// command line, as on Windows and Linux, Chromium drops its own pages and
// shows a new tab.
var bgdOpensPages = func() bool { return runtime.GOOS == "darwin" }

// bgdOpenPage brings the browser up on its extensions page, or just up
// where it doesn't take the address. bgdStart brings it up. Tests replace
// both.
var (
	bgdOpenPage = func(b bgdBrowser) {
		if bgdOpensPages() {
			bgdRun(b, b.Page)
			return
		}
		bgdRun(b, "")
	}
	bgdStart = func(b bgdBrowser) { bgdRun(b, "") }
)

func bgdRun(b bgdBrowser, page string) {
	if b.run == "" {
		return
	}
	cmd := exec.Command(b.run)
	if runtime.GOOS == "darwin" {
		args := []string{"-a", b.run}
		if page != "" {
			args = append(args, page)
		}
		cmd = exec.Command("/usr/bin/open", args...)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("open %s: %v", b.Name, err)
		return
	}
	if err := cmd.Wait(); err != nil {
		log.Printf("open %s: %v", b.Name, err)
	}
}

func bgdBase(path string) string {
	return path[strings.LastIndexAny(path, `/\`)+1:]
}
