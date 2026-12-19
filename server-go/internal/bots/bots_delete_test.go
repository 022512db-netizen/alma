package bots

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
)

// DELETE /api/bots/:id is what every client's "Delete Bot" calls (X:
// @AXmake110 found no way to delete a bot). A user-created bot goes away
// with its room seats and group memberships, a room it led gets a new
// lead, the default bot stays, and a bot's own tool turn may not delete.
func TestDeleteBotRoute(t *testing.T) {
	ctx := context.Background()
	db, dir := openTestDB(t)
	reg := NewRegistry(func() *sql.DB { return db }, dir)
	_, _ = reg.EnsureDefaultBot(ctx, "th_main")
	orch := NewOrchestrator(reg)
	orch.Attach(&fakeHost{db: db})

	r := router.New("")
	Register(r, RoutesDeps{Orchestrator: orch})

	do := func(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		rt := r.Lookup(req)
		if rt == nil {
			t.Fatalf("route not found: %s %s", method, path)
		}
		if err := rt.Handler(rec, req, raw, false); err != nil {
			t.Fatalf("handler error on %s %s: %v", method, path, err)
		}
		return rec
	}

	rec := do("POST", "/api/bots", map[string]any{"name": "Writer"}, nil)
	if rec.Code != 200 {
		t.Fatalf("POST /api/bots: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.ID == "" {
		t.Fatalf("no bot id in %s", rec.Body.String())
	}

	rec = do("POST", "/api/rooms", map[string]any{
		"title":        "Docs",
		"mode":         "lead",
		"leadBotId":    created.ID,
		"memberBotIds": []string{created.ID, DefaultBotID},
	}, nil)
	if rec.Code != 200 {
		t.Fatalf("POST /api/rooms: %d %s", rec.Code, rec.Body.String())
	}
	var room struct {
		ThreadID string `json:"threadId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &room)
	if room.ThreadID == "" {
		t.Fatalf("no room threadId in %s", rec.Body.String())
	}
	// New rooms are leaderless group chats; this one stands in for a room an
	// older version made in lead mode.
	if _, err := db.Exec(`UPDATE bot_rooms SET mode = 'lead', lead_bot_id = ? WHERE thread_id = ?`, created.ID, room.ThreadID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE bot_room_members SET role = 'lead' WHERE room_thread_id = ? AND bot_id = ?`, room.ThreadID, created.ID); err != nil {
		t.Fatal(err)
	}
	if before, _ := orch.GetRoom(ctx, room.ThreadID); before == nil || before.LeadBotID == nil || *before.LeadBotID != created.ID {
		t.Fatalf("room lead before delete = %+v, want %s", before, created.ID)
	}

	rec = do("POST", "/api/bots/"+created.ID+"/groups", map[string]any{
		"targetKind": "team_channel", "platform": "team", "targetId": "general",
	}, nil)
	if rec.Code != 200 {
		t.Fatalf("join group: %d %s", rec.Code, rec.Body.String())
	}

	// A bot's own tool turn can't delete a bot.
	tok := orch.Tokens.Issue(TurnTokenIdentity{BotID: DefaultBotID, ThreadID: "th_1"})
	if rec = do("DELETE", "/api/bots/"+created.ID, nil, map[string]string{"X-Alma-Turn-Token": tok}); rec.Code != 403 {
		t.Fatalf("tool-turn DELETE: got %d %s, want 403", rec.Code, rec.Body.String())
	}
	// The default bot can't be deleted.
	if rec = do("DELETE", "/api/bots/"+DefaultBotID, nil, nil); rec.Code != 400 {
		t.Fatalf("DELETE default bot: got %d %s, want 400", rec.Code, rec.Body.String())
	}

	if rec = do("DELETE", "/api/bots/"+created.ID, nil, nil); rec.Code != 200 {
		t.Fatalf("DELETE custom bot: got %d %s, want 200", rec.Code, rec.Body.String())
	}

	rec = do("GET", "/api/bots?all=1", nil, nil)
	var list struct {
		Bots []struct {
			ID string `json:"id"`
		} `json:"bots"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Bots) == 0 {
		t.Fatalf("GET /api/bots: %s", rec.Body.String())
	}
	for _, b := range list.Bots {
		if b.ID == created.ID {
			t.Fatalf("deleted bot still listed: %s", rec.Body.String())
		}
	}

	after, err := orch.GetRoom(ctx, room.ThreadID)
	if err != nil || after == nil {
		t.Fatalf("GetRoom after delete: %v %+v", err, after)
	}
	for _, m := range after.Members {
		if m.BotID == created.ID {
			t.Fatalf("deleted bot still a room member: %+v", after.Members)
		}
	}
	if after.LeadBotID == nil || *after.LeadBotID != DefaultBotID {
		t.Fatalf("room lead after delete = %v, want %s", after.LeadBotID, DefaultBotID)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM bot_group_memberships WHERE bot_id = ?`, created.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("group memberships left: %d (%v)", n, err)
	}

	if rec = do("DELETE", "/api/bots/"+created.ID, nil, nil); rec.Code != 404 {
		t.Fatalf("second DELETE: got %d %s, want 404", rec.Code, rec.Body.String())
	}
}
