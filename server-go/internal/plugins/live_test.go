package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// noFPMemo makes every Fingerprint walk the disk (the test changes files
// within the memo's lifetime).
func noFPMemo(t *testing.T) {
	t.Helper()
	fpMu.Lock()
	fpSeen = map[string]fpMemo{}
	fpMu.Unlock()
}

func liveFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "go-plugin-live.json")
	SetLiveFile(p)
	t.Cleanup(func() { SetLiveFile("") })
	return p
}

func cmd(id, plugin, title string) json.RawMessage {
	return json.RawMessage(`{"id":"` + id + `","pluginId":"` + plugin + `","title":"` + title + `"}`)
}

// G46: a plugin Node activated with no live call is dormant while its
// code is what Node ran; it then counts as neither hooks nor tools.
func TestDormantPlugins(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "plugins")
	db := routetest.DB(t, schemaSQL)
	pa := writePlugin(t, dir, "auth", "1.0.0", `,"permissions":["providers:manage","tools:register"]`)
	writePlugin(t, dir, "hooky", "1.0.0", "")
	if err := presync(ctx, db, mustList(t, dir)); err != nil {
		t.Fatal(err)
	}
	set := func() Set {
		t.Helper()
		noFPMemo(t)
		return ReadSet(ctx, db, dir)
	}

	// No store: nothing is dormant.
	if s := set(); !s.Hooks || !s.Tools || s.NodeFree() || s.Dormant() != nil {
		t.Fatalf("no store: %+v", s)
	}
	path := liveFile(t)
	if s := set(); !s.Hooks || s.Dormant() != nil {
		t.Fatalf("no report: %+v", s)
	}

	report := func(reps []LiveReport, cmds ...json.RawMessage) {
		t.Helper()
		noFPMemo(t)
		if err := NoteLive(dir, reps, cmds); err != nil {
			t.Fatal(err)
		}
	}
	report([]LiveReport{{ID: "auth"}, {ID: "hooky", Live: []string{"events.on"}}, {ID: "elsewhere"}},
		cmd("auth.login", "auth", "Log in"), cmd("hooky.x", "hooky", "X"))
	s := set()
	if !s.Hooks || s.NodeFree() || !reflect.DeepEqual(s.Dormant(), []string{"auth"}) || !s.Providers {
		t.Fatalf("one dormant: %+v", s)
	}
	if !s.TouchesTurn("openai:gpt") {
		t.Fatal("a live plugin's hooks")
	}
	if _, ok := DormantCommands(s); ok {
		t.Fatal("commands with a live plugin")
	}
	if DormantKey(s, "") != "" {
		t.Fatal("key with a live plugin")
	}

	// Disable the live one: every enabled plugin is dormant.
	if _, err := db.Exec(`UPDATE plugins SET enabled = 0 WHERE id = 'hooky'`); err != nil {
		t.Fatal(err)
	}
	s = set()
	if !s.NodeFree() || s.Hooks || s.Tools || !s.Providers || s.Empty() {
		t.Fatalf("all dormant: %+v", s)
	}
	if s.TouchesTurn("openai:gpt") || !s.TouchesTurn("plugin:auth:p:m") {
		t.Fatalf("turn gate: %+v", s)
	}
	cmds, ok := DormantCommands(s)
	if !ok || len(cmds) != 1 || string(cmds[0]) != string(cmd("auth.login", "auth", "Log in")) {
		t.Fatalf("commands: %s %v", cmds, ok)
	}

	// The key follows the code, the permissions, the settings, the storage.
	data := t.TempDir()
	k0 := DormantKey(s, data)
	if k0 == "" {
		t.Fatal("no key")
	}
	if err := os.MkdirAll(filepath.Join(data, "plugin-storage", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "plugin-storage", "auth", "secrets.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	k1 := DormantKey(set(), data)
	if k1 == "" || k1 == k0 {
		t.Fatal("storage not in the key")
	}
	if _, err := db.Exec(`UPDATE plugins SET settings = '{"a":1}' WHERE id = 'auth'`); err != nil {
		t.Fatal(err)
	}
	k2 := DormantKey(set(), data)
	if k2 == "" || k2 == k1 {
		t.Fatal("settings not in the key")
	}
	if k := DormantKey(set(), data); k != k2 {
		t.Fatal("key not stable")
	}

	// A later report of the same code adds to what was seen.
	report([]LiveReport{{ID: "auth", Live: []string{"ui.showNotification"}}})
	if s = set(); !s.Hooks || s.Dormant() != nil {
		t.Fatalf("now live: %+v", s)
	}
	report([]LiveReport{{ID: "auth"}})
	if s = set(); !s.Hooks {
		t.Fatal("a live use forgotten for the same code")
	}

	// Changed code is not believed until Node reports it.
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(pa, "main.js"), []byte("module.exports = {v:2}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s = set(); !s.Hooks {
		t.Fatal("changed code")
	}
	report([]LiveReport{{ID: "auth"}})
	if s = set(); !s.NodeFree() || !reflect.DeepEqual(s.Dormant(), []string{"auth"}) {
		t.Fatalf("changed code reported dormant: %+v", s)
	}
	// Changed again, unreported: not dormant.
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(pa, "extra.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s = set(); s.Dormant() != nil {
		t.Fatal("new file")
	}
	report([]LiveReport{{ID: "auth"}})

	// The store survives a restart; the kill switch.
	SetLiveFile(path)
	if s = set(); !reflect.DeepEqual(s.Dormant(), []string{"auth"}) {
		t.Fatalf("reloaded: %+v", s)
	}
	t.Setenv("ALMA_NODE_GEN_LAZY_DORMANT", "1")
	if s = set(); s.Dormant() != nil || !s.Hooks {
		t.Fatalf("kill switch: %+v", s)
	}
}

// G46: the idle host shows a dormant plugin as the Node that wakes for it
// holds it once activated.
func TestDormantIdleEntries(t *testing.T) {
	ctx := context.Background()
	db := routetest.DB(t, schemaSQL)
	dir := filepath.Join(t.TempDir(), "plugins")
	writePlugin(t, dir, "auth", "1.0.0", `,"permissions":["network"]`)
	writePlugin(t, dir, "off", "1.0.0", "")
	snap := IdleBoot(ctx, db, dir)
	if _, err := db.Exec(`UPDATE plugins SET enabled = 0 WHERE id = 'off'`); err != nil {
		t.Fatal(err)
	}
	if _, ok := IdleEntries(ctx, db, dir, snap); ok {
		t.Fatal("an enabled plugin never reported")
	}
	liveFile(t)
	noFPMemo(t)
	if err := NoteLive(dir, []LiveReport{{ID: "auth"}}, nil); err != nil {
		t.Fatal(err)
	}
	noFPMemo(t)
	got, ok := IdleEntries(ctx, db, dir, snap)
	if !ok {
		t.Fatal("dormant refused")
	}
	host := newFakeHost(t, db, dir)
	host.load()
	st, err := host.Host(ctx, "state", jsonx.NewObject())
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonx.MarshalString(st.Val("plugins")); jsonx.MarshalString(got) != want {
		t.Fatalf("entries %s\nwant %s", jsonx.MarshalString(got), want)
	}
	if e := got[0].(*jsonx.Object); e.Val("status") != "enabled" {
		t.Fatalf("status %v", e.Val("status"))
	}
}
