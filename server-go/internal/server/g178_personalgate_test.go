package server

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG178NativeInputsPersonalGate: with the personal agent Go's, a turn's
// tools may run in Go on any thread, personalGate carrying the source;
// with it Node's, they stay Node's.
func TestG178NativeInputsPersonalGate(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_PLUGINS_DIR", t.TempDir())
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, metadata TEXT);
		CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT);`)
	ctx := context.Background()
	h := jsonx.NewObject()
	h.Set("source", "cron")

	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db, Registry: router.New("")}
	in, why := s.turnNativeInputs(ctx, db, "main", "p:m", h)
	if in == nil || in.PersonalGate != nil || !in.Allowed {
		t.Fatalf("no personal agent: %+v %q", in, why)
	}

	var calls []string
	g38Personal(s, &calls)
	in, why = s.turnNativeInputs(ctx, db, "main", "p:m", h)
	if in == nil || !in.Allowed || in.PersonalGate == nil || in.PersonalGate.Source == nil || *in.PersonalGate.Source != "cron" {
		t.Fatalf("Go's agent: %+v %q", in, why)
	}
	in, _ = s.turnNativeInputs(ctx, db, "main", "p:m", jsonx.NewObject())
	if in == nil || in.PersonalGate == nil || in.PersonalGate.Source != nil {
		t.Fatalf("no source: %+v", in)
	}

	s.Registry = router.New("-personal")
	if in, why = s.turnNativeInputs(ctx, db, "main", "p:m", h); in != nil || why != "the personal agent is Node's" {
		t.Fatalf("Node's agent: %+v %q", in, why)
	}
}

// TestG178ToolGateBeforeStart: before Node's start op there is no agent,
// and Node's hooks gate (ok=false); nothing is held.
func TestG178ToolGateBeforeStart(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, metadata TEXT);`)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db, Registry: router.New("")}
	ctx := context.Background()
	if _, ok := s.personalToolGate(ctx, "Bash", json.RawMessage(`{"command":"ls"}`), "main", "", ""); ok {
		t.Fatal("no service: gated")
	}
	var calls []string
	g38Personal(s, &calls)
	if _, ok := s.personalToolGate(ctx, "Bash", json.RawMessage(`{"command":"ls"}`), "main", "", ""); ok {
		t.Fatal("not started: gated")
	}
	if s.personalToolHeld(ctx, "main", "") {
		t.Fatal("not started: held")
	}
	if len(calls) != 0 {
		t.Fatalf("Node was called: %v", calls)
	}
}
