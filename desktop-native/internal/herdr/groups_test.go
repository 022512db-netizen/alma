package herdr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func groupsHost(t *testing.T, keeps bool) (*Store, func(v any), *[]map[string]any, *bool) {
	t.Helper()
	var mu sync.Mutex
	groups := map[string]ThreadGroup{
		"t1": {ID: "grp_mu", Name: "Mu Docs"},
	}
	var puts []map[string]any
	refuse := false
	msgs := make(chan any, 8)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/herdr/info", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"online":true}`)) })
	mux.HandleFunc("/api/herdr/groups", func(w http.ResponseWriter, r *http.Request) {
		if !keeps {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPut {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			puts = append(puts, b)
			if refuse {
				http.Error(w, "no", http.StatusInternalServerError)
				return
			}
			if ren, ok := b["rename"].(map[string]any); ok {
				id, _ := ren["id"].(string)
				name, _ := ren["name"].(string)
				for k, v := range groups {
					if v.ID == id {
						groups[k] = ThreadGroup{ID: id, Name: name}
					}
				}
			} else if dis, ok := b["dissolve"].(string); ok {
				for k, v := range groups {
					if v.ID == dis {
						delete(groups, k)
					}
				}
			} else if tab, ok := b["tab"].(string); ok {
				if b["group"] == nil {
					delete(groups, tab)
				} else if gm, ok := b["group"].(map[string]any); ok {
					groups[tab] = ThreadGroup{ID: gm["id"].(string), Name: gm["name"].(string)}
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"groups": groups})
	})
	mux.HandleFunc("/ws/herdr", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"snapshot","snapshot":{"workspaces":[],"tabs":[],"panes":[]}}`))
		for {
			select {
			case v := <-msgs:
				b, _ := json.Marshal(v)
				_ = c.Write(r.Context(), websocket.MessageText, b)
			case <-r.Context().Done():
				return
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s := NewStore(BackendFor(LocalHostID, srv.URL, ""))
	s.Start()
	t.Cleanup(s.Stop)
	return s, func(v any) { msgs <- v }, &puts, &refuse
}

func waitGroups(t *testing.T, s *Store, want map[string]ThreadGroup) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if reflect.DeepEqual(s.State().Groups, want) {
			return
		}
	}
	t.Fatalf("groups %v, want %v", s.State().Groups, want)
}

func TestStoreGroups(t *testing.T) {
	s, push, _, refuse := groupsHost(t, true)
	waitGroups(t, s, map[string]ThreadGroup{"t1": {ID: "grp_mu", Name: "Mu Docs"}})

	ctx := context.Background()
	if err := s.SetTabGroup(ctx, "t2", &ThreadGroup{ID: "grp_mu", Name: "Mu Docs"}); err != nil {
		t.Fatal(err)
	}
	waitGroups(t, s, map[string]ThreadGroup{
		"t1": {ID: "grp_mu", Name: "Mu Docs"},
		"t2": {ID: "grp_mu", Name: "Mu Docs"},
	})

	if err := s.RenameGroup(ctx, "grp_mu", "Mu Suite"); err != nil {
		t.Fatal(err)
	}
	waitGroups(t, s, map[string]ThreadGroup{
		"t1": {ID: "grp_mu", Name: "Mu Suite"},
		"t2": {ID: "grp_mu", Name: "Mu Suite"},
	})

	// Socket update from another client.
	push(map[string]any{
		"type": "groups",
		"groups": map[string]any{
			"t1": map[string]any{"id": "grp_mu", "name": "Mu Suite"},
			"t3": map[string]any{"id": "grp_api", "name": "API"},
		},
	})
	waitGroups(t, s, map[string]ThreadGroup{
		"t1": {ID: "grp_mu", Name: "Mu Suite"},
		"t3": {ID: "grp_api", Name: "API"},
	})

	// Refused PUT reloads the server's authoritative state (t1 + t2).
	*refuse = true
	if err := s.DissolveGroup(ctx, "grp_mu"); err == nil {
		t.Fatal("expected error from refused PUT")
	}
	waitGroups(t, s, map[string]ThreadGroup{
		"t1": {ID: "grp_mu", Name: "Mu Suite"},
		"t2": {ID: "grp_mu", Name: "Mu Suite"},
	})
}

func TestStoreGroupsOlderHost(t *testing.T) {
	s, _, _, _ := groupsHost(t, false)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !s.State().Live; time.Sleep(20 * time.Millisecond) {
	}
	time.Sleep(150 * time.Millisecond)
	if st := s.State(); !st.Live || st.Groups != nil {
		t.Fatalf("live %v groups %v", st.Live, st.Groups)
	}
}
