package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestPromptsDragReorders drags Settings › Prompts' first card by its
// grip below the last and lets go: the drag ends there, the card takes
// the last place and the server gets the new order (Discord: humorce,
// the card followed the pointer until Escape and never dropped).
func TestPromptsDragReorders(t *testing.T) {
	var mu sync.Mutex
	var order []string
	sh := newSettingsHarnessWith(t, "prompts", 700, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/prompts/reorder":
			var body struct {
				OrderedIDs []string `json:"orderedIds"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			order = body.OrderedIDs
			mu.Unlock()
			w.Write([]byte(`{}`))
			return true
		case strings.HasPrefix(r.URL.Path, "/api/prompts"):
			byID := map[string]api.Prompt{
				"p1": {ID: "p1", Name: "alpha", Content: "first prompt"},
				"p2": {ID: "p2", Name: "beta", Content: "second prompt, a longer one that wraps onto another line of the card in this window and keeps going for a while longer still"},
				"p3": {ID: "p3", Name: "gamma", Content: "third prompt"},
			}
			mu.Lock()
			ids := order
			mu.Unlock()
			if ids == nil {
				ids = []string{"p1", "p2", "p3"}
			}
			var list []api.Prompt
			for i, id := range ids {
				p := byID[id]
				p.SortOrder = i
				list = append(list, p)
			}
			_ = json.NewEncoder(w).Encode(list)
			return true
		}
		return false
	})
	sh.frames(40)
	st := pageState[promptsState](&sh.a.sw, "prompts")
	for i := 0; i < 200 && len(st.local) < 3; i++ {
		sh.frames(1)
	}
	if len(st.local) != 3 {
		t.Fatalf("prompts not loaded: %d", len(st.local))
	}
	a, ok := sh.tt.Find("alpha")
	if !ok {
		t.Fatalf("alpha not drawn; texts %q", sh.tt.Texts())
	}
	g, ok := sh.tt.Find("gamma")
	if !ok {
		t.Fatalf("gamma not drawn")
	}
	fx, fy := a.X+18, a.Y+20 // the grip, the card's left (Find gives the card: its Label)
	tx, ty := fx, g.Y+g.H-6
	sh.tt.Move(fx, fy)
	sh.frames(1)
	sh.tt.Press(fx, fy)
	sh.frames(1)
	const n = 16
	for i := 1; i <= n; i++ {
		k := float32(i) / n
		sh.tt.Move(fx, fy+(ty-fy)*k)
		sh.frames(2)
	}
	sh.frames(10)
	// Held still, the rows stay put: no swapping back and forth.
	var ys []float32
	for i := 0; i < 6; i++ {
		sh.frames(1)
		r, _ := sh.tt.Find("gamma")
		ys = append(ys, r.Y)
	}
	for _, y := range ys[1:] {
		if y != ys[0] {
			t.Errorf("rows move with the pointer held still: gamma at %v", ys)
			break
		}
	}
	if st.dragID != "p1" {
		t.Fatalf("not dragging p1 from (%.0f,%.0f), alpha %+v: dragID %q", fx, fy, a, st.dragID)
	}
	sh.tt.Release(tx, ty)
	sh.frames(20)
	if st.dragID != "" {
		t.Fatalf("the drag did not end on release: dragID %q", st.dragID)
	}
	ids := promptIDs(st.local)
	if strings.Join(ids, ",") != "p2,p3,p1" {
		t.Errorf("order after the drop %v, want p2,p3,p1", ids)
	}
	for i := 0; i < 200; i++ {
		mu.Lock()
		got := strings.Join(order, ",")
		mu.Unlock()
		if got != "" {
			if got != "p2,p3,p1" {
				t.Errorf("server got order %s", got)
			}
			return
		}
		sh.frames(1)
	}
	t.Errorf("the server never got the new order")
}

func promptIDs(list []api.Prompt) []string {
	var ids []string
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	return ids
}
