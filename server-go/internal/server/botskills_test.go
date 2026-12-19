package server

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// A bot's chosen skills are its turns' skills (its routine runs included)
// unless the thread picked its own; the default agent's chats are as
// before.
func TestBotSkillsReachItsTurns(t *testing.T) {
	ctx := context.Background()
	db, dir := openBotsServerTestDB(t)
	reg := bots.NewRegistry(func() *sql.DB { return db }, dir)
	s := &Server{cfg: Config{DataDir: dir}, db: db, Bots: bots.NewOrchestrator(reg)}
	if _, err := reg.EnsureDefaultBot(ctx, "th_main"); err != nil {
		t.Fatal(err)
	}
	des, err := reg.CreateBot(ctx, bots.CreateBotInput{Name: "Designer", Slug: "designer", SkillIDs: []any{"sk_figma", "", "sk_color"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('th_routine', 'r', ?, 1, 1), ('th_alma', 'a', '{}', 1, 1)`,
		`{"isCron":true,"botRoutine":{"botId":"`+des.ID+`"}}`); err != nil {
		t.Fatal(err)
	}
	thread := func(skills any) *jsonx.Object {
		o := jsonx.NewObject()
		if skills != nil {
			o.Set("skillIds", skills)
		}
		return o
	}
	got, err := s.turnSkillIDs(ctx, "th_routine", turnprep.EnteredSend{}, thread(nil))
	if err != nil || jsonx.MarshalString(got) != `["sk_figma","sk_color"]` {
		t.Fatalf("bot routine skills = %s %v", jsonx.MarshalString(got), err)
	}
	got, _ = s.turnSkillIDs(ctx, "th_routine", turnprep.EnteredSend{}, thread(jsonx.Raw(`["sk_own"]`)))
	if jsonx.MarshalString(got) != `["sk_own"]` {
		t.Fatalf("thread's own pick lost: %s", jsonx.MarshalString(got))
	}
	if got, _ := s.turnSkillIDs(ctx, "th_alma", turnprep.EnteredSend{}, thread(nil)); got != nil {
		t.Fatalf("default agent got skills: %s", jsonx.MarshalString(got))
	}
	if _, err := s.turnSkillIDs(ctx, "th_alma", turnprep.EnteredSend{}, thread(jsonx.Raw(`[`))); err == nil {
		t.Fatal("bad JSON accepted")
	}
}
