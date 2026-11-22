package app

import (
	"testing"

	"github.com/egoist/mygo"
)

// Discord: _hyvex_a — the remote computer's window has no <webview>, so its
// in-app browser offers the page in this computer's browser; the link it
// offers must open there instead of being dropped with every other window.
func TestHoOpensOutside(t *testing.T) {
	for _, c := range []struct {
		url  string
		user bool
		want bool
	}{
		{"http://baidu.com/", true, true},
		{"https://example.com/a?b=c", true, true},
		{"https://example.com/", false, false}, // a script's pop-up
		{"file:///C:/Windows/win.ini", true, false},
		{"javascript:alert(1)", true, false},
		{"alma-handoff://localhost/connected.html", true, false},
		{"http://localhost:3000/", true, false},
		{"http://app.localhost/", true, false},
		{"http://127.0.0.1:23001/api/x", true, false},
		{"http://[::1]:8080/", true, false},
		{"http://0.0.0.0:8080/", true, false},
		{"", true, false},
	} {
		if got := hoOpensOutside(mygo.WindowOpenRequest{URL: c.url, UserInitiated: c.user}); got != c.want {
			t.Errorf("hoOpensOutside(%q, user=%v) = %v, want %v", c.url, c.user, got, c.want)
		}
	}
}
