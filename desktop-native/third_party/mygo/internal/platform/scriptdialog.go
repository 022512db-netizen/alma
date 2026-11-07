package platform

// ScriptDialog is a page's alert, confirm, prompt or beforeunload panel.
type ScriptDialog struct {
	// Type is "alert", "confirm", "prompt" or "beforeunload".
	Type          string
	Message       string
	DefaultPrompt string
	URL           string
}

// ScriptDialogHandler is implemented by a WindowHandler that may answer
// the page's script dialogs itself. ScriptDialog runs on the main thread;
// true means the app answers: answer must then be called exactly once, on
// the main thread, and the page waits for it. false shows the backend's
// own panel.
type ScriptDialogHandler interface {
	ScriptDialog(d ScriptDialog, answer func(accept bool, text string)) bool
	// HandlesScriptDialogs reports whether the app answers them now.
	HandlesScriptDialogs() bool
}

// ScriptDialogWindow is implemented by a Window whose engine must be told
// ahead whether the app answers script dialogs (WebView2 raises its
// ScriptDialogOpening event only with its default dialogs off).
type ScriptDialogWindow interface {
	SetScriptDialogsHandled(on bool)
}

// DevToolsCaller is implemented by a Window whose engine speaks the Chrome
// DevTools Protocol (WebView2). done gets the result object as JSON, on
// the main thread.
type DevToolsCaller interface {
	CallDevTools(method, params string, done func(result string, err error))
}
