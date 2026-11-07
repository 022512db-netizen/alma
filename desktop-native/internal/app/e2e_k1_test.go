//go:build e2e

package app

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EK1Download: a browser download goes to a temp file while the Save
// dialog (Electron's default will-download path) is up, and lands where the
// user chose; Cancel throws it away; a failure toasts once.
func TestE2EK1Download(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a
	answers := make(chan string, 4)
	asked := make(chan string, 4)
	old := k1DlAsk
	k1DlAsk = func(_ *App, def string) (string, error) {
		asked <- def
		d := <-answers
		if d == "" {
			return "", errors.New("canceled")
		}
		return d, nil
	}
	defer func() { k1DlAsk = old }()
	out := t.TempDir()

	start := func(name string) *mygo.DownloadEvent {
		ev := &mygo.DownloadEvent{URL: "https://example.com/" + name, SuggestedName: name, Path: filepath.Join(out, "Downloads", name)}
		a.k1DlWill(ev)
		select {
		case def := <-asked:
			if def != filepath.Join(out, "Downloads", name) {
				t.Fatalf("dialog default %q", def)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no Save dialog")
		}
		if ev.Path == filepath.Join(out, "Downloads", name) || filepath.Base(ev.Path) != name {
			t.Fatalf("download not redirected to a temp file: %q", ev.Path)
		}
		return ev
	}

	// 1. Engine done first, then the dialog: the file moves to the choice.
	ev := start("report.pdf")
	if err := os.WriteFile(ev.Path, []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.k1DlDone(ev.Path, nil)
	if n := len(a.toasts); n != 0 && a.toasts[0].desc == "report.pdf" {
		t.Fatal("toast before the dialog closed")
	}
	dest := filepath.Join(out, "chosen.pdf")
	answers <- dest
	e.settle(t, "moved", func() bool {
		_, err := os.Stat(dest)
		return err == nil && k1DlPending() == 0 && len(a.toasts) > 0 && a.toasts[0].desc == "chosen.pdf"
	})
	if tt := a.toasts[0]; tt.kind != toastSuccess || tt.onAction == nil {
		t.Fatalf("done toast %+v", tt)
	}
	if _, err := os.Stat(filepath.Dir(ev.Path)); !os.IsNotExist(err) {
		t.Fatalf("temp dir left behind: %v", err)
	}

	// 2. Dialog first (Cancel), then the engine: nothing kept, no toast.
	n := len(a.toasts)
	ev = start("big.zip")
	answers <- ""
	e.idle(300 * time.Millisecond)
	if k1DlPending() != 1 {
		t.Fatalf("pending %d after cancel with the engine still writing", k1DlPending())
	}
	os.WriteFile(ev.Path, []byte("zip"), 0o644)
	a.k1DlDone(ev.Path, nil)
	e.idle(300 * time.Millisecond)
	if k1DlPending() != 0 || len(a.toasts) != n {
		t.Fatalf("cancel: pending %d, toasts %d->%d", k1DlPending(), n, len(a.toasts))
	}
	if _, err := os.Stat(filepath.Dir(ev.Path)); !os.IsNotExist(err) {
		t.Fatal("canceled download kept")
	}

	// 3. A failure while the dialog is up: one error toast.
	ev = start("broken.bin")
	a.k1DlDone(ev.Path, errors.New("network error"))
	if tt := a.toasts[0]; tt.kind != toastError || tt.desc != "network error" {
		t.Fatalf("error toast %+v", tt)
	}
	n = len(a.toasts)
	answers <- filepath.Join(out, "broken.bin")
	e.idle(300 * time.Millisecond)
	if len(a.toasts) != n || k1DlPending() != 0 {
		t.Fatalf("failed download: toasts %d->%d pending %d", n, len(a.toasts), k1DlPending())
	}
	if _, err := os.Stat(filepath.Join(out, "broken.bin")); !os.IsNotExist(err) {
		t.Fatal("failed download landed")
	}

	// 4. A path we never redirected keeps c4's toast.
	a.k1DlDone("/Users/x/Downloads/other.txt", nil)
	if tt := a.toasts[0]; tt.desc != "other.txt" {
		t.Fatalf("fallback toast %+v", tt)
	}
}

// TestE2EK1PipExpandDeleted: Expand on a mirror whose thread was deleted
// navigates to it anyway (origin's focusMainWindowAndNavigateToThread),
// leaving the thread that was on screen; the 404 lands on the new chat.
func TestE2EK1PipExpandDeleted(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a
	var th struct{ ID string }
	artPostJSON(t, e.base, "/api/threads", map[string]any{"title": "Gone", "model": "fake:fake-1"}, &th)
	req, _ := http.NewRequest(http.MethodDelete, e.base+"/api/threads/"+th.ID, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	e.idle(800 * time.Millisecond)
	if a.current != e.id {
		t.Fatalf("current %q", a.current)
	}
	w := a.bpWorkspace("k1-gone")
	tab := a.bpOpenURL(w, "https://example.com/", "agent")
	it := bpPipItem{id: "browser:" + bpWsKey("k1-gone"), kind: "browser", label: "Gone", ws: w, tab: tab, threadID: th.ID}
	a.c4PipExpand(&it)
	e.settle(t, "left the on-screen thread", func() bool { return a.current != e.id })
	e.idle(1500 * time.Millisecond)
	if a.current != "" {
		t.Fatalf("deleted thread: current %q", a.current)
	}
	if a.c4S().pip.reveal != bpWsKey("k1-gone") {
		t.Fatalf("reveal %q", a.c4S().pip.reveal)
	}
	if a.artS().open {
		t.Fatal("the dock opened for a thread that is gone")
	}
}

// TestE2EK1AgentReading: openUrlForAgent's userReading. The dock closed (or
// on another tab, or the agent's own page active) brings the agent's new
// tab to the front; only the user reading their own page in the dock's
// Browser keeps it behind. Off-screen workspaces replace the agent's tab.
func TestE2EK1AgentReading(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	e := artE2ESetup(t, false)
	a := e.a
	e.wait(t, "dock ready", a.artReady)
	s := a.artS()
	key := bpWsKey(s.wsID)
	w := a.bpWorkspace(s.wsID)
	user := a.bpOpenURL(w, "https://example.com/", "user")
	w.active = user.id
	if a.c4FgKey() != key {
		t.Fatalf("fg key %q, want %q", a.c4FgKey(), key)
	}

	a.artSetOpen(false)
	e.idle(300 * time.Millisecond)
	if a.k1AgentUserReading(key, w) {
		t.Fatal("dock closed counts as reading")
	}
	a.artSetTab(artTabFiles)
	a.artSetOpen(true)
	e.idle(300 * time.Millisecond)
	if a.k1AgentUserReading(key, w) {
		t.Fatal("dock on Files counts as reading")
	}
	a.artSetTab(artTabPreview)
	e.idle(300 * time.Millisecond)
	if !a.k1AgentUserReading(key, w) {
		t.Fatal("the user's page in the dock's Browser is not reading")
	}
	ag := a.bpOpenURL(w, "https://example.org/agent", "agent")
	w.agent, w.active = ag.id, ag.id
	if a.k1AgentUserReading(key, w) {
		t.Fatal("the agent's own page counts as reading")
	}
	if len(w.tabs) != 2 {
		t.Fatalf("foreground tabs %d", len(w.tabs))
	}

	// Off screen: the agent's unpinned tab gives way, pinned ones stay.
	bw := a.bpWorkspace("k1-bg")
	bu := a.bpOpenURL(bw, "https://example.com/u", "user")
	bt := a.bpOpenURL(bw, "https://example.com/a", "agent")
	bw.agent, bw.active = bt.id, bu.id
	if a.k1AgentUserReading(bpWsKey("k1-bg"), bw) || bw.find(bt.id) != nil || bw.find(bu.id) == nil {
		t.Fatalf("background: tabs %d agent %q", len(bw.tabs), bw.agent)
	}
	bp := a.bpOpenURL(bw, "https://example.com/p", "agent")
	bp.pinned = true
	bw.agent = bp.id
	a.k1AgentUserReading(bpWsKey("k1-bg"), bw)
	if bw.find(bp.id) == nil {
		t.Fatal("a pinned agent tab was closed")
	}
}

// TestE2EK1PaDeleteKeepsShortcut: a deleted prompt app's shortcut stays
// registered until restart (origin's promptAppShortcuts outlives the
// delete), unless another app now wants the accelerator.
func TestE2EK1PaDeleteKeepsShortcut(t *testing.T) {
	acc := "CmdOrCtrl+Shift+9"
	other := "CmdOrCtrl+Shift+8"
	live := []api.PalPromptApp{{ID: "b", Enabled: true, Shortcut: &other}}
	if !k1PaKeepDeleted(live, map[string]string{"b": other}, "a", acc) {
		t.Fatal("deleted app's shortcut dropped")
	}
	if k1PaKeepDeleted(live, map[string]string{"b": acc}, "a", acc) {
		t.Fatal("deleted app holds an accelerator another app wants")
	}
	if k1PaKeepDeleted([]api.PalPromptApp{{ID: "a"}}, map[string]string{}, "a", acc) {
		t.Fatal("a listed (disabled) app is not a delete")
	}

	// menusAppsChanged with the app gone from the list: no unregister.
	a := New()
	a.menus.sys.setUp = true
	a.menus.sys.apps = map[string]string{"a": acc}
	a.menus.apps = nil
	a.menusAppsChanged()
	if a.menus.sys.apps["a"] != acc {
		t.Fatalf("registered after delete: %v", a.menus.sys.apps)
	}
}
