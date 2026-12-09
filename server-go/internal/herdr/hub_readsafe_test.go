package herdr

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A snapshot read that panics is a failed read, not the server's end
// (Discord: qbasic44).
func TestHubReadSafeRecoversPanic(t *testing.T) {
	b := &fakeBackend{socket: "/s", sockets: []string{"/s"}, snap: func(*fakeBackend) (*jsonx.Object, error) {
		panic("runtime error: invalid memory address or nil pointer dereference")
	}}
	h := NewHerdrHub(b, nil, HerdrHubOptions{Present: func(string) bool { return true }, Home: "/home/u", Clock: newFakeClock()})
	r := h.readSafe(b, "herdr-core")
	if r.snap != nil || !strings.Contains(r.reason, "herdr-core couldn't be read") {
		t.Fatalf("read = %+v", r)
	}
}
