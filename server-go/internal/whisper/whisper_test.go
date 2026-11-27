package whisper

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestB61Whisper(t *testing.T) {
	release := make(chan struct{})
	var uas []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uas = append(uas, r.Header.Get("User-Agent"))
		switch r.URL.Path {
		case "/ggml-tiny.bin":
			w.Write([]byte("tiny model"))
		case "/ggml-base.en.bin": // huggingface.co says no: the mirror has it
			w.WriteHeader(502)
		case "/mirror/ggml-base.en.bin", "/mirror/ggml-tiny.en.bin":
			w.Write([]byte("mirror model"))
		case "/ggml-tiny.en.bin": // huggingface.co never answers
			<-r.Context().Done()
		case "/ggml-small.bin":
			w.Header().Set("Content-Length", "8")
			w.Write([]byte("half"))
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			w.Write([]byte("rest"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	old, oldT := modelBases, headersTimeout
	modelBases, headersTimeout = []string{up.URL + "/", up.URL + "/mirror/"}, 300*time.Millisecond
	defer func() { modelBases, headersTimeout = old, oldT }()

	data := t.TempDir()
	dir := filepath.Join(data, "whisper_models")
	s := &Service{DataDir: data, Fetch: &providers.Streamer{}}
	reg := router.New("")
	s.Register(reg)
	do := func(method, target string) (int, map[string]any, error) {
		rec, err := routetest.Do(t, reg, method, target, "")
		if err != nil {
			return 0, nil, err
		}
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m, nil
	}
	if _, _, err := do("GET", "/api/whisper/models"); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("missing dir: %v", err)
	}
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "ggml-base.bin"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	code, m, _ := do("GET", "/api/whisper/models")
	if code != 200 || len(m["downloadedModels"].([]any)) != 1 || m["downloadedModels"].([]any)[0] != "base" || m["modelsDir"] != dir {
		t.Fatalf("list %d %v", code, m)
	}
	if code, m, _ := do("POST", "/api/whisper/models/huge/download"); code != 400 || m["error"] != "Invalid model ID: huge" {
		t.Fatalf("bad id %d %v", code, m)
	}
	if code, m, _ := do("POST", "/api/whisper/models/base/download"); code != 200 || m["message"] != "Model already downloaded" || m["modelPath"] != filepath.Join(dir, "ggml-base.bin") {
		t.Fatalf("existing %d %v", code, m)
	}
	waitGone := func(id string) {
		t.Helper()
		for i := 0; i < 200; i++ {
			_, m, _ := do("GET", "/api/whisper/models")
			if _, busy := m["downloadingModels"].(map[string]any)[id]; !busy {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s still downloading", id)
	}
	if _, m, _ := do("POST", "/api/whisper/models/tiny/download"); m["message"] != "Download started" {
		t.Fatalf("start %v", m)
	}
	waitGone("tiny")
	if b, err := os.ReadFile(filepath.Join(dir, "ggml-tiny.bin")); err != nil || string(b) != "tiny model" {
		t.Fatalf("tiny file %q %v", b, err)
	}
	if uas[0] != "Alma-Desktop-App" {
		t.Fatalf("UA %v", uas)
	}

	// huggingface.co refuses, or sends nothing: the mirror's copy is used.
	for _, id := range []string{"base.en", "tiny.en"} {
		do("POST", "/api/whisper/models/"+id+"/download")
		waitGone(id)
		if b, err := os.ReadFile(filepath.Join(dir, "ggml-"+id+".bin")); err != nil || string(b) != "mirror model" {
			t.Fatalf("%s from the mirror %q %v", id, b, err)
		}
	}

	// Upstream 404 on both hosts: nothing kept, the failure listed until the
	// next start.
	do("POST", "/api/whisper/models/medium/download")
	waitGone("medium")
	if _, m, _ := do("GET", "/api/whisper/models"); m["failedModels"].(map[string]any)["medium"] != "HTTP 404: Not Found" {
		t.Fatalf("failure %v", m["failedModels"])
	}
	if _, err := os.Stat(filepath.Join(dir, "ggml-medium.bin")); err == nil {
		t.Fatal("404 left a model")
	}
	if _, err := os.Stat(filepath.Join(dir, "ggml-medium.bin.tmp")); err == nil {
		t.Fatal("404 left a temp file")
	}

	// In progress: shown, a second start is a no-op, delete aborts it.
	do("POST", "/api/whisper/models/small/download")
	var prog map[string]any
	for i := 0; i < 200; i++ {
		_, m, _ := do("GET", "/api/whisper/models")
		if p, ok := m["downloadingModels"].(map[string]any)["small"].(map[string]any); ok && p["downloadedBytes"] == 4.0 {
			prog = p
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if prog == nil || prog["progress"] != 50.0 || prog["totalBytes"] != 8.0 || prog["eta"] != 0.0 {
		t.Fatalf("progress %v", prog)
	}
	if _, m, _ := do("POST", "/api/whisper/models/small/download"); m["message"] != "Download already in progress" {
		t.Fatalf("again %v", m)
	}
	if code, m, _ := do("DELETE", "/api/whisper/models/small"); code != 404 || m["error"] != "Model not found" {
		t.Fatalf("delete in progress %d %v", code, m)
	}
	if _, m, _ := do("GET", "/api/whisper/models"); len(m["failedModels"].(map[string]any)) != 1 {
		t.Fatalf("a cancelled download is no failure: %v", m["failedModels"])
	}
	if code, _, _ := do("DELETE", "/api/whisper/models/medium"); code != 404 {
		t.Fatal(code)
	}
	if _, m, _ := do("GET", "/api/whisper/models"); len(m["failedModels"].(map[string]any)) != 0 {
		t.Fatalf("delete keeps the failure: %v", m["failedModels"])
	}
	close(release)
	for i := 0; i < 200; i++ {
		if _, err := os.Stat(filepath.Join(dir, "ggml-small.bin.tmp")); err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(dir, "ggml-small.bin.tmp")); err == nil {
		t.Fatal("aborted download left its temp file")
	}
	if _, err := os.Stat(filepath.Join(dir, "ggml-small.bin")); err == nil {
		t.Fatal("aborted download finished")
	}

	// Delete.
	if code, m, _ := do("DELETE", "/api/whisper/models/tiny"); code != 200 || m["message"] != "Model deleted" {
		t.Fatalf("delete %d %v", code, m)
	}
	if code, m, _ := do("DELETE", "/api/whisper/models/..%2Fx"); code != 400 || m["error"] != "Invalid model ID: ../x" {
		t.Fatalf("traversal %d %v", code, m)
	}
	os.Mkdir(filepath.Join(dir, "ggml-d.bin"), 0o755)
	if _, _, err := do("DELETE", "/api/whisper/models/d"); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("dir delete: %v", err)
	}
	if !strings.HasSuffix(dir, "whisper_models") {
		t.Fatal(dir)
	}
}

// G22: Node's constructor makes the models directory; while Node is idle
// the list makes it.
func TestWhisperListIdle(t *testing.T) {
	data := t.TempDir()
	idle := false
	s := &Service{DataDir: data, Idle: func() bool { return idle }}
	reg := router.New("")
	s.Register(reg)
	if _, err := routetest.Do(t, reg, "GET", "/api/whisper/models", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("Node up, missing dir: %v", err)
	}
	idle = true
	rec, err := routetest.Do(t, reg, "GET", "/api/whisper/models", "")
	dir := filepath.Join(data, "whisper_models")
	want := `{"downloadedModels":[],"downloadingModels":{},"failedModels":{},"modelsDir":` + strings.TrimSpace(mustJSON(dir)) + `}`
	if err != nil || rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("idle: %v %d %s", err, rec.Code, rec.Body.String())
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("dir not made: %v", err)
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
