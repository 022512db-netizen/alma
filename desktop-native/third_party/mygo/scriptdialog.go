package mygo

import (
	"sync"

	"github.com/egoist/mygo/internal/platform"
)

// ScriptDialog is a page's JavaScript dialog: alert, confirm, prompt or
// beforeunload. The page waits until Answer is called.
type ScriptDialog struct {
	// Type is "alert", "confirm", "prompt" or "beforeunload".
	Type string
	// Message is the text the page passed.
	Message string
	// DefaultPrompt is a prompt's default text.
	DefaultPrompt string
	// URL is the page's address.
	URL string

	once   sync.Once
	answer func(accept bool, text string)
	direct bool // NewScriptDialog's: answer runs on the caller's goroutine
}

// NewScriptDialog is a dialog that answer closes, called on whichever
// goroutine calls Answer: for a host that raises dialogs of its own, and
// for tests of a SetScriptDialogHandler function.
func NewScriptDialog(typ, message, defaultPrompt, url string, answer func(accept bool, text string)) *ScriptDialog {
	return &ScriptDialog{Type: typ, Message: message, DefaultPrompt: defaultPrompt, URL: url, answer: answer, direct: true}
}

// Answer closes the dialog: accept is OK (false is Cancel), text is a
// prompt's value when accepted. Only the first call counts; it is safe
// from any goroutine.
func (d *ScriptDialog) Answer(accept bool, text string) {
	d.once.Do(func() {
		if d.answer == nil {
			return
		}
		if d.direct || isMainThread() {
			d.answer(accept, text)
			return
		}
		postMain(func() { d.answer(accept, text) })
	})
}

// scriptDialogHandlers holds Page.SetScriptDialogHandler's functions by
// window.
var scriptDialogHandlers sync.Map // *Window -> func(*ScriptDialog) bool

// SetScriptDialogHandler lets the app answer the page's JavaScript
// dialogs instead of the engine's panels: fn runs on the main thread and
// returns true when it takes the dialog, which it then answers with
// ScriptDialog.Answer (later, from any goroutine, is fine); false shows the
// usual panel. nil restores the panels.
func (p *Page) SetScriptDialogHandler(fn func(d *ScriptDialog) bool) {
	if fn == nil {
		scriptDialogHandlers.Delete(p.w)
	} else {
		scriptDialogHandlers.Store(p.w, fn)
	}
	p.w.page(func(n platform.Window) {
		if s, ok := nativePage(n).(platform.ScriptDialogWindow); ok {
			s.SetScriptDialogsHandled(fn != nil)
		}
	})
}

func (h *windowHandler) ScriptDialog(d platform.ScriptDialog, answer func(accept bool, text string)) bool {
	v, ok := scriptDialogHandlers.Load(h.w)
	if !ok {
		return false
	}
	fn := v.(func(*ScriptDialog) bool)
	return fn(&ScriptDialog{Type: d.Type, Message: d.Message, DefaultPrompt: d.DefaultPrompt, URL: d.URL, answer: answer})
}

func (h *windowHandler) HandlesScriptDialogs() bool {
	_, ok := scriptDialogHandlers.Load(h.w)
	return ok
}
