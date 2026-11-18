package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The composer's skill pickers list the thread's project skills
// (<ws>/.claude/skills, .agents/skills, .alma/skills): the skills are read
// with the project's path, and read again when the composer moves to a
// thread in another project (X: "Alma 只扫描全局的 skill").
func TestCmpSkillsReadWithProjectPath(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/skills" {
			ws := r.URL.Query().Get("workspacePath")
			mu.Lock()
			asked = append(asked, ws)
			mu.Unlock()
			name := "global-only"
			if ws != "" {
				name = "deploy"
			}
			json.NewEncoder(w).Encode(map[string]any{"skills": []map[string]any{{"id": name, "name": name, "enabled": true}}})
			return
		}
		w.Write([]byte("[]"))
	}))
	defer srv.Close()

	a, ts := liveApp()
	a.client = api.NewClient(srv.URL)
	var posted []func()
	var pmu sync.Mutex
	a.post = func(f func()) { pmu.Lock(); posted = append(posted, f); pmu.Unlock() }
	drain := func() {
		deadline := time.Now().Add(5 * time.Second)
		for a.cmp.listsLoading && time.Now().Before(deadline) {
			pmu.Lock()
			fs := posted
			posted = nil
			pmu.Unlock()
			for _, f := range fs {
				f()
			}
			time.Sleep(5 * time.Millisecond)
		}
		if a.cmp.listsLoading {
			t.Fatal("lists never loaded")
		}
	}
	w1, w2 := "w1", "w2"
	a.sb.workspaces = []api.Workspace{{ID: w1, Path: "/proj/one"}, {ID: w2, Path: "/proj/two"}}
	ts.data.Thread.WorkspaceID = &w1
	a.threads[0].WorkspaceID = &w1

	a.cmpLoadLists()
	drain()
	if len(a.cmp.skillList) != 1 || a.cmp.skillList[0].Name != "deploy" {
		t.Fatalf("skills = %+v, want the project's", a.cmp.skillList)
	}
	// within the 5s dedupe, the same project is not read again…
	a.cmpLoadLists()
	if a.cmp.listsLoading {
		t.Fatal("re-read the same project inside the dedupe window")
	}
	// …but another project is
	ts.data.Thread.WorkspaceID = &w2
	a.threads[0].WorkspaceID = &w2
	a.cmpLoadLists()
	drain()
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(asked, ",") != "/proj/one,/proj/two" {
		t.Fatalf("workspacePath asked = %q", asked)
	}
}
