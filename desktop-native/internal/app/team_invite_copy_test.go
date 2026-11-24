package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// "Copy an invite link" puts the link on the clipboard: it arrives after
// the click's frame, when a Context writes nothing, so "Invite link
// copied" used to show over an empty clipboard (Discord: Lifesign).
func TestTeamInviteLinkCopied(t *testing.T) {
	const link = "https://alma.now/team/join#abc"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/api/team/host/invites" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":"abc","link":"` + link + `","viaRelay":true}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	a := New()
	posted := make(chan func(), 16)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	url := "wss://relay.example"
	st := &cvTeamState{status: &api.TeamStatus{Mode: "host", Host: api.TeamHostStatus{Running: true,
		Relay: api.TeamRelayStatus{Enabled: true, SignedIn: true, URL: &url, State: "connected"}}}}
	tt := ui.NewTester(func(c *ui.Context) { a.cvTeamInviteBlock(c, a.palette(c), st) }, 600, 300)
	tt.Frame()
	if err := tt.Click("Copy an invite link"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for end := time.Now().Add(5 * time.Second); !st.inviteCopy; {
		select {
		case fn := <-posted:
			fn()
		case <-time.After(50 * time.Millisecond):
		}
		tt.Frame()
		if time.Now().After(end) {
			t.Fatal("no invite came back")
		}
	}
	tt.Frame()
	if !tt.HasText("Invite link copied") {
		t.Fatal("no \"copied\" line")
	}
	if got := tt.Clipboard(); got != link {
		t.Fatalf("clipboard %q, want %q", got, link)
	}
	// "copied" clears on its own and the link copies again (Discord:
	// Lifesign: "only once, then it stays copied").
	pump := func(until func() bool, what string) {
		for end := time.Now().Add(5 * time.Second); !until(); {
			select {
			case fn := <-posted:
				fn()
			case <-time.After(50 * time.Millisecond):
			}
			tt.Frame()
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
		tt.Frame()
	}
	pump(func() bool { return !st.inviteCopy }, "\"copied\" never cleared")
	if !tt.HasText("Invite link") || tt.HasText("Invite link copied") {
		t.Fatal("label did not go back to \"Invite link\"")
	}
	tt.SetClipboard("")
	if err := tt.Click("Copy invite link"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != link {
		t.Fatalf("second copy: clipboard %q, want %q", got, link)
	}
	if !st.inviteCopy || !tt.HasText("Invite link copied") {
		t.Fatal("second copy not marked copied")
	}
}
