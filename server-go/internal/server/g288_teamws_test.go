package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/teamhost"
	"github.com/yetone/alma/server-go/internal/teamws"
)

// g288WS is g287Host with the organizer's /ws/team served as server.go
// serves it (teamWSIdle; Node never comes up) and the Runtime's Local and
// Local wired as server.go wires it. StatusChanged, which the tunnel's
// goroutine runs at any time, is a no-op here: the test runs
// teamHostStatusChanged itself.
func g288WS(t *testing.T) (*Server, *httptest.Server, *[]g287Sync) {
	t.Helper()
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMWS", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOSTWS", "")
	s, _, _, synced := g287HostWith(t, func(s *Server, c *teamhost.Config) {
		c.Busy = func(string) bool { return false }
		c.Settings = s.Settings.Stored
		c.Local = func(frame []byte) { s.TeamWS.Broadcast(frame) }
		c.StatusChanged = func() {} // a stopped tunnel's notify, as Node's applyTeamRelay broadcasts
	})
	s.TeamWS = teamws.New(teamws.Config{
		Idle: s.teamWSIdle,
		NodeReady: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.TeamWS.TryServe(w, r) {
			http.Error(w, "to Node", http.StatusBadGateway)
		}
	}))
	t.Cleanup(srv.Close)
	return s, srv, synced
}

func g288Dial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+teamws.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func g288Next(t *testing.T, c *websocket.Conn) *jsonx.Object {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, b, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(b)
	o, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		t.Fatalf("frame %s", b)
	}
	if o.Val("team") != true || o.Val("timestamp") == nil {
		t.Fatalf("frame %s", b)
	}
	return o
}

// TestG288TeamWSWhileHosting: the Team page's /ws/team while Go hosts the
// team with Node idle gets the fresh TeamClient's status, then the frames
// Node's emitTeamLocal sends: TeamCore's fanOut and broadcastTeamStatus.
func TestG288TeamWSWhileHosting(t *testing.T) {
	s, srv, synced := g288WS(t)
	c := g288Dial(t, srv)
	first := g288Next(t, c)
	if first.Val("type") != "team_status" || jsonx.MarshalString(first.Val("data")) != jsonx.MarshalString(teamws.IdleStatus()) {
		t.Fatalf("connect frame %s", jsonx.MarshalString(first))
	}

	// A channel the organizer adds: team_channels_changed, with no member
	// connected to the listener.
	g287Op(t, s, `{"op":"channel","name":"Design"}`)
	f := g288Next(t, c)
	d, _ := jsonx.AsObject(f.Val("data"))
	chans, _ := d.Val("channels").([]any)
	if f.Val("type") != "team_channels_changed" || len(chans) != 2 { // general + Design
		t.Fatalf("channels frame %s", jsonx.MarshalString(f))
	}

	// A tunnel status change: team_status {...hostStatus, relay} on both.
	*synced = nil
	s.teamHostStatusChanged()
	f = g288Next(t, c)
	d, _ = jsonx.AsObject(f.Val("data"))
	relay, _ := jsonx.AsObject(d.Val("relay"))
	if f.Val("type") != "team_status" || d.Val("running") != true || relay == nil || relay.Val("enabled") != false || d.Keys()[len(d.Keys())-1] != "relay" {
		t.Fatalf("status frame %s", jsonx.MarshalString(f))
	}
	if len(*synced) != 1 || (*synced)[0].typ != "team_status" || jsonx.MarshalString((*synced)[0].data) != jsonx.MarshalString(d) {
		t.Fatalf("thread sync %+v", *synced)
	}
}

// TestG288TeamWSGate: the kill switch, and a phone's socket, go to Node.
func TestG288TeamWSGate(t *testing.T) {
	s, srv, _ := g288WS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + teamws.Path
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOSTWS", "1")
	if _, resp, err := websocket.Dial(ctx, url, nil); err == nil || resp == nil || resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("switch off: %v", err)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_TEAMHOSTWS", "")
	r := httptest.NewRequest(http.MethodGet, teamws.Path, nil)
	if !s.teamWSIdle(r) {
		t.Fatal("organizer's socket not taken")
	}
	r.Header.Set("User-Agent", "Alma/1 CFNetwork/1498 Darwin/24.0.0")
	if s.teamWSIdle(r) {
		t.Fatal("a phone's socket taken")
	}
}
