package app

// IabManager.maybeAutoShowPip: when the agent browses and that workspace's
// Browser panel is not on screen, the floating PiP mirror comes up on its
// own (chat.browserAutoPip, on unless false), without taking focus. A
// mirror the user closed stays closed for automatic shows until it has been
// quiet for ten minutes (pipStack's DISMISS_LAPSE_MS); when the panel comes
// on screen, that workspace's mirror goes away (main.ts
// iab:browser-visible -> hidePreviewPipFor).

import (
	"sync"
	"sync/atomic"
	"time"
)

const brIabPipDismissLapse = 10 * time.Minute

var (
	// brIabPipQuiet makes the next PiP window open without focus
	// (bpPipShow's hook).
	brIabPipQuiet atomic.Bool

	brIabPipMu        sync.Mutex
	brIabPipDismissed = map[string]time.Time{} // item id -> last quiet refresh
	brIabPanelWas     = map[*App]string{}      // workspace key whose panel was on screen
)

// brIabPipTakeQuiet reports (once) whether the PiP being opened is an
// automatic one.
func brIabPipTakeQuiet() bool { return brIabPipQuiet.Swap(false) }

// brIabPanelVisible: the artifact dock is open on its Browser tab for that
// workspace (the renderer's iab:browser-visible).
func (a *App) brIabPanelVisible(key string) bool {
	s := a.artS()
	return a.artOwner() != "" && s.open && s.tab == artTabPreview && bpWsKey(s.wsID) == key
}

// brIabMaybeAutoPip runs on the UI thread after the agent opened a fresh tab
// and after each navigation.
func (a *App) brIabMaybeAutoPip(key string, t *bpTab) {
	if t == nil || (t.view == nil && !t.creating && a.brIabPageOf(t) == nil) {
		return
	}
	if a.brIabPanelVisible(key) || !a.bpPipAutoShow() {
		return
	}
	w := a.bpS().ws[key]
	if w == nil {
		return
	}
	id := a.c4PipID(w, t) // c4_pip.go
	for _, it := range a.bpS().pip.items {
		if it.id == id && a.bpPipOpen() {
			return // already mirrored
		}
	}
	brIabPipMu.Lock()
	if at, ok := brIabPipDismissed[id]; ok {
		if time.Since(at) <= brIabPipDismissLapse {
			brIabPipDismissed[id] = time.Now()
			brIabPipMu.Unlock()
			return
		}
		delete(brIabPipDismissed, id)
	}
	brIabPipMu.Unlock()
	if !a.bpPipOpen() {
		brIabPipQuiet.Store(true)
		a.bpS().pip.autoShown = true
	}
	a.bpPipOpenTab(w, t)
}

// brIabPipNoteClose records the user's close (the panel's × button): only
// automatic shows respect it.
func (a *App) brIabPipNoteClose(it *bpPipItem) {
	ps := &a.bpS().pip
	brIabPipMu.Lock()
	defer brIabPipMu.Unlock()
	if len(ps.items) > 1 && it != nil {
		brIabPipDismissed[it.id] = time.Now()
		return
	}
	for _, x := range ps.items {
		brIabPipDismissed[x.id] = time.Now()
	}
}

// brIabPipManual clears the record when the user asks for the mirror by
// hand (upsertPresentation without auto).
func brIabPipManual(t *bpTab) {
	if t == nil {
		return
	}
	brIabPipMu.Lock()
	delete(brIabPipDismissed, c4PipTabID(t)) // c4_pip.go
	brIabPipMu.Unlock()
}

// brIabPipFrame runs once per main-window frame: when a workspace's Browser
// panel comes on screen, its browser mirrors are retired.
func (a *App) brIabPipFrame() {
	key := ""
	if s := a.artS(); a.artOwner() != "" && s.open && s.tab == artTabPreview {
		key = bpWsKey(s.wsID)
	}
	brIabPipMu.Lock()
	was := brIabPanelWas[a]
	brIabPanelWas[a] = key
	brIabPipMu.Unlock()
	if key == was || key == "" {
		return
	}
	w := a.bpS().ws[key]
	if w == nil {
		return
	}
	var ids []string
	for _, it := range a.bpS().pip.items {
		if it.kind == "browser" && it.ws == w {
			ids = append(ids, it.id)
		}
	}
	for _, id := range ids {
		a.bpPipRetire(id)
	}
}
