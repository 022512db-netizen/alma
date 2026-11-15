//go:build e2e

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EUx35Actions: the play icon beside a project thread's workspace,
// an action run in the dock's terminal (in the project's folder), a rerun
// in the same session, and the Add Action dialog.
func TestE2EUx35Actions(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	ctx := context.Background()
	c := api.NewClient(base)
	dir, _ := os.MkdirTemp("", "ux35-e2e-")
	dir, _ = filepath.EvalSymlinks(dir)
	t.Cleanup(func() { os.RemoveAll(dir) })
	_ = os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"dev":"vite","test":"vitest"}}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "pnpm-lock.yaml"), nil, 0o644)
	ws, err := c.WSCreateWorkspace(ctx, dir, "Orbit", "")
	if err != nil {
		t.Fatal(err)
	}
	th, err := c.CreateThread(ctx, map[string]any{"title": "Actions", "workspaceId": ws.ID})
	if err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	t.Cleanup(a.Close)
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady && a.threadByID(th.ID) != nil })
	a.navigate(th.ID)
	p.until(t, "workspace", 15*time.Second, tt, func() bool {
		w := a.cvThreadWorkspace()
		return w != nil && w.Path != ""
	})
	pjSettle(p, t, tt, 500*time.Millisecond)
	shot(t, tt, "ux35-1-header")
	if got := ux35Detect(ux35Dir(a.cvThreadWorkspace().Path)); len(got) != 2 || got[0].Command != "pnpm run dev" {
		t.Fatalf("detected %+v", got)
	}

	out := filepath.Join(dir, "out.txt")
	ux35Save(a.cvThreadWorkspace().Path, -1, "Mark", "echo one >> out.txt")
	a.ux35Run(a.cvThreadWorkspace().Path, ux35Get(a.cvThreadWorkspace().Path).Actions[0])
	p.until(t, "first run", 30*time.Second, tt, func() bool {
		b, _ := os.ReadFile(out)
		return strings.Contains(string(b), "one")
	})
	pjSettle(p, t, tt, 500*time.Millisecond)
	shot(t, tt, "ux35-2-terminal")
	a.ux35RunLast()
	p.until(t, "rerun", 20*time.Second, tt, func() bool {
		b, _ := os.ReadFile(out)
		return strings.Count(string(b), "one") == 2
	})
	n := 0
	for _, ss := range a.artS().term.sessions {
		if ss.name == "Mark" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d sessions named Mark, want 1", n)
	}

	a.ux35Edit(a.cvThreadWorkspace().Path, -1)
	ux35.dlgName, ux35.dlgCmd = "Dev server", "pnpm dev"
	pjSettle(p, t, tt, 500*time.Millisecond)
	shot(t, tt, "ux35-3-dialog")
	ux35.dlg = false
	pjSettle(p, t, tt, 300*time.Millisecond)
}
