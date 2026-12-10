package server

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/cron"
	"github.com/yetone/alma/server-go/internal/heartbeat"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
)

// TestG240ParkedStop: Node's shutdown stop to cron or the heartbeat is not
// obeyed from a parked child, and is from a quitting one; anything else
// reaches its handler with the body intact.
func TestG240ParkedStop(t *testing.T) {
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf}), Secret: "sec"}
	try := func(path, body string, secret bool) (taken bool, rest, answer string) {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		if secret {
			r.Header.Set(nodebridge.SecretHeader, "sec")
		}
		w := httptest.NewRecorder()
		taken = s.parkedStop(w, r)
		b, _ := io.ReadAll(r.Body)
		return taken, string(b), w.Body.String()
	}
	stop := `{"op":"stop"}`
	s.Child.Demand("boot")
	for _, p := range []string{cron.NodeBridgePath, heartbeat.NodeBridgePath} {
		if taken, rest, _ := try(p, stop, true); taken || rest != stop {
			t.Fatalf("%s quitting: taken %v, body %q", p, taken, rest)
		}
	}
	if !s.Child.Park("idle") {
		t.Fatal("park")
	}
	for _, p := range []string{cron.NodeBridgePath, heartbeat.NodeBridgePath} {
		if taken, _, answer := try(p, stop, true); !taken || answer != "{}" {
			t.Fatalf("%s parked: taken %v, %q", p, taken, answer)
		}
	}
	for _, k := range []struct {
		path, body string
		secret     bool
	}{
		{cron.NodeBridgePath, `{"op":"start","dir":"/x"}`, true},
		{cron.NodeBridgePath, stop, false},
		{"/__alma_go/email-node", stop, true},
		{cron.NodeBridgePath, `{"op":`, true},
	} {
		if taken, rest, _ := try(k.path, k.body, k.secret); taken || rest != k.body {
			t.Fatalf("%s %s: taken %v, body %q", k.path, k.body, taken, rest)
		}
	}
	t.Setenv("ALMA_NODE_PARK_REARM", "1")
	if taken, _, _ := try(cron.NodeBridgePath, stop, true); taken {
		t.Fatal("kill switch: taken")
	}
}

// TestG240ParkHeartbeat: a heartbeat Node held is Go's after a park, and
// the next Node is told; Go's own stays Go's; the kill switch leaves it.
func TestG240ParkHeartbeat(t *testing.T) {
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), Heartbeat: g211Heartbeat()}
	if s.hbGoNodeEnv() != nil {
		t.Fatal("Go held it before Node")
	}
	s.parkHeartbeat()
	if !s.hbOwned() {
		t.Fatal("not taken back")
	}
	if env := s.hbGoNodeEnv(); len(env) != 1 || env[0] != "ALMA_GO_HEARTBEAT=1" {
		t.Fatalf("the next Node is told %v", env)
	}
	s.parkHeartbeat()
	if !s.hbOwned() {
		t.Fatal("Go's own lost")
	}

	t.Setenv("ALMA_NODE_HEARTBEAT_WOKEN", "1")
	k := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), Heartbeat: g211Heartbeat()}
	k.hbGoNodeEnv()
	k.parkHeartbeat()
	if k.hbOwned() {
		t.Fatal("G22 kill switch: taken")
	}
}
