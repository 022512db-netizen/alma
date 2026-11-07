package app

// Trusted agent input on WebKit (WKWebView, WebKitGTK). Origin sends the
// CUA clicks, wheel, text and keys, the phone live browser's taps and
// keys, and a skill's raw Input.* commands through CDP's Input domain, so
// the page sees the user's own events (isTrusted, focus moves, default
// actions, user activation). WebKit has no protocol; mygo's Page.SendInput
// makes the platform's native events instead (NSEvents, GdkEvents) and
// hands them to the web view, with the same result. z3InputPage answers
// the Input.* commands with them, so x3CuaCDP's CDP sequence (origin's
// cuaMouse/cuaScroll/cuaType/cuaKeypress) runs unchanged on WebKit.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
)

// z3InputSender is a page whose engine takes native input.
type z3InputSender interface {
	CanSendInput() bool
	SendInput(ev mygo.InputEvent) error
}

func (p brIabView) CanSendInput() bool                 { return p.v.Page().CanSendInput() }
func (p brIabView) SendInput(ev mygo.InputEvent) error { return p.v.Page().SendInput(ev) }

// z3CanInput: the page is on WebKit with native input.
func z3CanInput(p brIabPage) bool {
	if brIabHasCDP(p) {
		return false
	}
	s, ok := p.(z3InputSender)
	return ok && s.CanSendInput()
}

// z3InputPage is p speaking the Input domain only, for x3CuaCDP.
type z3InputPage struct{ brIabPage }

func (z3InputPage) HasDevTools() bool { return true }
func (z z3InputPage) DevTools(method string, params json.RawMessage) (json.RawMessage, error) {
	m := map[string]any{}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &m); err != nil {
			return nil, err
		}
	}
	res, ok, err := z3CDPInput(z.brIabPage, method, m)
	if !ok {
		return nil, fmt.Errorf("'%s' wasn't found", method)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(res)
}

// z3CuaInput is brIabCua's trusted path on WebKit; ok false leaves the
// in-page synthesis to it (an engine without native input, a test fake).
func z3CuaInput(p brIabPage, body map[string]any) (st int, res any, ok bool) {
	if !z3CanInput(p) {
		return 0, nil, false
	}
	return x3CuaCDP(z3InputPage{p}, body)
}

// z3InputScale is the web view points per CSS pixel: the page zoom
// (brIabWebView's emulated viewport scales by it too).
func z3InputScale(p brIabPage) float64 {
	if zp, ok := p.(brIabZoomPage); ok {
		if z := zp.Zoom(); z > 0 {
			return z
		}
	}
	return 1
}

func z3Num(m map[string]any, k string) float64 {
	switch v := m[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}

// z3CDPButton is CDP's MouseButton as mygo's (0 left, 1 right, 2 middle).
func z3CDPButton(s string) (int, bool) {
	switch s {
	case "left":
		return 0, true
	case "right":
		return 1, true
	case "middle":
		return 2, true
	}
	return 0, false // none, back, forward
}

// z3CDPInput answers Input.dispatchMouseEvent, dispatchKeyEvent and
// insertText with native input. ok false: not an Input method it knows,
// or the page has no native input.
func z3CDPInput(p brIabPage, method string, params map[string]any) (res any, ok bool, err error) {
	s, _ := p.(z3InputSender)
	if s == nil || !strings.HasPrefix(method, "Input.") {
		return nil, false, nil
	}
	mods := int(z3Num(params, "modifiers"))
	typ, _ := params["type"].(string)
	switch method {
	case "Input.insertText":
		text, _ := params["text"].(string)
		if text == "" {
			return map[string]any{}, true, nil
		}
		return map[string]any{}, true, s.SendInput(mygo.InputEvent{Kind: mygo.InputInsertText, Text: text})
	case "Input.dispatchMouseEvent":
		sc := z3InputScale(p)
		ev := mygo.InputEvent{
			X: z3Num(params, "x") * sc, Y: z3Num(params, "y") * sc, Modifiers: mods,
			Buttons: int(z3Num(params, "buttons")), ClickCount: int(z3Num(params, "clickCount")),
		}
		btnName, _ := params["button"].(string)
		btn, real := z3CDPButton(btnName)
		ev.Button = btn
		switch typ {
		case "mouseMoved":
			ev.Kind = mygo.InputMouseMove
		case "mousePressed", "mouseReleased":
			if !real {
				// Chrome moves the pointer for a none/back/forward press.
				ev.Kind = mygo.InputMouseMove
				break
			}
			ev.Kind = mygo.InputMouseDown
			if typ == "mouseReleased" {
				ev.Kind = mygo.InputMouseUp
			}
			if ev.ClickCount < 1 {
				ev.ClickCount = 1
			}
		case "mouseWheel":
			ev.Kind = mygo.InputWheel
			ev.DeltaX, ev.DeltaY = z3Num(params, "deltaX")*sc, z3Num(params, "deltaY")*sc
		default:
			return nil, true, fmt.Errorf("Invalid type: %s", typ)
		}
		return map[string]any{}, true, s.SendInput(ev)
	case "Input.dispatchKeyEvent":
		ev := mygo.InputEvent{Modifiers: mods, KeyCode: int(z3Num(params, "windowsVirtualKeyCode"))}
		ev.Key, _ = params["key"].(string)
		ev.Code, _ = params["code"].(string)
		ev.Text, _ = params["text"].(string)
		if ev.Text == "" {
			ev.Text, _ = params["unmodifiedText"].(string)
		}
		switch typ {
		case "keyDown", "rawKeyDown":
			ev.Kind = mygo.InputKeyDown
			if typ == "rawKeyDown" && mods&7 == 0 && params["text"] == nil {
				ev.Text = "" // a raw key down types nothing
			}
		case "keyUp":
			ev.Kind = mygo.InputKeyUp
		case "char":
			// The character a key down left to its own char event.
			if ev.Text == "" {
				return map[string]any{}, true, nil
			}
			ev.Kind = mygo.InputInsertText
		default:
			return nil, true, fmt.Errorf("Invalid type: %s", typ)
		}
		if ev.Kind != mygo.InputInsertText && ev.Key == "" && ev.Code == "" && ev.Text == "" {
			return nil, true, errors.New("Invalid key")
		}
		return map[string]any{}, true, s.SendInput(ev)
	}
	return nil, false, nil
}
