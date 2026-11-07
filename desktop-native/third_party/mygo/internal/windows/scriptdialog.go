//go:build windows && (amd64 || arm64)

package windows

import (
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// Script dialogs the app answers (platform.ScriptDialogHandler): WebView2
// raises ScriptDialogOpening only while its default dialogs are off, so
// they are off exactly while the app has a handler.

const (
	wvAddScriptDialogOpening = 21 // ICoreWebView2

	// ICoreWebView2ScriptDialogOpeningEventArgs
	sdGetURI         = 3
	sdGetKind        = 4
	sdGetMessage     = 5
	sdAccept         = 6
	sdGetDefaultText = 7
	sdPutResultText  = 9
	sdGetDeferral    = 10
)

// handlesScriptDialogs reports whether the app answers w's dialogs.
func handlesScriptDialogs(w *window) bool {
	sh, ok := w.h.(platform.ScriptDialogHandler)
	return ok && sh.HandlesScriptDialogs()
}

// SetScriptDialogsHandled is platform.ScriptDialogWindow.
func (w *window) SetScriptDialogsHandled(on bool) {
	w.withWebView(func() {
		if w.settings != 0 {
			comCall(w.settings, setPutAreDefaultScriptDialogsEnabled, boolArg(!on))
		}
	})
}

func (w *window) addScriptDialogHandler() {
	var tok int64
	withHandler(w.scriptDialogOpening, func(h uintptr) uintptr {
		return comCall(w.webview, wvAddScriptDialogOpening, h, uintptr(unsafe.Pointer(&tok)))
	})
}

func (w *window) scriptDialogOpening(_, args uintptr) {
	var kind int32
	comCall(args, sdGetKind, uintptr(unsafe.Pointer(&kind)))
	typ := map[int32]string{0: "alert", 1: "confirm", 2: "prompt", 3: "beforeunload"}[kind]
	var p uintptr
	comCall(args, sdGetMessage, uintptr(unsafe.Pointer(&p)))
	message := takeWstr(p)
	p = 0
	comCall(args, sdGetDefaultText, uintptr(unsafe.Pointer(&p)))
	def := takeWstr(p)
	p = 0
	comCall(args, sdGetURI, uintptr(unsafe.Pointer(&p)))
	uri := takeWstr(p)
	sh, ok := w.h.(platform.ScriptDialogHandler)
	var deferral uintptr
	if !ok || typ == "" || failed(comCall(args, sdGetDeferral, uintptr(unsafe.Pointer(&deferral)))) || deferral == 0 {
		return // not accepted: dismissed
	}
	addRef(args)
	done := func(accept bool, text string) {
		if accept {
			if typ == "prompt" {
				comCall(args, sdPutResultText, uintptr(unsafe.Pointer(u16(text))))
			}
			comCall(args, sdAccept)
		}
		comCall(deferral, deferralComplete)
		release(deferral)
		release(args)
	}
	if !sh.ScriptDialog(platform.ScriptDialog{Type: typ, Message: message, DefaultPrompt: def, URL: uri}, done) {
		// The handler went away after WebView2 was told: dismiss, as a
		// page without dialogs gets.
		done(false, "")
	}
}

// CallDevTools is platform.DevToolsCaller.
func (w *window) CallDevTools(method, params string, done func(string, error)) {
	w.withWebViewOr(func() { w.devtools(method, params, done) }, func(err error) { done("", err) })
}
