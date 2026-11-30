package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A mid-turn compaction's context_usage_update carries the compacted size;
// refetching GET context-usage after context_compacted answered from the last
// saved reply (before the turn) and put the gauge back on a stale number
// (Discord: tangcuyu). Only a compaction between turns refetches.
func TestCVGaugeCompactedMidTurnKeepsBroadcast(t *testing.T) {
	var gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/context-usage") {
			gets.Add(1)
			_, _ = w.Write([]byte(`{"threadId":"t1","usagePercent":64.7,"totalTokens":323411,"contextWindow":500000}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	a.current = "t1"
	ev := func(typ, data string) { a.handleEvent(api.Event{Type: typ, Data: json.RawMessage(data)}) }

	ev("context_compacted", `{"threadId":"t1","compactedMessageCount":2,"originalTokens":400000,"compactedTokens":160000,"success":true,"duringMultiTurn":true}`)
	ev("context_usage_update", `{"threadId":"t1","usagePercent":32,"totalTokens":160000,"contextWindow":500000}`)
	time.Sleep(300 * time.Millisecond)
	if n := gets.Load(); n != 0 {
		t.Fatalf("mid-turn compaction refetched context-usage %d times", n)
	}
	if u := a.ctxUsage["t1"]; u == nil || u.TotalTokens != 160000 {
		t.Fatalf("gauge %+v, want the compacted 160000", u)
	}

	ev("context_compacted", `{"threadId":"t1","compactedMessageCount":2,"originalTokens":400000,"compactedTokens":160000,"success":true}`)
	deadline := time.Now().Add(3 * time.Second)
	for gets.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if gets.Load() == 0 {
		t.Fatal("a compaction between turns did not refetch context-usage")
	}
}
