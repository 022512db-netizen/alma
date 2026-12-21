package server

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// Use Herdr off ("Alma only") stops herdr's whole line, not only its tab:
// the runtime does not read herdr at launch, starts when the setting is
// turned on and stops again when it is turned off (Discord: royce).
func TestHerdrOffRuntimeIdle(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`)
	mustExec(t, db, `INSERT INTO app_settings (id, settings_data) VALUES ('default', '{"general":{"herdrEnabled":false}}')`)
	snap, _ := jsonx.Parse([]byte(`{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","agent":null,"cwd":"/w1"}]}`))
	var reads atomic.Int32
	rt := herdr.NewRuntime(herdr.RuntimeOptions{
		DataDir: filepath.Join(t.TempDir(), "herdr"),
		Old:     &g136Old{snap: snap.(*jsonx.Object)},
		NoCore:  true,
		Hub: herdr.HerdrHubOptions{Present: func(p string) bool {
			reads.Add(1)
			return p == "/x/herdr.sock"
		}},
		Getenv:          func(string) string { return "" },
		Home:            t.TempDir(),
		Lsof:            func(...string) string { return "" },
		ClaudeProcesses: func(context.Context) []string { return nil },
		ClaudeDirs:      func() []string { return nil },
		CodexHomes:      func() []string { return nil },
		Finders:         func(o herdr.SessionNamersOptions) herdr.SessionNamersOptions { return o },
	})
	rt.Calls.Pause = func(int) {}
	rt.Calls.Ps = func() string { return "" }
	rt.Calls.Kill = func(float64, string) {}
	s := &Server{db: db}
	s.herdrSvc = &herdr.Service{DataDir: t.TempDir()}
	s.herdrRT = rt
	t.Cleanup(rt.Stop)

	s.herdrGoStart(context.Background())
	time.Sleep(500 * time.Millisecond)
	if n := reads.Load(); n != 0 || rt.Hub.Online() {
		t.Fatalf("herdr read %d times with Use Herdr off", n)
	}

	settings := func(v string) *jsonx.Object {
		o, _ := jsonx.Parse([]byte(v))
		return o.(*jsonx.Object)
	}
	off, on := settings(`{"general":{"herdrEnabled":false}}`), settings(`{"general":{"herdrEnabled":true}}`)
	s.herdrGoSettingsWritten(off, on)
	for d := time.Now().Add(5 * time.Second); !rt.Hub.Online() && time.Now().Before(d); {
		time.Sleep(10 * time.Millisecond)
	}
	if !rt.Hub.Online() {
		t.Fatal("turned on, herdr isn't read")
	}

	s.herdrGoSettingsWritten(on, off)
	time.Sleep(300 * time.Millisecond)
	n := reads.Load()
	rt.Hub.Kick()
	time.Sleep(time.Second)
	if got := reads.Load(); got != n {
		t.Fatalf("turned off, herdr is still read (%d → %d)", n, got)
	}

	s.herdrGoSettingsWritten(off, on) // and on again
	for d := time.Now().Add(5 * time.Second); reads.Load() == n && time.Now().Before(d); {
		time.Sleep(10 * time.Millisecond)
	}
	if reads.Load() == n {
		t.Fatal("turned on again, herdr isn't read")
	}
}
