package herdr

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/toolgroupsummary"
)

func TestHerdrStepSummariesRouteAndStreamBroadcast(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE tool_group_summaries (
		segment_key TEXT PRIMARY KEY,
		thread_id TEXT NOT NULL,
		message_id TEXT NOT NULL,
		tool_signature TEXT,
		summaries TEXT NOT NULL,
		model TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}

	var svc *Service
	tgs := &toolgroupsummary.Service{
		DB: func() *sql.DB { return db },
		Generate: func(ctx context.Context, system, prompt string) (string, string, error) {
			return `{"en":"Check git status and inspect code","zh":"检查 git 状态并排查代码","ja":"git状態とコードを確認","ru":"Проверить git и код"}`, "mock:mini", nil
		},
		OnHerdrSummary: func(paneID, sessionID, segmentKey string, summaries *toolgroupsummary.SummaryText) {
			svc.BroadcastStepSummary(paneID, sessionID, segmentKey, summaries)
		},
	}
	svc = &Service{DataDir: t.TempDir(), StepSummaries: tgs}

	// Register a mock ChatStream watching pane w1:p1.
	pushed := make(chan string, 4)
	stream := &ChatStream{
		s:         svc,
		r:         &Runtime{o: RuntimeOptions{Now: func() float64 { return 1000 }}},
		pane:      "w1:p1",
		sessionID: "s1",
		send:      func(m *jsonx.Object) { pushed <- jsonx.MarshalString(m) },
	}
	svc.registerChatStream(stream)
	t.Cleanup(func() { svc.unregisterChatStream(stream) })

	reg := router.New("")
	svc.Register(reg)

	// Invalid body -> 400.
	bad := routetest.Obj(t, reg, "POST", "/api/herdr/step-summaries", `{}`, 400)
	if !strings.Contains(jsonx.MarshalString(bad), "groups[] is required") {
		t.Fatalf("unexpected 400: %s", jsonx.MarshalString(bad))
	}

	key := toolgroupsummary.SegmentKey("herdr", []string{"agy:1:0"})
	reqBody := `{"pane_id":"w1:p1","session_id":"s1","groups":[{"segment_key":"` + key + `","first_item_id":"agy:1:thinking","tools":[{"id":"agy:1:0","name":"mcp_tools_codemode","summary":"Inspect code"}],"thinking":["Checking step groups"]}]}`
	first := routetest.Obj(t, reg, "POST", "/api/herdr/step-summaries", reqBody, 200)
	if !strings.Contains(jsonx.MarshalString(first), `"pending":["`+key+`"]`) {
		t.Fatalf("expected pending key, got %s", jsonx.MarshalString(first))
	}
	if !tgs.WaitIdle(5 * time.Second) {
		t.Fatal("timeout waiting for summary worker")
	}

	select {
	case msg := <-pushed:
		if !strings.Contains(msg, `"type":"step_summary"`) || !strings.Contains(msg, "检查 git 状态并排查代码") {
			t.Fatalf("unexpected WS push: %s", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected WS step_summary push")
	}

	// Subsequent call hits SQLite cache immediately with empty pending.
	second := routetest.Obj(t, reg, "POST", "/api/herdr/step-summaries", reqBody, 200)
	s2 := jsonx.MarshalString(second)
	if !strings.Contains(s2, "检查 git 状态并排查代码") || !strings.Contains(s2, `"pending":[]`) {
		t.Fatalf("expected cached hit, got %s", s2)
	}
}
