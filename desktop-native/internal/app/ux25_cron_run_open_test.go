package app

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A run in Settings → Scheduled tasks → Recent runs opens the "⏰ Cron"
// conversation it ran in, and that shows what the run did: its prompt,
// its thinking and tool calls, its answer (Discord: WuSix — the chat
// opened, but no details of the run).
func TestCronRunOpensItsConversation(t *testing.T) {
	started := time.Now().Add(-20 * time.Minute).UTC().Format(time.RFC3339)
	done := time.Now().Add(-19 * time.Minute).UTC().Format(time.RFC3339)
	sh := newSettingsHarnessWith(t, "cron", 900, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/api/cron/jobs":
			w.Write([]byte(`[{"id":"j1","name":"Check in","scheduleType":"cron","schedule":"47 9 * * *","executionMode":"main","enabled":true,
				"runCount":3,"lastRunAt":"` + done + `","payload":{"systemEvent":"Check in on the user","threadId":"main1"}}]`))
			return true
		case "/api/cron/jobs/j1/runs":
			w.Write([]byte(`[{"id":"r1","jobId":"j1","startedAt":"` + started + `","completedAt":"` + done + `",
				"result":"Two mails need a reply","error":"[Delivery Success]","threadId":"side1"}]`))
			return true
		case "/api/threads/side1":
			w.Write([]byte(`{"id":"side1","title":"⏰ Cron: Check in","metadata":{"isCron":true,"cronFor":"main1",
				"activePath":["side1--u","side1--a"]},"messages":[
				{"id":"side1--u","threadId":"side1","message":{"id":"side1--u","role":"user","parts":[{"type":"text","text":"Check in on the user"}]}},
				{"id":"side1--a","threadId":"side1","message":{"id":"side1--a","role":"assistant","parts":[
					{"type":"step-start"},{"type":"reasoning","text":"Look at the inbox first."},
					{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"alma mail unread"},"output":"2 unread"},
					{"type":"text","text":"Two mails need a reply"}]}}]}`))
			return true
		case "/api/threads":
			w.Write([]byte(`[{"id":"main1","title":"Main"}]`))
			return true
		}
		return false
	})
	sh.frames(30)
	st, _ := sh.a.sw.pages["cron"].(*cronState)
	if st == nil || len(st.jobs) != 1 {
		t.Fatalf("no job: %q", sh.tt.Texts())
	}
	st.open["j1"] = true
	sh.a.cronLoadRuns(st, "j1")
	sh.frames(30)
	if err := sh.tt.Click("Two mails need a reply"); err != nil {
		t.Fatalf("no run row: %v\n%q", err, sh.tt.Texts())
	}
	sh.frames(5)
	if sh.a.current != "side1" {
		t.Fatalf("opened %q, want the run's conversation", sh.a.current)
	}
	main := ui.NewTester(sh.a.View, 1200, 800)
	var joined string
	for i := 0; i < 200; i++ {
		sh.frames(1)
		main.Advance(8 * time.Millisecond)
		main.Frame()
		joined = strings.Join(main.Texts(), "\n")
		if strings.Contains(joined, "Two mails need a reply") && strings.Contains(joined, "Check in on the user") {
			break
		}
	}
	for _, want := range []string{"Check in on the user", "Two mails need a reply"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no %q in the run's conversation: %q", want, main.Texts())
		}
	}
	artThumbShot(t, main, "cron-run-open")
}
