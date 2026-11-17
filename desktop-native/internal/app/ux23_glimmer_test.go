package app

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// glimmering is whether thread id's title is in its thinking glimmer.
func glimmering(id string) bool {
	s := m1Titles[id]
	return s != nil && s.gen
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The glimmer (T3Code #29383) starts on the click, before the server has
// said title_generating, and stops on every way out.
func TestUx23GlimmerLifecycle(t *testing.T) {
	var status atomic.Int32
	release := make(chan struct{}, 8)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
		w.Header().Set("Content-Type", "application/json")
		st := int(status.Load())
		w.WriteHeader(st)
		if st == http.StatusOK {
			w.Write([]byte(`{"id":"t1","title":"Hello"}`))
			return
		}
		w.Write([]byte(`{"error":"nope"}`))
	}))
	defer srv.Close()
	defer close(release)
	settle := ux23SettleAfter
	ux23SettleAfter = 50 * time.Millisecond
	defer func() { ux23SettleAfter = settle }()

	t.Run("failure stops it, with a toast", func(t *testing.T) {
		a, _ := liveApp()
		a.client = api.NewClient(srv.URL)
		a.state("t1").data.Messages = []api.Message{{ID: "m1"}}
		delete(m1Titles, "t1")
		status.Store(http.StatusBadGateway)
		a.ux23RegenTitle("t1")
		if !glimmering("t1") {
			t.Fatal("no glimmer while the request is out")
		}
		release <- struct{}{}
		waitFor(t, "the toast", func() bool { return len(a.toasts) > 0 })
		if glimmering("t1") {
			t.Fatal("the glimmer outlived the failure")
		}
	})

	t.Run("a 409 leaves it to the generation in flight", func(t *testing.T) {
		a, _ := liveApp()
		a.client = api.NewClient(srv.URL)
		a.state("t1").data.Messages = []api.Message{{ID: "m1"}}
		delete(m1Titles, "t1")
		a.handleEvent(ev("title_generating", map[string]any{"id": "t1", "isGeneratingTitle": true}))
		status.Store(http.StatusConflict)
		a.ux23RegenTitle("t1")
		release <- struct{}{}
		waitFor(t, "the toast", func() bool { return len(a.toasts) > 0 })
		if !glimmering("t1") {
			t.Fatal("a refused duplicate stopped the generation's glimmer")
		}
		a.handleEvent(ev("title_generating", map[string]any{"id": "t1", "isGeneratingTitle": false}))
		if glimmering("t1") {
			t.Fatal("title_generating false left it on")
		}
	})

	t.Run("title_generated stops it and types the title in", func(t *testing.T) {
		a, _ := liveApp()
		a.client = api.NewClient(srv.URL)
		a.state("t1").data.Messages = []api.Message{{ID: "m1"}}
		delete(m1Titles, "t1")
		status.Store(http.StatusOK)
		a.ux23RegenTitle("t1")
		a.handleEvent(ev("title_generating", map[string]any{"id": "t1", "isGeneratingTitle": true}))
		a.handleEvent(ev("title_generated", map[string]any{"id": "t1", "title": "Renamed"}))
		if glimmering("t1") || !m1Titles["t1"].hasNew {
			t.Fatalf("after title_generated: %+v", m1Titles["t1"])
		}
		release <- struct{}{}
		time.Sleep(4 * ux23SettleAfter)
		if s := m1Titles["t1"]; s == nil || !s.hasNew {
			t.Fatal("the settle timer dropped the typewriter's new title")
		}
	})

	t.Run("a reply whose event was lost settles", func(t *testing.T) {
		a, _ := liveApp()
		a.client = api.NewClient(srv.URL)
		a.state("t1").data.Messages = []api.Message{{ID: "m1"}}
		delete(m1Titles, "t1")
		status.Store(http.StatusOK)
		a.ux23RegenTitle("t1")
		release <- struct{}{}
		waitFor(t, "the settle", func() bool { return !glimmering("t1") })
	})

	// Auto-titling glimmers from the server's events alone.
	t.Run("auto-title", func(t *testing.T) {
		a, _ := liveApp()
		delete(m1Titles, "t1")
		a.handleEvent(ev("title_generating", map[string]any{"id": "t1", "isGeneratingTitle": true}))
		if !glimmering("t1") {
			t.Fatal("no glimmer for an auto title")
		}
		a.handleEvent(ev("title_generating", map[string]any{"id": "t1", "isGeneratingTitle": false}))
		if glimmering("t1") {
			t.Fatal("a failed auto title kept glimmering")
		}
	})
	delete(m1Titles, "t1")
}
