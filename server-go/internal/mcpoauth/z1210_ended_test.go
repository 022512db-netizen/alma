package mcpoauth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// A callback whose sign-in already ended gets a page that says how, not a
// deferral to "Unknown authorization request" (Discord: Kotori0629).
func TestCallbackAfterEnd(t *testing.T) {
	m := &Manager{}
	m.init()
	get := func(q string) (int, string, error) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/mcp/oauth/callback?"+q, nil)
		err := m.getCallback(w, r, nil, false)
		return w.Code, w.Body.String(), err
	}

	ch := m.registerPending("s1", "srv")
	code, body, err := get("state=s1&code=c")
	if err != nil || code != 200 || !strings.Contains(body, "Authorization successful") {
		t.Fatalf("first: %d %v", code, err)
	}
	if cb := <-ch; cb.code == nil || *cb.code != "c" {
		t.Fatal("flow did not get the code")
	}
	// The browser loads the callback again (reload, a second tab).
	code, body, err = get("state=s1&code=c")
	if err != nil || code != 200 || !strings.Contains(body, "Authorization successful") {
		t.Fatalf("again: %d %v", code, err)
	}

	// Authorize clicked again cancels the older state: its tab says so.
	ch2 := m.registerPending("s2", "srv")
	if !m.cancel("srv") {
		t.Fatal("cancel")
	}
	<-ch2
	code, body, err = get("state=s2&code=c")
	if err != nil || code != 400 || !strings.Contains(body, "replaced by a newer one") {
		t.Fatalf("replaced: %d %v %.80s", code, err, body)
	}

	// A state nobody issued still goes to Node.
	if _, _, err = get("state=nope&code=c"); httpx.DeferWhy(err) != "oauth state not Go's" {
		t.Fatal("unknown state must defer", err)
	}
	// G463: unless Node is idle, which holds no sign-in either.
	idle := false
	m.NodeIdle = func() bool { return idle }
	if _, _, err = get("state=nope&code=c"); err == nil {
		t.Fatal("Node up: its state")
	}
	idle = true
	code, body, err = get("state=nope&code=c")
	if err != nil || code != 400 || !strings.Contains(body, "Unknown authorization request") {
		t.Fatalf("idle: %d %v %.80s", code, err, body)
	}
	if code, body, _ = get("state=s1&code=c"); code != 200 || !strings.Contains(body, "Authorization successful") {
		t.Fatal("an ended state keeps its page", code)
	}
}

func TestPendingFor(t *testing.T) {
	m := &Manager{}
	m.init()
	m.registerPending("a", "one")
	m.mu.Lock()
	one, two := m.pendingFor("one"), m.pendingFor("two")
	m.mu.Unlock()
	if !one || two {
		t.Fatalf("%v %v", one, two)
	}
	m.cancel("one")
}
