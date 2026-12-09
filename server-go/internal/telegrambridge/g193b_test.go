package telegrambridge

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/cloudstt"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G193b: the cloud speech provider picked in Settings → Speech Input
// transcribes Telegram voice notes in Go; a failure falls back as Node's
// does, and a key list stays Node's. No provider is reached: the fetch is
// fake and the keys made up.
func TestG193bCloudVoice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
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
	if _, err := db.Exec(`INSERT INTO providers (id, name, type, models, api_key, base_url, enabled, created_at, updated_at) VALUES ('real', 'real', 'openai', '[]', 'sk-real', NULL, 1, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	whisperHits := 0
	whisper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		whisperHits++
		mu.Unlock()
		_, _ = io.WriteString(w, `{"text":"from whisper"}`)
	}))
	defer whisper.Close()
	old := groupWhisperURL
	groupWhisperURL = whisper.URL
	defer func() { groupWhisperURL = old }()
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api.telegram.org/bottok1/getFile":
			_, _ = io.WriteString(w, `{"ok":true,"result":{"file_path":"voice/f1.oga"}}`)
		case "/api.telegram.org/file/bottok1/voice/f1.oga":
			_, _ = io.WriteString(w, "OggS-voice")
		default:
			http.NotFound(w, r)
		}
	}))
	defer tg.Close()
	t.Setenv(authbase.Env, tg.URL)

	var sttCalls []string
	sttFail := false
	fetch := func(_ context.Context, method, url string, headers []providers.Header, body []byte) (*providers.FetchResult, error) {
		mu.Lock()
		defer mu.Unlock()
		ct := ""
		for _, h := range headers {
			if strings.EqualFold(h.Name, "content-type") {
				ct = h.Value
			}
		}
		sttCalls = append(sttCalls, method+" "+url+" "+ct+" "+string(body))
		if sttFail {
			return &providers.FetchResult{Status: 500, Body: []byte("boom")}, nil
		}
		return &providers.FetchResult{Status: 200, Body: []byte(`{"results":{"channels":[{"detected_language":"ja","alternatives":[{"transcript":" こんにちは "}]}]}}`)}, nil
	}

	var groupArgs []string
	rig := &ownedRig{}
	rt := &rtLog{}
	cfg := rig.cfg(t, rt, &sendRec{})
	inner := cfg.RT
	cfg.RT = func(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
		if a := body.Val("args"); get(a, "method") == "goTranscribeGroupVoice" {
			mu.Lock()
			groupArgs = append(groupArgs, jsonx.MarshalString(get(a, "args")))
			mu.Unlock()
		}
		return inner(ctx, body)
	}
	cfg.DB = func() *sql.DB { return db }
	cfg.DataDir = dataDir
	cfg.STT = &cloudstt.Service{DB: cfg.DB, Fetch: fetch}
	set := func(js string) {
		t.Helper()
		rig.mu.Lock()
		rig.settings = js
		rig.mu.Unlock()
		if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, 'x', 'x')`, js); err != nil {
			t.Fatal(err)
		}
	}
	const deepgram = `{"telegram":{"enabled":true,"botToken":"tok1"},"whisper":{"provider":"deepgram","language":"ja","model":"small"},"speechProviders":{"deepgram":{"apiKey":"dg-fake"}}}`
	set(deepgram)
	s := New(cfg)
	defer s.Close()
	s.Boot()
	b := s.owned()
	if b == nil {
		t.Fatal("no owned bot")
	}
	nodeAsked := func(name string) int {
		n := 0
		for _, c := range rt.all() {
			if c == name {
				n++
			}
		}
		return n
	}
	counts := func() (int, int) { mu.Lock(); defer mu.Unlock(); return len(sttCalls), whisperHits }

	// A private voice note: the provider's text and language.
	v, err := b.transcribe("f1")
	if err != nil || jsonx.MarshalString(v) != `{"text":"こんにちは","language":"ja"}` {
		t.Fatalf("transcribe %s %v", jsonx.MarshalString(v), err)
	}
	mu.Lock()
	if len(sttCalls) != 1 || sttCalls[0] != "POST https://api.deepgram.com/v1/listen?model=nova-3&smart_format=true&language=ja audio/ogg OggS-voice" {
		t.Fatalf("stt %q", sttCalls)
	}
	mu.Unlock()
	// A failing provider: OpenAI's whisper-1, as Node falls back.
	mu.Lock()
	sttFail = true
	mu.Unlock()
	if v, err := b.transcribe("f1"); err != nil || get(v, "text") != "from whisper" {
		t.Fatalf("fallback %s %v", jsonx.MarshalString(v), err)
	}
	if n, w := counts(); n != 2 || w != 1 || nodeAsked("transcribe") != 0 {
		t.Fatalf("fallback calls %d %d %v", n, w, rt.all())
	}

	// A group voice note.
	audio := filepath.Join(home, "v.oga")
	if err := os.WriteFile(audio, []byte("OggS-group"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.addHistory(-100, "Amy", "[media] [audio: "+audio+"]", false, nil, nil, nil, float64(3))
	mu.Lock()
	sttFail = false
	mu.Unlock()
	b.groupVoice(-100, audio, "Amy", 3)
	if h := jsonx.MarshalString(s.ledger().op(obj("call", "view", "chatId", float64(-100)))); !strings.Contains(h, `"text":"🎤 \"こんにちは\""`) {
		t.Fatalf("history %s", h)
	}
	// Failing, without a local model: whisper-1.
	mu.Lock()
	sttFail = true
	mu.Unlock()
	b.groupVoice(-100, audio, "Amy", 4)
	if n, w := counts(); n != 4 || w != 2 || nodeAsked("bot:goTranscribeGroupVoice") != 0 {
		t.Fatalf("group fallback %d %d %v", n, w, rt.all())
	}
	// Failing, with a local model: Node's whisper, told not to ask the provider again.
	if err := os.MkdirAll(filepath.Join(dataDir, "whisper_models"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "whisper_models", "ggml-small.bin"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.groupVoice(-100, audio, "Amy", 5)
	mu.Lock()
	if len(groupArgs) != 1 || groupArgs[0] != `[-100,`+jsonx.MarshalString(audio)+`,"Amy",5,true]` {
		t.Fatalf("node args %q", groupArgs)
	}
	mu.Unlock()

	// A key list (Node's key rotation) is Node's, the whole call.
	set(`{"telegram":{"enabled":true,"botToken":"tok1"},"whisper":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake1,ds-fake2"}}}`)
	n0, w0 := counts()
	b.groupVoice(-100, audio, "Amy", 6)
	_, _ = b.transcribe("f1")
	mu.Lock()
	if len(groupArgs) != 2 || groupArgs[1] != `[-100,`+jsonx.MarshalString(audio)+`,"Amy",6]` {
		t.Fatalf("node args %q", groupArgs)
	}
	mu.Unlock()
	if n, w := counts(); n != n0 || w != w0 || nodeAsked("transcribe") != 1 {
		t.Fatalf("dashscope %d %d %v", n-n0, w-w0, rt.all())
	}
}
