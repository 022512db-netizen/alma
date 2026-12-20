package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestGoalLoopPollQuiet: the goal/loop indicator's poll redraws only when
// the answer changed, and arms its next fetch off the build, once.
func TestGoalLoopPollQuiet(t *testing.T) {
	goal := `{"goal":{"condition":"ship it","setAt":1}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/threads/t0/goal":
			w.Write([]byte(goal))
		default:
			w.Write([]byte(`{"loop":null}`))
		}
	}))
	defer srv.Close()
	a := New()
	defer a.Close()
	a.client = api.NewClient(srv.URL)
	a.current = "t0"
	quiet := make(chan func(), 16)
	redraws := 0
	a.postQuiet = func(fn func()) { quiet <- fn }
	a.post = func(fn func()) { redraws++; fn() }
	fetch := func() {
		t.Helper()
		a.cvIndFetchGL("t0", true)
		select {
		case fn := <-quiet:
			fn()
		case <-time.After(5 * time.Second):
			t.Fatal("no answer")
		}
	}
	fetch()
	st := a.cvIndThread("t0")
	if redraws != 1 || st.goal == nil || st.goal.Condition != "ship it" {
		t.Fatalf("first answer: redraws %d, goal %+v", redraws, st.goal)
	}
	if !st.glArmed {
		t.Fatal("the next poll is not armed")
	}
	fetch()
	if redraws != 1 {
		t.Fatalf("the same answer redrew: %d", redraws)
	}
	goal = `{"goal":{"condition":"ship it","setAt":1,"pausedAt":5}}`
	fetch()
	if redraws != 2 || st.goal.PausedAt != 5 {
		t.Fatalf("a changed answer: redraws %d, goal %+v", redraws, st.goal)
	}
}
