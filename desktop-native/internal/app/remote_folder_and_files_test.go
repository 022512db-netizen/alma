package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func strPtr(s string) *string { return &s }

func TestCVWorkspaceRemoteHidesOpenFolderButton(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("en") })

	// 1. JSON decoding preserves remoteHostId on CVWorkspace.
	var decoded api.CVWorkspace
	if err := json.Unmarshal([]byte(`{"id":"ws-ssh","name":"remote-repo","path":"/home/ubuntu/remote-repo","remoteHostId":"ssh-1"}`), &decoded); err != nil {
		t.Fatalf("unmarshal CVWorkspace: %v", err)
	}
	if decoded.RemoteHostID == nil || *decoded.RemoteHostID != "ssh-1" {
		t.Fatalf("decoded.RemoteHostID = %v, want ssh-1", decoded.RemoteHostID)
	}

	a := New()
	localWs := &api.CVWorkspace{ID: "ws-local", Name: "local-repo", Path: t.TempDir()}
	sshWs := &api.CVWorkspace{ID: "ws-ssh", Name: "remote-repo", Path: "/home/ubuntu/remote-repo", RemoteHostID: strPtr("ssh-1")}
	fallbackWs := &api.CVWorkspace{ID: "ws-fallback", Name: "fallback-repo", Path: "/srv/app"}
	a.sb.workspaces = []api.Workspace{
		{ID: "ws-fallback", Name: "fallback-repo", Path: "/srv/app", RemoteHostID: strPtr("ssh-2")},
	}

	if a.cvWorkspaceIsRemote(localWs) || !a.cvShowWorkspaceFolderButton(localWs) {
		t.Fatalf("local workspace should show open-folder button")
	}
	if !a.cvWorkspaceIsRemote(sshWs) || a.cvShowWorkspaceFolderButton(sshWs) {
		t.Fatalf("SSH remote workspace must hide open-folder button")
	}
	if !a.cvWorkspaceIsRemote(fallbackWs) || a.cvShowWorkspaceFolderButton(fallbackWs) {
		t.Fatalf("sidebar-known SSH remote workspace must hide open-folder button")
	}

	// 2. Render cvMeta in top-right title strip for SSH remote vs local workspace.
	wsID := "ws-ssh"
	a.current = "t1"
	a.threads = []api.Thread{{ID: "t1", Title: "Remote chat", WorkspaceID: &wsID}}
	a.sb.workspaces = append(a.sb.workspaces, api.Workspace{
		ID: "ws-ssh", Name: "remote-repo", Path: "/home/ubuntu/remote-repo", RemoteHostID: strPtr("ssh-1"),
	})
	a.cv.ws = map[string]*cvWorkspace{
		"ws-ssh": {loaded: true, w: sshWs},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		p := a.palette(c)
		ui.Row(c).Fill().Children(func() { a.cvMeta(c, p, false, nil) })
	}, 600, 60)
	tt.Frame()
	if _, ok := tt.Find("/home/ubuntu/remote-repo"); ok {
		t.Fatalf("remote SSH workspace must not render clickable Open folder button in cvMeta")
	}

	// Switch to local workspace: open-folder button IS rendered with its path label.
	localID := "ws-local"
	a.threads = []api.Thread{{ID: "t1", Title: "Local chat", WorkspaceID: &localID}}
	a.sb.workspaces = append(a.sb.workspaces, api.Workspace{
		ID: "ws-local", Name: "local-repo", Path: localWs.Path,
	})
	a.cv.ws["ws-local"] = &cvWorkspace{loaded: true, w: localWs}
	tt.Frame()
	if _, ok := tt.Find(localWs.Path); !ok {
		t.Fatalf("local workspace should render Open folder button with label %q", localWs.Path)
	}
}

func TestArtCanRevealSSHRemoteWorkspace(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("en") })

	a := New()
	s := a.artS()

	// Local workspace: reveal is allowed.
	s.wsID, s.wsPath, s.wsRemoteHostID = "ws-local", t.TempDir(), ""
	if !a.artCanReveal(s) {
		t.Fatalf("local workspace artCanReveal = false, want true")
	}

	// SSH remote workspace on local backend: artSide.remote is false, so local
	// Finder/Explorer reveal cannot open the remote path and must be hidden.
	s.wsID, s.wsPath, s.wsRemoteHostID = "ws-ssh", "/home/ubuntu/repo", "ssh-1"
	if a.artCanReveal(s) {
		t.Fatalf("SSH remote workspace artCanReveal = true, want false")
	}

	// Preview header must not render the Reveal in Finder / File Explorer icon button.
	s.files.view = artFileView{
		path:    "README.md",
		kind:    artKindText,
		content: &api.ArtFileContent{Content: "# Hi", Language: "markdown", Path: "README.md"},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		p := a.palette(c)
		ui.Column(c).Fill().Children(func() { a.artPreviewHeader(c, p, s) })
	}, 600, 60)
	tt.Frame()
	if _, ok := tt.Find(artRevealLabel()); ok {
		t.Fatalf("preview header must hide %q button on SSH remote workspace", artRevealLabel())
	}

	// Local workspace DOES render the preview header reveal button.
	s.wsID, s.wsPath, s.wsRemoteHostID = "ws-local", t.TempDir(), ""
	tt.Frame()
	if _, ok := tt.Find(artRevealLabel()); !ok {
		t.Fatalf("preview header should show %q button on local workspace", artRevealLabel())
	}
}

func TestArtLoadTreeFailureDoesNotSpinLoopOrBlock(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("en") })

	var calls atomic.Int32
	var sawRefresh atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.URL.Query().Get("refresh") == "true" {
			sawRefresh.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"slow filesystem timeout"}`))
			return
		}
		_, _ = w.Write([]byte(`{"files":[{"name":"main.go","path":"main.go","type":"file"}],"workspacePath":"/repo"}`))
	}))
	t.Cleanup(srv.Close)

	a := New()
	a.ctx = context.Background()
	a.client = api.NewClient(srv.URL)
	s := a.artS()
	s.wsID, s.wsPath = "ws-slow", `\\wsl.localhost\Ubuntu\home\ray\huge`

	tt := ui.NewTester(func(c *ui.Context) {
		p := a.palette(c)
		ui.Column(c).Fill().Children(func() { a.artFilesTab(c, p, s) })
	}, 600, 400)

	// Frame 1 triggers initial artLoadTree.
	tt.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for (s.files.loading || s.files.loadErr == "") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s.files.loadErr == "" {
		t.Fatalf("expected loadErr to be recorded after failed /files fetch")
	}

	// Subsequent frames must NOT re-trigger artLoadTree in an infinite loop,
	// and must show the non-blocking inline Retry button.
	for range 5 {
		tt.Frame()
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("artFilesTab retried automatically on failure: calls=%d, want 1", got)
	}
	if !tt.HasText("Retry") {
		t.Fatalf("expected inline Retry button on load failure; texts: %v", tt.Texts())
	}

	// Clicking manual refresh / retry passes refresh=true and recovers cleanly.
	a.artLoadTreeRefresh(s)
	deadline = time.Now().Add(3 * time.Second)
	for (!s.files.loaded || s.files.loading) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !s.files.loaded || s.files.loadErr != "" || len(s.files.tree) != 1 {
		t.Fatalf("after retry: loaded=%v loadErr=%q len=%d", s.files.loaded, s.files.loadErr, len(s.files.tree))
	}
	if !sawRefresh.Load() {
		t.Fatalf("expected manual refresh to send refresh=true query param")
	}
	if strings.Contains(s.files.loadErr, "timeout") {
		t.Fatalf("loadErr should clear on recovery")
	}
}
