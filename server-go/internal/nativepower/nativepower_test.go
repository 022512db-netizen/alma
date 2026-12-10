package nativepower

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
)

func TestIdleUpdates(t *testing.T) {
	now := time.Unix(1000, 0)
	idle := true
	var sent []string
	s := &Service{
		Idle:      func() bool { return idle },
		WaitReady: func(context.Context) error { return nil },
		Forward:   func(_ context.Context, b []byte) error { sent = append(sent, string(b)); return nil },
		Now:       func() time.Time { return now },
	}
	post := func(remote, body string) (int, string, error) {
		r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
		r.RemoteAddr = remote
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		err := s.post(w, r, []byte(body), false)
		return w.Code, strings.TrimSpace(w.Body.String()), err
	}
	for _, k := range []struct {
		remote, body string
		code         int
		want         string
	}{
		{"10.0.0.2:5", `{}`, 403, `{"error":"loopback only"}`},
		{"127.0.0.1:5", ``, 200, `{"success":true}`},
		{"127.0.0.1:5", `{}`, 200, `{"success":true}`},
		{"[::1]:5", `{"idleSeconds":-1}`, 400, `{"error":"idleSeconds must be a number >= 0"}`},
		{"127.0.0.1:5", `{"idleSeconds":"5"}`, 400, `{"error":"idleSeconds must be a number >= 0"}`},
		{"127.0.0.1:5", `{"idleSeconds":null}`, 400, `{"error":"idleSeconds must be a number >= 0"}`},
		{"127.0.0.1:5", `{"event":"ct-nope"}`, 400, `{"error":"unknown event"}`},
		{"127.0.0.1:5", `{"event":null}`, 400, `{"error":"unknown event"}`},
		{"127.0.0.1:5", `{"displays":[]}`, 400, `{"error":"displays must be a non-empty list of {id, bounds}"}`},
		{"127.0.0.1:5", `{"displays":[{"id":"1","bounds":{"x":0,"y":0,"width":1,"height":1}}]}`, 400, `{"error":"displays must be a non-empty list of {id, bounds}"}`},
		{"127.0.0.1:5", `{"displays":[{"id":1,"bounds":{"x":0,"y":0,"width":1}}]}`, 400, `{"error":"displays must be a non-empty list of {id, bounds}"}`},
		{"127.0.0.1:5", `{"displays":[{"id":1,"bounds":{"x":0,"y":0,"width":1,"height":1e400}}]}`, 400, `{"error":"displays must be a non-empty list of {id, bounds}"}`},
		// Fields before the bad one are kept, as in nativeUpdate.
		{"127.0.0.1:5", `{"screenAccess":false,"accessibility":1,"idleSeconds":-3}`, 400, `{"error":"idleSeconds must be a number >= 0"}`},
		{"127.0.0.1:5", `{"displays":[{"id":7,"bounds":{"x":0,"y":0,"width":1512,"height":982},"label":"x"}],"idleSeconds":4.5,"focused":true,"event":"lock-screen"}`, 200, `{"success":true}`},
		{"127.0.0.1:5", `{"event":"resume"}`, 200, `{"success":true}`},
	} {
		code, got, err := post(k.remote, k.body)
		if err != nil || code != k.code || got != k.want {
			t.Fatalf("%s: %d %s %v, want %d %s", k.body, code, got, err, k.code, k.want)
		}
	}
	if len(sent) != 0 {
		t.Fatalf("forwarded while idle: %q", sent)
	}
	now = now.Add(10 * time.Second)
	want := `{"displays":[{"id":7,"bounds":{"x":0,"y":0,"width":1512,"height":982},"label":"x"}],"screenAccess":false,"accessibility":false,"idleSeconds":14.5,"focused":true,"event":"lock-screen"}`
	if got := string(s.Update()); got != want {
		t.Fatalf("update:\n%s\nwant\n%s", got, want)
	}
	// Unlocked again: no event to hand over.
	if code, _, _ := post("127.0.0.1:5", `{"event":"unlock-screen"}`); code != 200 {
		t.Fatal(code)
	}
	if got := string(s.Update()); strings.Contains(got, "event") {
		t.Fatalf("unlocked: %s", got)
	}
	// Node up: the first post hands over what Go kept, then defers.
	idle = false
	if _, _, err := post("127.0.0.1:5", `{"focused":false}`); err != httpx.ErrDefer {
		t.Fatalf("Node up: %v", err)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], `"idleSeconds":14.5`) {
		t.Fatalf("sent %q", sent)
	}
	s.Resync()
	if _, _, err := post("127.0.0.1:5", `{}`); err != httpx.ErrDefer || len(sent) != 1 {
		t.Fatalf("handed twice: %v %q", err, sent)
	}
	// A loopback check comes before Node's: still 403.
	if code, _, err := post("192.168.1.9:1", `{}`); code != 403 || err != nil {
		t.Fatal(code, err)
	}
}

func TestResyncNothingKept(t *testing.T) {
	called := false
	s := &Service{Idle: func() bool { return true }, Forward: func(context.Context, []byte) error { called = true; return nil }}
	s.Resync()
	if called || s.Update() != nil {
		t.Fatal("nothing was kept")
	}
	r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(`{"event":"unlock-screen"}`))
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("Content-Type", "application/json")
	if err := s.post(httptest.NewRecorder(), r, []byte(`{"event":"unlock-screen"}`), false); err != nil {
		t.Fatal(err)
	}
	s.Resync()
	if called {
		t.Fatal("an unlock alone changes nothing in Node")
	}
}

// G24: the recorder Go runs hears every power event and reads the grants,
// Node idle or up; a flush keeps the grants.
func TestObserveAndGrants(t *testing.T) {
	idle := true
	var events []string
	s := &Service{
		Idle:      func() bool { return idle },
		WaitReady: func(context.Context) error { return nil },
		Forward:   func(context.Context, []byte) error { return nil },
		Observe:   func(e string) { events = append(events, e) },
	}
	post := func(body string) error {
		r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5"
		r.Header.Set("Content-Type", "application/json")
		return s.post(httptest.NewRecorder(), r, []byte(body), false)
	}
	if sc, ax := s.Grants(); !sc || ax {
		t.Fatalf("unknown grants: %v %v, want granted screen, no ax", sc, ax)
	}
	_ = post(`{"screenAccess":false,"accessibility":true,"event":"lock-screen"}`)
	_ = post(`{"idleSeconds":-1,"event":"suspend"}`) // bad before the event: none
	_ = post(`{"event":"ct-nope"}`)
	if sc, ax := s.Grants(); sc || !ax {
		t.Fatalf("grants %v %v", sc, ax)
	}
	s.Resync()
	if sc, ax := s.Grants(); sc || !ax {
		t.Fatalf("after a flush: %v %v", sc, ax)
	}
	idle = false
	if err := post(`{"screenAccess":true,"event":"unlock-screen"}`); err != httpx.ErrDefer {
		t.Fatal(err)
	}
	if sc, _ := s.Grants(); !sc {
		t.Fatal("grant not seen with Node up")
	}
	if strings.Join(events, ",") != "lock-screen,unlock-screen" {
		t.Fatal(events)
	}
}

// G37b: userIsAtDesk() on the shim's view of the feed, Node up or idle.
func TestAtDesk(t *testing.T) {
	now := time.Unix(1000, 0)
	idle := true
	s := &Service{
		Idle:      func() bool { return idle },
		WaitReady: func(context.Context) error { return nil },
		Forward:   func(context.Context, []byte) error { return nil },
		Now:       func() time.Time { return now },
	}
	post := func(body string) {
		r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5"
		r.Header.Set("Content-Type", "application/json")
		_ = s.post(httptest.NewRecorder(), r, []byte(body), false)
	}
	if !s.AtDesk() {
		t.Fatal("no feed yet: getSystemIdleTime() is 0")
	}
	post(`{"idleSeconds":30}`)
	now = now.Add(29_999 * time.Millisecond) // floor(59.999) = 59
	if !s.AtDesk() {
		t.Fatal("59 s idle")
	}
	now = now.Add(time.Millisecond)
	if s.AtDesk() {
		t.Fatal("60 s idle, unfocused")
	}
	post(`{"focused":true}`)
	if !s.AtDesk() {
		t.Fatal("an Alma window in front: five minutes")
	}
	s.Resync() // handed to Node: still the shim's view
	idle = false
	now = now.Add(240 * time.Second)
	if s.AtDesk() {
		t.Fatal("300 s idle, focused")
	}
	post(`{"idleSeconds":1,"focused":false}`) // Node up: seen on the way through
	if !s.AtDesk() {
		t.Fatal("feed with Node up not seen")
	}
	post(`{"idleSeconds":-1,"focused":true}`) // a bad field stops the read
	now = now.Add(70 * time.Second)
	if s.AtDesk() {
		t.Fatal("focus after a bad idle value was taken")
	}
}

// G201e2: the displays as the shim holds them, Node up or idle; a bad list
// keeps the last good one.
func TestDisplaysKept(t *testing.T) {
	idle := true
	s := &Service{
		Idle:      func() bool { return idle },
		WaitReady: func(context.Context) error { return nil },
		Forward:   func(context.Context, []byte) error { return nil },
	}
	post := func(body string) {
		r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5"
		r.Header.Set("Content-Type", "application/json")
		_ = s.post(httptest.NewRecorder(), r, []byte(body), false)
	}
	if s.Displays() != nil {
		t.Fatal("displays before the feed")
	}
	post(`{"displays":[{"id":1,"label":"Built-in","bounds":{"x":0,"y":0,"width":1512,"height":982},"scaleFactor":2,"primary":true}]}`)
	d := s.Displays()
	if len(d) != 1 {
		t.Fatal(d)
	}
	s.Resync()
	post(`{"displays":[]}`)
	post(`{"displays":[{"id":1}]}`)
	if len(s.Displays()) != 1 {
		t.Fatal("a bad list replaced the last good one")
	}
	idle = false
	post(`{"displays":[{"id":1,"bounds":{"x":0,"y":0,"width":1512,"height":982}},{"id":7,"bounds":{"x":1512,"y":0,"width":2560,"height":1440}}]}`)
	if len(s.Displays()) != 2 {
		t.Fatal(s.Displays())
	}
}
