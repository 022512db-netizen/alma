package bots

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

type roundtableTestHost struct {
	*fakeHost
	threadModel  string
	defaultModel string
	onSmallText  func(ctx context.Context) string
	broadcasts   []string
}

func (h *roundtableTestHost) ThreadModel(ctx context.Context, threadID string) string {
	return h.threadModel
}

func (h *roundtableTestHost) DefaultModel(ctx context.Context) string {
	return h.defaultModel
}

func (h *roundtableTestHost) SmallText(ctx context.Context, _, _, _ string) string {
	if h.onSmallText != nil {
		return h.onSmallText(ctx)
	}
	return ""
}

func (h *roundtableTestHost) Broadcast(_ context.Context, typ string, _ any) {
	h.mu.Lock()
	h.broadcasts = append(h.broadcasts, typ)
	h.mu.Unlock()
}

func TestRoundtableSlowRouterStillPumpsLeadBotAndEmptyModelReportsError(t *testing.T) {
	origRouter, origPump := roomRouterTimeout, roomPumpTimeout
	roomRouterTimeout = 20 * time.Millisecond
	roomPumpTimeout = 2 * time.Second
	t.Cleanup(func() {
		roomRouterTimeout, roomPumpTimeout = origRouter, origPump
	})

	ctx := context.Background()
	db, dir := openTestDB(t)
	reg := NewRegistry(func() *sql.DB { return db }, dir)
	_, _ = reg.EnsureDefaultBot(ctx, "")
	pm, err := reg.CreateBotFromTemplate(ctx, "developer", CreateBotInput{})
	if err != nil {
		t.Fatal(err)
	}

	host := &roundtableTestHost{
		fakeHost:     &fakeHost{db: db, msgTexts: map[string]string{}},
		threadModel:  "p:m",
		defaultModel: "p:m",
		onSmallText: func(rctx context.Context) string {
			<-rctx.Done()
			return ""
		},
	}
	orch := NewOrchestrator(reg)
	orch.Attach(host)

	room, err := orch.CreateRoom(ctx, CreateRoomInput{
		Title:               "Brainstorm",
		Mode:                "roundtable",
		MemberBotIDs:        []string{DefaultBotID, pm.ID},
		LeadBotID:           DefaultBotID,
		MaxConsecutiveTurns: 8,
	})
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	// 1. Even when caller's ctx expires during pickNextSpeaker, pump runs with
	// a fresh context and starts the lead bot instead of failing GetRoom.
	shortCtx, cancel := context.WithTimeout(ctx, 15*time.Millisecond)
	defer cancel()
	if err := orch.OnUserMessage(shortCtx, room.ThreadID, "Discuss bots & rooms"); err != nil {
		t.Fatalf("OnUserMessage: %v", err)
	}
	host.mu.Lock()
	gotTurns := len(host.startedTurns)
	gotBot := ""
	if gotTurns > 0 {
		gotBot = host.startedTurns[0].BotID
	}
	host.mu.Unlock()
	if gotTurns != 1 || gotBot != DefaultBotID {
		t.Fatalf("startedTurns = %d (bot=%q), want 1 lead bot %q", gotTurns, gotBot, DefaultBotID)
	}

	// 2. When no model is configured anywhere, pump clears generating state and
	// broadcasts generation_error rather than silently leaving the user hanging.
	host.mu.Lock()
	host.threadModel = ""
	host.defaultModel = ""
	host.broadcasts = nil
	host.startedTurns = nil
	host.mu.Unlock()
	orch.mu.Lock()
	if fl := orch.floors[room.ThreadID]; fl != nil {
		fl.pumping = false
		fl.speakingBotID = ""
	}
	orch.mu.Unlock()

	if err := orch.OnUserMessage(ctx, room.ThreadID, "Hello again"); err != nil {
		t.Fatalf("OnUserMessage (no model): %v", err)
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.startedTurns) != 0 {
		t.Fatalf("expected 0 started turns without model, got %d", len(host.startedTurns))
	}
	hasGen, hasErr := false, false
	for _, b := range host.broadcasts {
		if b == "thread_generating" {
			hasGen = true
		}
		if b == "generation_error" {
			hasErr = true
		}
	}
	if !hasGen || !hasErr {
		t.Fatalf("broadcasts = %v, want thread_generating and generation_error", host.broadcasts)
	}
}
