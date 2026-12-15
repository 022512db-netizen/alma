package health

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetDaemonAndVersion(t *testing.T) {
	t.Run("non-daemon omits daemon field", func(t *testing.T) {
		s := &Service{
			Ready:   func() bool { return true },
			Version: "0.4.2752",
		}
		w := httptest.NewRecorder()
		if err := s.Get(w, httptest.NewRequest(http.MethodGet, "/api/health", nil), nil, false); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("json: %v", err)
		}
		if _, exists := body["daemon"]; exists {
			t.Fatalf("expected daemon key to be omitted when false, got %v", body["daemon"])
		}
		if body["version"] != "0.4.2752" {
			t.Fatalf("version = %v, want 0.4.2752", body["version"])
		}
	})

	t.Run("daemon exposes daemon=true, version, dataDir and execPath", func(t *testing.T) {
		s := &Service{
			Ready:    func() bool { return true },
			Daemon:   true,
			Version:  "0.4.2753",
			DataDir:  t.TempDir(),
			ExecPath: "/Applications/Alma.app/Contents/Resources/alma-server/go/alma-server",
		}
		w := httptest.NewRecorder()
		if err := s.Get(w, httptest.NewRequest(http.MethodGet, "/api/health", nil), nil, false); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("json: %v", err)
		}
		if body["daemon"] != true {
			t.Fatalf("daemon = %v, want true", body["daemon"])
		}
		if body["version"] != "0.4.2753" {
			t.Fatalf("version = %v, want 0.4.2753", body["version"])
		}
		if body["dataDir"] != s.DataDir {
			t.Fatalf("dataDir = %v, want %q", body["dataDir"], s.DataDir)
		}
		if body["execPath"] != s.ExecPath {
			t.Fatalf("execPath = %v, want %q", body["execPath"], s.ExecPath)
		}
	})
}
