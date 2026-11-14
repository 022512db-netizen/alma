package cloudsync

import (
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func setup(t *testing.T, settings *string) (*router.Registry, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	db := routetest.DB(t, `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT, created_at TEXT, updated_at TEXT)`)
	if settings != nil {
		if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', ?, '', '')`, *settings); err != nil {
			t.Fatal(err)
		}
	}
	reg := router.New("")
	Register(reg, func() *sql.DB { return db })
	return reg, home
}

func body(t *testing.T, reg *router.Registry, method, target, in string, status int) string {
	t.Helper()
	w, err := routetest.Do(t, reg, method, target, in)
	if err != nil || w.Code != status {
		t.Fatalf("%s %s: %v %d %s", method, target, err, w.Code, w.Body)
	}
	return w.Body.String()
}

func TestLifecycle(t *testing.T) {
	s := `{"b":2,"a":[1,{"x":1e2}],"e":{}}`
	reg, home := setup(t, &s)
	def := strings.ReplaceAll(defaultSyncDir(home), `\`, `\\`)
	if got := body(t, reg, "GET", "/api/cloud-sync/state", "", 200); got != `{"enabled":false,"syncDir":"`+def+`","lastSnapshotAt":null}` {
		t.Fatalf("defaults: %s", got)
	}
	if got := body(t, reg, "POST", "/api/cloud-sync/push-snapshot", "", 500); got != `{"error":"Cloud sync is not enabled"}` {
		t.Fatalf("push disabled: %s", got)
	}
	dir := filepath.Join(t.TempDir(), "a", "b")
	jdir := strings.ReplaceAll(dir, `\`, `\\`)
	if got := body(t, reg, "POST", "/api/cloud-sync/enable", `{"syncDir":"  `+jdir+`\n"}`, 200); got != `{"enabled":true,"syncDir":"`+jdir+`","lastSnapshotAt":null}` {
		t.Fatalf("enable: %s", got)
	}
	// An empty body keeps the directory.
	if got := body(t, reg, "POST", "/api/cloud-sync/enable", "", 200); !strings.Contains(got, jdir) {
		t.Fatalf("enable again: %s", got)
	}
	cfgPath, _ := configPath()
	raw, _ := os.ReadFile(cfgPath)
	if string(raw) != "{\n  \"enabled\": true,\n  \"syncDir\": \""+jdir+"\",\n  \"lastSnapshotAt\": null\n}" {
		t.Fatalf("config file: %q", raw)
	}
	if got := body(t, reg, "POST", "/api/cloud-sync/push-snapshot", "", 200); got != `{"success":true}` {
		t.Fatalf("push: %s", got)
	}
	snap, err := os.ReadFile(filepath.Join(dir, "snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`^\{\n  "version": 1,\n  "createdAt": "(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z)",\n  "settings": \{\n    "b": 2,\n    "a": \[\n      1,\n      \{\n        "x": 100\n      \}\n    \],\n    "e": \{\}\n  \}\n\}$`)
	m := re.FindSubmatch(snap)
	if m == nil {
		t.Fatalf("snapshot: %s", snap)
	}
	if got := body(t, reg, "POST", "/api/cloud-sync/disable", "", 200); got != `{"enabled":false,"syncDir":"`+jdir+`","lastSnapshotAt":"`+string(m[1])+`"}` {
		t.Fatalf("disable: %s", got)
	}
}

func TestOddConfigs(t *testing.T) {
	reg, _ := setup(t, nil)
	cfgPath, _ := configPath()
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		if err := os.WriteFile(cfgPath, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Extra keys survive a write; missing ones are absent from the state.
	write(`{"x":1,"enabled":"yes"}`)
	if got := body(t, reg, "GET", "/api/cloud-sync/state", "", 200); got != `{"enabled":"yes"}` {
		t.Fatalf("partial: %s", got)
	}
	body(t, reg, "POST", "/api/cloud-sync/disable", "", 200)
	if raw, _ := os.ReadFile(cfgPath); string(raw) != "{\n  \"x\": 1,\n  \"enabled\": false\n}" {
		t.Fatalf("kept keys: %q", raw)
	}
	// Corrupt: the defaults.
	write(`{oops`)
	if got := body(t, reg, "GET", "/api/cloud-sync/state", "", 200); !strings.HasPrefix(got, `{"enabled":false,"syncDir":`) {
		t.Fatalf("corrupt: %s", got)
	}
	// Enabled without a usable directory, or a non-object file: Node's.
	write(`{"enabled":true,"syncDir":"rel/dir"}`)
	if _, err := routetest.Do(t, reg, "POST", "/api/cloud-sync/push-snapshot", ""); err == nil {
		t.Fatal("relative syncDir: want defer")
	}
	write(`null`)
	if _, err := routetest.Do(t, reg, "GET", "/api/cloud-sync/state", ""); err == nil {
		t.Fatal("null config: want defer")
	}
	// No settings row: settings is null.
	dir := t.TempDir()
	write(`{"enabled":1,"syncDir":` + strings.ReplaceAll(`"`+dir+`"`, `\`, `\\`) + `}`)
	body(t, reg, "POST", "/api/cloud-sync/push-snapshot", "", 200)
	if snap, _ := os.ReadFile(filepath.Join(dir, "snapshot.json")); !strings.HasSuffix(string(snap), "\"settings\": null\n}") {
		t.Fatalf("no settings: %s", snap)
	}
}

func TestBadSettingsDefers(t *testing.T) {
	s := `{not json`
	reg, _ := setup(t, &s)
	body(t, reg, "POST", "/api/cloud-sync/enable", `{"syncDir":`+strings.ReplaceAll(`"`+t.TempDir()+`"`, `\`, `\\`)+`}`, 200)
	if _, err := routetest.Do(t, reg, "POST", "/api/cloud-sync/push-snapshot", ""); err == nil {
		t.Fatal("bad settings: want defer")
	}
}
