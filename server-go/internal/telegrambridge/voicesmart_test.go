package telegrambridge

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

// G207: the smart voice decision of a Telegram reply is the tool model's,
// asked from Go; Node's 'voice-smart' only under the kill switch or
// without a tool model service.
func TestG207VoiceSmart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	llm := mockllm.New()
	defer llm.Close()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "alma.db")
	if _, err := schema.Migrate(context.Background(), dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO providers (id, name, type, models, api_key, base_url, enabled, created_at, updated_at) VALUES ('p1', 'P', 'custom', '[]', 'k', ?, 1, 'c', 'u')`, llm.URL+"/v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', '{"toolModel":{"model":"p1:small"}}', 'c', 'u')`); err != nil {
		t.Fatal(err)
	}
	dbf := func() *sql.DB { return db }

	rig := &ownedRig{settings: `{"telegram":{"enabled":true,"botToken":"tok1"}}`}
	rt := &rtLog{}
	cfg := rig.cfg(t, rt, &sendRec{})
	cfg.DB = dbf
	cfg.DataDir = dataDir
	cfg.Gen = &toolgen.Service{DB: dbf, Net: &providers.Streamer{DB: dbf}}
	s := New(cfg)
	defer s.Close()
	s.Boot()
	b := s.owned()
	if b == nil {
		t.Fatal("no owned bot")
	}
	askedNode := func() int {
		n := 0
		for _, c := range rt.all() {
			if c == "voice-smart" {
				n++
			}
		}
		return n
	}
	lastBody := func() string {
		reqs := llm.RequestsOf(mockllm.KindChat)
		if len(reqs) == 0 {
			t.Fatal("no tool model request")
		}
		return string(reqs[len(reqs)-1].Body)
	}

	// A private chat: VOICE.
	llm.Enqueue(mockllm.Reply{Text: " voice"})
	if !b.voiceSmart("hi there", 7, false) {
		t.Fatal("VOICE answer read as text")
	}
	body := lastBody()
	for _, want := range []string{
		`Private chat. User sent text.\nAlma's reply: \"hi there\"\n\nVOICE or TEXT?`,
		`Answer ONLY \"VOICE\" or \"TEXT\".`,
		`In private chats, be more willing to use voice for casual conversation.`,
		`"max_tokens":8`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("request lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "Recent context") {
		t.Fatalf("a private chat has no context lines: %s", body)
	}

	// TEXT.
	llm.Enqueue(mockllm.Reply{Text: "TEXT"})
	if b.voiceSmart("see https://example.invalid", 7, false) {
		t.Fatal("TEXT answer read as voice")
	}

	// A group: the last five ledger lines, each cut at 100 UTF-16 units; the
	// reply excerpt at 200.
	l := s.ledger()
	for i := 0; i < 6; i++ {
		l.add(-100, obj("from", "Amy", "text", strings.Repeat(string(rune('a'+i)), 120)))
	}
	long := strings.Repeat("r", 250)
	llm.Enqueue(mockllm.Reply{Text: "TEXT"})
	if b.voiceSmart(long, -100, false) {
		t.Fatal("TEXT answer read as voice")
	}
	body = lastBody()
	want := `Group chat. User sent text.\nRecent context:\n[Amy]: ` + strings.Repeat("b", 100)
	if !strings.Contains(body, want) || strings.Contains(body, strings.Repeat("a", 100)) {
		t.Fatalf("context lines: %s", body)
	}
	if !strings.Contains(body, `[Amy]: `+strings.Repeat("f", 100)+`\n\nAlma's reply: \"`+strings.Repeat("r", 200)+`\"`) {
		t.Fatalf("last line or excerpt: %s", body)
	}

	// Voice input: voice, without asking the model.
	n := len(llm.RequestsOf(mockllm.KindChat))
	if !b.voiceSmart("ok", 7, true) || len(llm.RequestsOf(mockllm.KindChat)) != n {
		t.Fatal("voice input should answer voice without the model")
	}
	if askedNode() != 0 {
		t.Fatalf("Node was asked: %v", rt.all())
	}

	// The kill switch, and no tool model service: Node decides.
	t.Setenv(EnvNodeSignals, "1")
	b.voiceSmart("hi", 7, false)
	if askedNode() != 1 {
		t.Fatalf("kill switch: %v", rt.all())
	}
	t.Setenv(EnvNodeSignals, "")
	s.cfg.Gen = nil
	b.voiceSmart("hi", 7, false)
	if askedNode() != 2 || len(llm.RequestsOf(mockllm.KindChat)) != n {
		t.Fatalf("no service: %v", rt.all())
	}
}
