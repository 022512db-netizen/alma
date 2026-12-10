package threadshttp

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// TestG230HeadlessThread: `alma run`'s headless thread is created in Go,
// metadata.headless set by a second write, as createThread sets it.
func TestG230HeadlessThread(t *testing.T) {
	db, reg, log := setup(t)
	row := routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Run","headless":true,"reasoningEffort":"high"}`, 201)
	meta, _ := jsonx.AsObject(row.Val("metadata"))
	if meta.Val("headless") != true || row.Val("reasoningEffort") != "high" {
		t.Fatalf("row %s", jsonx.Marshal(row))
	}
	var stored string
	if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = ?`, row.Val("id")).Scan(&stored); err != nil || stored != `{"headless":true}` {
		t.Fatalf("stored %q %v", stored, err)
	}
	if got := *log; len(got) != 1 || got[0].typ != "thread_created" || !strings.Contains(got[0].data, `"headless":true`) {
		t.Fatalf("broadcast %v", got)
	}
	// headless other than true: a plain chat.
	row = routetest.Obj(t, reg, "POST", "/api/threads", `{"title":"Run","headless":"yes"}`, 201)
	if meta, _ := jsonx.AsObject(row.Val("metadata")); meta.Has("headless") {
		t.Fatalf("row %s", jsonx.Marshal(row))
	}

	t.Setenv("ALMA_NODE_HEADLESS_THREAD", "1")
	isDefer(t, reg, "POST", "/api/threads", `{"title":"A","headless":true}`)
}
