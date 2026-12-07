package telegrambridge

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G43: a private voice message is transcribed in Go (whisper-1,
// verbose_json), its language normalized.
func TestG43Transcribe(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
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
	for _, p := range [][]any{
		{"old", "openai", "sk-old", nil, 1, "2026-01-01"},
		{"proxy", "openai", "sk-proxy", "https://proxy.invalid/v1", 1, "2026-02-01"},
		{"proxy2", "openai", "sk-proxy2", "https://proxy2.invalid/v1", 1, "2026-02-15"},
		{"off", "openai", "sk-off", nil, 0, "2026-05-01"},
		{"dummy", "openai", "dummy", nil, 1, "2026-04-01"},
		{"real", "openai", "sk-real", nil, 1, "2026-03-15"},
	} {
		if _, err := db.Exec(`INSERT INTO providers (id, name, type, models, api_key, base_url, enabled, created_at, updated_at) VALUES (?, ?, ?, '[]', ?, ?, ?, ?, ?)`,
			p[0], p[0], p[1], p[2], p[3], p[4], p[5], p[5]); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var got struct{ auth, model, format, filename, ctype, body string }
	whisperHits := 0
	answer := `{"text":" 你好 ","language":"Chinese"}`
	status := 200
	whisper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		whisperHits++
		got.auth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			got.model = r.FormValue("model")
			got.format = r.FormValue("response_format")
			if fh := r.MultipartForm.File["file"]; len(fh) == 1 {
				got.filename = fh[0].Filename
				got.ctype = fh[0].Header.Get("Content-Type")
				f, _ := fh[0].Open()
				data, _ := io.ReadAll(f)
				got.body = string(data)
			}
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer whisper.Close()
	old := groupWhisperURL
	groupWhisperURL = whisper.URL
	defer func() { groupWhisperURL = old }()

	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api.telegram.org/bottok1/getFile":
			body, _ := io.ReadAll(r.Body)
			switch {
			case strings.Contains(string(body), `"nofile"`):
				_, _ = io.WriteString(w, `{"ok":false}`)
			case strings.Contains(string(body), `"gone"`):
				_, _ = io.WriteString(w, `{"ok":true,"result":{"file_path":"voice/gone.oga"}}`)
			default:
				_, _ = io.WriteString(w, `{"ok":true,"result":{"file_path":"voice/f1.oga"}}`)
			}
		case "/api.telegram.org/file/bottok1/voice/f1.oga":
			_, _ = io.WriteString(w, "OggS-voice")
		default:
			http.NotFound(w, r)
		}
	}))
	defer tg.Close()
	t.Setenv(authbase.Env, tg.URL)

	rig := &ownedRig{settings: `{"telegram":{"enabled":true,"botToken":"tok1"}}`}
	rt := &rtLog{}
	cfg := rig.cfg(t, rt, &sendRec{})
	cfg.DB = func() *sql.DB { return db }
	cfg.DataDir = dataDir
	s := New(cfg)
	defer s.Close()
	s.Boot()
	b := s.owned()
	if b == nil {
		t.Fatal("no owned bot")
	}
	hits := func() int { mu.Lock(); defer mu.Unlock(); return whisperHits }
	run := func(fileID string) string {
		t.Helper()
		v, err := b.transcribe(fileID)
		if err != nil {
			t.Fatal(err)
		}
		return jsonx.MarshalString(v)
	}

	if r := run("f1"); r != `{"text":" 你好 ","language":"zh"}` {
		t.Fatalf("transcribe %s", r)
	}
	mu.Lock()
	if got.auth != "Bearer sk-real" || got.model != "whisper-1" || got.format != "verbose_json" || got.filename != "voice.ogg" || got.ctype != "audio/ogg" || got.body != "OggS-voice" {
		t.Fatalf("request %+v", got)
	}
	mu.Unlock()

	for lang, want := range map[string]string{
		`"language":" EN "`:    `"en"`,
		`"language":"Welsh"`:   `"cy"`,
		`"language":"klingon"`: `"klingon"`,
		`"language":""`:        `null`,
		`"language":null`:      `null`,
		`"other":1`:            `null`,
	} {
		mu.Lock()
		answer = `{"text":"hi",` + lang + `}`
		mu.Unlock()
		if r := run("f1"); r != `{"text":"hi","language":`+want+`}` {
			t.Fatalf("%s: %s", lang, r)
		}
	}

	// null: no text, an error status, no file, a download that is not ok.
	n := hits()
	mu.Lock()
	answer = `{"text":""}`
	mu.Unlock()
	if r := run("f1"); r != "null" {
		t.Fatalf("no text %s", r)
	}
	mu.Lock()
	answer, status = `{"error":"x"}`, 500
	mu.Unlock()
	if r := run("f1"); r != "null" {
		t.Fatalf("500 %s", r)
	}
	mu.Lock()
	answer, status = `{"text":"ok","language":"english"}`, 200
	mu.Unlock()
	if run("nofile") != "null" || run("gone") != "null" || hits() != n+2 {
		t.Fatalf("no file / a 404 download: %d", hits()-n)
	}

	// Whisper switched off: null, never posted.
	rig.mu.Lock()
	rig.settings = `{"telegram":{"enabled":true,"botToken":"tok1"},"whisper":{"enabled":false}}`
	rig.mu.Unlock()
	if run("f1") != "null" || hits() != n+2 {
		t.Fatal("whisper off: posted")
	}
	rig.mu.Lock()
	rig.settings = `{"telegram":{"enabled":true,"botToken":"tok1"}}`
	rig.mu.Unlock()

	// Only proxies: the newest of them; no key at all: null, never posted.
	if _, err := db.Exec(`DELETE FROM providers WHERE id IN ('real', 'old')`); err != nil {
		t.Fatal(err)
	}
	if run("f1") != `{"text":"ok","language":"en"}` {
		t.Fatal("proxy key")
	}
	mu.Lock()
	if got.auth != "Bearer sk-proxy2" {
		t.Fatalf("proxy auth %s", got.auth)
	}
	mu.Unlock()
	if _, err := db.Exec(`DELETE FROM providers WHERE type = 'openai' AND enabled = 1`); err != nil {
		t.Fatal(err)
	}
	if run("f1") != "null" || hits() != n+3 {
		t.Fatal("no key: posted")
	}
	for _, c := range rt.all() {
		if c == "transcribe" {
			t.Fatal("Node was asked")
		}
	}

	// The channel kept in Node: Node's call.
	t.Setenv("ALMA_NODE_CHANNEL_TELEGRAM", "1")
	_, _ = b.transcribe("f1")
	asked := false
	for _, c := range rt.all() {
		asked = asked || c == "transcribe"
	}
	if !asked || hits() != n+3 {
		t.Fatalf("Node channel: %v", rt.all())
	}
}
