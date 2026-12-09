package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// A task moved to Main chat follows the main chat: its Open chat is the
// main chat, not the chat it was first made in (Discord: humorce).
func TestCronOpenThreadFollowsMain(t *testing.T) {
	a := New()
	a.sb.pers.id = "main1"
	a.threads = []api.Thread{{ID: "src"}, {ID: "other"}}
	j := api.CronJob{ID: "j1", ExecutionMode: "main"}
	j.Payload.SourceThreadID = "src"
	if got := a.cronOpenThread(j); got != "main1" {
		t.Fatalf("unassigned main job opens %q, want the main chat", got)
	}
	j.Payload.SourceThreadID = "gone"
	if got := a.cronOpenThread(j); got != "main1" {
		t.Fatalf("unassigned main job whose source chat is gone opens %q", got)
	}
	j.Payload.ThreadID = "other"
	if got := a.cronOpenThread(j); got != "other" {
		t.Fatalf("assigned job opens %q", got)
	}
	j.Payload.ThreadID = "deleted"
	if got := a.cronOpenThread(j); got != "" {
		t.Fatalf("a job whose chat was deleted opens %q", got)
	}
}

// Recent runs is there before the first run, says "Not run yet", and a
// run that starts while the page is open shows at once, its chat
// openable, on the server's cron_state_changed (Discord: humorce).
func TestCronRecentRunsLive(t *testing.T) {
	fxWithLang(t, "en")
	var ran atomic.Bool
	var jobsHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/runs"):
			if ran.Load() {
				w.Write([]byte(`[{"id":"r1","jobId":"j1","startedAt":"` + time.Now().UTC().Format(time.RFC3339) + `","completedAt":null,"result":null,"error":null,"threadId":"cron1"}]`))
				return
			}
			w.Write([]byte(`[]`))
		case r.URL.Path == "/api/cron/jobs":
			jobsHits.Add(1)
			n := "0"
			if ran.Load() {
				n = "1"
			}
			w.Write([]byte(`[{"id":"j1","name":"digest","enabled":true,"scheduleType":"every","schedule":"2h","executionMode":"isolated","runCount":` + n + `,"payload":{}}]`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	a.showSettings("cron", "")
	tt := ui.NewTester(a.SettingsView, 900, 520)
	frames := func() {
		for i := 0; i < 40; i++ {
			time.Sleep(5 * time.Millisecond)
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if err := tt.Click("Recent runs"); err != nil {
		t.Fatalf("no Recent runs before the first run: %v (%q)", err, tt.Texts())
	}
	frames()
	if !tt.HasText("Not run yet") {
		t.Fatalf("the open list should say Not run yet: %q", tt.Texts())
	}
	ran.Store(true)
	before := jobsHits.Load()
	a.handleEvent(api.Event{Type: "cron_state_changed"})
	frames()
	if jobsHits.Load() == before {
		t.Fatal("cron_state_changed did not reload the page")
	}
	if !tt.HasText("Running…") {
		t.Fatalf("the started run is not listed: %q", tt.Texts())
	}
	st := pageState[cronState](&a.sw, "cron")
	if rs := st.runs["j1"]; len(rs) != 1 || rs[0].ThreadID != "cron1" {
		t.Fatalf("runs %+v", rs)
	}
}
