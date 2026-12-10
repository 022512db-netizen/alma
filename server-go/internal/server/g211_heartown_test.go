package server

import (
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/heartbeat"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
)

func g211Heartbeat() *heartbeat.Service {
	return &heartbeat.Service{Go: &heartbeat.GoTick{
		DB:        func() *sql.DB { return nil },
		StartTurn: func(string, []byte) (bool, bool) { return false, false },
	}}
}

// The first to decide owns the heartbeat; Node started after Go took it is
// told; a tick Go cannot run releases it to Node.
func TestG211Owner(t *testing.T) {
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), Heartbeat: g211Heartbeat()}
	if !s.hbTake() || !s.hbOwned() || s.hbTake() {
		t.Fatal("idle launch: not taken once")
	}
	if env := s.hbGoNodeEnv(); len(env) != 1 || env[0] != "ALMA_GO_HEARTBEAT=1" {
		t.Fatalf("env: %v", env)
	}
	if !s.hbRelease() || s.hbOwned() || s.hbRelease() {
		t.Fatal("release")
	}
	if env := s.hbGoNodeEnv(); env != nil {
		t.Fatalf("released, env: %v", env)
	}

	n := &Server{Heartbeat: g211Heartbeat()}
	if env := n.hbGoNodeEnv(); env != nil || n.hbTake() {
		t.Fatalf("Node first: %v", env)
	}
	if (&Server{}).hbTake() {
		t.Fatal("no heartbeat service: taken")
	}
	off := &Server{Heartbeat: g211Heartbeat()}
	off.Heartbeat.Go.On = func() bool { return false }
	if off.hbTake() {
		t.Fatal("Go ticks off: taken")
	}
	for _, k := range []string{"ALMA_NODE_HEARTBEAT_WOKEN", "ALMA_NODE_GEN_LAZY_HEARTBEAT", "ALMA_NODE_GEN_LAZY_HEARTBEATBOOT"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "1")
			if (&Server{Heartbeat: g211Heartbeat()}).hbTake() {
				t.Fatal("taken")
			}
		})
	}

	// Held, the routes wait for no start of Node's.
	s.hbOwner.Store(loopOwnerGo)
	if s.lazyRouteStarted(heartbeat.Group) != nil {
		t.Fatal("held: waits for Node's start")
	}
	s.hbOwner.Store(loopOwnerNode)
	if s.lazyRouteStarted(heartbeat.Group) == nil {
		t.Fatal("Node's: no wait")
	}
}

// With Node up, the patrol reads and clears Node's Telegram groups.
func TestG211TelegramGroups(t *testing.T) {
	var mu sync.Mutex
	var got []string
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.URL.Path+" "+string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"result":[{"chatId":-5,"title":"g","platform":"telegram"}]}`)
	}))
	t.Cleanup(node.Close)
	s := &Server{Child: nodechild.New(nodechild.Config{}), // Node up
		Bridge: nodebridge.New(func() string { return strings.TrimPrefix(node.URL, "http://") }, "s")}

	if g := s.heartbeatGroups(); len(g) != 0 || len(got) != 0 {
		t.Fatalf("not held: %v %v", g, got)
	}
	s.hbOwner.Store(loopOwnerGo)
	g := s.heartbeatGroups()
	if len(g) != 1 || len(got) != 1 || got[0] != `/__alma_go/heartbeat {"op":"groups"}` {
		t.Fatalf("held: %v %v", g, got)
	}
	s.heartbeatClearSkipped(-5.0)
	if len(got) != 2 || got[1] != `/__alma_go/heartbeat {"op":"clear-skipped","chatId":-5}` {
		t.Fatalf("clear: %v", got)
	}

	// Node idle: nothing asked.
	idle := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), Bridge: s.Bridge}
	idle.hbOwner.Store(loopOwnerGo)
	if g := idle.heartbeatGroups(); len(g) != 0 || len(got) != 2 {
		t.Fatalf("idle: %v %v", g, got)
	}
}
