package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestSetupFromHerdrMessage(t *testing.T) {
	s := NewStore(BackendFor(LocalHostID, "http://127.0.0.1:1", ""))
	s.apply(map[string]any{"type": "herdr", "online": false, "reason": "No herdr socket", "setup": map[string]any{"phase": "missing", "error": "curl: (6)"}})
	if got := s.State().Setup; !reflect.DeepEqual(got, Setup{Phase: SetupMissing, Error: "curl: (6)", Progress: -1}) {
		t.Fatalf("setup = %+v", got)
	}
	// Online: whatever setup said before is over.
	s.apply(map[string]any{"type": "herdr", "online": true})
	if got := s.State().Setup; !reflect.DeepEqual(got, Setup{}) {
		t.Fatalf("setup online = %+v", got)
	}
	// An older Alma says nothing about setup.
	s.apply(map[string]any{"type": "herdr", "online": false})
	if got := s.State().Setup; !reflect.DeepEqual(got, Setup{}) {
		t.Fatalf("setup from an older Alma = %+v", got)
	}
}

// An install under way: its step and progress, the agents beside it, and
// a failure's kind and output for the report. Online, the agents stay.
func TestSetupProgressAndAgents(t *testing.T) {
	s := NewStore(BackendFor(LocalHostID, "http://127.0.0.1:1", ""))
	s.apply(map[string]any{"type": "herdr", "online": false, "setup": map[string]any{
		"phase": "installing", "step": "download", "progress": 0.42,
		"agents":      []any{map[string]any{"kind": "claude", "name": "Claude Code", "phase": "queued"}},
		"installable": []any{"claude", "codex"},
	}})
	st := s.State().Setup
	if st.Phase != SetupInstalling || st.Step != "download" || st.Progress != 0.42 || !st.AgentsBusy() {
		t.Fatalf("installing = %+v", st)
	}
	if !reflect.DeepEqual(st.Installable, []AgentKind{"claude", "codex"}) {
		t.Fatalf("installable = %v", st.Installable)
	}
	s.apply(map[string]any{"type": "herdr", "online": true, "setup": map[string]any{
		"phase": "stopped",
		"agents": []any{map[string]any{"kind": "claude", "name": "Claude Code", "phase": "failed", "error": "Failed to get a valid version",
			"code": "region", "log": "line"}},
	}})
	st = s.State().Setup
	if st.Phase != "" || len(st.Agents) != 1 || st.Agents[0].Code != "region" || st.Agents[0].Log != "line" || st.Agents[0].Progress != -1 || st.AgentsBusy() {
		t.Fatalf("online = %+v", st)
	}
}

// Onboard against an older Alma, which has no onboard route: Herdr Core's
// install alone.
func TestOnboardFallsBackToInstall(t *testing.T) {
	var paths []string
	var body map[string]any
	newer := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/api/herdr/setup/onboard" {
			if !newer {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"online": true})
	}))
	defer srv.Close()
	s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	if err := s.Onboard(context.Background(), []AgentKind{"codex"}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(body, map[string]any{"agents": []any{"codex"}}) {
		t.Fatalf("body = %v", body)
	}
	newer = false
	paths = nil
	if err := s.Onboard(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(paths) < 2 || paths[0] != "/api/herdr/setup/onboard" || paths[1] != "/api/herdr/setup/install" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestInstallAndStartCore(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/api/herdr/setup/start" {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"online": false, "phase": "stopped", "error": "no core"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"online": true, "phase": "stopped"})
	}))
	defer srv.Close()
	s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	if err := s.InstallCore(context.Background()); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := s.StartCore(context.Background()); err == nil {
		t.Fatal("start: want the failure")
	}
	want := []string{"POST /api/herdr/setup/install", "POST /api/herdr/setup/start"}
	if len(paths) != 2 || paths[0] != want[0] || paths[1] != want[1] {
		t.Fatalf("paths = %v", paths)
	}
}

// herdr back from offline: the blank snapshot held is offline's until its
// own comes, so nothing reads it as a herdr with no chats.
func TestHerdrBackOnlineWaitsForSnapshot(t *testing.T) {
	s := NewStore(BackendFor(LocalHostID, "http://127.0.0.1:1", ""))
	s.apply(map[string]any{"type": "herdr", "online": true})
	s.apply(map[string]any{"type": "snapshot", "snapshot": map[string]any{
		"workspaces": []any{map[string]any{"workspace_id": "w1", "label": "alma"}},
		"tabs":       []any{map[string]any{"tab_id": "w1:t1", "workspace_id": "w1"}},
		"panes":      []any{map[string]any{"pane_id": "w1:p1", "workspace_id": "w1", "tab_id": "w1:t1"}},
	}})
	if st := s.State(); !st.Live || len(st.Snapshot.Panes) != 1 {
		t.Fatalf("first snapshot: live %v, panes %d", st.Live, len(st.Snapshot.Panes))
	}
	s.apply(map[string]any{"type": "herdr", "online": false})
	if st := s.State(); !st.Live || len(st.Snapshot.Panes) != 0 {
		t.Fatalf("offline: live %v, panes %d", st.Live, len(st.Snapshot.Panes))
	}
	s.apply(map[string]any{"type": "herdr", "online": true})
	if st := s.State(); st.Live {
		t.Fatal("back online before its snapshot: the offline blank is live")
	}
	s.apply(map[string]any{"type": "snapshot", "snapshot": map[string]any{}})
	if st := s.State(); !st.Live || !st.HerdrOnline {
		t.Fatalf("its snapshot: live %v, online %v", st.Live, st.HerdrOnline)
	}
	// Online again while online (a setup change): the snapshot held stays live.
	s.apply(map[string]any{"type": "herdr", "online": true})
	if !s.State().Live {
		t.Fatal("a repeated online message made the snapshot not live")
	}
}
