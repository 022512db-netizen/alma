package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestArchivePreviewRoute(t *testing.T) {
	cases := []struct {
		host, id string
	}{
		{LocalHostID, "a1"},
		{LocalHostID, "past:claude:11111111-1111-4111-8111-111111111111"},
		{"mac-mini", "a/b c"},
	}
	for _, tc := range cases {
		r := ArchiveRoute(tc.host, tc.id)
		if !IsAgentsPath(r) {
			t.Fatalf("IsAgentsPath(%q) = false", r)
		}
		if _, _, ok := AgentsRoute(r); ok {
			t.Fatalf("AgentsRoute(%q) unexpectedly matched archive preview route", r)
		}
		h, id, ok := ArchivePreviewRoute(r)
		if !ok || h != tc.host || id != tc.id {
			t.Fatalf("ArchivePreviewRoute(%q) = (%q, %q, %v), want (%q, %q, true)", r, h, id, ok, tc.host, tc.id)
		}
	}
	for _, bad := range []string{"/agents", "/agents/local/p1", "/agents/local/archive/", "/agents/local/archive/a/b"} {
		if _, _, ok := ArchivePreviewRoute(bad); ok {
			t.Fatalf("ArchivePreviewRoute(%q) unexpectedly matched", bad)
		}
	}
}

func TestChatBackendArchiveChatAndSubagent(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RequestURI())
		switch r.URL.Path {
		case "/api/herdr/archive/chat":
			switch r.URL.Query().Get("id") {
			case "ok":
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Query().Get("before") == "120" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"session_id": "s1",
						"home":       "/Users/dev",
						"page": map[string]any{
							"start": 0,
							"end":   120,
							"items": []any{
								map[string]any{"id": "u0", "kind": "user", "text": "Earlier question"},
							},
						},
					})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"session_id": "s1",
					"home":       "/Users/dev",
					"settings":   map[string]any{"cwd": "/repo", "gitBranch": "main"},
					"page": map[string]any{
						"start": 120,
						"end":   300,
						"items": []any{
							map[string]any{"id": "u1", "kind": "user", "text": "Review PR"},
							map[string]any{"id": "a1", "kind": "assistant", "text": "LGTM"},
						},
					},
				})
			case "missing":
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "not_found", "message": "no such archived chat"}})
			case "nofile":
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "transcript_not_found", "message": "missing"}})
			case "outdated":
				http.NotFound(w, r)
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "read_failed", "message": "disk boom"}})
			}
		case "/api/herdr/archive/subagent":
			if r.URL.Query().Get("tool") == "t1" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"agent": map[string]any{"type": "Explore", "finished": true},
					"page": map[string]any{
						"start": 0,
						"end":   50,
						"items": []any{
							map[string]any{"id": "sa1", "kind": "assistant", "text": "Done"},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "subagent_not_found"}})
		}
	}))
	defer srv.Close()

	b := NewChatBackend(LocalHostID, srv.URL)
	ctx := context.Background()

	res := b.ArchiveChat(ctx, "ok", -1, 200)
	if res.Phase != "ready" || res.SessionID != "s1" || res.Home != "/Users/dev" || res.Page == nil || len(res.Page.Items) != 2 || res.Page.Start != 120 {
		t.Fatalf("ArchiveChat(ok) = %+v", res)
	}
	if res.Settings == nil || res.Settings.GitBranch != "main" {
		t.Fatalf("settings = %+v", res.Settings)
	}

	older := b.ArchiveChat(ctx, "ok", 120, 200)
	if older.Phase != "ready" || older.Page == nil || older.Page.Start != 0 || len(older.Page.Items) != 1 || older.Page.Items[0].Text != "Earlier question" {
		t.Fatalf("ArchiveChat(older) = %+v", older)
	}

	if r := b.ArchiveChat(ctx, "missing", -1, 60); r.Phase != "unavailable" || r.Code != "not_found" {
		t.Fatalf("missing = %+v", r)
	}
	if r := b.ArchiveChat(ctx, "nofile", -1, 60); r.Phase != "unavailable" || r.Code != "transcript_not_found" {
		t.Fatalf("nofile = %+v", r)
	}
	if r := b.ArchiveChat(ctx, "outdated", -1, 60); r.Phase != "outdated" {
		t.Fatalf("outdated = %+v", r)
	}
	if r := b.ArchiveChat(ctx, "err", -1, 60); r.Phase != "failed" || r.Message != "disk boom" {
		t.Fatalf("err = %+v", r)
	}

	sub := b.ArchiveSubagent(ctx, "ok", "t1", 200)
	if sub.Phase != "ready" || !sub.Done || sub.Type != "Explore" || len(sub.Items) != 1 {
		t.Fatalf("ArchiveSubagent(t1) = %+v", sub)
	}
	subMiss := b.ArchiveSubagent(ctx, "ok", "nope", 200)
	if subMiss.Phase != "missing" || !subMiss.Done {
		t.Fatalf("ArchiveSubagent(nope) = %+v", subMiss)
	}
}
