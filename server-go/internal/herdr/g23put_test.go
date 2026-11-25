package herdr

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG23PutIdle: with Node idle and no herdr, put's body check and its
// pane_not_found come from here and the hub is not asked; a socket on
// disk, or Node up, leaves the route to Node.
func TestG23PutIdle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("idleOffline is never sure on Windows")
	}
	f := newHub()
	reg, s := hubReg(f)
	s.DataDir = t.TempDir()
	home, err := os.MkdirTemp("/tmp", "g23p")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	env := map[string]string{"PATH": filepath.Join(home, "bin")}
	idle := true
	s.Idle = func(context.Context) (IdleEnv, bool) {
		return IdleEnv{Env: func(k string) string { return env[k] }, Home: home, Host: "h"}, idle
	}
	bad := `{"error":{"code":"bad_request","message":"expected {pane, name, data: base64}"}}`
	for _, body := range []string{"", "{}", `{"pane":" ","name":"a","data":""}`, `{"pane":"p1","name":"..","data":""}`,
		`{"pane":"p1","name":3,"data":""}`, `{"pane":"p1","name":"a"}`, `{"pane":"p1","name":"a","data":1}`} {
		wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/put", body, 400), bad)
	}
	wantJSON(t, routetest.Obj(t, reg, "POST", "/api/herdr/put", `{"pane":" p1 ","name":"dir/a.txt","data":"aGk="}`, 404),
		`{"error":{"code":"pane_not_found","message":"pane p1 is not open"}}`)
	if f.ops() != "" {
		t.Fatalf("idle put reached the hub: %s", f.ops())
	}
	idle = false
	if rec, err := routetest.Do(t, reg, "POST", "/api/herdr/put", `{"pane":"p1","name":"a","data":"aGk="}`); err == nil {
		t.Fatalf("Node up: answered %d %s", rec.Code, rec.Body.String())
	}
}
