package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// With a side chat of another project (or none) open beside the main
// thread, the Tools & Skills card flickered without end (Discord: Sen):
// both composers kept one skills list, each asking for its own project's,
// so every answer sent the other off to fetch again and the open card's
// list changed each time. Each project's skills are kept apart now.
func TestUx34SideChatLeavesTheSkillsCardStill(t *testing.T) {
	ux34Sides = map[string]*ux34Side{"side": {Parent: "t1", Base: 0}}
	defer func() { ux34Sides = nil }()
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/skills" {
			w.Write([]byte("[]"))
			return
		}
		ws := r.URL.Query().Get("workspacePath")
		mu.Lock()
		asked[ws]++
		mu.Unlock()
		name := "everywhere"
		if ws != "" {
			name = "deploy-main"
		}
		json.NewEncoder(w).Encode(map[string]any{"skills": []map[string]any{{"id": name, "name": name, "source": "personal", "enabled": true}}})
	}))
	defer srv.Close()

	a, ts := liveApp()
	a.client = api.NewClient(srv.URL)
	var pmu sync.Mutex
	var posted []func()
	a.post = func(f func()) { pmu.Lock(); posted = append(posted, f); pmu.Unlock() }
	w1 := "w1"
	a.sb.workspaces = []api.Workspace{{ID: w1, Path: "/proj/one"}}
	ts.data.Thread.WorkspaceID = &w1
	a.threads[0].WorkspaceID = &w1
	a.cmp.models = []api.CmpModel{{ProviderID: "c", ProviderName: "Mine", ProviderType: "custom", ID: "m", Name: "M",
		Capabilities: api.CmpCaps{FunctionCalling: true}}}
	side := api.Thread{ID: "side", Title: "Side chat · Hello", UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	a.threads = append(a.threads, side)
	m := mustMsg("s-u1", "user", "Can I cache the list?", 0)
	m.ThreadID = "side"
	a.state("side").data = &api.ThreadWithMessages{Thread: side, Messages: []api.Message{m}}
	a.state("t1").data.Model, a.state("side").data.Model = "c:m", "c:m"

	tt := ui.NewTester(a.View, 1400, 820)
	frames := func(n int, each func()) {
		for range n {
			pmu.Lock()
			fs := posted
			posted = nil
			pmu.Unlock()
			for _, f := range fs {
				f()
			}
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
			if each != nil {
				each()
			}
			time.Sleep(2 * time.Millisecond) // the requests are real ones
		}
	}
	frames(3, nil)
	a.ux34SetActiveSide("t1", "side")
	a.artOpen(artTabSideChat)
	a.cmpSetSkills("t1", cmpSel{ids: []string{"deploy-main"}})
	a.cmpSetSkills("side", cmpSel{ids: []string{"everywhere"}})
	a.cmp.capsTab = "skills"
	frames(60, nil)
	hits := tt.FindAll("Tools & Skills")
	if len(hits) != 2 {
		t.Fatalf("want a Tools & Skills button in each composer, got %d: %q", len(hits), tt.Texts())
	}
	main := hits[0]
	if hits[1].X < main.X {
		main = hits[1]
	}
	tt.Move(main.X+main.W/2, main.Y+main.H/2)
	frames(40, nil)
	mu.Lock()
	before := asked["/proj/one"] + asked[""]
	mu.Unlock()
	n := 0
	frames(150, func() {
		n++
		if !a.cmp.capsP.open || a.cmp.capsP.owner != "t1" {
			t.Fatalf("frame %d: the card closed under a resting pointer (open %v, owner %q)", n, a.cmp.capsP.open, a.cmp.capsP.owner)
		}
		if !tt.HasText("deploy-main") || tt.HasText("everywhere") {
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("frame %d: the main thread's card lists the side chat's skills (its own: %v, the side chat's: %v; asked %v)",
				n, tt.HasText("deploy-main"), tt.HasText("everywhere"), asked)
		}
	})
	mu.Lock()
	defer mu.Unlock()
	if got := asked["/proj/one"] + asked[""] - before; got > 2 {
		t.Fatalf("the two composers fetched the skills %d times in 150 frames", got)
	}
}

// A side chat not sent yet lists its thread's project skills.
func TestUx34DraftSideChatReadsItsThreadsProject(t *testing.T) {
	a, ts := liveApp()
	w1 := "w1"
	a.sb.workspaces = []api.Workspace{{ID: w1, Path: "/proj/one"}}
	ts.data.Thread.WorkspaceID = &w1
	a.threads[0].WorkspaceID = &w1
	a.current = ux34DraftKey("t1")
	if got := a.cmpSkillsWorkspacePath(); got != "/proj/one" {
		t.Fatalf("project of a draft side chat = %q", got)
	}
}
