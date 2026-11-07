//go:build linux && (amd64 || arm64)

package linux

import (
	"sync"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/platform"
)

// Script dialogs the app answers (platform.ScriptDialogHandler): the web
// view's script-dialog signal, taken by returning TRUE with a reference
// kept until the answer.

var (
	webkitScriptDialogGetDialogType        func(d ptr) int32
	webkitScriptDialogGetMessage           func(d ptr) ptr
	webkitScriptDialogPromptGetDefaultText func(d ptr) ptr
	webkitScriptDialogConfirmSetConfirmed  func(d ptr, confirmed bool)
	webkitScriptDialogPromptSetText        func(d ptr, text *byte)
	webkitScriptDialogRef                  func(d ptr) ptr
	webkitScriptDialogUnref                func(d ptr)
	webkitScriptDialogClose                func(d ptr)
	scriptDialogOnce                       sync.Once
	cbScriptDialog                         ptr
)

func (w *window) connectScriptDialog(data ptr) {
	scriptDialogOnce.Do(func() {
		l := libWebKit
		mustBind(l, &webkitScriptDialogGetDialogType, "webkit_script_dialog_get_dialog_type")
		mustBind(l, &webkitScriptDialogGetMessage, "webkit_script_dialog_get_message")
		mustBind(l, &webkitScriptDialogPromptGetDefaultText, "webkit_script_dialog_prompt_get_default_text")
		mustBind(l, &webkitScriptDialogConfirmSetConfirmed, "webkit_script_dialog_confirm_set_confirmed")
		mustBind(l, &webkitScriptDialogPromptSetText, "webkit_script_dialog_prompt_set_text")
		mustBind(l, &webkitScriptDialogRef, "webkit_script_dialog_ref")
		mustBind(l, &webkitScriptDialogUnref, "webkit_script_dialog_unref")
		mustBind(l, &webkitScriptDialogClose, "webkit_script_dialog_close")
		cbScriptDialog = purego.NewCallback(func(web, d, data ptr) bool {
			w := theBackend.window(data)
			if w == nil {
				return false
			}
			sh, ok := w.h.(platform.ScriptDialogHandler)
			if !ok || !sh.HandlesScriptDialogs() {
				return false // WebKit's own dialog
			}
			kind := webkitScriptDialogGetDialogType(d)
			typ := map[int32]string{0: "alert", 1: "confirm", 2: "prompt", 3: "beforeunload"}[kind]
			if typ == "" {
				return false
			}
			def := ""
			if typ == "prompt" {
				def = goStr(webkitScriptDialogPromptGetDefaultText(d))
			}
			webkitScriptDialogRef(d)
			took := sh.ScriptDialog(platform.ScriptDialog{Type: typ, Message: goStr(webkitScriptDialogGetMessage(d)), DefaultPrompt: def, URL: w.URL()}, func(accept bool, text string) {
				switch typ {
				case "confirm", "beforeunload":
					webkitScriptDialogConfirmSetConfirmed(d, accept)
				case "prompt":
					if accept {
						webkitScriptDialogPromptSetText(d, cs(text))
					}
				}
				webkitScriptDialogClose(d)
				webkitScriptDialogUnref(d)
			})
			if !took {
				webkitScriptDialogUnref(d)
			}
			return took
		})
	})
	connect(w.web, "script-dialog", cbScriptDialog, data)
}
