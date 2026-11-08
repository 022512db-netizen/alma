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
