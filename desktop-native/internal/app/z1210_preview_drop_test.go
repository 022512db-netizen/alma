package app

import (
	"errors"
	"fmt"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Only the server's "File not found" means the file is gone; any other 404
// or failure is an error the preview can retry (Discord: Festria).
func TestArtNotFoundOnlyForMissingFile(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&api.Error{Status: 404, Message: "File not found"}, true},
		{fmt.Errorf("load: %w", &api.Error{Status: 404, Message: "File not found: a.md"}), true},
		{&api.Error{Status: 404, Message: "Workspace not found"}, false},
		{&api.Error{Status: 404, Message: "404 Not Found"}, false},
		{&api.Error{Status: 404, Message: "<html>Cannot GET /api/workspaces/x/files/a.md</html>"}, false},
		{&api.Error{Status: 502, Message: "File not found"}, false},
		{errors.New("dial tcp: 404 not found"), false},
	} {
		if got := artNotFound(c.err); got != c.want {
			t.Errorf("artNotFound(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

// A dropped folder's path goes into the draft (Discord: ivan_lu).
func TestCmpDraftWithPath(t *testing.T) {
	for _, c := range [][3]string{
		{"", "/a/b", "/a/b "},
		{"look at", "/a/b", "look at /a/b "},
		{"look at ", `C:\My Code\x`, `look at "C:\My Code\x" `},
		{"line\n", "/a", "line\n/a "},
	} {
		if got := cmpDraftWithPath(c[0], c[1]); got != c[2] {
			t.Errorf("cmpDraftWithPath(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
