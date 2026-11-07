//go:build darwin

package darwin

import "github.com/egoist/mygo/internal/platform"

// jsHandled offers a WKUIDelegate script panel to the app
// (platform.ScriptDialogHandler) before the NSAlert of dialog.go: true
// means the app took it and calls the completion handler when it answers.
func jsHandled(w *window, typ, message, defaultText string, handler uintptr) bool {
	if w == nil {
		return false
	}
	sh, ok := w.h.(platform.ScriptDialogHandler)
	if !ok || !sh.HandlesScriptDialogs() {
		return false
	}
	handler = blockCopy(handler)
	took := sh.ScriptDialog(platform.ScriptDialog{Type: typ, Message: message, DefaultPrompt: defaultText, URL: w.URL()}, func(accept bool, text string) {
		withPool(func() {
			switch typ {
			case "confirm":
				callBlock(handler, boolArg(accept))
			case "prompt":
				var result id
				if accept {
					result = nsString(text)
				}
				callBlock(handler, uintptr(result))
			default:
				callBlock(handler)
			}
		})
		blockRelease(handler)
	})
	if !took {
		blockRelease(handler)
	}
	return took
}
