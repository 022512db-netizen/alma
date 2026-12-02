package app

// One window instead of the whole display (the phone's window picker,
// /ws/screen?window=<id>), as the macOS helper's screen_windows,
// shot_window and focus_window do it there (computer-use RemoteWindows.swift):
//
//	POST /screen/windows {icons, thumbWidth} -> {windows: [row…]}
//	POST /screen/shot {windowId, maxWidth, quality, cursor} -> image/jpeg
//	     (X-Width, X-Height, X-Window: the window's slwWindowInfo as
//	     percent-encoded JSON) | {error, code: 'window_closed'}
//	POST /screen/focus {windowId} -> {success} | {error, code?}
//	POST /screen/close {windowId} -> {success} | {error, code?}  (its x)
//	POST /screen/input {…, window_id} -> fractions are of that window
//
// Window ids are HWNDs; sizes are DIPs of the monitor the window is on,
// and displayId is that monitor's HMONITOR (the displays' ids). A window
// that is gone, hidden, cloaked or minimised answers window_closed, as the
// helper's does for a window that is no longer on screen: the phone then
// shows the whole display again. Focusing restores a minimised window
// instead, since asking for it is the phone choosing that window.

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

// errSlwWindowClosed: the window asked for is no longer on screen.
var errSlwWindowClosed = errors.New("window_closed: the window is no longer on screen")

// errSlwSystemPrompt: a Windows prompt (a firewall or other system question)
// dims the whole desktop, and no window takes a click until it is answered.
// The phone sees only its window, so it is told rather than tapping in vain.
var errSlwSystemPrompt = errors.New("Windows is asking something on the computer (the desktop behind it is dimmed), and no window can be clicked until it is answered. Switch to the whole screen to answer it")

// slwWindowsRequest is screen-windows.ts's windows().
type slwWindowsRequest struct {
	Icons      bool `json:"icons"`
	ThumbWidth int  `json:"thumbWidth"`
}

// slwFocusRequest is screen-windows.ts's focusWindow().
type slwFocusRequest struct {
	WindowID int64 `json:"windowId"`
}

// slwWindowRow is one of computerUseManager's ScreenWindowRow.
type slwWindowRow struct {
	ID          int64  `json:"id"`
	PID         int    `json:"pid"`
	App         string `json:"app"`
	Title       string `json:"title"`
	X           int    `json:"x"`
	Y           int    `json:"y"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	DisplayID   int64  `json:"displayId"`
	Focused     bool   `json:"focused,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Thumb       string `json:"thumb,omitempty"`
	ThumbWidth  int    `json:"thumbWidth,omitempty"`
	ThumbHeight int    `json:"thumbHeight,omitempty"`
}

// slwWindowInfo is where a captured window is now (the helper's
// shot_window's `window`).
type slwWindowInfo struct {
	App       string `json:"app"`
	Title     string `json:"title"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	DisplayID int64  `json:"displayId"`
}

// slwWindowHeader is info for the X-Window header: JSON, percent-encoded so
// a title in any script stays inside what a header may carry
// (decodeURIComponent reads it back).
func slwWindowHeader(info slwWindowInfo) string {
	b, _ := json.Marshal(info)
	return url.PathEscape(string(b))
}

// slwMaxWindows caps the picker's list, as the helper's does.
const slwMaxWindows = 40

// slwMinWindowW and slwMinWindowH (DIPs) leave out slivers nobody would
// call a window, as the helper's 120×80 points.
const (
	slwMinWindowW = 120
	slwMinWindowH = 80
)

// slwWindowCandidate is what decides whether a top-level window is one a
// person would pick: what Alt+Tab shows, roughly.
type slwWindowCandidate struct {
	Visible, Iconic, Cloaked bool
	Owned                    bool
	Style, ExStyle           uint32
	Class, Title             string
	// Width and Height are the window's in DIPs.
	Width, Height int
}

const (
	slwWSChild         = 0x40000000
	slwWSExToolWindow  = 0x00000080
	slwWSExAppWindow   = 0x00040000
	slwWSExNoActivate  = 0x08000000
	slwWSExTransparent = 0x00000020
	slwWSExLayered     = 0x00080000
)

// slwShellClasses are the shell's own top-level windows: the desktop and
// the taskbars, never something to control on its own.
var slwShellClasses = map[string]bool{
	"Progman": true, "WorkerW": true, "Shell_TrayWnd": true, "Shell_SecondaryTrayWnd": true,
	"Windows.UI.Core.CoreWindow": true, "XamlExplorerHostIslandWindow": true,
	"TopLevelWindowForOverflowXamlIsland": true, "NotifyIconOverflowWindow": true,
}

// slwListable says whether c belongs in the picker: shown, not minimised,
// not cloaked (another virtual desktop, a suspended Store app), titled, a
// real size, an app's window rather than a tool palette, an owned popup or
// the shell's chrome.
func slwListable(c slwWindowCandidate) bool {
	if !c.Visible || c.Iconic || c.Cloaked || c.Style&slwWSChild != 0 {
		return false
	}
	if strings.TrimSpace(c.Title) == "" || slwShellClasses[c.Class] {
		return false
	}
	if c.ExStyle&slwWSExAppWindow == 0 {
		if c.ExStyle&slwWSExToolWindow != 0 || c.Owned || c.ExStyle&slwWSExNoActivate != 0 {
			return false
		}
	}
	// Click-through overlays (a screen recorder's frame, a game's HUD).
	if c.ExStyle&(slwWSExTransparent|slwWSExLayered) == slwWSExTransparent|slwWSExLayered {
		return false
	}
	return c.Width >= slwMinWindowW && c.Height >= slwMinWindowH
}

// slwAppName is what to call an app: its executable's FileDescription
// ("Notepad", "Google Chrome"), else the executable's name without .exe.
func slwAppName(description, exePath string) string {
	if d := strings.TrimSpace(description); d != "" {
		return d
	}
	base := filepath.Base(strings.ReplaceAll(exePath, `\`, "/"))
	if base == "." || base == "/" || base == "" {
		return "App"
	}
	if ext := filepath.Ext(base); strings.EqualFold(ext, ".exe") {
		base = base[:len(base)-len(ext)]
	}
	return base
}

// slwToDIP is a physical length or coordinate at dpi in DIPs, rounded to
// the nearest (a monitor left of the primary one has negative ones).
func slwToDIP(v int32, dpi int) int {
	if dpi <= 0 {
		dpi = 96
	}
	if v < 0 {
		return -((int(-v)*96 + dpi/2) / dpi)
	}
	return (int(v)*96 + dpi/2) / dpi
}

// slwUnblend recovers a picture's straight alpha and colour from it drawn
// once on black and once on white (any icon, alpha or masked, comes out
// right this way): per channel, white-black is how much of the background
// shows through. Both are BGRA rows; the result is RGBA, non-premultiplied.
func slwUnblend(onBlack, onWhite []byte) []byte {
	out := make([]byte, len(onBlack))
	for i := 0; i+3 < len(onBlack) && i+3 < len(onWhite); i += 4 {
		see := 0
		for c := range 3 {
			see = max(see, int(onWhite[i+c])-int(onBlack[i+c]))
		}
		a := 255 - min(255, max(0, see))
		out[i+3] = byte(a)
		if a == 0 {
			continue
		}
		for c := range 3 {
			// onBlack is colour×alpha: undo that.
			out[i+2-c] = byte(min(255, (int(onBlack[i+c])*255+a/2)/a))
		}
	}
	return out
}

// slwWindowRoutes adds the window routes (slwRoutes calls it).
func slwWindowRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /screen/windows", func(w http.ResponseWriter, r *http.Request) {
		var req slwWindowsRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		rows, err := slwWindows(req)
		if err != nil {
			slwError(w, err)
			return
		}
		if rows == nil {
			rows = []slwWindowRow{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"windows": rows})
	})
	mux.HandleFunc("POST /screen/focus", func(w http.ResponseWriter, r *http.Request) {
		var req slwFocusRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil || req.WindowID == 0 {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		if err := slwFocusWindow(req.WindowID); err != nil {
			slwError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	})
	mux.HandleFunc("POST /screen/close", func(w http.ResponseWriter, r *http.Request) {
		var req slwFocusRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil || req.WindowID == 0 {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		if err := slwCloseWindow(req.WindowID); err != nil {
			slwError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	})
}

// slwWriteWindowShot answers /screen/shot for one window.
func slwWriteWindowShot(w http.ResponseWriter, req slwShotRequest) {
	jpg, width, height, info, err := slwShotWindow(req)
	if err != nil {
		slwError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Width", strconv.Itoa(width))
	w.Header().Set("X-Height", strconv.Itoa(height))
	w.Header().Set("X-Window", slwWindowHeader(info))
	_, _ = w.Write(jpg)
}
