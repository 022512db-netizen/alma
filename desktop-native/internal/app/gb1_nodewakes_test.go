package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// G342: a fake server's wakes become server_node_woke events, each once.
func TestGb1PollWakes(t *testing.T) {
	gb1Sandbox(t)
	var mu sync.Mutex
	run, seq, queries := "r1", 2, []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/api/server/node-wakes" {
			http.NotFound(w, r)
			return
		}
		queries = append(queries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		body := `{"run":"` + run + `","seq":` + map[int]string{2: "2", 3: "3"}[seq] + `,"wakes":[` +
			`{"seq":1,"at":1700000000000,"kind":"boot","reason":"boot: plugins enabled"},` +
			`{"seq":2,"at":1700000060000,"kind":"route","reason":"route personal"}`
		if seq == 3 {
			body += `,{"seq":3,"at":1700000120000,"kind":"proxy","reason":"proxy GET /api/skills/:x"}`
		}
		_, _ = w.Write([]byte(body + `]}`))
	}))
	t.Cleanup(srv.Close)
	c := api.NewClient(srv.URL)
	now := time.UnixMilli(1700000100000)
	var got []map[string]any
	capture := func(event string, props map[string]any) {
		if event != "server_node_woke" {
			t.Errorf("event %q", event)
		}
		got = append(got, props)
	}
	ctx := context.Background()

	if !gb1PollWakes(ctx, c, now, capture) || len(got) != 2 || got[0]["kind"] != "boot" || got[1]["reason"] != "route personal" || got[0]["wakeAgeSec"] != 100 || got[1]["wakeAgeSec"] != 40 {
		t.Fatalf("first: %v", got)
	}
	// The server gives every kept wake again; only seq 3 is new.
	mu.Lock()
	seq = 3
	mu.Unlock()
	if !gb1PollWakes(ctx, c, now, capture) || len(got) != 3 || got[2]["kind"] != "proxy" {
		t.Fatalf("second: %v", got)
	}
	if _, ok := got[2]["wakeAgeSec"]; ok {
		t.Fatalf("a wake after now has an age: %v", got[2])
	}
	if !gb1PollWakes(ctx, c, now, capture) || len(got) != 3 {
		t.Fatalf("third: %v", got)
	}
	// A new server run: its wakes are all new.
	mu.Lock()
	run = "r2"
	mu.Unlock()
	if !gb1PollWakes(ctx, c, now, capture) || len(got) != 6 {
		t.Fatalf("new run: %d", len(got))
	}
	mu.Lock()
	if queries[0] != "" || queries[1] != "after=2&run=r1" || queries[3] != "after=3&run=r1" {
		t.Fatalf("queries %v", queries)
	}
	mu.Unlock()

	// No route (an older server): stop asking.
	old := api.NewClient(srv.URL + "/old")
	if gb1PollWakes(ctx, old, now, capture) {
		t.Fatal("404 kept polling")
	}
	if !gb1PollWakes(ctx, nil, now, capture) {
		t.Fatal("no client yet stopped polling")
	}
}
