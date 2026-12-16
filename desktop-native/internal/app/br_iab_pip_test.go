package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestBrIabPipResolveBackgroundTabFallback(t *testing.T) {
	a := New()
	a.post = func(fn func()) { fn() }

	// Dock is closed on thread B, while thread A's workspace has a background tab
	// whose URL is set (even with no live view yet).
	a.current = "th-b"
	a.artS().open = false
	a.artS().wsID = "ws-b"

	w := a.bpWorkspace("ws-a")
	tab := a.bpOpenURL(w, "https://example.com/bg", "user")

	key, gotW, gotT, err := a.brIabPipResolveTarget("")
	if err != nil {
		t.Fatalf("brIabPipResolveTarget failed: %v", err)
	}
	if key != "ws-a" || gotW != w || gotT != tab {
		t.Fatalf("got (%q, %v, %v), want (ws-a, w, tab)", key, gotW, gotT)
	}
}

func TestBrIabPipActionReturnsRealErrorsAndStatus(t *testing.T) {
	a := New()
	a.post = func(fn func()) { fn() }

	// Status when closed reports open=false cleanly.
	code, out := a.brIabHandle(api.BrIabRequest{Op: "pip/status", Body: json.RawMessage(`{}`)})
	m, _ := out.(map[string]any)
	if code != 200 || m["open"] != false {
		t.Fatalf("pip/status closed = %d %v", code, out)
	}

	// Show with no browser tab returns a real error instead of silent open=false.
	code, out = a.brIabHandle(api.BrIabRequest{Op: "pip/show", Body: json.RawMessage(`{}`)})
	m, _ = out.(map[string]any)
	if code != 500 || m["open"] != false || !strings.Contains(m["error"].(string), "No in-app browser is open") {
		t.Fatalf("pip/show no tab = %d %v", code, out)
	}

	// Show with a background tab but no desktop window returns a real window error.
	w := a.bpWorkspace("ws-pip")
	a.bpOpenURL(w, "https://example.com/pip", "user")
	code, out = a.brIabHandle(api.BrIabRequest{Op: "pip/toggle", Body: json.RawMessage(`{}`)})
	m, _ = out.(map[string]any)
	if code != 500 || m["open"] != false || !strings.Contains(m["error"].(string), "No desktop window") {
		t.Fatalf("pip/toggle no window = %d %v", code, out)
	}

	// Hide is idempotent and returns 200 open=false.
	code, out = a.brIabHandle(api.BrIabRequest{Op: "pip/hide", Body: json.RawMessage(`{}`)})
	m, _ = out.(map[string]any)
	if code != 200 || m["open"] != false {
		t.Fatalf("pip/hide = %d %v", code, out)
	}
}
