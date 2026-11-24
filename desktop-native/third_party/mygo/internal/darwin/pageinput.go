//go:build darwin

package darwin

// Native page input (platform.PageInputSender): NSEvents made here and
// handed straight to the WKWebView, as AppKit hands it the user's, so the
// page's events are trusted (isTrusted). They skip the window, whose
// sendEvent: would make the web view the first responder and take the
// user's keyboard, and MyGoWebView's overrides, which tell the content of
// presses and drag the window.
//
// Keys go through WebKit without an input method: while one is sent,
// MyGoWebView's _web_superInputContext is nil, which WebKit takes for a
// page without text input, and interprets the key by the key bindings
// alone (insertText:, moveLeft:, insertNewline:, ...). A key down the page
// leaves unhandled WebKit sends again through NSApp, for the menus and
// the window: those of a synthetic key are dropped there, so an agent's
// keys never reach the app's shortcuts or the native UI. A right press's
// context menu is not shown either (pageInputOwnsMenu), as no menu shows
// for the DevTools protocol's.

import (
	"errors"
	"math"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/internal/platform"
)

var (
	pageInputOnce sync.Once
	pageInputErr  error

	piSetType       func(event uintptr, typ uint32)
	piSetIntField   func(event uintptr, field uint32, value int64)
	piSetFloatField func(event uintptr, field uint32, value float64)
	piSetLocation   func(event uintptr, p NSPoint)

	// pageInputKeying is set while a synthetic key is sent: the web view
	// then has no input context.
	pageInputKeying bool
	// pageInputPressed is the buttons mask each web view's synthetic
	// presses hold, for moves to drag with.
	pageInputPressed = map[id]int{}
	// pageInputSent holds the latest synthetic key downs and right presses,
	// retained, for NSApp's sendEvent: and willOpenMenu:withEvent: to know.
	pageInputSent [64]id
	pageInputNext int
	// pageInputMenuUntil is the time (systemUptime) until which WebKit's
	// context menu of the web view pageInputMenuView is a synthetic right
	// press's.
	pageInputMenuView  id
	pageInputMenuUntil float64
)

// pageInputSetup installs what synthesis needs, once: the CoreGraphics
// event setters, the input context override and NSApp's filter.
func pageInputSetup() error {
	pageInputOnce.Do(func() {
		purego.RegisterLibFunc(&piSetType, libCG, "CGEventSetType")
		purego.RegisterLibFunc(&piSetIntField, libCG, "CGEventSetIntegerValueField")
		purego.RegisterLibFunc(&piSetFloatField, libCG, "CGEventSetDoubleValueField")
		purego.RegisterLibFunc(&piSetLocation, libCG, "CGEventSetLocation")

		web := objc.Class(class("MyGoWebView"))
		if web == 0 {
			pageInputErr = errors.New("mygo: no web view class")
			return
		}
		web.AddMethod(sel("_web_superInputContext"), objc.NewIMP(func(self id, cmd objc.SEL) id {
			if pageInputKeying {
				return 0
			}
			return sendSuper(self, "MyGoWebView", cmd)
		}), "@@:")

		// NSApp's class, MyGoApplication, takes a sendEvent: that drops
		// synthetic key downs WebKit sends again. The method is added to
		// the class NSApp was made with (Backend.Init); NSApp's class is
		// never changed. Key-value observing has subclassed NSApp by then
		// (the app delegate and AppKit's remote views, as an input method's
		// or an open panel's, watch its effectiveAppearance), and an object
		// whose class is changed from under it loses those observers: the
		// next removeObserver: throws, which an NSRemoteView's dealloc did,
		// and the uncaught exception crashed the app (Discord: Lifesign).
		appClass := objc.Class(class(applicationClass))
		if appClass == 0 || !sendBool(theBackend.app, "isKindOfClass:", uintptr(appClass)) {
			pageInputErr = errors.New("mygo: NSApp is not a " + applicationClass)
			return
		}
		appClass.AddMethod(sel("sendEvent:"), objc.NewIMP(func(self id, cmd objc.SEL, ev id) {
			if pageInputIsSent(ev) && sendInt(ev, "type") == 10 { // NSEventTypeKeyDown
				return
			}
			sendSuper(self, applicationClass, cmd, uintptr(ev))
		}), "v@:@")
	})
	return pageInputErr
}

// pageInputKeep remembers a synthetic event.
func pageInputKeep(ev id) {
	release(pageInputSent[pageInputNext])
	pageInputSent[pageInputNext] = retain(ev)
	pageInputNext = (pageInputNext + 1) % len(pageInputSent)
}

func pageInputIsSent(ev id) bool {
	if ev == 0 {
		return false
	}
	for _, e := range pageInputSent {
		if e == ev {
			return true
		}
	}
	return false
}

// pageInputOwnsMenu reports whether WebKit's context menu opening on the
// web view view is for a synthetic right press, which shows none.
func pageInputOwnsMenu(view, ev id) bool {
	if pageInputIsSent(ev) || pageInputIsSent(send(theBackend.app, "currentEvent")) {
		return true
	}
	return view == pageInputMenuView && pageInputUptime() < pageInputMenuUntil
}

func pageInputUptime() float64 {
	return msgFloat(send(class("NSProcessInfo"), "processInfo"), sel("systemUptime"))
}

// pageInputFlags is the NSEvent modifier flags of the protocol's mask.
func pageInputFlags(m int) uint {
	var f uint
	if m&1 != 0 {
		f |= 1 << 19 // NSEventModifierFlagOption
	}
	if m&2 != 0 {
		f |= 1 << 18 // NSEventModifierFlagControl
	}
	if m&4 != 0 {
		f |= 1 << 20 // NSEventModifierFlagCommand
	}
	if m&8 != 0 {
		f |= 1 << 17 // NSEventModifierFlagShift
	}
	return f
}

// SendPageInput is platform.PageInputSender.
func (w *window) SendPageInput(ev platform.PageInput) (err error) {
	if w.closed || w.web == 0 {
		return errors.New("mygo: the web view is closed")
	}
	if err := pageInputSetup(); err != nil {
		return err
	}
	withPool(func() {
		switch ev.Kind {
		case platform.PageMouseMove, platform.PageMouseDown, platform.PageMouseUp:
			err = w.pageMouse(ev)
		case platform.PageWheel:
			err = w.pageWheel(ev)
		case platform.PageKeyDown, platform.PageKeyUp:
			err = w.pageKey(ev)
		case platform.PageInsertText:
			if ev.Text != "" {
				send(w.web, "insertText:", uintptr(nsString(ev.Text)))
			}
		default:
			err = errors.New("mygo: unknown page input")
		}
	})
	return err
}

// pageWindow is the web view's window, its number and the point (x, y)
// of the web view in it.
func (w *window) pageWindow(x, y float64) (win id, number int, loc NSPoint) {
	win = send(w.web, "window")
	if win != 0 {
		number = sendInt(win, "windowNumber")
	}
	if !sendBool(w.web, "isFlipped") {
		y = msgRect(w.web, sel("bounds")).Size.Height - y
	}
	loc = msgPointFromView(w.web, sel("convertPoint:toView:"), NSPoint{x, y}, 0)
	return
}

func (w *window) pageMouse(ev platform.PageInput) error {
	_, number, loc := w.pageWindow(ev.X, ev.Y)
	held := pageInputPressed[w.web]
	if ev.Buttons != 0 && ev.Kind == platform.PageMouseMove {
		held = ev.Buttons
	}
	var typ uint
	var name string
	clicks := ev.ClickCount
	var pressure float32
	switch ev.Kind {
	case platform.PageMouseMove:
		clicks = 0
		switch {
		case held&1 != 0:
			typ, name = 6, "mouseDragged:" // NSEventTypeLeftMouseDragged
			pressure = 1
		case held&2 != 0:
			typ, name = 7, "rightMouseDragged:"
			pressure = 1
		case held&4 != 0:
			typ, name = 27, "otherMouseDragged:"
			pressure = 1
		default:
			typ, name = 5, "mouseMoved:"
		}
	case platform.PageMouseDown:
		pressure = 1
		switch ev.Button {
		case 1:
			typ, name = 3, "rightMouseDown:"
		case 2:
			typ, name = 25, "otherMouseDown:" // NSEvent's other button is the middle one
		default:
			typ, name = 1, "mouseDown:"
		}
		pageInputPressed[w.web] = held | pageInputButtonMask(ev.Button)
	case platform.PageMouseUp:
		switch ev.Button {
		case 1:
			typ, name = 4, "rightMouseUp:"
		case 2:
			typ, name = 26, "otherMouseUp:"
		default:
			typ, name = 2, "mouseUp:"
		}
		if m := held &^ pageInputButtonMask(ev.Button); m != 0 {
			pageInputPressed[w.web] = m
		} else {
			delete(pageInputPressed, w.web)
		}
	}
	if clicks < 1 && ev.Kind != platform.PageMouseMove {
		clicks = 1
	}
	now := pageInputUptime()
	e := msgMouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
		typ, loc, pageInputFlags(ev.Modifiers), now, number, 0, 0, clicks, pressure)
	if e == 0 {
		return errors.New("mygo: no mouse event")
	}
	if typ == 3 {
		pageInputKeep(e)
		pageInputMenuView, pageInputMenuUntil = w.web, now+2
	}
	sendSuper(w.web, "MyGoWebView", sel(name), uintptr(e))
	return nil
}

func pageInputButtonMask(button int) int {
	switch button {
	case 1:
		return 2
	case 2:
		return 4
	}
	return 1
}

// pageWheel scrolls as a touchpad does, by points: a scroll wheel event
// of Core Graphics made from a mouse moved NSEvent, so it carries the
// window, with continuous (pixel) deltas.
func (w *window) pageWheel(ev platform.PageInput) error {
	_, number, want := w.pageWindow(ev.X, ev.Y)
	base := msgMouseEvent(class("NSEvent"), sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
		5, want, pageInputFlags(ev.Modifiers), pageInputUptime(), number, 0, 0, 0, 0) // NSEventTypeMouseMoved
	cg := uintptr(send(base, "CGEvent"))
	if cg == 0 {
		return errors.New("mygo: no wheel event")
	}
	dy, dx := -ev.DeltaY, -ev.DeltaX
	piSetType(cg, 22)         // kCGEventScrollWheel
	piSetIntField(cg, 88, 1)  // kCGScrollWheelEventIsContinuous
	piSetIntField(cg, 99, 0)  // kCGScrollWheelEventScrollPhase
	piSetIntField(cg, 123, 0) // kCGScrollWheelEventMomentumPhase
	piSetIntField(cg, 11, lines(dy))
	piSetIntField(cg, 12, lines(dx))
	piSetFloatField(cg, 93, dy) // kCGScrollWheelEventFixedPtDeltaAxis1
	piSetFloatField(cg, 94, dx)
	piSetIntField(cg, 96, int64(math.Round(dy))) // kCGScrollWheelEventPointDeltaAxis1
	piSetIntField(cg, 97, int64(math.Round(dx)))
	e := send(class("NSEvent"), "eventWithCGEvent:", cg)
	if e == 0 || sendInt(e, "type") != 22 { // NSEventTypeScrollWheel
		return errors.New("mygo: no wheel event")
	}
	// The way through CGEvent moves the point by the window's origin once
	// more: move it back (Core Graphics' y goes down).
	near := func(p NSPoint) bool { return math.Abs(p.X-want.X) < 0.5 && math.Abs(p.Y-want.Y) < 0.5 }
	if got := msgPoint(e, sel("locationInWindow")); !near(got) {
		at := cgEventGetLocation(cg)
		piSetLocation(cg, NSPoint{at.X - (got.X - want.X), at.Y + (got.Y - want.Y)})
		e = send(class("NSEvent"), "eventWithCGEvent:", cg)
		if e == 0 || !near(msgPoint(e, sel("locationInWindow"))) {
			return errors.New("mygo: cannot place the wheel event")
		}
	}
	sendSuper(w.web, "MyGoWebView", sel("scrollWheel:"), uintptr(e))
	return nil
}

// lines is a point delta in a wheel's lines (10 points each), at least
// one for any scroll.
func lines(d float64) int64 {
	l := int64(math.Round(d / 10))
	if l == 0 && d != 0 {
		if d > 0 {
			return 1
		}
		return -1
	}
	return l
}

func (w *window) pageKey(ev platform.PageInput) error {
	k := pageInputKeyFor(ev)
	_, number, _ := w.pageWindow(0, 0)
	flags := pageInputFlags(ev.Modifiers) | k.flags
	typ, name := uint(10), "keyDown:" // NSEventTypeKeyDown
	if ev.Kind == platform.PageKeyUp {
		typ, name = 11, "keyUp:"
	}
	if k.modifier != 0 {
		// A modifier key: AppKit tells of it by the flags changing.
		typ, name = 12, "flagsChanged:" // NSEventTypeFlagsChanged
		if ev.Kind == platform.PageKeyDown {
			flags |= k.modifier
		} else {
			flags &^= k.modifier
		}
		k.chars, k.bare = "", ""
	}
	e := msgKeyEvent(class("NSEvent"), sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
		typ, NSPoint{}, flags, pageInputUptime(), number, 0, nsString(k.chars), nsString(k.bare), false, k.code)
	if e == 0 {
		return errors.New("mygo: no key event")
	}
	if typ == 10 {
		pageInputKeep(e)
	}
	pageInputKeying = true
	send(w.web, name, uintptr(e))
	pageInputKeying = false
	return nil
}
