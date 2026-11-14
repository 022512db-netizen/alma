package localembed

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type fake struct {
	calls []string
	fail  bool
}

func setup(t *testing.T) (*router.Registry, *Service, *fake) {
	t.Helper()
	f := &fake{}
	s := &Service{DataDir: t.TempDir(), Bridge: func(_ context.Context, op, id string) error {
		f.calls = append(f.calls, op+" "+id)
		if f.fail {
			return errors.New("node down")
		}
		return nil
	}}
	r := router.New("")
	s.Register(r)
	return r, s, f
}

func mkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "model.onnx"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestList(t *testing.T) {
	r, s, _ := setup(t)
	mkdir(t, filepath.Join(s.CacheDir(), "Xenova", "bge-small-en-v1.5"))
	mkdir(t, filepath.Join(s.CacheDir(), "models--Xenova--multilingual-e5-small"))
	got := jsonx.MarshalString(routetest.Obj(t, r, "GET", "/api/local-embeddings/models", "", 200))
	want := `{"models":[` +
		`{"id":"all-MiniLM-L6-v2","name":"MiniLM L6 v2","huggingfaceId":"Xenova/all-MiniLM-L6-v2","dimensions":384,"sizeLabel":"~23 MB","description":"Fast and lightweight. Good for general use.","downloaded":false},` +
		`{"id":"bge-small-en-v1.5","name":"BGE Small EN v1.5","huggingfaceId":"Xenova/bge-small-en-v1.5","dimensions":384,"sizeLabel":"~33 MB","description":"High quality English embeddings.","downloaded":true},` +
		`{"id":"multilingual-e5-small","name":"Multilingual E5 Small","huggingfaceId":"Xenova/multilingual-e5-small","dimensions":384,"sizeLabel":"~118 MB","description":"Multilingual support (100+ languages).","downloaded":true},` +
		`{"id":"paraphrase-multilingual-MiniLM-L12-v2","name":"Paraphrase Multilingual MiniLM","huggingfaceId":"Xenova/paraphrase-multilingual-MiniLM-L12-v2","dimensions":384,"sizeLabel":"~118 MB","description":"Good multilingual semantic similarity.","downloaded":false}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestDelete(t *testing.T) {
	r, s, f := setup(t)
	direct := filepath.Join(s.CacheDir(), "Xenova", "bge-small-en-v1.5")
	dashed := filepath.Join(s.CacheDir(), "models--Xenova--bge-small-en-v1.5")
	mkdir(t, direct)
	mkdir(t, dashed)
	for _, id := range []string{"bge-small-en-v1.5", "Xenova%2Fbge-small-en-v1.5"} {
		if got := jsonx.MarshalString(routetest.Obj(t, r, "DELETE", "/api/local-embeddings/models/"+id, "", 200)); got != `{"success":true}` {
			t.Fatalf("%s: %s", id, got)
		}
	}
	for _, d := range []string{direct, dashed} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Fatalf("%s still there: %v", d, err)
		}
	}
	if len(f.calls) != 2 || f.calls[0] != "unload Xenova/bge-small-en-v1.5" || f.calls[1] != f.calls[0] {
		t.Fatalf("calls %v", f.calls)
	}
	// Only curated ids: a raw path never reaches RemoveAll.
	outside := filepath.Join(s.DataDir, "keep")
	mkdir(t, outside)
	for _, id := range []string{"..", "Xenova%2F..%2F..%2Fkeep", "nope"} {
		routetest.Obj(t, r, "DELETE", "/api/local-embeddings/models/"+id, "", 404)
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, "DELETE", "/api/local-embeddings/models/nope%20x", "", 404)); got != `{"error":"Unknown model: nope x"}` {
		t.Fatal(got)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 {
		t.Fatalf("calls %v", f.calls)
	}
	// Node down: nothing is removed, Node gets the request.
	mkdir(t, direct)
	f.fail = true
	if _, err := routetest.Do(t, r, "DELETE", "/api/local-embeddings/models/bge-small-en-v1.5", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("Node down: %v", err)
	}
	if _, err := os.Stat(direct); err != nil {
		t.Fatal(err)
	}
}

func TestDownload(t *testing.T) {
	r, _, f := setup(t)
	for _, b := range []string{`{}`, `{"modelId":""}`, `{"modelId":null}`, `{"modelId":0}`, `{"modelId":false}`} {
		if got := jsonx.MarshalString(routetest.Obj(t, r, "POST", "/api/local-embeddings/download", b, 400)); got != `{"error":"modelId is required"}` {
			t.Fatalf("%s: %s", b, got)
		}
	}
	for _, b := range []string{"", `[]`, `{"modelId":5}`, `{"modelId":{}}`, `{"modelId":true}`, `{"modelId":"\ud800"}`, `{"modelId":`} {
		if _, err := routetest.Do(t, r, "POST", "/api/local-embeddings/download", b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v, want defer", b, err)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("calls %v", f.calls)
	}
	if got := jsonx.MarshalString(routetest.Obj(t, r, "POST", "/api/local-embeddings/download", `{"modelId":"bge-small-en-v1.5"}`, 200)); got != `{"success":true,"message":"Download started"}` {
		t.Fatal(got)
	}
	if len(f.calls) != 1 || f.calls[0] != "download bge-small-en-v1.5" {
		t.Fatalf("calls %v", f.calls)
	}
	f.fail = true
	if _, err := routetest.Do(t, r, "POST", "/api/local-embeddings/download", `{"modelId":"x"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("Node down: %v", err)
	}
}
