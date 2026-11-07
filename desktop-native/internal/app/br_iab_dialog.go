package app

// `alma iab dialog` on the real engines: IabManager's CDP dialog session
// (dialogWatch/Get/Handle/Stop) on the page's own JavaScript dialogs,
// through mygo's Page.SetScriptDialogHandler (WKUIDelegate panels,
// WebView2 ScriptDialogOpening, WebKitGTK script-dialog). While watching,
// the app owns the page's dialogs: an unhandled one keeps the page blocked
// until `dialog accept|dismiss`, as with Page.enable in Electron.

import (
	"errors"
	"fmt"
	"sync"

	"github.com/egoist/mygo"
)

// brIabDialogPage is a page whose dialogs the host can own.
type brIabDialogPage interface {
	SetDialogHandler(fn func(d *mygo.ScriptDialog) bool)
}

func (p brIabView) SetDialogHandler(fn func(d *mygo.ScriptDialog) bool) {
	p.v.Page().SetScriptDialogHandler(fn)
}

type brIabDlgSess struct {
	auto    string // "accept", "dismiss" or ""
	pending *mygo.ScriptDialog
	page    brIabDialogPage
}

var (
	brIabDlgMu sync.Mutex
	brIabDlgs  = map[string]*brIabDlgSess{} // tab id
)

// brIabDlgInfo is the pending dialog as Page.javascriptDialogOpening
// reports it.
func brIabDlgInfo(d *mygo.ScriptDialog) map[string]any {
	m := map[string]any{"type": d.Type, "message": d.Message, "url": d.URL}
	if d.Type == "prompt" {
		m["defaultPrompt"] = d.DefaultPrompt
	}
	return m
}

// brIabDialogWatch is dialogWatch (auto is "accept", "dismiss" or "").
func brIabDialogWatch(tabID string, dp brIabDialogPage, auto string) map[string]any {
	var a any
	if auto != "" {
		a = auto
	}
	brIabDlgMu.Lock()
	s := brIabDlgs[tabID]
	if s != nil {
		s.auto = auto
		brIabDlgMu.Unlock()
		return map[string]any{"watching": true, "auto": a}
	}
	s = &brIabDlgSess{auto: auto, page: dp}
	brIabDlgs[tabID] = s
	brIabDlgMu.Unlock()
	dp.SetDialogHandler(func(d *mygo.ScriptDialog) bool {
		brIabDlgMu.Lock()
		defer brIabDlgMu.Unlock()
		if brIabDlgs[tabID] != s {
			return false
		}
		if s.auto != "" {
			accept := s.auto == "accept"
			text := ""
			if accept && d.Type == "prompt" {
				text = d.DefaultPrompt
			}
			s.pending = nil
			d.Answer(accept, text)
			return true
		}
		if s.pending != nil { // a second dialog never opens over the first
			s.pending.Answer(false, "")
		}
		s.pending = d
		return true
	})
	return map[string]any{"watching": true, "auto": a}
}

// brIabDialogNative answers /api/iab/dialog for a page with real dialogs.
func brIabDialogNative(tabID string, dp brIabDialogPage, action, auto string, text any) (int, any) {
	if auto != "accept" && auto != "dismiss" {
		auto = ""
	}
	switch action {
	case "watch":
		return brIabOK(brIabDialogWatch(tabID, dp, auto))
	case "get":
		brIabDlgMu.Lock()
		var v any
		if s := brIabDlgs[tabID]; s != nil && s.pending != nil {
			v = brIabDlgInfo(s.pending)
		}
		brIabDlgMu.Unlock()
		return 200, map[string]any{"success": true, "value": v}
	case "accept", "dismiss":
		brIabDlgMu.Lock()
		s := brIabDlgs[tabID]
		brIabDlgMu.Unlock()
		if s == nil {
			brIabDialogWatch(tabID, dp, "")
		}
		brIabDlgMu.Lock()
		s = brIabDlgs[tabID]
		d := s.pending
		s.pending = nil
		brIabDlgMu.Unlock()
		if d == nil {
			d = x3DlgTakeHeld(tabID) // x3_iab_dialog.go: one a `dialog stop` left open
		}
		if d == nil {
			// Page.handleJavaScriptDialog with nothing open.
			return brIabFail(errors.New("No dialog is showing"))
		}
		t := ""
		if action == "accept" && text != nil {
			t = fmt.Sprint(text)
		}
		d.Answer(action == "accept", t)
		return 200, map[string]any{"success": true}
	case "stop":
		brIabDlgMu.Lock()
		s := brIabDlgs[tabID]
		delete(brIabDlgs, tabID)
		brIabDlgMu.Unlock()
		if s != nil {
			s.page.SetDialogHandler(nil)
			// origin's dialogStop leaves an open dialog open (x3_iab_dialog.go).
			x3DlgHold(tabID, s.pending)
		}
		return 200, map[string]any{"success": true}
	}
	return brIabErr(400, fmt.Errorf("Unknown dialog action: %s", action))
}
