package server

import (
	"slices"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

func TestTurnsChildEnv(t *testing.T) {
	env := []string{"A=1", "ALMA_GO_TURNS=stale"}
	for _, c := range []struct {
		flag, routes string
		on           bool
	}{
		{"", "all", true},
		{"1", "all", true},
		{"0", "all", false},
		{"", "off", false},
		{"", "-threads", false},
	} {
		t.Setenv("ALMA_GO_TURNS", c.flag)
		got, on := turnsChildEnv(slices.Clone(env), router.New(c.routes))
		want := []string{"A=1"}
		if c.on {
			want = append(want, "ALMA_GO_TURNS=1")
		}
		if on != c.on || !slices.Equal(got, want) {
			t.Errorf("flag %q routes %q: %v %v", c.flag, c.routes, on, got)
		}
	}
}
