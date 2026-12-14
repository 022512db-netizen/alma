package app

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// View → Actual Size / Zoom In / Zoom Out (Cmd+0, Cmd+=, Cmd+-). Origin's
// viewMenu role zooms the focused page, and Chromium keeps the level per
// host, so the main window, Quick Chat and the other windows of the app's
// origin share it and it outlives a restart. mygo's zoom roles act on web
// pages only, so the app keeps one level, saved in userData, that uiSApply
// multiplies with ui.fontSize.

// fa6ZoomSteps are Chromium's zoom factors (kPresetZoomFactors).
var fa6ZoomSteps = []float64{0.25, 0.33, 0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3, 4, 5}

var fa6ZoomState struct {
	once   sync.Once
	mu     sync.Mutex
	saveMu sync.Mutex
	seq    uint64
	z      float64
}

// fa6ZoomFile is where the level is kept; a var for tests.
var fa6ZoomFile = func() string { return filepath.Join(fa6UserData(), "native-zoom") }

// fa6ZoomLevel is the zoom factor, 1 when none was set.
func fa6ZoomLevel() float64 {
	fa6ZoomState.once.Do(func() {
		fa6ZoomState.z = 1
		if b, err := os.ReadFile(fa6ZoomFile()); err == nil {
			if z, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil && z >= fa6ZoomSteps[0] && z <= fa6ZoomSteps[len(fa6ZoomSteps)-1] {
				fa6ZoomState.z = z
			}
		}
	})
	fa6ZoomState.mu.Lock()
	defer fa6ZoomState.mu.Unlock()
	return fa6ZoomState.z
}

// fa6ZoomNext is the step after cur in direction dir, 1 for dir 0.
func fa6ZoomNext(cur float64, dir int) float64 {
	switch {
	case dir > 0:
		for _, s := range fa6ZoomSteps {
			if s > cur+0.001 {
				return s
			}
		}
		return fa6ZoomSteps[len(fa6ZoomSteps)-1]
	case dir < 0:
		for i := len(fa6ZoomSteps) - 1; i >= 0; i-- {
			if fa6ZoomSteps[i] < cur-0.001 {
				return fa6ZoomSteps[i]
			}
		}
		return fa6ZoomSteps[0]
	}
	return 1
}

// fa6Zoom steps the level (dir 0 resets it), saves it and redraws.
func (a *App) fa6Zoom(dir int) {
	z := fa6ZoomNext(fa6ZoomLevel(), dir)
	fa6ZoomState.mu.Lock()
	changed := math.Abs(fa6ZoomState.z-z) > 0.0001
	var seq uint64
	var p string
	if changed {
		fa6ZoomState.z = z
		fa6ZoomState.seq++
		seq = fa6ZoomState.seq
		p = fa6ZoomFile()
	}
	fa6ZoomState.mu.Unlock()
	if !changed {
		return
	}
	if p != "" {
		go func() {
			fa6ZoomState.saveMu.Lock()
			defer fa6ZoomState.saveMu.Unlock()
			fa6ZoomState.mu.Lock()
			stale := seq != fa6ZoomState.seq
			fa6ZoomState.mu.Unlock()
			if stale {
				return
			}
			if z == 1 {
				_ = os.Remove(p)
				return
			}
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = os.WriteFile(p, []byte(strconv.FormatFloat(z, 'f', -1, 64)), 0o600)
		}()
	}
	for _, w := range mygo.Windows() {
		w.Invalidate()
	}
}

// fa6ZoomShortcuts handles Ctrl+= / Ctrl++ / Ctrl+- / Ctrl+0 on platforms
// without an application menu bar (Windows, Linux), where menusAppMenu does
// not install fa6ViewMenu (Discord: Kayphoon).
func (a *App) fa6ZoomShortcuts(c *ui.Context) {
	if runtime.GOOS == "darwin" {
		return
	}
	a.fa6HandleZoomShortcuts(c)
}

func (a *App) fa6HandleZoomShortcuts(c *ui.Context) {
	switch {
	case c.Shortcut(ui.Cmd, ui.KeyEqual), c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual):
		a.fa6Zoom(1)
	case c.Shortcut(ui.Cmd, ui.KeyMinus):
		a.fa6Zoom(-1)
	case c.Shortcut(ui.Cmd, ui.Key0):
		if !a.lgToCommander() {
			a.fa6Zoom(0)
		}
	}
}

// fa6ViewMenu is the viewMenu role's menu with zoom items that act on the
// app's native windows.
func (a *App) fa6ViewMenu() *mygo.MenuItem {
	zoom := func(role mygo.MenuRole, dir int) *mygo.MenuItem {
		// The role gives the label and accelerator; mygo does nothing with
		// it for a native window, and Click zooms.
		return &mygo.MenuItem{Role: role, Click: func(*mygo.MenuItem, *mygo.Window) {
			if dir != 0 {
				a.fa6Zoom(dir)
				return
			}
			// ⌘0 in a member's chat of an operation goes back to its
			// commander (lg_battle.go); anywhere else it resets the zoom.
			a.update(func() {
				if !a.lgToCommander() {
					a.fa6Zoom(0)
				}
			})
		}}
	}
	return &mygo.MenuItem{Role: mygo.RoleViewMenu, Submenu: []*mygo.MenuItem{
		{Role: mygo.RoleReload, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.update(func() { a.bpReloadShown() }) // ⌘R reloads the Preview's page
		}},
		// No Force Reload: a native window has nothing to reload past its
		// cache, and its ⇧⌘R took the key from Run Action (Discord).
		{Role: mygo.RoleToggleDevTools},
		mygo.Separator(),
		zoom(mygo.RoleResetZoom, 0),
		zoom(mygo.RoleZoomIn, 1),
		zoom(mygo.RoleZoomOut, -1),
		mygo.Separator(),
		{Role: mygo.RoleToggleFullScreen},
	}}
}

// fa6ZoomReset forgets the level, so the next fa6ZoomLevel reads the file.
func fa6ZoomReset() {
	fa6ZoomState.mu.Lock()
	defer fa6ZoomState.mu.Unlock()
	fa6ZoomState.once = sync.Once{}
	fa6ZoomState.seq++
	fa6ZoomState.z = 1
}
