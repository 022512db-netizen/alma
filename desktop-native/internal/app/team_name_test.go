package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// The rail heads a hosted team with its own name, else the organizer's
// (Discord: Lifesign).
func TestTeamRailTeamName(t *testing.T) {
	for _, c := range []struct {
		host api.TeamHostStatus
		want string
	}{
		{api.TeamHostStatus{Name: "Org", TeamName: "Night Shift", Running: true}, "Night Shift"},
		{api.TeamHostStatus{Name: "Org", Running: true}, "Org"},
	} {
		a := New()
		st := &cvTeamState{status: &api.TeamStatus{Mode: "host", Host: c.host}}
		tt := ui.NewTester(func(ctx *ui.Context) { a.cvTeamRail(ctx, a.palette(ctx), st) }, 600, 400)
		tt.Frame()
		if !tt.HasText(c.want) {
			t.Errorf("rail %q, want %q", tt.Texts(), c.want)
		}
	}
}
