package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/plugins"
)

// g328Node is an awake Node's plugin host: it answers state with known and
// records each op.
func g328Node(t *testing.T, known string) (*Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var ops []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var in struct {
			Op string `json:"op"`
		}
		_ = json.Unmarshal(b, &in)
		mu.Lock()
		ops = append(ops, in.Op)
		mu.Unlock()
		if r.URL.Path != "/__alma_go/plugins" {
			http.NotFound(w, r)
			return
		}
		if in.Op == "state" {
			io.WriteString(w, `{"initialized":true,"plugins":[],"knownUpdates":`+known+`}`)
			return
		}
		io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf})}
	host := strings.TrimPrefix(srv.URL, "http://")
	s.Bridge = nodebridge.New(func() string { s.bridgeDemand(""); return host }, "s")
	s.Child.Demand("test: awake")
	return s, &ops
}

// TestG328CheckRoundNotUse: with Node awake, the checker's state read and
// set-updates reach Node but are not use; a route's read is, and so is the
// round with the kill switch.
func TestG328CheckRoundNotUse(t *testing.T) {
	t.Setenv("ALMA_NODE_PARK_PLUGIN_CHECKS", "")
	t.Setenv("ALMA_NODE_PARK_FEEDS", "")
	s, ops := g328Node(t, `[]`)
	used := func(ctx context.Context, op string) bool {
		t.Helper()
		s.park.last.Store(0)
		a := jsonx.NewObject()
		if op == "set-updates" {
			a.Set("updates", []any{})
		}
		if _, err := s.pluginsHost(ctx, op, a); err != nil {
			t.Fatal(err)
		}
		return s.park.last.Load() != 0
	}
	check := plugins.ForRead(plugins.ForCheck(context.Background()))
	if used(check, "state") || used(plugins.ForCheck(context.Background()), "set-updates") {
		t.Fatal("the checker's round is use")
	}
	if !used(plugins.ForRead(context.Background()), "state") {
		t.Fatal("a route's read is not use")
	}
	if !used(plugins.ForCheck(context.Background()), "check-updates") {
		t.Fatal("the round's check-updates fallback is not use")
	}
	t.Setenv("ALMA_NODE_PARK_PLUGIN_CHECKS", "1")
	if !used(check, "state") {
		t.Fatal("kill switch: the round is not use")
	}
	if got := strings.Join(*ops, ","); got != "state,set-updates,state,check-updates,state" {
		t.Fatalf("Node ops %s", got)
	}
}

// TestG328ParkTakesKnown: before a park the idle host takes the known
// updates Node holds (none: it shows none), without a use; a host that is
// not Go's takes nothing.
func TestG328ParkTakesKnown(t *testing.T) {
	t.Setenv("ALMA_NODE_PARK_PLUGIN_CHECKS", "")
	t.Setenv("ALMA_NODE_PARK_FEEDS", "")
	s, ops := g328Node(t, `[{"pluginId":"a","latestVersion":"2.0.0"}]`)
	s.parkPluginKnown(context.Background())
	if len(*ops) != 0 || s.plugHost.known != nil {
		t.Fatalf("not booted: ops %v known %v", *ops, s.plugHost.known)
	}
	s.plugHost.booted = true
	s.plugHost.known = []any{"stale"}
	s.parkPluginKnown(context.Background())
	if got := jsonx.MarshalString(s.plugHost.known); got != `[{"pluginId":"a","latestVersion":"2.0.0"}]` {
		t.Fatalf("known %s", got)
	}
	if s.park.last.Load() != 0 {
		t.Fatal("the read before a park is use")
	}

	s2, _ := g328Node(t, `[]`)
	s2.plugHost.booted = true
	s2.plugHost.known = []any{"installed since"}
	s2.parkPluginKnown(context.Background())
	if s2.plugHost.known != nil {
		t.Fatalf("known %v", s2.plugHost.known)
	}

	t.Setenv("ALMA_NODE_PARK_PLUGIN_CHECKS", "1")
	s2.plugHost.known = []any{"kept"}
	s2.parkPluginKnown(context.Background())
	if len(s2.plugHost.known) != 1 {
		t.Fatal("kill switch: known replaced")
	}
}
