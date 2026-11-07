package mygo

import (
	"errors"

	"github.com/egoist/mygo/internal/platform"
)

// InputKind is what an InputEvent does.
type InputKind = platform.PageInputKind

// Input event kinds.
const (
	InputMouseMove  = platform.PageMouseMove
	InputMouseDown  = platform.PageMouseDown
	InputMouseUp    = platform.PageMouseUp
	InputWheel      = platform.PageWheel
	InputKeyDown    = platform.PageKeyDown
	InputKeyUp      = platform.PageKeyUp
	InputInsertText = platform.PageInsertText
)

// InputEvent is native input for Page.SendInput, shaped as the DevTools
// protocol's Input.dispatchMouseEvent / dispatchKeyEvent / insertText:
// coordinates in the web view's points from its top-left, Modifiers
// 1 Alt, 2 Control, 4 Meta, 8 Shift.
type InputEvent = platform.PageInput

// ErrNoInput is returned by Page.SendInput on a backend that cannot
// deliver native input to pages (WebView2 has the DevTools protocol for
// it instead).
var ErrNoInput = errors.New("mygo: this web engine cannot take native page input")

// nativePage is the object of the engine showing the page: an embedded
// web view's own, not the window it is in, whose methods webViewNative
// otherwise forwards for drag regions.
func nativePage(n platform.Window) any {
	if wv, ok := n.(*webViewNative); ok {
		return wv.web
	}
	return n
}

// CanSendInput reports whether Page.SendInput works on this page's engine
// (WKWebView, WebKitGTK).
func (p *Page) CanSendInput() bool {
	if p.w.content != nil {
		return false
	}
	return pageGet(p.w, func(n platform.Window) bool {
		_, ok := nativePage(n).(platform.PageInputSender)
		return ok
	})
}

// SendInput delivers ev to the page as the user's input: the page sees
// trusted events (isTrusted), at the page point given, without the user's
// pointer moving or the window taking the keyboard. It returns once the
// engine has the event; the page handles it asynchronously, as it does
// the user's.
func (p *Page) SendInput(ev InputEvent) error {
	if p.w.content != nil {
		return errNoPage
	}
	err := ErrNoInput
	p.w.do(func(n platform.Window) {
		if s, ok := nativePage(n).(platform.PageInputSender); ok {
			err = s.SendPageInput(ev)
		}
	})
	if p.w.IsDestroyed() {
		return errDestroyed
	}
	return err
}
