package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// A link clicked in a conversation on a computer whose Alma can't open
// links (no /api/herdr/open-url): it opens here, the app goes back to the
// conversation rather than staying on that computer's whole screen, and
// that computer's next link opens here directly.
func TestHdtOpenOnRemoteUnsupportedGoesBack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"Unmatched route"}`))
	}))
	defer srv.Close()
	posted := make(chan func(), 16)
	a := &App{}
	a.post = func(fn func()) { posted <- fn }
	a.navigate("/agents/mini/p1")
	from := a.cvRoute()

	a.hdtOpenOnRemote("mini", "Studio Mac", &herdr.Backend{HostID: "mini", Base: srv.URL}, "https://admin.internal/orders")
	if got := a.cvRoute(); got != herdr.ScreenRoute("mini") {
		t.Fatalf("route while opening = %q", got)
	}
	select {
	case fn := <-posted:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("no result")
	}
	if got := a.cvRoute(); got != from {
		t.Fatalf("route after = %q, want back to %q", got, from)
	}
	s := a.hdt()
	if s.remoteOpening["mini"] != "" || s.remoteWin["mini"] != 0 || s.remoteTab["mini"] != 0 {
		t.Fatalf("left state: %v %v %v", s.remoteOpening, s.remoteWin, s.remoteTab)
	}
	if !s.linksHere["mini"] {
		t.Fatal("the next link would go there again")
	}
}
