package nodebridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPluginSet(t *testing.T) {
	var p pluginSet
	now := time.Now()
	if p.knownEmpty(now) {
		t.Fatal("unknown is not empty")
	}
	p.note("a", 0, 0, now)
	if !p.knownEmpty(now) {
		t.Fatal("empty at gen 0")
	}
	if p.knownEmpty(now.Add(pluginSetTTL)) {
		t.Fatal("past the TTL Node is asked again")
	}
	p.note("a", 1, 1, now) // a provider registered
	if p.knownEmpty(now) {
		t.Fatal("gen 1 has a provider")
	}
	p.note("a", 0, 0, now) // a late answer from before the change
	if p.knownEmpty(now) {
		t.Fatal("a stale answer must not hide the provider")
	}
	p.note("a", 2, 0, now)
	if !p.knownEmpty(now) {
		t.Fatal("unregistered at gen 2")
	}
	p.note("b", 0, 1, now) // Node restarted with a plugin
	if p.knownEmpty(now) {
		t.Fatal("a new Node process starts over")
	}
}

func TestPluginListSkipsKnownEmpty(t *testing.T) {
	var asks atomic.Int32
	var answer atomic.Value
	answer.Store(`{"data":[],"epoch":"e","gen":0,"count":0}`)
	ns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asks.Add(1)
		_, _ = w.Write([]byte(answer.Load().(string)))
	}))
	defer ns.Close()
	c := New(func() string { return strings.TrimPrefix(ns.URL, "http://") }, "s")
	ctx := context.Background()
	for range 3 {
		if l, err := c.PluginProviders(ctx); err != nil || len(l) != 0 {
			t.Fatal(l, err)
		}
	}
	if asks.Load() != 1 {
		t.Fatalf("asked %d times, want 1", asks.Load())
	}
	// Node says a provider registered: the next list asks.
	answer.Store(`{"data":[{"id":"p"}],"epoch":"e","gen":1,"count":1}`)
	rec := httptest.NewRecorder()
	c.ServePluginSet(rec, httptest.NewRequest("POST", PluginSetPath, strings.NewReader(`{"epoch":"e","gen":1,"count":1}`)))
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	if l, err := c.PluginModels(ctx); err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	if l, _ := c.PluginProviders(ctx); len(l) != 1 || asks.Load() != 3 {
		t.Fatal(l, asks.Load())
	}
	// An answer without the registry state (an older Node) never skips.
	answer.Store(`{"data":[]}`)
	c2 := New(func() string { return strings.TrimPrefix(ns.URL, "http://") }, "s")
	_, _ = c2.PluginProviders(ctx)
	_, _ = c2.PluginProviders(ctx)
	if asks.Load() != 5 {
		t.Fatal(asks.Load())
	}
}
