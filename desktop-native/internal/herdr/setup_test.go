package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSetupFromHerdrMessage(t *testing.T) {
	s := NewStore(BackendFor(LocalHostID, "http://127.0.0.1:1", ""))
	s.apply(map[string]any{"type": "herdr", "online": false, "reason": "No herdr socket", "setup": map[string]any{"phase": "missing", "error": "curl: (6)"}})
	if got := s.State().Setup; got != (Setup{Phase: SetupMissing, Error: "curl: (6)"}) {
		t.Fatalf("setup = %+v", got)
	}
	// Online: whatever setup said before is over.
	s.apply(map[string]any{"type": "herdr", "online": true})
	if got := s.State().Setup; got != (Setup{}) {
		t.Fatalf("setup online = %+v", got)
	}
	// An older Alma says nothing about setup.
	s.apply(map[string]any{"type": "herdr", "online": false})
	if got := s.State().Setup; got != (Setup{}) {
		t.Fatalf("setup from an older Alma = %+v", got)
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
