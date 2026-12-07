package nodebridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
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

// G1: Go's own enabled-plugin set answers "empty" without asking Node,
// unless Node last said it holds a provider.
func TestGoPluginSetSkipsNode(t *testing.T) {
	var asks atomic.Int32
	ns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asks.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"id":"p"}],"epoch":"e","gen":1,"count":1}`))
	}))
	defer ns.Close()
	var noProviders atomic.Bool
	noProviders.Store(true)
	c := New(func() string { return strings.TrimPrefix(ns.URL, "http://") }, "s")
	c.GoPluginSet = func(context.Context) bool { return noProviders.Load() }
	ctx := context.Background()
	if !c.PluginProvidersEmpty(ctx) {
		t.Fatal("not empty")
	}
	for range 3 {
		if l, err := c.PluginProviders(ctx); err != nil || len(l) != 0 {
			t.Fatal(l, err)
		}
		if l, err := c.ImagePluginModels(ctx); err != nil || len(l) != 0 {
			t.Fatal(l, err)
		}
	}
	if asks.Load() != 0 {
		t.Fatalf("asked Node %d times", asks.Load())
	}
	// A plugin that may register one: Node is asked.
	noProviders.Store(false)
	if l, _ := c.PluginProviders(ctx); len(l) != 1 || asks.Load() != 1 {
		t.Fatal(l, asks.Load())
	}
	// Node holds a provider though Go's set rules it out: Node wins.
	noProviders.Store(true)
	if c.PluginProvidersEmpty(ctx) {
		t.Fatal("Node said it holds a provider")
	}
	// Node unregistered it.
	rec := httptest.NewRecorder()
	c.ServePluginSet(rec, httptest.NewRequest("POST", PluginSetPath, strings.NewReader(`{"epoch":"e","gen":2,"count":0}`)))
	n := asks.Load()
	if !c.PluginProvidersEmpty(ctx) || asks.Load() != n {
		t.Fatal("unregistered at gen 2")
	}
}

type memListCache struct {
	lists  map[string][]any
	counts map[string]int
	puts   int
}

func (m *memListCache) Get(_ context.Context, path string) ([]any, int, bool) {
	l, ok := m.lists[path]
	return l, m.counts[path], ok
}

func (m *memListCache) Put(_ context.Context, path string, list []any, count int) {
	m.puts++
	m.lists[path] = list
	m.counts[path] = count
}

// G46: an idle Node's plugin lists come from what a settled Node answered;
// an unsettled answer is not kept.
func TestPluginListCache(t *testing.T) {
	var asks atomic.Int32
	var answer atomic.Value
	answer.Store(`{"data":[{"id":"p"}],"epoch":"e","gen":1,"count":1}`)
	ns := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asks.Add(1)
		_, _ = w.Write([]byte(answer.Load().(string)))
	}))
	defer ns.Close()
	c := New(func() string { return strings.TrimPrefix(ns.URL, "http://") }, "s")
	m := &memListCache{lists: map[string][]any{}, counts: map[string]int{}}
	c.PluginCache = m
	var idle atomic.Bool
	c.Idle = idle.Load
	ctx := context.Background()

	if _, _ = c.PluginProviders(ctx); m.puts != 0 {
		t.Fatal("an unsettled answer kept")
	}
	answer.Store(`{"data":[{"id":"p"}],"epoch":"e","gen":1,"count":1,"settled":true}`)
	l, err := c.PluginProviders(ctx)
	if err != nil || len(l) != 1 || m.puts != 1 || m.counts["/__alma_go/plugin-providers"] != 1 {
		t.Fatal(l, err, m.puts, m.counts)
	}
	l[0].(*jsonx.Object).Set("id", "changed") // the caller's copy
	if _, err := c.ImagePluginModels(ctx); err != nil || m.puts != 2 {
		t.Fatal(err, m.puts)
	}

	idle.Store(true)
	n := asks.Load()
	if l, err := c.PluginProviders(ctx); err != nil || len(l) != 1 || l[0].(*jsonx.Object).Val("id") != "p" {
		t.Fatal(l, err)
	}
	if c.PluginProvidersEmpty(ctx) {
		t.Fatal("empty with a kept provider")
	}
	if _, err := c.ImagePluginModels(ctx); err != nil {
		t.Fatal(err)
	}
	if asks.Load() != n {
		t.Fatalf("an idle Node asked %d times", asks.Load()-n)
	}
	m.counts["/__alma_go/plugin-providers"] = 0
	if !c.PluginProvidersEmpty(ctx) {
		t.Fatal("a kept empty registry")
	}
}
