package herdr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseScheduledSendFromSnapshot(t *testing.T) {
	raw := `{"workspaces":[{"workspace_id":"w1","label":"alma"}],
	"tabs":[{"tab_id":"t1","workspace_id":"w1","number":1}],
	"panes":[
	 {"pane_id":"p1","workspace_id":"w1","tab_id":"t1","agent":"claude","scheduled_send":{"text":"继续","at":1800000000000,"created_at":1799990000000}},
	 {"pane_id":"p2","workspace_id":"w1","tab_id":"t1","agent":"codex"},
	 {"pane_id":"p3","workspace_id":"w1","tab_id":"t1","agent":"codex","scheduled_send":null},
	 {"pane_id":"p4","workspace_id":"w1","tab_id":"t1","agent":"codex","scheduled_send":{"text":"","at":1800000000000}},
	 {"pane_id":"p5","workspace_id":"w1","tab_id":"t1","agent":"codex","scheduled_send":{"text":"x"}}
	]}`
	s := ParseSnapshotJSON([]byte(raw))
	if len(s.Panes) != 5 {
		t.Fatalf("panes: %d", len(s.Panes))
	}
	got := s.Panes[0].ScheduledSend
	if got == nil || got.Text != "继续" || got.At != 1800000000000 || got.CreatedAt != 1799990000000 {
		t.Fatalf("p1: %+v", got)
	}
	if !got.Time().Equal(time.UnixMilli(1800000000000)) {
		t.Fatalf("Time: %v", got.Time())
	}
	for _, p := range s.Panes[1:] {
		if p.ScheduledSend != nil {
			t.Fatalf("%s: want none, got %+v", p.ID, p.ScheduledSend)
		}
	}
	if cp := ChatPaneOf(s, s.Panes[0]); cp.ScheduledSend != got {
		t.Fatalf("ChatPaneOf drops scheduled_send: %+v", cp.ScheduledSend)
	}
}

func TestScheduledSendBody(t *testing.T) {
	at := time.UnixMilli(1800000000000)
	b, err := json.Marshal(ScheduledSendBody("w1:p1", "继续", at))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"at":1800000000000,"pane_id":"w1:p1","text":"继续"}` {
		t.Fatalf("body: %s", b)
	}
}

func TestChatBackendScheduledSend(t *testing.T) {
	type call struct {
		method, pane string
		body         map[string]any
	}
	var calls []call
	cur := map[string]any(nil)
	old := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/herdr/scheduled-send" {
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if old {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		c := call{method: r.Method, pane: r.URL.Query().Get("pane_id")}
		if r.Method == http.MethodPut {
			if r.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("content type %q", r.Header.Get("Content-Type"))
			}
			_ = json.NewDecoder(r.Body).Decode(&c.body)
		}
		calls = append(calls, c)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"result": cur})
		case http.MethodPut:
			if c.body["text"] == "" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "bad_request", "message": "text is required"}})
				return
			}
			cur = map[string]any{"text": c.body["text"], "at": c.body["at"], "created_at": 1}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": cur})
		case http.MethodDelete:
			had := cur != nil
			cur = nil
			_ = json.NewEncoder(w).Encode(map[string]any{"cancelled": had})
		}
	}))
	defer srv.Close()
	b := &ChatBackend{Base: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()

	if s, err := b.ScheduledSend(ctx, "w1:p1"); err != nil || s != nil {
		t.Fatalf("none set: %+v %v", s, err)
	}
	at := time.UnixMilli(1800000000000)
	s, err := b.SetScheduledSend(ctx, "w1:p1", "继续", at)
	if err != nil || s == nil || s.Text != "继续" || s.At != at.UnixMilli() {
		t.Fatalf("set: %+v %v", s, err)
	}
	put := calls[len(calls)-1]
	if put.method != http.MethodPut || put.body["pane_id"] != "w1:p1" || put.body["text"] != "继续" || put.body["at"] != float64(at.UnixMilli()) {
		t.Fatalf("PUT: %+v", put)
	}
	if s, err := b.ScheduledSend(ctx, "w1:p1"); err != nil || s == nil || s.Text != "继续" {
		t.Fatalf("get: %+v %v", s, err)
	}
	if calls[len(calls)-1].pane != "w1:p1" {
		t.Fatalf("GET pane_id: %+v", calls[len(calls)-1])
	}
	if _, err := b.SetScheduledSend(ctx, "w1:p1", "", at); err == nil || err.Error() != "text is required" {
		t.Fatalf("bad request: %v", err)
	}
	if err := b.CancelScheduledSend(ctx, "w1:p1"); err != nil {
		t.Fatal(err)
	}
	if del := calls[len(calls)-1]; del.method != http.MethodDelete || del.pane != "w1:p1" {
		t.Fatalf("DELETE: %+v", del)
	}

	old = true
	if _, err := b.SetScheduledSend(ctx, "w1:p1", "x", at); !errors.Is(err, ErrScheduledSendOld) {
		t.Fatalf("old host: %v", err)
	}
	if err := b.CancelScheduledSend(ctx, "w1:p1"); !errors.Is(err, ErrScheduledSendOld) {
		t.Fatalf("old host cancel: %v", err)
	}
}
