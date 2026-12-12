package localembed

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// fakeHF stands in for huggingface.co: the tiny test model's files.
type fakeHF struct {
	mu       sync.Mutex
	files    map[string][]byte
	status   int // non-zero: every file answers this
	stall    bool
	unported bool
	urls     []string
}

func newFakeHF(t *testing.T) *fakeHF {
	t.Helper()
	src := filepath.Join("..", "embedrun", "testdata")
	f := &fakeHF{files: map[string][]byte{"config.json": []byte(`{"model_type":"bert"}`)}}
	for from, to := range map[string]string{
		"tiny.onnx":                     embedrunModelFile,
		"tinytok/tokenizer.json":        "tokenizer.json",
		"tinytok/tokenizer_config.json": "tokenizer_config.json",
	} {
		b, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(from)))
		if err != nil {
			t.Fatal(err)
		}
		f.files[to] = b
	}
	return f
}

func (f *fakeHF) Preflight(context.Context, bool, providers.StreamRequest) error {
	if f.unported {
		return errors.New("unported")
	}
	return nil
}

func (f *fakeHF) Net(ctx context.Context, req providers.StreamRequest) (*providers.StreamResponse, error) {
	f.mu.Lock()
	f.urls = append(f.urls, req.URL)
	f.mu.Unlock()
	if f.status != 0 {
		return &providers.StreamResponse{Status: f.status, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	_, file, _ := strings.Cut(req.URL, "/resolve/main/")
	b := f.files[file]
	h := http.Header{"Content-Length": {strconv.Itoa(len(b))}}
	if f.stall && file == embedrunModelFile {
		pr, pw := io.Pipe()
		go func() { pw.Write(b[:10]) }() // then nothing
		context.AfterFunc(ctx, func() { pw.CloseWithError(ctx.Err()) })
		return &providers.StreamResponse{Status: 200, Header: h, Body: pr}, nil
	}
	return &providers.StreamResponse{Status: 200, Header: h, Body: io.NopCloser(bytes.NewReader(b))}, nil
}

type sent struct {
	mu   sync.Mutex
	list []string
}

func (s *sent) add(o *jsonx.Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, jsonx.MarshalString(o))
}

func (s *sent) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.list...)
}

func g461Runner(t *testing.T, f *fakeHF, idle bool) (*Runner, *sent) {
	t.Helper()
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "")
	old := modelHost
	modelHost = "https://example.invalid/"
	t.Cleanup(func() { modelHost = old })
	s := &sent{}
	r := &Runner{CacheDir: t.TempDir(), Fetch: f, NodeIdle: func() bool { return idle }, Broadcast: s.add,
		After: func(time.Duration, func()) {}}
	return r, s
}

func TestG461DownloadThenRun(t *testing.T) {
	f := newFakeHF(t)
	r, s := g461Runner(t, f, true)
	v, err := r.Embed(context.Background(), "multilingual-e5-small", "hello")
	if err != nil || len(v) == 0 {
		t.Fatal(v, err)
	}
	var want []string
	for _, file := range modelFiles {
		want = append(want, "https://example.invalid/"+e5+"/resolve/main/"+file)
		b, err := os.ReadFile(filepath.Join(r.CacheDir, filepath.FromSlash(e5), filepath.FromSlash(file)))
		if err != nil || !bytes.Equal(b, f.files[file]) {
			t.Fatal(file, err)
		}
	}
	if strings.Join(f.urls, " ") != strings.Join(want, " ") {
		t.Fatal(f.urls)
	}
	leftovers, _ := filepath.Glob(filepath.Join(r.CacheDir, "*", "*", "*.download"))
	if len(leftovers) > 0 {
		t.Fatal(leftovers)
	}
	total := 0
	for _, b := range f.files {
		total += len(b)
	}
	list := s.all()
	if len(list) < 3 || list[0] != `{"status":"downloading","modelId":"`+e5+`","progress":0}` {
		t.Fatal(list)
	}
	n := strconv.Itoa(total)
	ready := `{"status":"ready","modelId":"` + e5 + `","progress":100,"file":"onnx/model_quantized.onnx","loadedBytes":` + n + `,"totalBytes":` + n + `}`
	if list[len(list)-1] != ready || !strings.HasPrefix(list[len(list)-2], `{"status":"loading",`) {
		t.Fatal(list)
	}
	if o, ok := r.Progress(); !ok || jsonx.MarshalString(o) != ready {
		t.Fatal(o, ok)
	}
	// Downloaded: the next run fetches nothing.
	f.urls = nil
	if _, err := r.Embed(context.Background(), e5, "again"); err != nil || len(f.urls) != 0 {
		t.Fatal(err, f.urls)
	}
}

func TestG461LeftToNode(t *testing.T) {
	f := newFakeHF(t)
	r, _ := g461Runner(t, f, false)
	_, err := r.Embed(context.Background(), e5, "hello")
	if !errors.Is(err, ErrNode) || httpx.DeferWhy(err) != "local model not downloaded" || len(f.urls) != 0 {
		t.Fatal("Node up: Node downloads", err, f.urls)
	}
	if _, ok := r.Progress(); ok {
		t.Fatal("no state of Go's")
	}
	r.NodeIdle = func() bool { return true }
	f.unported = true
	if _, err := r.Embed(context.Background(), e5, "hello"); httpx.DeferWhy(err) != "local model download not Go's" || len(f.urls) != 0 {
		t.Fatal(err)
	}
	f.unported = false
	if _, err := r.Embed(context.Background(), "Xenova/bge-small-en-v1.5", "hello"); httpx.DeferWhy(err) != "local model not run in Go" {
		t.Fatal(err)
	}
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "1")
	if _, err := r.Embed(context.Background(), e5, "hello"); !errors.Is(err, ErrNode) || len(f.urls) != 0 {
		t.Fatal(err)
	}
}

func TestG461DownloadFails(t *testing.T) {
	f := newFakeHF(t)
	f.status = 404
	r, s := g461Runner(t, f, true)
	_, err := r.Embed(context.Background(), e5, "hello")
	msg := `Could not locate file: "https://example.invalid/` + e5 + `/resolve/main/config.json".`
	if err == nil || errors.Is(err, ErrNode) || err.Error() != msg {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.CacheDir, filepath.FromSlash(e5), "config.json")); err == nil {
		t.Fatal("a failed file was kept")
	}
	o, ok := r.Progress()
	want := `{"status":"error","modelId":"` + e5 + `","progress":0,"error":` + jsonx.MarshalString(msg) + `}`
	if !ok || jsonx.MarshalString(o) != want {
		t.Fatal(o)
	}
	if l := s.all(); l[len(l)-1] != want {
		t.Fatal(l)
	}
	if fileError(418, "u").Error() != `Error (418) occurred while trying to load file: "u".` {
		t.Fatal(fileError(418, "u"))
	}
}

func TestG461Stall(t *testing.T) {
	old := stallTimeout
	stallTimeout = 50 * time.Millisecond
	t.Cleanup(func() { stallTimeout = old })
	f := newFakeHF(t)
	f.stall = true
	r, _ := g461Runner(t, f, true)
	if _, err := r.Embed(context.Background(), e5, "hello"); !errors.Is(err, errStalled) {
		t.Fatal(err)
	}
	dir := filepath.Join(r.CacheDir, filepath.FromSlash(e5))
	if _, err := os.Stat(filepath.Join(dir, "tokenizer.json")); err != nil {
		t.Fatal("the files before it stay", err)
	}
	if r.hasModelFile(e5) {
		t.Fatal("a stalled model file was kept")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "onnx", "*.download")); len(left) > 0 {
		t.Fatal(left)
	}
	// The next try fetches only the model file.
	f.stall, f.urls = false, nil
	if _, err := r.Embed(context.Background(), e5, "hello"); err != nil || len(f.urls) != 1 {
		t.Fatal(err, f.urls)
	}
}

func TestG461DownloadRoute(t *testing.T) {
	f := newFakeHF(t)
	run, _ := g461Runner(t, f, true)
	var calls []string
	svc := &Service{DataDir: filepath.Dir(run.CacheDir), Runner: run, Bridge: func(_ context.Context, op, id string) error {
		calls = append(calls, op+" "+id)
		return nil
	}}
	run.CacheDir = svc.CacheDir()
	r := router.New("")
	svc.Register(r)
	got := jsonx.MarshalString(routetest.Obj(t, r, "POST", "/api/local-embeddings/download", `{"modelId":"multilingual-e5-small"}`, 200))
	if got != `{"success":true,"message":"Download started"}` || len(calls) != 0 {
		t.Fatal(got, calls)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		o, _ := run.Progress()
		if o != nil && (o.Val("status") == "ready" || o.Val("status") == "error") {
			if o.Val("status") != "ready" || !run.Loaded(e5) {
				t.Fatal(jsonx.MarshalString(o))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// BGE is Node's to download.
	routetest.Obj(t, r, "POST", "/api/local-embeddings/download", `{"modelId":"bge-small-en-v1.5"}`, 200)
	if strings.Join(calls, ",") != "download bge-small-en-v1.5" {
		t.Fatal(calls)
	}
	// Deleting the model leaves the state idle, the other fields kept.
	routetest.Obj(t, r, "DELETE", "/api/local-embeddings/models/multilingual-e5-small", "", 200)
	if o, _ := run.Progress(); o == nil || !strings.HasPrefix(jsonx.MarshalString(o), `{"status":"idle","modelId":null,"progress":0,"file":`) {
		t.Fatal(o)
	}
}
