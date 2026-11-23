package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSlwListable(t *testing.T) {
	ok := slwWindowCandidate{Visible: true, Class: "Notepad", Title: "notes.txt - Notepad", Width: 800, Height: 600}
	if !slwListable(ok) {
		t.Fatal("a plain app window should be listed")
	}
	for name, edit := range map[string]func(*slwWindowCandidate){
		"hidden":      func(c *slwWindowCandidate) { c.Visible = false },
		"minimised":   func(c *slwWindowCandidate) { c.Iconic = true },
		"cloaked":     func(c *slwWindowCandidate) { c.Cloaked = true },
		"child":       func(c *slwWindowCandidate) { c.Style |= slwWSChild },
		"untitled":    func(c *slwWindowCandidate) { c.Title = "  " },
		"desktop":     func(c *slwWindowCandidate) { c.Class = "Progman" },
		"taskbar":     func(c *slwWindowCandidate) { c.Class = "Shell_TrayWnd" },
		"tool":        func(c *slwWindowCandidate) { c.ExStyle |= slwWSExToolWindow },
		"owned":       func(c *slwWindowCandidate) { c.Owned = true },
		"noactivate":  func(c *slwWindowCandidate) { c.ExStyle |= slwWSExNoActivate },
		"clickthru":   func(c *slwWindowCandidate) { c.ExStyle |= slwWSExTransparent | slwWSExLayered },
		"too narrow":  func(c *slwWindowCandidate) { c.Width = slwMinWindowW - 1 },
		"too short":   func(c *slwWindowCandidate) { c.Height = slwMinWindowH - 1 },
		"tool+hidden": func(c *slwWindowCandidate) { c.ExStyle |= slwWSExAppWindow; c.Visible = false },
	} {
		c := ok
		edit(&c)
		if slwListable(c) {
			t.Errorf("%s: listed, want left out", name)
		}
	}
	// WS_EX_APPWINDOW puts a window on the taskbar even when it is owned
	// or a tool window: those are listed.
	for name, edit := range map[string]func(*slwWindowCandidate){
		"owned app window": func(c *slwWindowCandidate) { c.Owned = true; c.ExStyle |= slwWSExAppWindow },
		"tool app window":  func(c *slwWindowCandidate) { c.ExStyle |= slwWSExToolWindow | slwWSExAppWindow },
		"layered only":     func(c *slwWindowCandidate) { c.ExStyle |= slwWSExLayered },
		"smallest":         func(c *slwWindowCandidate) { c.Width, c.Height = slwMinWindowW, slwMinWindowH },
	} {
		c := ok
		edit(&c)
		if !slwListable(c) {
			t.Errorf("%s: left out, want listed", name)
		}
	}
}

func TestSlwAppName(t *testing.T) {
	for _, c := range []struct{ desc, exe, want string }{
		{"Notepad", `C:\Windows\System32\notepad.exe`, "Notepad"},
		{"  Google Chrome ", `C:\Program Files\Google\Chrome\Application\chrome.exe`, "Google Chrome"},
		{"", `C:\Tools\putty.EXE`, "putty"},
		{"", `C:\Tools\run.cmd`, "run.cmd"},
		{"", "", "App"},
	} {
		if got := slwAppName(c.desc, c.exe); got != c.want {
			t.Errorf("slwAppName(%q, %q) = %q, want %q", c.desc, c.exe, got, c.want)
		}
	}
}

func TestSlwToDIP(t *testing.T) {
	for _, c := range []struct {
		v    int32
		dpi  int
		want int
	}{{1920, 96, 1920}, {1920, 144, 1280}, {2560, 192, 1280}, {1001, 120, 801}, {-300, 144, -200}, {800, 0, 800}} {
		if got := slwToDIP(c.v, c.dpi); got != c.want {
			t.Errorf("slwToDIP(%d, %d) = %d, want %d", c.v, c.dpi, got, c.want)
		}
	}
}

func TestSlwUnblend(t *testing.T) {
	// BGRA pixels: opaque red, transparent, half-transparent green.
	onBlack := []byte{0, 0, 255, 0, 0, 0, 0, 0, 0, 128, 0, 0}
	onWhite := []byte{0, 0, 255, 0, 255, 255, 255, 0, 127, 255, 127, 0}
	got := slwUnblend(onBlack, onWhite)
	want := []byte{255, 0, 0, 255, 0, 0, 0, 0, 0, 255, 0, 128}
	for i := range want {
		if d := int(got[i]) - int(want[i]); d < -1 || d > 1 {
			t.Fatalf("slwUnblend = %v, want %v", got, want)
		}
	}
}

func TestSlwWindowHeader(t *testing.T) {
	info := slwWindowInfo{App: "記事本", Title: "a \"quoted\" title\r\nwith 改行 % and ✓", X: -10, Y: 20, Width: 800, Height: 600, DisplayID: 65537}
	h := slwWindowHeader(info)
	if strings.ContainsAny(h, "\r\n\"") {
		t.Fatalf("header carries raw control or quote characters: %q", h)
	}
	for _, r := range h {
		if r > 0x7E || r < 0x20 {
			t.Fatalf("header is not printable ASCII: %q", h)
		}
	}
	// What screen-windows.ts does with it: decodeURIComponent, JSON.parse.
	raw, err := url.PathUnescape(h)
	if err != nil {
		t.Fatal(err)
	}
	var back slwWindowInfo
	if err := json.Unmarshal([]byte(raw), &back); err != nil {
		t.Fatal(err)
	}
	if back != info {
		t.Fatalf("round trip = %+v, want %+v", back, info)
	}
}

func TestSlwErrorWindowClosed(t *testing.T) {
	rec := httptest.NewRecorder()
	slwError(rec, errSlwWindowClosed)
	var body struct{ Error, Code string }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	if body.Code != "window_closed" || body.Error == "" {
		t.Fatalf("slwError(window closed) = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSlwFocusRouteNeedsWindow(t *testing.T) {
	mux := http.NewServeMux()
	slwWindowRoutes(mux)
	for _, body := range []string{`{}`, `not json`} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/screen/focus", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("focus %s: %d, want 400", body, rec.Code)
		}
	}
}
