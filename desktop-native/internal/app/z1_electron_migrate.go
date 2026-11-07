package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/egoist/mygo"
)

// Taking over from the Electron app. Installed Electron users get the
// native app through Electron's own auto-update (latest*.yml on
// updates.alma.now), installed over the Electron app in place. The first
// native launch then carries over what lived only in the Electron
// process: the main window's bounds and the renderer's localStorage. The
// backend data (alma.db, settings, workspaces) is shared already:
// sidecar.DataDir is Electron's userData.
//
// Z1MigrateElectron runs before the first window and is idempotent: the
// window state converts only from Electron's format, and the
// localStorage import runs once, recorded by a marker file.

// z1ElectronUserData is Electron's app.getPath('userData') of the "alma"
// package; tests point it elsewhere.
var z1ElectronUserData = func() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "alma")
}

// z1NativeUserData is mygo's PathUserData (UserConfigDir/Alma): the same
// directory as Electron's on macOS and Windows, ~/.config/Alma on Linux.
var z1NativeUserData = func() string {
	d, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return d
}

// z1MarkerPath records that the localStorage import ran.
var z1MarkerPath = func() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "alma-native", "electron-imported")
}

// z1LSMaxValue skips values larger than this (caches, drafts of whole
// documents): ui-prefs.json is rewritten whole on every change.
const z1LSMaxValue = 64 << 10

// Z1AppImageExitAfterInstall reports whether electron-updater's
// AppImageUpdater started this AppImage only to finish an install
// (APPIMAGE_EXIT_AFTER_INSTALL=true, run synchronously while the old app
// quits): the app must exit at once.
func Z1AppImageExitAfterInstall() bool {
	return runtime.GOOS == "linux" && os.Getenv("APPIMAGE_EXIT_AFTER_INSTALL") == "true"
}

// Z1MigrateElectron imports the Electron app's window bounds and
// localStorage. Call it before app.New and the first window.
func Z1MigrateElectron() {
	if os.Getenv("ALMA_NO_ELECTRON_IMPORT") == "1" {
		return
	}
	old, native := z1ElectronUserData(), z1NativeUserData()
	if old == "" || native == "" {
		return
	}
	z1MigrateWindowState(filepath.Join(old, "window-state.json"), filepath.Join(native, "window-state.json"))
	if !z1SameDir(old, native) {
		z1CopyIfAbsent(filepath.Join(old, "quick-chat-window-state.json"), filepath.Join(native, "quick-chat-window-state.json"))
	}
	marker := z1MarkerPath()
	if marker == "" {
		return
	}
	if _, err := os.Stat(marker); err == nil {
		return
	}
	z1ImportLocalStorage(filepath.Join(old, "Local Storage", "leveldb"))
	z1RemoveUpdaterCache()
	_ = os.MkdirAll(filepath.Dir(marker), 0o755)
	_ = os.WriteFile(marker, []byte("1\n"), 0o644)
}

func z1SameDir(a, b string) bool {
	sa, errA := os.Stat(a)
	sb, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(sa, sb)
	}
	if runtime.GOOS == "linux" {
		return a == b
	}
	return strings.EqualFold(a, b)
}

// z1ElectronWindowState is Electron's window-state.json (main.ts
// saveWindowState).
type z1ElectronWindowState struct {
	Width       *int  `json:"width"`
	Height      *int  `json:"height"`
	X           *int  `json:"x"`
	Y           *int  `json:"y"`
	IsMaximized *bool `json:"isMaximized"`
}

// z1MigrateWindowState rewrites Electron's state as mygo's
// {"main": WindowState}. src and dst are one file on macOS and Windows: a
// file already in mygo's format is left alone, as is an existing dst.
func z1MigrateWindowState(src, dst string) {
	b, err := os.ReadFile(src)
	if err != nil {
		return
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		return
	}
	if _, electron := top["width"]; !electron {
		return // mygo's format already (or unknown)
	}
	var e z1ElectronWindowState
	if json.Unmarshal(b, &e) != nil || e.Width == nil || e.Height == nil || *e.Width < 200 || *e.Height < 150 {
		return
	}
	if !z1SameDir(filepath.Dir(src), filepath.Dir(dst)) {
		if _, err := os.Stat(dst); !errors.Is(err, fs.ErrNotExist) {
			return
		}
	}
	st := mygo.WindowState{Width: *e.Width, Height: *e.Height}
	if e.X != nil && e.Y != nil {
		st.X, st.Y = *e.X, *e.Y
	} else {
		return // mygo has no "centered" state; let it place the window
	}
	if e.IsMaximized != nil {
		st.Maximized = *e.IsMaximized
	}
	out, err := json.MarshalIndent(map[string]mygo.WindowState{"main": st}, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if os.WriteFile(dst+".tmp", out, 0o644) == nil {
		_ = os.Rename(dst+".tmp", dst)
	}
}

func z1CopyIfAbsent(src, dst string) {
	if _, err := os.Stat(dst); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	_ = os.WriteFile(dst, b, 0o644)
}

// z1LSReadAll reads every live localStorage key of the leveldb at dir,
// preferring the packaged app's file:// origin over a dev server's.
func z1LSReadAll(dir string) map[string]string {
	files, _ := os.ReadDir(dir)
	type ent struct {
		c3LSEntry
		key string
	}
	best := map[string]ent{} // origin \x00 key
	add := func(userKey []byte, seq uint64, deleted bool, value []byte) {
		if len(userKey) < 3 || userKey[0] != '_' {
			return
		}
		i := bytes.IndexByte(userKey, 0)
		if i < 1 || i+1 >= len(userKey) {
			return
		}
		origin, enc, raw := string(userKey[1:i]), userKey[i+1], userKey[i+2:]
		var key string
		switch enc {
		case 1:
			r := make([]rune, len(raw))
			for j, c := range raw {
				r[j] = rune(c)
			}
			key = string(r)
		case 0:
			s, ok := c3LSValue(append([]byte{0}, raw...))
			if !ok {
				return
			}
			key = s
		default:
			return
		}
		id := origin + "\x00" + key
		if e, ok := best[id]; ok && e.seq >= seq {
			return
		}
		best[id] = ent{c3LSEntry{seq: seq, deleted: deleted, origin: origin, value: append([]byte{}, value...)}, key}
	}
	for _, f := range files {
		name := f.Name()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		switch filepath.Ext(name) {
		case ".log":
			c3LDBLog(raw, add)
		case ".ldb", ".sst":
			c3LDBTable(raw, add)
		}
	}
	var live []ent
	for _, e := range best {
		if !e.deleted {
			live = append(live, e)
		}
	}
	// file:// last, so it wins; else the newest write wins.
	sort.Slice(live, func(i, j int) bool {
		fi, fj := strings.HasPrefix(live[i].origin, "file://"), strings.HasPrefix(live[j].origin, "file://")
		if fi != fj {
			return fj
		}
		return live[i].seq < live[j].seq
	})
	out := map[string]string{}
	for _, e := range live {
		if v, ok := c3LSValue(e.value); ok {
			out[e.key] = v
		}
	}
	return out
}

// z1ImportLocalStorage merges the Electron localStorage into the native
// stores that stand in for it, never over a key the native app has set:
// ui-prefs.json (artPrefs: JSON values as such, other strings as JSON
// strings), native-local-storage.json (cvLocal), native-ui-local.json
// (pmLocal), and the files of the debug panel and the crew panel.
func z1ImportLocalStorage(dir string) {
	ls := z1LSReadAll(dir)
	if len(ls) == 0 {
		return
	}
	for k, v := range ls {
		if len(v) > z1LSMaxValue || strings.HasPrefix(k, "META:") {
			delete(ls, k)
		}
	}
	// ui-prefs.json
	artPrefsMu.Lock()
	prefs := artPrefsLoad()
	n := 0
	for k, v := range ls {
		if _, ok := prefs[k]; ok {
			continue
		}
		if json.Valid([]byte(v)) {
			prefs[k] = json.RawMessage(v)
		} else {
			b, _ := json.Marshal(v)
			prefs[k] = b
		}
		n++
	}
	if p := artPrefsPath(); p != "" && n > 0 {
		if all, err := json.Marshal(prefs); err == nil {
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = os.WriteFile(p, all, 0o644)
		}
	}
	artPrefsMu.Unlock()
	// native-local-storage.json
	cvLocalGet("") // loads
	cvLocal.mu.Lock()
	n = 0
	for k, v := range ls {
		if _, ok := cvLocal.m[k]; !ok {
			cvLocal.m[k] = v
			n++
		}
	}
	b, err := json.Marshal(cvLocal.m)
	cvLocal.mu.Unlock()
	if p := cvLocalPath(); p != "" && err == nil && n > 0 {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, b, 0o644)
	}
	// native-ui-local.json
	if v, ok := ls["alma-show-external-threads"]; ok {
		pmLocal.Lock()
		pmLocalLoad()
		_, set := pmLocal.m["alma-show-external-threads"]
		pmLocal.Unlock()
		if !set {
			pmLocalSet("alma-show-external-threads", v == "true")
		}
	}
	if v, ok := ls["debug-panel-geometry"]; ok && json.Valid([]byte(v)) {
		z1WriteIfAbsent(cvDbgGeoPath(), []byte(v))
	}
	if v, ok := ls["agent-crew-panel-width"]; ok {
		var w float64
		if json.Unmarshal([]byte(v), &w) == nil && w > 0 {
			z1WriteIfAbsent(cvCrewWidthPath(), []byte(v))
		}
	}
}

func z1WriteIfAbsent(p string, b []byte) {
	if p == "" {
		return
	}
	if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, b, 0o644)
}

// z1RemoveUpdaterCache deletes electron-updater's download cache
// (updaterCacheDirName "alma-updater"), which held the native installer
// that replaced Electron, and Squirrel.Mac's staging directory.
func z1RemoveUpdaterCache() {
	var dirs []string
	switch runtime.GOOS {
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs,
				filepath.Join(home, "Library", "Caches", "alma-updater"),
				filepath.Join(home, "Library", "Caches", "com.yetone.alma.ShipIt"))
		}
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			dirs = append(dirs, filepath.Join(d, "alma-updater"))
		}
	default:
		if d, err := os.UserCacheDir(); err == nil {
			dirs = append(dirs, filepath.Join(d, "alma-updater"))
		}
	}
	for _, d := range dirs {
		_ = os.RemoveAll(d)
	}
}

// Z1AfterReady carries over Electron's open-at-login entry, once the app
// is ready: on Windows Electron's Run value has the same name (the
// AppUserModelId com.yetone.alma, mygo's identifier) but no mygo login
// argument, so the setting would read as off.
func Z1AfterReady() {
	if z1ElectronLoginItem() && !mygo.App.OpenAtLogin() {
		_ = mygo.App.SetOpenAtLogin(true)
	}
}
