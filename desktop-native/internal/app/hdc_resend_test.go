package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// An edit of a message the host no longer has can't be sent in its place,
// now or later: it ends, with the words (and what was being typed before) in
// the box to send as a new message. Any other failure leaves the edit open.
func TestHdcEditOfAGoneMessageEnds(t *testing.T) {
	code := "message_not_found"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"error":{"code":"` + code + `","message":"x"}}`))
	}))
	defer srv.Close()

	for _, tc := range []struct{ code, saved, text, edit string }{
		{"message_not_found", "", "changed", ""},
		{"message_not_found", "typed before", "changed\n\ntyped before", ""},
		{"no_checkpoint", "typed before", "changed", "m1"},
	} {
		code = tc.code
		a := New()
		t.Cleanup(a.Close)
		done := make(chan func(), 4)
		a.post = func(fn func()) { done <- fn }
		ps := &hdcPaneSt{key: "k", sel: &hdcSel{Backend: herdr.NewChatBackend("local", srv.URL), Pane: herdr.ChatPane{ID: "p1", Agent: "claude", AgentStatus: "idle"}}}
		d := a.hdcSt().draft("k")
		d.text = tc.saved
		a.hdcStartEdit(ps, &herdr.ChatItem{ID: "m1", Kind: "user", Text: "first"})
		d.text = "changed"
		a.hdcSendEdit(ps, d, "changed", func(string) { t.Error("sent") })
		for d.sending {
			select {
			case fn := <-done:
				fn()
			case <-time.After(10 * time.Second):
				t.Fatal("no answer")
			}
		}
		if d.text != tc.text || d.edit != tc.edit || d.err == "" {
			t.Errorf("%s, %q before: text %q edit %q err %q", tc.code, tc.saved, d.text, d.edit, d.err)
		}
		if gone := strings.Contains(d.err, "new message"); gone != (tc.edit == "") {
			t.Errorf("%s: err %q", tc.code, d.err)
		}
	}
}
