package voicesend

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL);
CREATE TABLE providers (id TEXT PRIMARY KEY, type TEXT, api_key TEXT, base_url TEXT);`

type call struct {
	mode, method, url string
	headers           []providers.Header
	body              []byte
}

type rig struct {
	db      *sql.DB
	reg     *router.Registry
	svc     *Service
	pending []string
	pendRes *jsonx.Object
	calls   []call
	fetch   func(c call) (*providers.FetchResult, error)
	ffmpeg  [][]string
	ffErr   error
}

func newRig(t *testing.T) *rig {
	t.Helper()
	rg := &rig{db: routetest.DB(t, schema), reg: router.New("")}
	rg.pendRes = jsonx.NewObject()
	rg.pendRes.Set("success", false)
	rg.fetch = func(c call) (*providers.FetchResult, error) {
		if strings.Contains(c.url, "/sendVoice") {
			return &providers.FetchResult{Status: 200, Body: []byte(`{"ok":true,"result":{}}`)}, nil
		}
		return &providers.FetchResult{Status: 200, Body: []byte("MP3")}, nil
	}
	tmp := t.TempDir()
	rg.svc = &Service{
		DB: func() *sql.DB { return rg.db },
		Pending: func(_ context.Context, text string) (*jsonx.Object, error) {
			rg.pending = append(rg.pending, text)
			return rg.pendRes, nil
		},
		Fetch: func(_ context.Context, mode, method, u string, h []providers.Header, b []byte) (*providers.FetchResult, error) {
			c := call{mode, method, u, h, b}
			rg.calls = append(rg.calls, c)
			return rg.fetch(c)
		},
		FFmpeg: func(_ context.Context, args []string) error {
			rg.ffmpeg = append(rg.ffmpeg, args)
			if rg.ffErr != nil {
				return rg.ffErr
			}
			in, err := os.ReadFile(args[2])
			if err != nil {
				return err
			}
			return os.WriteFile(args[len(args)-1], append([]byte("OGG:"), in...), 0o644)
		},
		TmpDir: tmp,
	}
	rg.svc.Register(rg.reg)
	return rg
}

func (rg *rig) settings(t *testing.T, s string) {
	t.Helper()
	if _, err := rg.db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', ?)`, s); err != nil {
		t.Fatal(err)
	}
}

func (rg *rig) post(t *testing.T, body string, status int) string {
	t.Helper()
	return string(jsonx.Marshal(routetest.Obj(t, rg.reg, "POST", "/api/voice/send", body, status)))
}

func (rg *rig) isDefer(t *testing.T, body string) {
	t.Helper()
	if _, err := routetest.Do(t, rg.reg, "POST", "/api/voice/send", body); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("%s: err = %v, want defer", body, err)
	}
}

func header(c call, name string) string {
	for _, h := range c.headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// TestVoiceSendChecks: the 400s, the pending callback's answers, and no
// fallback without a bot token and a chat.
func TestVoiceSendChecks(t *testing.T) {
	rg := newRig(t)
	for _, b := range []string{"", `{}`, `{"text":""}`, `{"text":7}`, `{"text":["a"]}`} {
		if got := rg.post(t, b, 400); got != `{"success":false,"error":"Missing \"text\" field"}` {
			t.Fatalf("%q: %s", b, got)
		}
	}
	if len(rg.pending) != 0 {
		t.Fatal("pending called for a 400")
	}
	if got := rg.post(t, `{"text":"hi"}`, 200); got != `{"success":false,"error":"No active Telegram context and no bot token configured"}` {
		t.Fatal(got)
	}
	rg.settings(t, `{"telegram":{"botToken":"tok"}}`)
	if got := rg.post(t, `{"text":"hi"}`, 200); !strings.Contains(got, "no bot token") {
		t.Fatal(got)
	}
	rg.pendRes.Set("success", true)
	if got := rg.post(t, `{"text":"hi"}`, 200); got != `{"success":true}` {
		t.Fatal(got)
	}
	rg.pendRes = jsonx.NewObject()
	rg.pendRes.Set("threw", "Error: boom")
	if got := rg.post(t, `{"text":"hi"}`, 500); got != `{"success":false,"error":"Error: boom"}` {
		t.Fatal(got)
	}
	if strings.Join(rg.pending, ",") != "hi,hi,hi,hi" || len(rg.calls) != 0 {
		t.Fatalf("pending %v, calls %d", rg.pending, len(rg.calls))
	}

	// Inputs Node would read differently: nothing runs.
	n := len(rg.pending)
	rg.settings(t, `not json`)
	rg.isDefer(t, `{"text":"hi"}`)
	rg.settings(t, `{"telegram":{"botToken":7,"chatId":1}}`)
	rg.isDefer(t, `{"text":"hi"}`)
	rg.settings(t, `{"telegram":{"botToken":"t"}}`)
	rg.isDefer(t, `{"text":"hi","chatId":{"a":1}}`)
	rg.settings(t, `{"telegram":{"botToken":"t","chatId":1},"tts":{"provider":"elevenlabs","apiKey":["k"]}}`)
	rg.isDefer(t, `{"text":"hi"}`)
	rg.isDefer(t, `[1]`)
	if len(rg.pending) != n {
		t.Fatal("pending called for a deferred request")
	}
	rg.svc.Pending = nil
	rg.isDefer(t, `{"text":"hi"}`)
}

// TestVoiceSendElevenLabs: ElevenLabs' mp3, ffmpeg's OGG/Opus at
// convertToOpus's paths (removed after), then sendVoice's form.
func TestVoiceSendElevenLabs(t *testing.T) {
	rg := newRig(t)
	rg.settings(t, `{"telegram":{"botToken":"tok","chatId":"999"},"heartbeat":{"targetChatId":5},"tts":{"provider":"elevenlabs","apiKey":"xk","voiceId":"v1","modelId":"m2"}}`)
	if got := rg.post(t, `{"text":"hello","chatId":12345}`, 200); got != `{"success":true}` {
		t.Fatal(got)
	}
	if len(rg.calls) != 2 {
		t.Fatalf("calls = %d", len(rg.calls))
	}
	el := rg.calls[0]
	if el.mode != "bare" || el.method != "POST" || el.url != "https://api.elevenlabs.io/v1/text-to-speech/v1" ||
		header(el, "xi-api-key") != "xk" || header(el, "Content-Type") != "application/json" ||
		string(el.body) != `{"text":"hello","model_id":"m2"}` {
		t.Fatalf("elevenlabs = %+v %s", el, el.body)
	}
	args := rg.ffmpeg[0]
	if len(args) != 12 || !strings.HasPrefix(filepath.Base(args[2]), "alma-tts-in-") || !strings.HasSuffix(args[2], ".mp3") ||
		strings.Join(args[3:11], " ") != "-c:a libopus -b:a 64k -ar 48000 -ac 1" || !strings.HasPrefix(filepath.Base(args[11]), "alma-tts-out-") {
		t.Fatalf("ffmpeg %v", args)
	}
	for _, f := range []string{args[2], args[11]} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("%s left behind", f)
		}
	}
	tg := rg.calls[1]
	if tg.mode != "net" || !strings.HasSuffix(tg.url, "api.telegram.org/bottok/sendVoice") {
		t.Fatalf("telegram = %s %s", tg.mode, tg.url)
	}
	mt, params, err := mime.ParseMediaType(header(tg, "Content-Type"))
	if err != nil || mt != "multipart/form-data" || !strings.HasPrefix(params["boundary"], "----formdata-undici-0") {
		t.Fatalf("content-type %q", header(tg, "Content-Type"))
	}
	mr := multipart.NewReader(bytes.NewReader(tg.body), params["boundary"])
	p1, _ := mr.NextPart()
	v1, _ := io.ReadAll(p1)
	p2, _ := mr.NextPart()
	v2, _ := io.ReadAll(p2)
	if p1.FormName() != "chat_id" || string(v1) != "12345" || p2.FormName() != "voice" || p2.FileName() != "voice.ogg" ||
		p2.Header.Get("Content-Type") != "audio/ogg" || string(v2) != "OGG:MP3" {
		t.Fatalf("form: %s=%s %s/%s=%s", p1.FormName(), v1, p2.FormName(), p2.FileName(), v2)
	}

	// Telegram's ok:false, its non-JSON answer, a failed fetch.
	rg.fetch = func(c call) (*providers.FetchResult, error) {
		if strings.Contains(c.url, "/sendVoice") {
			return &providers.FetchResult{Status: 400, Body: []byte(`{"ok":false}`)}, nil
		}
		return &providers.FetchResult{Status: 200, Body: []byte("MP3")}, nil
	}
	if got := rg.post(t, `{"text":"hello"}`, 200); got != `{"success":false}` {
		t.Fatal(got)
	}
	if !strings.Contains(string(rg.calls[len(rg.calls)-1].body), "\r\n\r\n999\r\n") {
		t.Fatal("settings chat id not used")
	}
	rg.fetch = func(c call) (*providers.FetchResult, error) {
		if strings.Contains(c.url, "/sendVoice") {
			return &providers.FetchResult{Status: 502, Body: []byte(`<html>`)}, nil
		}
		return &providers.FetchResult{Status: 200, Body: []byte("MP3")}, nil
	}
	if got := rg.post(t, `{"text":"hello"}`, 500); !strings.Contains(got, `"error":"SyntaxError:`) {
		t.Fatal(got)
	}
	rg.fetch = func(c call) (*providers.FetchResult, error) {
		if strings.Contains(c.url, "/sendVoice") {
			return nil, errors.New("fetch failed")
		}
		return &providers.FetchResult{Status: 200, Body: []byte("MP3")}, nil
	}
	if got := rg.post(t, `{"text":"hello"}`, 500); got != `{"success":false,"error":"TypeError: fetch failed"}` {
		t.Fatal(got)
	}
}

// TestVoiceSendOpenAI: a failed ElevenLabs falls back to OpenAI tts-1 with
// getOpenAIApiKeyForTts's key; no key, OpenAI's error and ffmpeg's are
// "TTS generation failed" with no Telegram request.
func TestVoiceSendOpenAI(t *testing.T) {
	rg := newRig(t)
	rg.settings(t, `{"telegram":{"botToken":"tok"},"heartbeat":{"targetChatId":42},"tts":{"provider":"elevenlabs","apiKey":"xk"}}`)
	tgCalls := func() int {
		n := 0
		for _, c := range rg.calls {
			if strings.Contains(c.url, "sendVoice") {
				n++
			}
		}
		return n
	}
	rg.fetch = func(c call) (*providers.FetchResult, error) {
		switch {
		case strings.Contains(c.url, "elevenlabs"):
			return &providers.FetchResult{Status: 401, Body: []byte("no")}, nil
		case strings.Contains(c.url, "/sendVoice"):
			return &providers.FetchResult{Status: 200, Body: []byte(`{"ok":true}`)}, nil
		}
		return &providers.FetchResult{Status: 200, Body: []byte("OAI")}, nil
	}
	if got := rg.post(t, `{"text":"hi"}`, 200); got != `{"success":false,"error":"TTS generation failed"}` {
		t.Fatal(got) // no OpenAI provider
	}
	if !strings.HasSuffix(rg.calls[0].url, "/text-to-speech/r6qgCCGI7RWKXCagm158") || !strings.Contains(string(rg.calls[0].body), `"model_id":"eleven_multilingual_v2"`) {
		t.Fatalf("defaults: %s %s", rg.calls[0].url, rg.calls[0].body)
	}
	for _, q := range []string{
		`INSERT INTO providers VALUES ('a', 'openai', 'sk-proxy', 'https://proxy')`,
		`INSERT INTO providers VALUES ('b', 'openai', 'sk-dummy', NULL)`,
		`INSERT INTO providers VALUES ('c', 'openai', 'sk-real', '')`,
	} {
		if _, err := rg.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rg.calls = nil
	if got := rg.post(t, `{"text":"hi"}`, 200); got != `{"success":true}` {
		t.Fatal(got)
	}
	oa := rg.calls[1]
	if oa.url != "https://api.openai.com/v1/audio/speech" || header(oa, "Authorization") != "Bearer sk-real" ||
		string(oa.body) != `{"model":"tts-1","voice":"alloy","input":"hi"}` {
		t.Fatalf("openai = %s %v %s", oa.url, oa.headers, oa.body)
	}
	if !strings.Contains(string(rg.calls[2].body), "\r\n\r\n42\r\n") || !strings.Contains(string(rg.calls[2].body), "OGG:OAI") {
		t.Fatal("heartbeat chat / audio")
	}
	// Only a proxied key: the first row's.
	if _, err := rg.db.Exec(`DELETE FROM providers WHERE id <> 'a'`); err != nil {
		t.Fatal(err)
	}
	rg.calls = nil
	rg.post(t, `{"text":"hi"}`, 200)
	if header(rg.calls[1], "Authorization") != "Bearer sk-proxy" {
		t.Fatal("first-row key")
	}
	n := tgCalls()
	rg.ffErr = errors.New("exit status 1")
	if got := rg.post(t, `{"text":"hi"}`, 200); !strings.Contains(got, "TTS generation failed") {
		t.Fatal(got)
	}
	rg.ffErr = nil
	rg.fetch = func(c call) (*providers.FetchResult, error) {
		if strings.Contains(c.url, "openai") {
			return nil, errors.New("fetch failed")
		}
		return &providers.FetchResult{Status: 401}, nil
	}
	if got := rg.post(t, `{"text":"hi"}`, 200); !strings.Contains(got, "TTS generation failed") {
		t.Fatal(got)
	}
	if tgCalls() != n {
		t.Fatal("Telegram called after a TTS failure")
	}
	if left, _ := filepath.Glob(filepath.Join(rg.svc.TmpDir, "*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
