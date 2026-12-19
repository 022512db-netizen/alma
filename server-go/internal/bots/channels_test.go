package bots

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/chanbind"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

func migratedDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, store.DBFile)
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, dir
}

// A chat belongs to one bot: binding it to another moves it, BoundBot finds
// the owner (enabled only), unbinding releases the chat's mapping.
func TestChannelBindings(t *testing.T) {
	ctx := context.Background()
	db, dir := migratedDB(t)
	reg := NewRegistry(func() *sql.DB { return db }, dir)
	mira, err := reg.CreateBot(ctx, CreateBotInput{Name: "Mira"})
	if err != nil {
		t.Fatal(err)
	}
	kai, err := reg.CreateBot(ctx, CreateBotInput{Name: "Kai"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('dm_mira', 'Mira', 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	dm := "dm_mira"
	if _, err := reg.UpdateBot(ctx, mira.ID, UpdateBotInput{DmThreadID: &dm}); err != nil {
		t.Fatal(err)
	}

	if _, err := reg.BindChannel(ctx, mira.ID, "slack", "c1", ""); err == nil {
		t.Fatal("slack accepted")
	}
	if _, err := reg.BindChannel(ctx, mira.ID, "feishu", " ", ""); err == nil {
		t.Fatal("empty chat accepted")
	}
	got, err := reg.BindChannel(ctx, mira.Slug, "Feishu", "oc_1", "Team chat")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Channels) != 1 || got.Channels[0] != (ChannelBinding{Platform: "feishu", ChatID: "oc_1", Name: "Team chat"}) {
		t.Fatalf("channels %+v", got.Channels)
	}
	if _, err := reg.BindChannel(ctx, mira.ID, "weixin", "wx_1", ""); err != nil {
		t.Fatal(err)
	}
	// Binding again renames, and keeps the other chats.
	got, _ = reg.BindChannel(ctx, mira.ID, "feishu", "oc_1", "Renamed")
	if len(got.Channels) != 2 || got.Channels[0].Name != "Renamed" {
		t.Fatalf("rebind %+v", got.Channels)
	}
	if b, _ := reg.BoundBot(ctx, "feishu", "oc_1"); b == nil || b.ID != mira.ID {
		t.Fatalf("BoundBot = %+v", b)
	}
	if b, _ := reg.BoundBot(ctx, "lark", "oc_1"); b != nil {
		t.Fatal("lark is its own platform")
	}

	// The chat moves to Kai; Mira keeps WeChat.
	if _, err := reg.BindChannel(ctx, kai.ID, "feishu", "oc_1", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := reg.BoundBot(ctx, "feishu", "oc_1"); b == nil || b.ID != kai.ID {
		t.Fatalf("after move BoundBot = %+v", b)
	}
	m2, _ := reg.GetBot(ctx, mira.ID)
	if len(m2.Channels) != 1 || m2.Channels[0].Platform != "weixin" {
		t.Fatalf("mira after move %+v", m2.Channels)
	}
	all, _ := reg.ListChannelBindings(ctx)
	if len(all) != 2 {
		t.Fatalf("list %+v", all)
	}
	for _, b := range all {
		if b.BotID == "" {
			t.Fatalf("binding without bot %+v", b)
		}
	}

	// A disabled bot gives its chats back to their own threads.
	off := false
	if _, err := reg.UpdateBot(ctx, mira.ID, UpdateBotInput{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if b, _ := reg.BoundBot(ctx, "weixin", "wx_1"); b != nil {
		t.Fatal("disabled bot still owns the chat")
	}
	on := true
	reg.UpdateBot(ctx, mira.ID, UpdateBotInput{Enabled: &on})

	// Unbind: the chat's mapping onto the DM thread is released.
	if _, err := chanbind.Route(ctx, db, "weixin", "wx_1", "wx_1", chanbind.Binding{ThreadID: dm}); err != nil {
		t.Fatal(err)
	}
	if _, removed, err := reg.UnbindChannel(ctx, mira.ID, "weixin", "nope"); err != nil || removed {
		t.Fatalf("unbind unknown: %v %v", removed, err)
	}
	m3, removed, err := reg.UnbindChannel(ctx, mira.ID, "weixin", "wx_1")
	if err != nil || !removed || len(m3.Channels) != 0 {
		t.Fatalf("unbind: %+v %v %v", m3, removed, err)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM channel_mappings WHERE thread_id = ? AND is_active = 1`, dm).Scan(&n)
	if n != 0 {
		t.Fatalf("%d active mappings left on the DM thread", n)
	}
	if b, _ := reg.BoundBot(ctx, "weixin", "wx_1"); b != nil {
		t.Fatal("still bound")
	}
}

func TestChannelBindingRoutes(t *testing.T) {
	ctx := context.Background()
	db, dir := migratedDB(t)
	reg := NewRegistry(func() *sql.DB { return db }, dir)
	_, _ = reg.EnsureDefaultBot(ctx, "th_main")
	orch := NewOrchestrator(reg)
	orch.Attach(&fakeHost{db: db})
	mira, _ := reg.CreateBot(ctx, CreateBotInput{Name: "Mira"})
	ensured := 0
	r := router.New("")
	Register(r, RoutesDeps{
		Orchestrator: orch,
		EnsureDMThread: func(_ context.Context, bot *BotProfile) (string, error) {
			ensured++
			tid := "dm_" + bot.ID
			_, _ = reg.UpdateBot(ctx, bot.ID, UpdateBotInput{DmThreadID: &tid})
			return tid, nil
		},
	})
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
			t.Fatalf("no route %s %s", method, path)
		}
		if err := rt.Handler(rec, req, raw, false); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return rec
	}

	tok := orch.Tokens.Issue(TurnTokenIdentity{BotID: mira.ID, ThreadID: "t"})
	if rec := do("POST", "/api/bots/"+mira.ID+"/channels", map[string]any{"platform": "telegram", "chatId": "42"}, map[string]string{"X-Alma-Turn-Token": tok}); rec.Code != 403 {
		t.Fatalf("a bot binding chats: %d", rec.Code)
	}
	if rec := do("POST", "/api/bots/"+mira.ID+"/channels", map[string]any{"platform": "irc", "chatId": "42"}, nil); rec.Code != 400 {
		t.Fatalf("bad platform: %d", rec.Code)
	}
	rec := do("POST", "/api/bots/"+mira.ID+"/channels", map[string]any{"platform": "telegram", "chatId": "42", "name": "Me"}, nil)
	if rec.Code != 200 {
		t.Fatalf("bind: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Channels   []ChannelBinding `json:"channels"`
		DmThreadID string           `json:"dmThreadId"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Channels) != 1 || out.Channels[0].ChatID != "42" || out.DmThreadID != "dm_"+mira.ID || ensured == 0 {
		t.Fatalf("bind body %s (ensured %d)", rec.Body.String(), ensured)
	}
	rec = do("GET", "/api/groups/targets", nil, nil)
	var targets struct {
		Bindings []ChannelBinding `json:"bindings"`
	}
	json.Unmarshal(rec.Body.Bytes(), &targets)
	if len(targets.Bindings) != 1 || targets.Bindings[0].BotID != mira.ID {
		t.Fatalf("targets %s", rec.Body.String())
	}
	if rec := do("DELETE", "/api/bots/"+mira.ID+"/channels?platform=telegram&chatId=42", nil, map[string]string{"X-Alma-Turn-Token": tok}); rec.Code != 403 {
		t.Fatalf("a bot unbinding: %d", rec.Code)
	}
	rec = do("DELETE", "/api/bots/"+mira.ID+"/channels?platform=telegram&chatId=42", nil, nil)
	out.Channels = nil
	json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || len(out.Channels) != 0 {
		t.Fatalf("unbind %d %s", rec.Code, rec.Body.String())
	}
}
