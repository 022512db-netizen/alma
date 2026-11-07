package app

import (
	"errors"
	"strings"
)

// CUA input that the page sees as the user's (event.isTrusted): on an
// engine with the DevTools protocol (WebView2) the clicks, wheel, text and
// keys go through CDP's Input domain exactly as origin's IabManager
// cuaMouse/cuaScroll/cuaType/cuaKeypress send them
// (electron/tools/iabManager.ts:1547-1616, keyInfo at :2135). WebKit has no
// such domain; brIabCua's in-page synthesis stays for it.

type x3CDPKey struct {
	key, code, text string
	vk              int
}

var x3CDPNamedKeys = map[string]x3CDPKey{
	// Enter carries a character, so it submits a form (origin's comment).
	"Enter": {"Enter", "Enter", "\r", 13}, "Tab": {"Tab", "Tab", "", 9}, "Escape": {"Escape", "Escape", "", 27},
	"Backspace": {"Backspace", "Backspace", "", 8}, "Delete": {"Delete", "Delete", "", 46},
	"ArrowUp": {"ArrowUp", "ArrowUp", "", 38}, "ArrowDown": {"ArrowDown", "ArrowDown", "", 40},
	"ArrowLeft": {"ArrowLeft", "ArrowLeft", "", 37}, "ArrowRight": {"ArrowRight", "ArrowRight", "", 39},
	"Home": {"Home", "Home", "", 36}, "End": {"End", "End", "", 35},
	"PageUp": {"PageUp", "PageUp", "", 33}, "PageDown": {"PageDown", "PageDown", "", 34},
	"Space": {" ", "Space", " ", 32},
}

// x3KeyInfo is keyInfo.
func x3KeyInfo(key string) x3CDPKey {
	if k, ok := x3CDPNamedKeys[key]; ok {
		return k
	}
	if r := []rune(key); len(r) == 1 && r[0] <= 0xFFFF { // one UTF-16 unit, as key.length === 1
		up := []rune(strings.ToUpper(key))[0]
		code := ""
		switch {
		case up >= 'A' && up <= 'Z':
			code = "Key" + string(up)
		case r[0] >= '0' && r[0] <= '9':
			code = "Digit" + key
		}
		return x3CDPKey{key: key, code: code, text: key, vk: int(up)}
	}
	return x3CDPKey{key: key}
}

// x3CuaCDP sends brIabCua's input through CDP when the engine has it; ok
// false leaves it to brIabCua.
func x3CuaCDP(p brIabPage, body map[string]any) (st int, res any, ok bool) {
	if !brIabHasCDP(p) {
		return 0, nil, false
	}
	send := func(method string, params map[string]any) error {
		_, err := brIabSend(p, method, params)
		return err
	}
	x, y := brIabNum(body, "x", 0), brIabNum(body, "y", 0)
	var err error
	switch act := brIabStr(body, "action"); act {
	case "click", "double_click", "move":
		button := brIabStr(body, "button")
		if button == "" {
			button = "left"
		}
		if err = send("Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": x, "y": y}); err != nil || act == "move" {
			break
		}
		count := 1
		if act == "double_click" {
			count = 2
		}
		for i := 1; i <= count && err == nil; i++ {
			if err = send("Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "x": x, "y": y, "button": button, "clickCount": i}); err == nil {
				err = send("Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "x": x, "y": y, "button": button, "clickCount": i})
			}
		}
	case "scroll":
		err = send("Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": x, "y": y, "deltaX": brIabNum(body, "deltaX", 0), "deltaY": brIabNum(body, "deltaY", 0)})
	case "type":
		err = send("Input.insertText", map[string]any{"text": brIabStr(body, "text")})
	case "keypress":
		var raw []string
		switch k := body["keys"].(type) {
		case []any:
			for _, x := range k {
				s, _ := x.(string)
				raw = append(raw, s)
			}
		case string:
			raw = strings.Split(k, "+")
		}
		mods := 0
		var keys []string
		for _, r := range raw {
			k := strings.TrimSpace(r)
			if k == "" {
				continue
			}
			switch strings.ToLower(k) {
			case "alt":
				mods |= 1
			case "control", "ctrl":
				mods |= 2
			case "meta", "cmd", "command":
				mods |= 4
			case "shift":
				mods |= 8
			default:
				if n, ok := brIabKeyNames[strings.ToLower(k)]; ok && len([]rune(k)) > 1 {
					k = n // brIabCua's names ("enter", "esc", "up"...)
					if k == " " {
						k = "Space"
					}
				}
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			st, res = brIabFail(errors.New("No non-modifier key to press"))
			return st, res, true
		}
		for _, k := range keys {
			info := x3KeyInfo(k)
			base := map[string]any{"modifiers": mods, "key": info.key, "code": info.code, "windowsVirtualKeyCode": info.vk, "nativeVirtualKeyCode": info.vk}
			down := map[string]any{"type": "rawKeyDown"}
			if info.text != "" && mods == 0 {
				down["type"] = "keyDown"
			}
			if info.text != "" {
				down["text"] = info.text
			}
			for k, v := range base {
				down[k] = v
			}
			if err = send("Input.dispatchKeyEvent", down); err != nil {
				break
			}
			up := map[string]any{"type": "keyUp"}
			for k, v := range base {
				up[k] = v
			}
			if err = send("Input.dispatchKeyEvent", up); err != nil {
				break
			}
		}
	default:
		return 0, nil, false // brIabCua's own answer
	}
	if err != nil {
		st, res = brIabFail(err)
		return st, res, true
	}
	st, res = brIabOK(nil)
	return st, res, true
}
