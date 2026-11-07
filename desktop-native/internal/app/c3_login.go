package app

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// The login item is the OS's to say (main.ts get-auto-start:
// app.getLoginItemSettings().openAtLogin): general.autoStart is only what
// Alma last asked for, and the user can remove the item in System
// Settings (or a cleanup tool can). So the native app reads the item back
// from the OS — on the first settings load and whenever the settings
// window opens — and when the two disagree, the setting follows the OS,
// so the Launch at login checkbox shows what will really happen.

var (
	c3LoginMu   sync.Mutex
	c3LoginLast time.Time
)

// c3LoginRead is the OS read; tests replace it.
var c3LoginRead = func() (bool, bool) {
	if !mygo.App.IsReady() {
		return false, false
	}
	return mygo.App.OpenAtLogin(), true
}

// c3LoginSync compares the OS with the settings, at most every 30s
// unless forced.
func (a *App) c3LoginSync(force bool) {
	c3LoginMu.Lock()
	if !force && time.Since(c3LoginLast) < 30*time.Second {
		c3LoginMu.Unlock()
		return
	}
	c3LoginLast = time.Now()
	c3LoginMu.Unlock()
	go func() {
		open, ok := c3LoginRead()
		if !ok {
			return
		}
		a.update(func() { a.c3LoginApply(open) })
	}()
}

// c3LoginApply makes general.autoStart say open.
func (a *App) c3LoginApply(open bool) {
	if a.settingsTree == nil {
		return
	}
	g, _ := a.settingsTree["general"].(map[string]any)
	if truthy(g["autoStart"]) == open {
		return
	}
	next := map[string]any{}
	for k, v := range g {
		next[k] = v
	}
	next["autoStart"] = open
	a.settingsTree["general"] = next
	// An open settings window without edits shows it at once.
	if a.sw.local != nil && !a.sw.dirty() {
		a.sw.set("general.autoStart", open)
		if sg, ok := a.sw.saved["general"].(map[string]any); ok {
			sg["autoStart"] = open
		}
	}
	if cl := a.client; cl != nil {
		go func() { _ = cl.UpdateSettings(a.ctx, map[string]any{"general": next}) }()
	}
}
