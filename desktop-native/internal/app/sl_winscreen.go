package app

// The phone's view of a Windows computer (/ws/screen): what the macOS
// helper and screen-linux.ts do there, done by this app, which runs in the
// signed-in session the server's sidecar has no desktop of its own in.
// Linux X11 has /screen/shot alone (sl_x11screen.go).
// electron/screen-windows.ts reaches it through the capture host:
//
//	POST /screen/shot {displayId?, maxWidth, quality, cursor} -> image/jpeg
//	     (X-Width, X-Height) | {error, code?}
//	POST /screen/input RemoteInputArgs -> {success} | {error, code?}
//	POST /screen/state, /screen/unlock, /screen/lock: the lock screen
//	     (sl_winsecure_windows.go)
//
// and one window rather than the display (sl_winwindow.go). Coordinates on
// the wire are 0…1 fractions of the display (or that window), as everywhere
// in screen-live. Display ids are the ones the app reports to the server's
// screen module (an HMONITOR on Windows, sl_screen.go's displays).

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf16"
)

// slwShotRequest is screen-windows.ts's shot.
type slwShotRequest struct {
	DisplayID *int64 `json:"displayId"`
	// WindowID: that window alone (sl_winwindow.go), not the display.
	WindowID *int64  `json:"windowId"`
	MaxWidth int     `json:"maxWidth"`
	Quality  float64 `json:"quality"`
	// Cursor draws the pointer into the picture (the phone draws its own in
	// mouse mode, and then it is left out).
	Cursor bool `json:"cursor"`
}

// slwInputArgs is computerUseManager's RemoteInputArgs.
type slwInputArgs struct {
	Kind      string  `json:"kind"`
	Action    string  `json:"action"`
	Button    string  `json:"button"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	DX        float64 `json:"dx"`
	DY        float64 `json:"dy"`
	Key       string  `json:"key"`
	Text      string  `json:"text"`
	DisplayID *int64  `json:"display_id"`
	// WindowID: x and y are fractions of that window, wherever it is now.
	WindowID *int64 `json:"window_id"`
}

// errSlwLocked: the input desktop is not the user's (the lock screen, a UAC
// prompt): nothing on it can be seen or driven from an app, only from the
// Alma Screen service (sl_winsecure_windows.go), which isn't installed.
var errSlwLocked = errors.New("Windows is showing its lock screen or a security prompt. Turn on Unlock from phone in Alma's Settings → Remote Access on the computer to see and unlock it from here, or unlock it at the computer")

var errSlwUnsupported = errors.New("Screen streaming is not available here")

// slwError writes err for screen-windows.ts.
func slwError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	body := map[string]any{"error": err.Error()}
	switch {
	case errors.Is(err, errSlwLocked):
		body["code"] = "locked"
	case errors.Is(err, errSlwWindowClosed):
		body["code"] = "window_closed"
	}
	w.WriteHeader(http.StatusInternalServerError)
	_ = json.NewEncoder(w).Encode(body)
}

// slwRoutes adds the screen routes where this platform has them.
func slwRoutes(mux *http.ServeMux) {
	if !slwSupported {
		return
	}
	mux.HandleFunc("POST /screen/shot", func(w http.ResponseWriter, r *http.Request) {
		var req slwShotRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		if req.WindowID != nil {
			slwWriteWindowShot(w, req)
			return
		}
		jpg, width, height, err := slwShot(req)
		if err != nil {
			slwError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("X-Width", strconv.Itoa(width))
		w.Header().Set("X-Height", strconv.Itoa(height))
		_, _ = w.Write(jpg)
	})
	if !slwInputSupported {
		return // Linux: screen-linux.ts drives input with xdotool, and has no windows to pick
	}
	mux.HandleFunc("POST /screen/input", func(w http.ResponseWriter, r *http.Request) {
		var args slwInputArgs
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&args); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		if err := slwInput(args); err != nil {
			slwError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	})
	slwWindowRoutes(mux)
	slwLockRoutes(mux)
}

// Virtual-key codes.
const (
	slwVKBack     = 0x08
	slwVKTab      = 0x09
	slwVKReturn   = 0x0D
	slwVKShift    = 0x10
	slwVKControl  = 0x11
	slwVKMenu     = 0x12 // Alt
	slwVKEscape   = 0x1B
	slwVKSpace    = 0x20
	slwVKPrior    = 0x21
	slwVKNext     = 0x22
	slwVKEnd      = 0x23
	slwVKHome     = 0x24
	slwVKLeft     = 0x25
	slwVKUp       = 0x26
	slwVKRight    = 0x27
	slwVKDown     = 0x28
	slwVKDelete   = 0x2E
	slwVKLWin     = 0x5B
	slwVKF1       = 0x70
	slwVKOEMMinus = 0xBD
)

var slwNamedKeys = map[string]uint16{
	"return": slwVKReturn, "enter": slwVKReturn,
	"tab":    slwVKTab,
	"delete": slwVKBack, "backspace": slwVKBack,
	"forwarddelete": slwVKDelete,
	"escape":        slwVKEscape, "esc": slwVKEscape,
	"left": slwVKLeft, "right": slwVKRight, "up": slwVKUp, "down": slwVKDown,
	"home": slwVKHome, "end": slwVKEnd,
	"pageup": slwVKPrior, "pagedown": slwVKNext,
	"space": slwVKSpace,
	"-":     slwVKOEMMinus, "=": 0xBB, "[": 0xDB, "]": 0xDD, "\\": 0xDC,
	";": 0xBA, "'": 0xDE, ",": 0xBC, ".": 0xBE, "/": 0xBF, "`": 0xC0,
}

// slwExtendedKey says whether vk is one of the keys Windows sends with the
// extended flag (the arrows and the block above them).
func slwExtendedKey(vk uint16) bool {
	switch vk {
	case slwVKPrior, slwVKNext, slwVKEnd, slwVKHome, slwVKLeft, slwVKUp, slwVKRight, slwVKDown, slwVKDelete, 0x2D, slwVKLWin:
		return true
	}
	return false
}

// slwCombo is the helper's combo ("cmd+shift+left") as the modifiers to
// hold and the key to press. The phone speaks in a Mac's shortcuts, so they
// mean on Windows what they do there: ⌘C/⌘V/⌘Z are Ctrl, ⌘Tab is Alt+Tab,
// ⌘Space opens search, ⌘←/→ go to the line's ends and ⌘↑/↓ to the text's,
// ⌥←/→ move by word and ⌥⌫ deletes one (Ctrl, there).
func slwCombo(combo string) (mods []uint16, vk uint16, ok bool) {
	parts := strings.Split(strings.ToLower(combo), "+")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	last := parts[len(parts)-1]
	if last == "" && len(parts) > 1 && parts[len(parts)-2] == "" {
		last = "+" // "cmd++"
		parts = parts[:len(parts)-1]
	}
	parts = parts[:len(parts)-1]
	switch {
	case slwNamedKeys[last] != 0:
		vk = slwNamedKeys[last]
	case len(last) == 1 && last[0] >= 'a' && last[0] <= 'z':
		vk = uint16(last[0]-'a') + 'A'
	case len(last) == 1 && last[0] >= '0' && last[0] <= '9':
		vk = uint16(last[0])
	case len(last) >= 2 && last[0] == 'f':
		n, err := strconv.Atoi(last[1:])
		if err != nil || n < 1 || n > 24 {
			return nil, 0, false
		}
		vk = slwVKF1 + uint16(n-1)
	default:
		return nil, 0, false
	}
	var cmd, ctrl, alt, shift, superKey bool
	for _, m := range parts {
		switch m {
		case "cmd", "command", "meta":
			cmd = true
		case "super", "win", "logo":
			superKey = true
		case "ctrl", "control":
			ctrl = true
		case "opt", "option", "alt":
			alt = true
		case "shift":
			shift = true
		default:
			return nil, 0, false
		}
	}
	win := superKey
	if cmd {
		switch vk {
		case slwVKTab:
			alt = true
		case slwVKSpace:
			win, vk = true, 'S'
		case slwVKLeft:
			vk = slwVKHome
		case slwVKRight:
			vk = slwVKEnd
		case slwVKUp:
			ctrl, vk = true, slwVKHome
		case slwVKDown:
			ctrl, vk = true, slwVKEnd
		default:
			ctrl = true
		}
	}
	if alt && !cmd {
		switch vk {
		case slwVKLeft, slwVKRight, slwVKBack, slwVKDelete:
			alt, ctrl = false, true
		}
	}
	if ctrl {
		mods = append(mods, slwVKControl)
	}
	if alt {
		mods = append(mods, slwVKMenu)
	}
	if shift {
		mods = append(mods, slwVKShift)
	}
	if win {
		mods = append(mods, slwVKLWin)
	}
	return mods, vk, true
}

// slwTextUnits is text as what SendInput types: UTF-16 units, with the line
// breaks and tabs as their keys (negative: a virtual key).
func slwTextUnits(text string) []int32 {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []int32
	for _, u := range utf16.Encode([]rune(text)) {
		switch u {
		case '\n', '\r':
			out = append(out, -slwVKReturn)
		case '\t':
			out = append(out, -slwVKTab)
		default:
			out = append(out, int32(u))
		}
	}
	return out
}

// slwWheelPerPoint is the wheel delta for one of the phone's points: 40
// points a notch (120), as screen-linux.ts's WHEEL_STEP_PX.
const slwWheelPerPoint = 3.0

// slwWheel turns scroll steps into wheel deltas, keeping what is left over
// for the next step so slow drags still scroll.
type slwWheel struct{ restX, restY float64 }

// step is the vertical and horizontal deltas for a scroll of dx, dy points
// in the natural direction (positive dy shows what is above: wheel up;
// positive dx shows what is left: wheel left).
func (s *slwWheel) step(dx, dy float64) (v, h int32) {
	s.restY += dy * slwWheelPerPoint
	s.restX += -dx * slwWheelPerPoint
	v, h = int32(s.restY), int32(s.restX)
	s.restY -= float64(v)
	s.restX -= float64(h)
	return v, h
}

// slwFit is the picture's size for a display of w×h pixels no wider than
// maxW (0: the display's own).
func slwFit(w, h, maxW int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	if maxW <= 0 || maxW >= w {
		return w, h
	}
	return maxW, max(1, (maxW*h+w/2)/w)
}

// slwFrac is a 0…1 fraction of a span starting at origin, as a pixel in it.
func slwFrac(origin, span int32, f float64) int32 {
	f = min(1, max(0, f))
	p := origin + int32(f*float64(span))
	if span > 0 && p >= origin+span {
		p = origin + span - 1
	}
	return p
}
