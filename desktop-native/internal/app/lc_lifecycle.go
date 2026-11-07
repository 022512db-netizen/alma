package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// userData/lifecycle.log (origin electron/lifecycleLog.ts): one line per
// launch, quit request and exit, so an "Alma quit by itself" report can be
// attributed afterwards (menu, update install, relaunch, a signal, the OS).
// Writes are synchronous: they happen a handful of times per process, the
// last ones while it exits. The file is capped, not rotated.

const lcLogMax = 1 << 20 // LIFECYCLE_LOG_MAX_BYTES

var lc struct {
	mu        sync.Mutex
	reason    string
	installed bool
}

// lcPath is the log file; a seam for tests.
var lcPath = func() string {
	d := fa6UserData()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "lifecycle.log")
}

// lcNow is Date's clock; a seam for tests.
var lcNow = time.Now

// lcAppend is appendLifecycle: `<ISO time> pid=<pid> v=<version> <event>
// [<detail JSON>]`.
func lcAppend(event string, detail map[string]any) {
	file := lcPath()
	if file == "" {
		return
	}
	line := lcNow().UTC().Format("2006-01-02T15:04:05.000Z") + " pid=" + strconv.Itoa(os.Getpid()) + " v=" + gb1AppVersion() + " " + event
	if detail != nil {
		if b, err := json.Marshal(detail); err == nil {
			line += " " + string(b)
		}
	}
	line += "\n"
	lc.mu.Lock()
	defer lc.mu.Unlock()
	var size int64
	if st, err := os.Stat(file); err == nil {
		size = st.Size()
	}
	if size+int64(len(line)) > lcLogMax {
		return
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return // logging never breaks launch or quit
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}

// lcNoteQuit is noteQuitReason: why the app is about to quit; the first
// reason of a quit wins.
func lcNoteQuit(reason string, detail map[string]any) {
	lc.mu.Lock()
	if lc.reason == "" {
		lc.reason = reason
	}
	lc.mu.Unlock()
	lcAppend("quit-requested reason="+reason, detail)
}

// lcQuitReason is getQuitReason.
func lcQuitReason() string {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	if lc.reason == "" {
		return "unattributed (Cmd+Q, Dock/tray quit, OS logout or shutdown)"
	}
	return lc.reason
}

// lcPlatform is process.platform.
func lcPlatform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

// LcInstall is installLifecycleLog: main calls it once, in the instance
// that holds the lock, after Fa6Logs.
func LcInstall() {
	lc.mu.Lock()
	if lc.installed {
		lc.mu.Unlock()
		return
	}
	lc.installed = true
	lc.mu.Unlock()
	lcAppend("launch", map[string]any{"platform": lcPlatform()})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { lcAppend("before-quit reason="+lcQuitReason(), nil) })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { lcAppend("will-quit", nil) })
	mygo.App.OnQuit(func() { lcAppend("quit exitCode=0", nil) })
}
