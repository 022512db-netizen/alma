package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/router"
)

// G189: GET /api/raft/status while Node is idle is the stopped status.
func TestG189RaftStatusIdle(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_LAZY_RAFT", "")
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true})}
	reg := router.New("")
	s.registerRaftIdle(reg)
	get := func() string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/raft/status", nil)
		w := httptest.NewRecorder()
		if err := reg.Lookup(req).Handler(w, req, nil, false); errors.Is(err, httpx.ErrDefer) {
			return "defer"
		} else if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(w.Body.String())
	}
	if got := get(); got != `{"running":false,"connected":false,"agentName":null,"serverName":null,"startedAt":null,"lastEventTime":null,"lastError":null}` {
		t.Fatal(got)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_RAFT", "1")
	if got := get(); got != "defer" {
		t.Fatal(got)
	}
}
