//go:build linux && (amd64 || arm64)

package linux

// Native page input (platform.PageInputSender): GdkEvents made here and
// handed straight to the WebKitWebView, as GTK hands it the user's, so the
// page's events are trusted (isTrusted). They are marked (send_event set,
// and a time kept in pageInputSent) so that mygo's own handlers pass over
// them: a press tells the content nothing and drags no window
// (cbButtonPress, cbMotion), a key WebKit leaves unhandled and sends again
// to the window reaches no accelerator or other widget (cbMenuKey), and a
// right press shows no context menu (cbContextMenu), as none shows for the
// DevTools protocol's. The web view does not take the keyboard from the
// user's widget either: it cannot be focused while a press is sent.
//
// Text goes in by WebKit's InsertText editing command, which is how the
// DevTools protocol's Input.insertText types it: beforeinput and input,
// no keys.

import (
	"errors"
	"math"
	"sync"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/egoist/mygo/internal/platform"
)

var (
	pageInputOnce  sync.Once
	pageInputReady bool

	piEventNew          func(typ int32) ptr
	piSetDevice         func(event, device ptr)
	piSeatPointer       func(seat ptr) ptr
	piSeatKeyboard      func(seat ptr) ptr
	piUnicodeToKeyval   func(wc uint32) uint32
	piSetCanFocus       func(w ptr, can bool)
	piGetCanFocus       func(w ptr) bool
	piExecEditingCmdArg func(web ptr, command, argument *byte)
	piMonotonic         func() int64
	piCurrentEvent      func() ptr
	piStopEmission      func(instance ptr, signal *byte)
	piIMType            func() uintptr
	piGetIM             func(web ptr) ptr
	piSetIM             func(web, ctx ptr)
	piTypeQuery         func(t uintptr, q *gTypeQueryInfo)
	piRegisterType      func(parent uintptr, name *byte, classSize uint32, classInit ptr, instanceSize uint32, instanceInit ptr, flags uint32) uintptr
	piObjectNew         func(t uintptr, end ptr) ptr

	// pageInputNoIM is an input method context that takes no key: while a
	// synthetic key is sent, the web view has it, and WebKit types the
	// key's own character rather than what the user's input method (an
	// IME mid-composition, say) would make of it. 0 when WebKitGTK has no
	// input method contexts (before 2.28).
	pageInputNoIM ptr

	// pageInputTime is the time of the last synthetic event; a press of a
	// new click moves it past the double-click time.
	pageInputTime uint32
	// pageInputPressed is the buttons mask (1 left, 2 right, 4 middle)
	// each web view's synthetic presses hold.
	pageInputPressed = map[ptr]int{}
	// pageInputSent is the times of the latest synthetic events, and
	// pageInputWeb their web views.
	pageInputSent [128]uint32
	pageInputWeb  [128]ptr
	pageInputNext int
	// pageInputKeyed is when (ms, monotonic) each web view last took a
	// synthetic key: the focus moves WebKit asks for after it (a Tab
	// through the page's elements focuses the view, one past its ends
	// leaves it) move no keyboard of the user's.
	pageInputKeyed = map[ptr]int64{}
	// cbPageInputGrab and cbPageInputGone are a web view's grab-focus and
	// destroy handlers.
	cbPageInputGrab, cbPageInputGone ptr
)

// pageInputTabbing: web took a synthetic key just now.
func pageInputTabbing(web ptr) bool {
	t, ok := pageInputKeyed[web]
	return ok && piMonotonic()/1000-t < 2000
}

// pageInputKeying marks web as taking a synthetic key, and keeps WebKit
// from focusing it for one: the grab comes later, from the web process,
// with no event of the user's going on.
func pageInputKeying(web ptr) {
	if _, ok := pageInputKeyed[web]; !ok {
		if cbPageInputGrab == 0 {
			cbPageInputGrab = purego.NewCallback(func(widget, data ptr) {
				if !pageInputTabbing(widget) {
					return
				}
				if ev := piCurrentEvent(); ev != 0 {
					user := !pageInputIsSent(ev)
					gdkEventFree(ev)
					if user {
						return
					}
				}
				piStopEmission(widget, cs("grab-focus"))
			})
			cbPageInputGone = purego.NewCallback(func(widget, data ptr) {
				delete(pageInputKeyed, widget)
				delete(pageInputPressed, widget)
			})
		}
		connect(web, "grab-focus", cbPageInputGrab, 0)
		connect(web, "destroy", cbPageInputGone, 0)
	}
	pageInputKeyed[web] = piMonotonic() / 1000
}

func pageInputSetup() bool {
	pageInputOnce.Do(func() {
		pageInputReady = bind(libGDK, &piEventNew, "gdk_event_new") &&
			bind(libGDK, &piSetDevice, "gdk_event_set_device") &&
			bind(libGDK, &piSeatPointer, "gdk_seat_get_pointer") &&
			bind(libGDK, &piSeatKeyboard, "gdk_seat_get_keyboard") &&
			bind(libGDK, &piUnicodeToKeyval, "gdk_unicode_to_keyval") &&
			bind(libGTK, &piSetCanFocus, "gtk_widget_set_can_focus") &&
			bind(libGTK, &piGetCanFocus, "gtk_widget_get_can_focus") &&
			bind(libWebKit, &piExecEditingCmdArg, "webkit_web_view_execute_editing_command_with_argument") &&
			bind(libGLib, &piMonotonic, "g_get_monotonic_time") &&
			bind(libGTK, &piCurrentEvent, "gtk_get_current_event") &&
			bind(libGObject, &piStopEmission, "g_signal_stop_emission_by_name")
		if pageInputReady {
			pageInputTime = uint32(piMonotonic() / 1000)
		}
		if pageInputReady && bind(libWebKit, &piIMType, "webkit_input_method_context_get_type") &&
			bind(libWebKit, &piGetIM, "webkit_web_view_get_input_method_context") &&
			bind(libWebKit, &piSetIM, "webkit_web_view_set_input_method_context") &&
			bind(libGObject, &piTypeQuery, "g_type_query") && bind(libGObject, &piRegisterType, "g_type_register_static_simple") &&
			bind(libGObject, &piObjectNew, "g_object_new") {
			// A subclass with no virtual functions: WebKit calls none it
			// lacks, so it filters no key and commits nothing.
			var q gTypeQueryInfo
			parent := piIMType()
			piTypeQuery(parent, &q)
			if t := piRegisterType(parent, cs("MyGoPageInputNoIM"), q.classSize, 0, q.instanceSize, 0, 0); t != 0 {
				pageInputNoIM = piObjectNew(t, 0)
			}
		}
	})
	return pageInputReady
}

// pageInputStamp is the time of a new synthetic event of web, kept.
func pageInputStamp(web ptr, step uint32) uint32 {
	pageInputTime += step
	pageInputSent[pageInputNext] = pageInputTime
	pageInputWeb[pageInputNext] = web
	pageInputNext = (pageInputNext + 1) % len(pageInputSent)
	return pageInputTime
}

// pageInputOf is the web view of a synthetic event, or 0 for any other.
func pageInputOf(event ptr) ptr {
	if event == 0 || field[int8](event, 16) == 0 { // send_event
		return 0
	}
	t := field[uint32](event, 20)
	for i, s := range pageInputSent {
		if s == t && pageInputWeb[i] != 0 {
			return pageInputWeb[i]
		}
	}
	return 0
}

// pageInputIsSent: event is a synthetic one (pageinput.go), which mygo's
// handlers leave to WebKit.
func pageInputIsSent(event ptr) bool { return pageInputOf(event) != 0 }

// pageInputResent is cbMenuKey's: a synthetic key down WebKit left
// unhandled and sends again to the window goes back to the web view, which
// passes it on (forwarding it, WebKit waits for it there), and no further.
func pageInputResent(event ptr) bool {
	web := pageInputOf(event)
	if web == 0 {
		return false
	}
	if field[int32](event, 0) == 8 { // GDK_KEY_PRESS
		gtkWidgetEvent(web, event)
	}
	return true
}

func piSet[T any](ev ptr, offset uintptr, v T) {
	*(*T)(unsafe.Add(*(*unsafe.Pointer)(unsafe.Pointer(&ev)), offset)) = v
}

// pageInputState is the GdkModifierType of modifiers and held buttons.
func pageInputState(mods, held int) uint32 {
	var s uint32
	if mods&8 != 0 {
		s |= 1 // GDK_SHIFT_MASK
	}
	if mods&2 != 0 {
		s |= 1 << 2 // GDK_CONTROL_MASK
	}
	if mods&1 != 0 {
		s |= 1 << 3 // GDK_MOD1_MASK
	}
	if mods&4 != 0 {
		s |= 1<<26 | 1<<28 // GDK_SUPER_MASK, GDK_META_MASK
	}
	if held&1 != 0 {
		s |= 1 << 8 // GDK_BUTTON1_MASK
	}
	if held&4 != 0 {
		s |= 1 << 9 // GDK_BUTTON2_MASK
	}
	if held&2 != 0 {
		s |= 1 << 10 // GDK_BUTTON3_MASK
	}
	return s
}

// SendPageInput implements platform.PageInputSender.
func (w *window) SendPageInput(ev platform.PageInput) error {
	if w.closed || w.web == 0 {
		return errors.New("mygo: the page is closed")
	}
	if !pageInputSetup() {
		return errors.New("mygo: GTK lacks what page input needs")
	}
	if ev.Kind == platform.PageInsertText {
		piExecEditingCmdArg(w.web, cs("InsertText"), cs(ev.Text))
		return nil
	}
	win := gtkWidgetGetWindow(w.web)
	if win == 0 {
		return errors.New("mygo: the web view is not shown")
	}
	seat := gdkDisplayGetDefaultSeat(gdkDisplayGetDefault())
	switch ev.Kind {
	case platform.PageMouseMove, platform.PageMouseDown, platform.PageMouseUp, platform.PageWheel:
		return w.pageMouse(ev, win, piSeatPointer(seat))
	case platform.PageKeyDown, platform.PageKeyUp:
		return w.pageKey(ev, win, piSeatKeyboard(seat))
	}
	return errors.New("mygo: unknown page input")
}

// pageInputNoDrag keeps a synthetic press from starting a drag and drop
// off X11, from the press to the release: GTK begins one on Wayland at the
// pointer's surface, and with the user's pointer outside the app's the
// compositor ends the connection (a protocol error). The page cancels the
// dragstart, which it sees as ever.
func (w *window) pageInputNoDrag(on bool) {
	if theBackend == nil || theBackend.onX11 {
		return
	}
	if on {
		w.Eval(`(()=>{const k=Symbol.for('mygo.noDrag');if(window[k])return;window[k]=e=>e.preventDefault();addEventListener('dragstart',window[k],true)})()`)
		return
	}
	w.Eval(`(()=>{const k=Symbol.for('mygo.noDrag');if(!window[k])return;removeEventListener('dragstart',window[k],true);delete window[k]})()`)
}

func (w *window) pageMouse(ev platform.PageInput, win, device ptr) error {
	held := pageInputPressed[w.web]
	bit := [3]int{1, 2, 4}[min(max(ev.Button, 0), 2)]
	gdkButton := [3]uint32{1, 3, 2}[min(max(ev.Button, 0), 2)]
	var rx, ry int32
	gdkWindowGetOrigin(win, &rx, &ry)
	var e ptr
	switch ev.Kind {
	case platform.PageMouseMove:
		e = piEventNew(3) // GDK_MOTION_NOTIFY
		// GdkEventMotion: state 48, x_root 64, y_root 72.
		piSet(e, 48, pageInputState(ev.Modifiers, held))
		piSet(e, 64, float64(rx)+ev.X)
		piSet(e, 72, float64(ry)+ev.Y)
		piSet(e, 20, pageInputStamp(w.web, 1))
	case platform.PageMouseDown, platform.PageMouseUp:
		typ := int32(4) // GDK_BUTTON_PRESS
		step := uint32(1)
		if ev.Kind == platform.PageMouseUp {
			typ = 7 // GDK_BUTTON_RELEASE
		} else if ev.ClickCount <= 1 {
			step = 2000 // past the double-click time: a new click
		}
		e = piEventNew(typ)
		// GdkEventButton: state 48, button 52, x_root 64, y_root 72.
		piSet(e, 48, pageInputState(ev.Modifiers, held))
		piSet(e, 52, gdkButton)
		piSet(e, 64, float64(rx)+ev.X)
		piSet(e, 72, float64(ry)+ev.Y)
		piSet(e, 20, pageInputStamp(w.web, step))
		if ev.Kind == platform.PageMouseDown {
			if held == 0 {
				w.pageInputNoDrag(true)
			}
			held |= bit
		} else {
			held &^= bit
		}
	case platform.PageWheel:
		e = piEventNew(31) // GDK_SCROLL
		// GdkEventScroll: state 40, direction 44, x_root 56, y_root 64,
		// delta_x 72, delta_y 80. WebKitGTK makes a smooth scroll's unit
		// Scrollbar::pixelsPerLineStep of the view's width or height
		// pixels, the wheel event's delta too.
		var a gdkRectangle
		gtkWidgetGetAllocation(w.web, &a)
		piSet(e, 40, pageInputState(ev.Modifiers, held))
		piSet(e, 44, uint32(4)) // GDK_SCROLL_SMOOTH
		piSet(e, 56, float64(rx)+ev.X)
		piSet(e, 64, float64(ry)+ev.Y)
		piSet(e, 72, ev.DeltaX/pageInputLine(a.Width))
		piSet(e, 80, ev.DeltaY/pageInputLine(a.Height))
		piSet(e, 20, pageInputStamp(w.web, 1))
	}
	if held == 0 {
		if pageInputPressed[w.web] != 0 {
			defer w.pageInputNoDrag(false)
		}
		delete(pageInputPressed, w.web)
	} else {
		pageInputPressed[w.web] = held
	}
	piSet(e, 8, gObjectRef(win))
	piSet(e, 16, int8(1)) // send_event: the mark
	piSet(e, 24, ev.X)
	piSet(e, 32, ev.Y)
	piSetDevice(e, device)
	// WebKit focuses the web view on a press: the user's keyboard stays
	// where it is.
	can := piGetCanFocus(w.web)
	if can {
		piSetCanFocus(w.web, false)
	}
	gtkWidgetEvent(w.web, e)
	if can {
		piSetCanFocus(w.web, true)
	}
	gdkEventFree(e)
	return nil
}

// pageInputLine is WebKitGTK's Scrollbar::pixelsPerLineStep: a view size
// to the 2/3, truncated.
func pageInputLine(size int32) float64 {
	if size <= 0 {
		return 40
	}
	return float64(int32(math.Pow(float64(size), 2.0/3.0)))
}

// pageInputNamedKeys is the keyvals of the DOM's named keys.
var pageInputNamedKeys = map[string]uint32{
	"Enter": 0xff0d, "Tab": 0xff09, "Backspace": 0xff08, "Escape": 0xff1b, "Delete": 0xffff, "Insert": 0xff63,
	"ArrowLeft": 0xff51, "ArrowUp": 0xff52, "ArrowRight": 0xff53, "ArrowDown": 0xff54,
	"Home": 0xff50, "End": 0xff57, "PageUp": 0xff55, "PageDown": 0xff56, "ContextMenu": 0xff67, "Help": 0xff6a,
	"Shift": 0xffe1, "Control": 0xffe3, "Alt": 0xffe9, "Meta": 0xffeb, "CapsLock": 0xffe5, "NumLock": 0xff7f,
	"F1": 0xffbe, "F2": 0xffbf, "F3": 0xffc0, "F4": 0xffc1, "F5": 0xffc2, "F6": 0xffc3,
	"F7": 0xffc4, "F8": 0xffc5, "F9": 0xffc6, "F10": 0xffc7, "F11": 0xffc8, "F12": 0xffc9,
	"Space": 0x20, " ": 0x20,
}

// pageInputCodeKeys is the keyvals of the right-hand modifiers and the
// keypad by the DOM's code.
var pageInputCodeKeys = map[string]uint32{
	"ShiftRight": 0xffe2, "ControlRight": 0xffe4, "AltRight": 0xffea, "MetaRight": 0xffec,
	"NumpadEnter": 0xff8d, "NumpadAdd": 0xffab, "NumpadSubtract": 0xffad, "NumpadMultiply": 0xffaa,
	"NumpadDivide": 0xffaf, "NumpadDecimal": 0xffae,
	"Numpad0": 0xffb0, "Numpad1": 0xffb1, "Numpad2": 0xffb2, "Numpad3": 0xffb3, "Numpad4": 0xffb4,
	"Numpad5": 0xffb5, "Numpad6": 0xffb6, "Numpad7": 0xffb7, "Numpad8": 0xffb8, "Numpad9": 0xffb9,
}

// pageInputKeyval is the keyval of a DOM key event.
func pageInputKeyval(ev platform.PageInput) (keyval uint32, modifier bool) {
	if k, ok := pageInputCodeKeys[ev.Code]; ok {
		return k, k >= 0xffe1 && k <= 0xffee
	}
	if k, ok := pageInputNamedKeys[ev.Key]; ok {
		if ev.Key == "Tab" && ev.Modifiers&8 != 0 {
			k = 0xfe20 // ISO_Left_Tab
		}
		return k, k >= 0xffe1 && k <= 0xffee
	}
	text := ev.Key
	if utf8.RuneCountInString(text) != 1 {
		text = ev.Text
	}
	if r, n := utf8.DecodeRuneInString(text); n > 0 && n == len(text) {
		if ev.Modifiers&8 == 0 && ev.Modifiers&7 != 0 {
			r = unicode.ToLower(r) // Ctrl+A is Control and a
		}
		return piUnicodeToKeyval(uint32(r)), false
	}
	return 0, false
}

func (w *window) pageKey(ev platform.PageInput, win, device ptr) error {
	keyval, modifier := pageInputKeyval(ev)
	if keyval == 0 || keyval == 0x01ffffff {
		return errors.New("mygo: no key for " + ev.Key)
	}
	var code uint16
	km := gdkKeymapGetForDisplay(gdkDisplayGetDefault())
	var keys ptr
	var n int32
	if km != 0 && gdkKeymapGetEntriesForKeyval(km, keyval, &keys, &n) && n > 0 {
		code = uint16(field[uint32](keys, 0)) // GdkKeymapKey: keycode 0
		gFree(keys)
	}
	typ := int32(8) // GDK_KEY_PRESS
	if ev.Kind == platform.PageKeyUp {
		typ = 9 // GDK_KEY_RELEASE
	}
	e := piEventNew(typ)
	// GdkEventKey: window 8, send_event 16, time 20, state 24, keyval 28,
	// hardware_keycode 48, is_modifier 51.
	piSet(e, 8, gObjectRef(win))
	piSet(e, 16, int8(1))
	piSet(e, 20, pageInputStamp(w.web, 1))
	piSet(e, 24, pageInputState(ev.Modifiers, pageInputPressed[w.web]))
	piSet(e, 28, keyval)
	piSet(e, 48, code)
	if modifier {
		piSet(e, 51, uint8(1))
	}
	piSetDevice(e, device)
	pageInputKeying(w.web)
	var im ptr
	if pageInputNoIM != 0 {
		if im = piGetIM(w.web); im != 0 {
			gObjectRef(im)
		}
		piSetIM(w.web, pageInputNoIM)
	}
	gtkWidgetEvent(w.web, e)
	if pageInputNoIM != 0 {
		piSetIM(w.web, im)
		if im != 0 {
			gObjectUnref(im)
		}
	}
	gdkEventFree(e)
	return nil
}
