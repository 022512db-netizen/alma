package platform

// PageInputKind is what a PageInput does.
type PageInputKind int

const (
	// PageMouseMove moves the pointer to X, Y; with Buttons set it drags.
	PageMouseMove PageInputKind = iota
	// PageMouseDown presses Button at X, Y.
	PageMouseDown
	// PageMouseUp releases Button at X, Y.
	PageMouseUp
	// PageWheel scrolls by DeltaX, DeltaY at X, Y.
	PageWheel
	// PageKeyDown presses the key Key / Code.
	PageKeyDown
	// PageKeyUp releases it.
	PageKeyUp
	// PageInsertText inserts Text at the page's caret, as an input method
	// commits it: no key events.
	PageInsertText
)

// PageInput is one input event a PageInputSender delivers to its page as
// the user's: the page's events have isTrusted set. Its fields follow the
// DevTools protocol's Input.dispatchMouseEvent and dispatchKeyEvent.
type PageInput struct {
	Kind PageInputKind
	// X, Y are in the web view's points, from its top-left corner.
	X, Y float64
	// Button is 0 left, 1 right, 2 middle (the DOM's button).
	Button int
	// Buttons is the DOM's buttons mask held during a move: 1 left,
	// 2 right, 4 middle.
	Buttons int
	// ClickCount is the press's click number: 2 for a double click's
	// second press.
	ClickCount int
	// DeltaX, DeltaY scroll right and down, in points.
	DeltaX, DeltaY float64
	// Modifiers is the protocol's mask: 1 Alt, 2 Control, 4 Meta (Command),
	// 8 Shift.
	Modifiers int
	// Key and Code are the DOM's KeyboardEvent key and code ("a", "KeyA";
	// "Enter", "Enter"); Text is what the key types, if anything.
	Key, Code, Text string
	// KeyCode is the Windows virtual key code, when known.
	KeyCode int
}

// PageInputSender is implemented by a web view (or window page) that can
// deliver native input to its page without moving the user's pointer or
// keyboard focus. SendPageInput runs on the main thread.
type PageInputSender interface {
	SendPageInput(ev PageInput) error
}
