package server

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// A room turn the idle driver runs without Node reads the thread as the
// bot whose turn it is, both for the prompt body and for the messages the
// model gets (turnPromptRequest). yetone, room "All": the messages were
// read as Alma's, so Designer took Alma's 别 for its own reply and said 别
// again; hidden as a repeat and woken again it passed, Product Manager saw
// two 别 of its own and passed too, and the 8-character relay stopped at
// the first step. Every bot's first unread there held the owner's message,
// so the room never reached triage: the turns went straight to the bots.
func TestGoAloneRoomTurnReadsHistoryAsBot(t *testing.T) {
	ctx := context.Background()
	db, dir := openBotsServerTestDB(t)
	reg := bots.NewRegistry(func() *sql.DB { return db }, dir)
	s := &Server{cfg: Config{DataDir: dir}, db: db, Bots: bots.NewOrchestrator(reg), nodeEnv: []string{"TZ=Asia/Shanghai"}}
	if _, err := reg.EnsureDefaultBot(ctx, "th_main"); err != nil {
		t.Fatal(err)
	}
	des, err := reg.CreateBot(ctx, bots.CreateBotInput{Name: "Designer", Slug: "designer"})
	if err != nil {
		t.Fatal(err)
	}
	pm, err := reg.CreateBot(ctx, bots.CreateBotInput{Name: "Product Manager", Slug: "product-manager"})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	const t0, t1 = "2026-12-20T06:06:51.000Z", "2026-12-20T06:06:55.000Z"
	exec(`INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('th_room', 'All', ?, 1, 1)`,
		`{"activePath":["u","a"],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":"`+t0+`","lastUserMessageAt":"`+t0+`","coverage":"active-path"},"botRoom":{"botIds":["alma","`+des.ID+`","`+pm.ID+`"]}}`)
	row := func(id, parent, at, msg, meta string) {
		var p any
		if parent != "" {
			p = parent
		}
		exec(`INSERT INTO chat_messages (id, thread_id, parent_id, slot_id, depth, message, timestamp, metadata, created_at, updated_at) VALUES (?, 'th_room', ?, ?, '0', ?, ?, ?, ?, ?)`,
			id, p, id, msg, at, meta, at, at)
	}
	row("u", "", t0, `{"id":"u","role":"user","parts":[{"type":"text","text":"挨个说出：别逗你爻光姐笑了"}]}`, `{}`)
	row("a", "u", t1, `{"id":"a","role":"assistant","parts":[{"type":"text","text":"别"}]}`,
		`{"botAuthor":{"botId":"alma","slug":"alma","name":"Alma"}}`)

	// The prompt body records the speaking bot under the prepareId.
	e := turnprep.EnteredSend{Model: "p:m", BotID: des.ID, RoomThreadID: "th_room"}
	e.Facts.Source, e.Facts.HasSource = "bot-room", true
	s.buildPromptBodies(ctx, db, "th_room", "prep_des", e, nil)
	var persp turnprep.Perspective
	s.prepReqs.Peek("prep_des", func(q *turnprep.Request) { persp = q.Perspective })
	if persp.BotID != des.ID || persp.OwnerName != "Owner" || !persp.TagUser {
		t.Fatalf("buildPromptBodies did not keep the bot's perspective: %+v", persp)
	}

	// The model's messages are read as Designer: Alma's step is Alma's, the
	// room context trails as the turn's own message, and nothing is
	// Designer's own reply yet.
	history := func() *jsonx.Object {
		h := jsonx.NewObject()
		h.Set("retryOfMessageId", nil)
		h.Set("source", "bot-room")
		h.Set("ephemeralContext", "<bot_room>")
		h.Set("quickChat", false)
		h.Set("activityRecorder", false)
		h.Set("providerId", "p")
		h.Set("modelId", "m")
		h.Set("model", "p:m")
		in := jsonx.NewObject()
		in.Set("history", h)
		return in
	}
	s.turnPromptRequest("th_room", "prep_des", history())
	var msgs []any
	var why string
	s.prepReqs.Peek("prep_des", func(q *turnprep.Request) { msgs, why = q.Messages, q.MessagesWhy })
	if why != "" {
		t.Fatalf("messages not built: %s", why)
	}
	got := string(jsonx.Marshal(msgs))
	if strings.Contains(got, `"role":"assistant"`) {
		t.Fatalf("Designer's turn reads Alma's 别 as its own reply:\n%s", got)
	}
	if !strings.Contains(got, `"text":"[Alma (@alma)]: 别"`) {
		t.Fatalf("Alma's step is not attributed to Alma:\n%s", got)
	}
	if !strings.HasSuffix(got, `{"id":"bot-turn-cue","role":"user","parts":[{"type":"text","text":"<bot_room>"}]}]`) {
		t.Fatalf("the room context does not trail the turn:\n%s", got)
	}

	// Designer posts 逗. Product Manager's first turn (its unread: the
	// owner's task, 别, 逗) reads both steps from their authors, and Alma's
	// next turn reads its 别 as its own and Designer's 逗 as Designer's.
	exec(`UPDATE chat_threads SET metadata = json_set(metadata, '$.activePath', json('["u","a","d"]')) WHERE id = 'th_room'`)
	row("d", "a", "2026-12-20T06:07:03.000Z", `{"id":"d","role":"assistant","parts":[{"type":"text","text":"逗"}]}`,
		`{"botAuthor":{"botId":"`+des.ID+`","slug":"designer","name":"Designer"}}`)
	turn := func(botID, prep string) string {
		t.Helper()
		e := turnprep.EnteredSend{Model: "p:m", BotID: botID, RoomThreadID: "th_room"}
		e.Facts.Source, e.Facts.HasSource = "bot-room", true
		s.buildPromptBodies(ctx, db, "th_room", prep, e, nil)
		s.turnPromptRequest("th_room", prep, history())
		var msgs []any
		var why string
		s.prepReqs.Peek(prep, func(q *turnprep.Request) { msgs, why = q.Messages, q.MessagesWhy })
		if why != "" {
			t.Fatalf("%s: messages not built: %s", botID, why)
		}
		var b strings.Builder
		for _, m := range msgs {
			o := m.(*jsonx.Object)
			if o.Val("id") == "u" || o.Val("id") == "bot-turn-cue" {
				continue
			}
			parts := o.Val("parts").([]any)
			b.WriteString(o.Val("role").(string) + " " + parts[len(parts)-1].(*jsonx.Object).Val("text").(string) + " | ")
		}
		return b.String()
	}
	if got, want := turn(pm.ID, "prep_pm"), "user [Alma (@alma)]: 别 | user [Designer (@designer)]: 逗 | "; got != want {
		t.Fatalf("PM's view:\n got %s\nwant %s", got, want)
	}
	if got, want := turn("alma", "prep_alma"), "assistant 别 | user [Designer (@designer)]: 逗 | "; got != want {
		t.Fatalf("Alma's view:\n got %s\nwant %s", got, want)
	}

	// A plain turn of the thread (no bot resolved) still reads it as Alma.
	s.turnPromptRequest("th_room", "prep_plain", history())
	s.prepReqs.Peek("prep_plain", func(q *turnprep.Request) { msgs = q.Messages })
	if got := string(jsonx.Marshal(msgs)); !strings.Contains(got, `"role":"assistant"`) || strings.Contains(got, "bot-turn-cue") {
		t.Fatalf("plain turn changed:\n%s", got)
	}
}
