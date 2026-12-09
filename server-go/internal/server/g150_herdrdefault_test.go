package server

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdr"
)

// G150: herdr is Go's by default; ALMA_GO_HERDR=0 leaves it to Node. In a
// test binary only 1 turns it on.
func TestG150HerdrGoDefault(t *testing.T) {
	for _, c := range []struct {
		v      string
		inTest bool
		want   bool
	}{
		{"", false, true},
		{"1", false, true},
		{"0", false, false},
		{"yes", false, true},
		{"", true, false},
		{"0", true, false},
		{"1", true, true},
	} {
		if got := herdrGoOn(c.v, c.inTest); got != c.want {
			t.Errorf("herdrGoOn(%q, %v) = %v", c.v, c.inTest, got)
		}
	}
	// A test's server with the variable unset builds no runtime.
	t.Setenv(herdrGoKey, "")
	os.Unsetenv(herdrGoKey)
	s := &Server{herdrSvc: &herdr.Service{DataDir: t.TempDir()}}
	if rt := s.herdrGoRuntime(herdr.RuntimeOptions{}); rt != nil {
		t.Fatal("a test's server read herdr")
	}
}

// New builds the runtime before the Service registers its routes, so the
// runtime's (archive, sleep, agents, setup, migrate...) are Go's.
func TestG150HerdrRoutesAfterRuntime(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	rt := strings.Index(string(src), "s.herdrRT = s.herdrGoRuntime(herdr.RuntimeOptions{})")
	reg := strings.Index(string(src), "s.herdrSvc.Register(r)")
	if rt < 0 || reg < 0 || rt > reg {
		t.Fatal("the herdr routes are registered before the runtime is built", rt, reg)
	}
}
