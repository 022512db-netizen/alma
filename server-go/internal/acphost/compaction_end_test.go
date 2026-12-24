package acphost

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/acpsession"
)

type compactionHub struct{ sent []string }

func (h *compactionHub) Broadcast(_ context.Context, typ string, data any, _ []string) error {
	b, _ := json.Marshal(data)
	h.sent = append(h.sent, typ+string(b))
	return nil
}

// An agent stopped while it compacts may never report the end: the turn's
// end closes it, once, and leaves a compaction the agent closed alone.
func TestEndCompactionClosesOnlyAnOpenOne(t *testing.T) {
	hub := &compactionHub{}
	h := &Host{d: Deps{Threads: hub, Log: t.Logf}}
	start := func() { h.onCompaction("th", acpsession.CompactionStatus{Kind: acpsession.CompactionStarted}) }

	h.EndCompaction("th")
	if len(hub.sent) != 0 {
		t.Fatalf("closed what was never opened: %v", hub.sent)
	}
	start()
	h.EndCompaction("other")
	h.EndCompaction("th")
	h.EndCompaction("th")
	if len(hub.sent) != 2 || !strings.HasPrefix(hub.sent[1], "context_compacted") || !strings.Contains(hub.sent[1], `"success":false`) {
		t.Fatalf("an open compaction: %v", hub.sent)
	}
	start()
	h.onCompaction("th", acpsession.CompactionStatus{Kind: acpsession.CompactionCompleted})
	h.EndCompaction("th")
	if len(hub.sent) != 4 || !strings.Contains(hub.sent[3], `"success":true`) {
		t.Fatalf("a finished compaction: %v", hub.sent)
	}
}
