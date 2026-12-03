package acp

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// An SSH project's agent is ssh, started in a folder here, while the session
// keeps the host's path (Discord: tovelo).
func TestSpawnCwdStartsTheProcessElsewhere(t *testing.T) {
	stop := errors.New("stop")
	for _, tc := range []struct{ spawnCwd, want string }{{"/Users/me", "/Users/me"}, {"", "/home/me/proj"}} {
		var got string
		m := NewProvider(Settings{
			Command: "ssh", Session: jsjson.Obj("cwd", "/home/me/proj"), SpawnCwd: tc.spawnCwd,
			Spawn: func(_ string, _ []string, cwd string, _ []string, _ io.Writer) (*AgentProcess, error) {
				got = cwd
				return nil, stop
			},
		}).Call()
		if err := m.ConnectClient(context.Background()); !errors.Is(err, stop) {
			t.Fatalf("err = %v", err)
		}
		if got != tc.want {
			t.Errorf("SpawnCwd %q: spawned in %q, want %q", tc.spawnCwd, got, tc.want)
		}
		if cwd := m.sessionCwd(false); cwd != "/home/me/proj" {
			t.Errorf("session cwd = %q", cwd)
		}
	}
}
