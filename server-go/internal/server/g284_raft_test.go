package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/raftbridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// G284: Go owns the raft.build agent; Node is told so, and the status is
// Go's whether or not Node is idle.
func TestG284RaftOwned(t *testing.T) {
	t.Setenv(raftbridge.EnvNodeBot, "")
	reg := router.New("")
	env := raftChildEnv([]string{"A=1", raftbridge.EnvOwned + "=0"}, reg)
	if strings.Join(env, " ") != "A=1 "+raftbridge.EnvOwned+"=1" {
		t.Fatalf("env %v", env)
	}
	t.Setenv(raftbridge.EnvNodeBot, "1")
	if env := raftChildEnv([]string{raftbridge.EnvOwned + "=1"}, reg); len(env) != 0 {
		t.Fatalf("kill switch env %v", env)
	}
	t.Setenv(raftbridge.EnvNodeBot, "")

	t.Setenv("ALMA_NODE_GEN_LAZY_RAFT", "1") // not idle: still Go's
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true})}
	s.Raft = raftbridge.New(raftbridge.Config{Owned: true, Home: t.TempDir()})
	t.Cleanup(s.Raft.Close)
	s.registerRaftIdle(reg)
	req := httptest.NewRequest(http.MethodGet, "/api/raft/status", nil)
	w := httptest.NewRecorder()
	if err := reg.Lookup(req).Handler(w, req, nil, false); errors.Is(err, httpx.ErrDefer) || err != nil {
		t.Fatalf("deferred: %v", err)
	}
	if got := strings.TrimSpace(w.Body.String()); got != `{"running":false,"connected":false,"agentName":null,"serverName":null,"startedAt":null,"lastEventTime":null,"lastError":null}` {
		t.Fatal(got)
	}
	if !s.raftGo() {
		t.Fatal("raftGo")
	}
}
