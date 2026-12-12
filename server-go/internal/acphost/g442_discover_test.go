package acphost

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/acp"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/acpsession"
)

// g442Host is a host whose agents come from spawn.
func g442Host(t *testing.T, spawn *acp.SpawnFunc, spawns *int) *Host {
	t.Helper()
	var mu sync.Mutex
	h := New(Deps{
		Hooks:   &fakeHooks{},
		DB:      func() *sql.DB { return nil },
		APIPort: "23001",
		Spawn: func(c string, a []string, cwd string, env []string, w io.Writer) (*acp.AgentProcess, error) {
			mu.Lock()
			*spawns++
			mu.Unlock()
			return (*spawn)(c, a, cwd, env, w)
		},
		Stderr: io.Discard,
		Log:    func(string, ...any) {},
		Manager: acpsession.ManagerDeps{
			Dispose:             func(s *acpsession.Session, _ bool) { s.Agent.Close() },
			ClaudeExecutableEnv: func(string, []string, map[string]*string) map[string]string { return nil },
			ListProcesses:       func() []acpsession.ProcessInfo { return nil },
			KillTurnCommands:    func(acpsession.TurnCommandPlan) int { return 0 },
			WriteTurnState:      func(string, acpsession.TurnState) {},
			RemoveTurnFile:      func(string) {},
			TurnDir:             filepath.Join(t.TempDir(), "turns"),
			CancelGrace:         10 * time.Millisecond,
			DisableAutoReaper:   true,
		},
	})
	t.Cleanup(h.CleanupAll)
	return h
}

// g442Silent is an agent that initializes but never answers session/new.
func g442Silent(stderr string) acp.SpawnFunc {
	return func(_ string, _ []string, _ string, _ []string, w io.Writer) (*acp.AgentProcess, error) {
		if stderr != "" {
			_, _ = io.WriteString(w, stderr)
		}
		toR, toW := io.Pipe()
		fromR, fromW := io.Pipe()
		block := make(chan struct{})
		acp.NewConnection(toR, fromW, func(ctx context.Context, method string, _ any) (any, error) {
			if method == acp.MethodInitialize {
				return jsjson.Obj("protocolVersion", 1, "agentCapabilities", jsjson.NewObject(), "authMethods", []any{}), nil
			}
			select {
			case <-block:
			case <-ctx.Done():
			}
			return nil, errors.New("closed")
		}, func(context.Context, string, any) error { return nil })
		var once sync.Once
		return &acp.AgentProcess{Stdout: fromR, Stdin: toW, Kill: func() error {
			once.Do(func() { close(block); toR.Close(); fromW.Close() })
			return nil
		}}, nil
	}
}

// G442: model discovery is one session of a throwaway agent, its
// session/new answer as JSON; npx gets a second try after a cache purge;
// a failure says what the agent said where it said something.
func TestG442DiscoverSession(t *testing.T) {
	var spawn acp.SpawnFunc
	spawns := 0
	h := g442Host(t, &spawn, &spawns)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	l := ProbeLaunch{AcpCommand: "claude-code-acp", Command: "fake-agent", Cwd: "/work", Timeout: 300 * time.Millisecond}

	spawn = (&fakeAgent{efforts: []string{"low", "high"}}).spawn
	b, err := h.DiscoverSession(ctx, l)
	if err != nil || !strings.Contains(string(b), `"configOptions"`) || !strings.Contains(string(b), `"sessionId"`) {
		t.Fatalf("session: %s %v", b, err)
	}

	// Silent agent, not npx: one try, the timeout message.
	spawns = 0
	purged := 0
	l.Purge = func() { purged++ }
	spawn = g442Silent("")
	_, err = h.DiscoverSession(ctx, l)
	if err == nil || err.Error() != `Timeout: "claude-code-acp" did not respond. Make sure it is installed and working.` || spawns != 1 || purged != 0 {
		t.Fatalf("timeout: %v (spawns %d, purged %d)", err, spawns, purged)
	}
	var said interface{ AcpAgentSaid() bool }
	if errors.As(err, &said) {
		t.Error("a silent agent said something")
	}

	// npx: a purge and a second try; what it printed is what it said.
	spawns = 0
	l.Launcher = "npx"
	spawn = g442Silent("Error: Invalid API key\n")
	_, err = h.DiscoverSession(ctx, l)
	if err == nil || err.Error() != `"claude-code-acp" failed to start: Error: Invalid API key` || spawns != 2 || purged != 1 {
		t.Fatalf("npx retry: %v (spawns %d, purged %d)", err, spawns, purged)
	}
	if !errors.As(err, &said) {
		t.Error("not marked as said")
	}

	// A spawn that fails outright: no retry, said under the configured name.
	spawns, purged = 0, 0
	spawn = func(string, []string, string, []string, io.Writer) (*acp.AgentProcess, error) {
		return nil, &exec.Error{Name: "fake-agent", Err: exec.ErrNotFound}
	}
	_, err = h.DiscoverSession(ctx, l)
	if err == nil || !strings.HasPrefix(err.Error(), `"claude-code-acp" could not be started: "fake-agent" was not found`) || spawns != 1 || purged != 0 || !errors.As(err, &said) {
		t.Fatalf("spawn: %v (spawns %d, purged %d)", err, spawns, purged)
	}
}
