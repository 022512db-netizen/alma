package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G176: the personal agent's conversationFile, under the name it asks for,
// written by Go.
func TestG176ConversationFile(t *testing.T) {
	t.Setenv(personalNoticesNodeKey, "")
	db := routetest.DB(t, crystalReadsSchema)
	s := &Server{db: db}
	s.cfg.DataDir = t.TempDir()
	crThread(t, db, "t", false,
		`{"role":"user","parts":[{"type":"text","text":"plan the trip"}]}`,
		`{"role":"assistant","parts":[{"type":"text","text":"done"}]}`)
	h := &personal.NodeHost{}
	s.personalNoticesGo(h, nil)
	if h.GoConversationFile == nil {
		t.Fatal("not wired")
	}
	ctx := context.Background()
	dir := filepath.Join(s.cfg.DataDir, "conversation-snapshots")

	file, ok := h.GoConversationFile(ctx, "t", "follow t/1")
	if !ok || file != filepath.Join(dir, "follow_t_1.md") {
		t.Fatal(file, ok)
	}
	b, _ := os.ReadFile(file)
	if got := string(b); !strings.HasPrefix(got, "# Conversation t\n\n") || !strings.Contains(got, "## user · ") || !strings.HasSuffix(got, "done\n") {
		t.Fatal(got)
	}
	// No name: <thread>-<now>.md.
	if file, ok := h.GoConversationFile(ctx, "t", ""); !ok || !strings.HasPrefix(filepath.Base(file), "t-") {
		t.Fatal(file, ok)
	}
	// A thread that is gone has nothing to write.
	if file, ok := h.GoConversationFile(ctx, "gone", "x"); !ok || file != "" {
		t.Fatal(file, ok)
	}
	// The kill switch leaves it to Node.
	t.Setenv(personalNoticesNodeKey, "1")
	h = &personal.NodeHost{}
	s.personalNoticesGo(h, nil)
	if h.GoConversationFile != nil {
		t.Fatal("kill switch")
	}
}
