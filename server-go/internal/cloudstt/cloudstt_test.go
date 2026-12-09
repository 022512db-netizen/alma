package cloudstt

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// No test reaches a provider: every request goes to fakeFetch, and the
// keys are made up.

type call struct {
	Method, URL string
	Headers     map[string]string
	Body        []byte
}

type reply struct {
	status int
	body   string
	err    error
	header http.Header
}

func ok(body string) reply { return reply{status: 200, body: body} }

type fakeFetch struct {
	t       *testing.T
	replies []reply
	calls   []call
}

func (f *fakeFetch) fetch(_ context.Context, method, url string, headers []providers.Header, body []byte) (*providers.FetchResult, error) {
	h := map[string]string{}
	for _, x := range headers {
		h[strings.ToLower(x.Name)] = x.Value
	}
	f.calls = append(f.calls, call{method, url, h, body})
	if len(f.replies) == 0 {
		f.t.Fatalf("unexpected fetch %s %s", method, url)
	}
	r := f.replies[0]
	f.replies = f.replies[1:]
	if r.err != nil {
		return nil, r.err
	}
	return &providers.FetchResult{Status: r.status, Body: []byte(r.body), Header: r.header}, nil
}

func (f *fakeFetch) urls() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, c.Method+" "+c.URL)
	}
	return out
}

func bodyJSON(t *testing.T, c call) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse(c.Body)
	if err != nil {
		t.Fatalf("body %q: %v", c.Body, err)
	}
	o, _ := jsonx.AsObject(v)
	return o
}

const schema = `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, created_at TEXT, updated_at TEXT);`

type fixture struct {
	db     *sql.DB
	f      *fakeFetch
	reg    *router.Registry
	sleeps int
	now    time.Time
	// open stands in for Doubao's streaming recognizer (nil: a dial fails
	// the test).
	open DoubaoOpener
	// dsOpen stands in for DashScope's sockets (nil: a dial fails the test).
	dsOpen DashscopeOpener
}

func newFixture(t *testing.T, settings string, replies ...reply) *fixture {
	t.Helper()
	fx := &fixture{db: routetest.DB(t, schema), f: &fakeFetch{t: t, replies: replies}, now: time.Unix(1_800_000_000, 0)}
	if settings != "" {
		if _, err := fx.db.Exec(`INSERT INTO app_settings (id, settings_data) VALUES ('default', ?)`, settings); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{
		DB:    func() *sql.DB { return fx.db },
		Fetch: fx.f.fetch,
		Sleep: func(d time.Duration) { fx.sleeps++; fx.now = fx.now.Add(d) },
		Now:   func() time.Time { return fx.now },
		DoubaoOpen: func(ctx context.Context, url string, headers []providers.Header) (DoubaoSocket, error) {
			if fx.open == nil {
				t.Fatalf("unexpected dial %s", url)
			}
			return fx.open(ctx, url, headers)
		},
		DashscopeOpen: func(ctx context.Context, url string, headers []providers.Header) (DashscopeSocket, error) {
			if fx.dsOpen == nil {
				t.Fatalf("unexpected dial %s", url)
			}
			return fx.dsOpen(ctx, url, headers)
		},
	}
	fx.reg = router.New("")
	s.Register(fx.reg)
	return fx
}

// post sends a raw body with the given headers.
func (fx *fixture) post(t *testing.T, target string, body []byte, kv ...string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	for i := 0; i+1 < len(kv); i += 2 {
		req.Header.Add(kv[i], kv[i+1])
	}
	rt := fx.reg.Lookup(req)
	if rt == nil {
		t.Fatalf("no route for %s", target)
	}
	b, over, err := httpx.ReadBody(req, httpx.BodyLimit)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	return w, rt.Handler(w, req, b, over)
}

func (fx *fixture) want(t *testing.T, target string, body []byte, status int, wantJSON string, kv ...string) {
	t.Helper()
	w, err := fx.post(t, target, body, kv...)
	if err != nil {
		t.Fatalf("%s: %v", target, err)
	}
	if w.Code != status || strings.TrimSpace(w.Body.String()) != wantJSON {
		t.Fatalf("%s: %d %s, want %d %s", target, w.Code, w.Body, status, wantJSON)
	}
}

func (fx *fixture) deferred(t *testing.T, target string, body []byte, kv ...string) {
	t.Helper()
	if _, err := fx.post(t, target, body, kv...); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("%s: %v, want a defer", target, err)
	}
}

var ogg = []byte("OggS")

func deepgramSettings(extra string) string {
	return `{"whisper":{"provider":"deepgram"` + extra + `},"speechProviders":{"deepgram":{"apiKey":"k"}}}`
}

// index.test.ts 'uses whisper.language unless told one, and normalizes the answer'.
func TestG193Language(t *testing.T) {
	fx := newFixture(t, deepgramSettings(`,"language":"ja"`),
		ok(`{"results":{"channels":[{"detected_language":"ja","alternatives":[{"transcript":"こんにちは"}]}]}}`),
		ok(`{"results":{"channels":[{"detected_language":"zh-TW","alternatives":[{"transcript":"你好"}]}]}}`),
		ok(`{"results":{"channels":[{"alternatives":[{"transcript":" hi "}]}]}}`),
	)
	fx.want(t, "/api/speech/transcribe", ogg, 200, `{"text":"こんにちは","language":"ja"}`, "Content-Type", "audio/ogg")
	fx.want(t, "/api/speech/transcribe?language=auto", ogg, 200, `{"text":"你好","language":"zh"}`, "Content-Type", "audio/ogg")
	// A language given as en-US is asked as en, and answered when the provider names none.
	fx.want(t, "/api/speech/transcribe?language=en-US", ogg, 200, `{"text":"hi","language":"en"}`, "Content-Type", "audio/ogg")
	want := []string{
		"POST https://api.deepgram.com/v1/listen?model=nova-3&smart_format=true&language=ja",
		"POST https://api.deepgram.com/v1/listen?model=nova-3&smart_format=true&detect_language=true",
		"POST https://api.deepgram.com/v1/listen?model=nova-3&smart_format=true&language=en",
	}
	if got := fx.f.urls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("urls %q", got)
	}
	c := fx.f.calls[0]
	if c.Headers["authorization"] != "Token k" || c.Headers["content-type"] != "audio/ogg" || !bytes.Equal(c.Body, ogg) {
		t.Fatalf("call %+v", c)
	}
}

// index.test.ts 'routes to each provider'.
func TestG193Routes(t *testing.T) {
	for _, c := range []struct{ id, extra, url string }{
		{"soniox", ``, "https://api.soniox.com/v1/files"},
		{"assemblyai", ``, "https://api.assemblyai.com/v2/upload"},
		{"assemblyai", `,"region":"EU"`, "https://api.eu.assemblyai.com/v2/upload"},
		{"gladia", ``, "https://api.gladia.io/v2/upload"},
		{"deepgram", `,"sttModel":"nova-2"`, "https://api.deepgram.com/v1/listen?model=nova-2&smart_format=true&detect_language=true"},
		{"mimo", ``, "https://api.xiaomimimo.com/v1/chat/completions"},
		{"mimo", `,"apiKey":"tp-x","region":"ams"`, "https://token-plan-ams.xiaomimimo.com/v1/chat/completions"},
		{"mimo", `,"apiKey":"TTP-x","region":"zz"`, "https://token-plan-cn.xiaomimimo.com/v1/chat/completions"},
		{"doubao", ``, doubaoASRURL},
		{"dashscope", ``, dashscopeCN + dashscopePath},
		{"dashscope", `,"region":"intl","sttModel":"qwen-audio-3.1-asr-flash"`, dashscopeIntl + dashscopePath},
	} {
		fx := newFixture(t, `{"whisper":{"provider":"`+c.id+`"},"speechProviders":{"`+c.id+`":{"apiKey":"k"`+c.extra+`}}}`, reply{status: 500, body: "{}"})
		w, err := fx.post(t, "/api/speech/transcribe", pcm16ToWav(make([]byte, 8), 16000))
		if err != nil || w.Code != 502 {
			t.Fatalf("%s: %v %d %s", c.id, err, w.Code, w.Body)
		}
		if len(fx.f.calls) != 1 || fx.f.calls[0].URL != c.url {
			t.Fatalf("%s: %q", c.id, fx.f.urls())
		}
	}
	// Several keys in one field: Node's key rotation.
	for _, id := range []string{"deepgram", "dashscope"} {
		fx := newFixture(t, `{"whisper":{"provider":"`+id+`"},"speechProviders":{"`+id+`":{"apiKey":"a,b"}}}`)
		fx.deferred(t, "/api/speech/transcribe", ogg)
		fx.deferred(t, "/api/speech/test", []byte(`{"provider":"`+id+`","config":{"apiKey":"a\nb"}}`), "Content-Type", "application/json")
		if len(fx.f.calls) != 0 {
			t.Fatal(fx.f.urls())
		}
	}
}

func TestG193TranscribeRoute(t *testing.T) {
	fx := newFixture(t, `{"whisper":{"provider":"local"}}`)
	fx.want(t, "/api/speech/transcribe", nil, 400, `{"error":"No audio"}`)
	fx.want(t, "/api/speech/transcribe", ogg, 400, `{"error":"No speech provider is set up"}`, "Content-Type", "audio/ogg")
	// The app-wide parsers read these first (no Buffer); a coded body is inflated.
	fx.deferred(t, "/api/speech/transcribe", []byte(`{"a":1}`), "Content-Type", "application/json")
	fx.deferred(t, "/api/speech/transcribe", []byte(`a=1`), "Content-Type", "application/x-www-form-urlencoded")
	fx.deferred(t, "/api/speech/transcribe", ogg, "Content-Encoding", "gzip")
	fx.deferred(t, "/api/speech/transcribe", ogg, "Content-Type", "audio/ogg; =")
	fx.deferred(t, "/api/speech/transcribe?language=%zz", ogg)
	fx.deferred(t, "/api/speech/transcribe", make([]byte, audioLimit+1))

	// No settings at all: no provider.
	fx = newFixture(t, "")
	fx.want(t, "/api/speech/transcribe", ogg, 400, `{"error":"No speech provider is set up"}`)
	fx = newFixture(t, `not json`)
	fx.want(t, "/api/speech/transcribe", ogg, 400, `{"error":"No speech provider is set up"}`)

	// The audio type: x-alma-audio-type, else the content type, else audio/wav.
	for _, c := range []struct {
		kv   []string
		want string
	}{
		{[]string{"Content-Type", "audio/webm;codecs=opus", "X-Alma-Audio-Type", "audio/mp4"}, "audio/mp4"},
		{[]string{"Content-Type", "Audio/WebM ; codecs=opus"}, "Audio/WebM"},
		{[]string{"Content-Type", "application/octet-stream"}, "audio/wav"},
		{nil, "audio/wav"},
	} {
		fx = newFixture(t, deepgramSettings(""), ok(`{}`))
		fx.want(t, "/api/speech/transcribe?language=fr&language=de", ogg, 200, `{"text":"","language":null}`, c.kv...)
		if got := fx.f.calls[0].Headers["content-type"]; got != c.want {
			t.Fatalf("%q: %q", c.kv, got)
		}
		// Two languages are no string: detected.
		if !strings.HasSuffix(fx.f.calls[0].URL, "detect_language=true") {
			t.Fatal(fx.f.calls[0].URL)
		}
	}

	// A provider's refusal is a 502 with its message.
	fx = newFixture(t, deepgramSettings(""), reply{status: 401, body: `{"err_code":"INVALID_AUTH","err_msg":"Invalid credentials."}`})
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Deepgram: HTTP 401 INVALID_AUTH: Invalid credentials."}`)
	// A fetch Go cannot make before anything went out is Node's.
	fx = newFixture(t, deepgramSettings(""), reply{err: providers.ErrUnportedFetch})
	fx.deferred(t, "/api/speech/transcribe", ogg)
	// A rejected fetch is undici's message.
	fx = newFixture(t, deepgramSettings(""), reply{err: errors.New("fetch failed")})
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"fetch failed"}`)
	// An unparseable answer is the SyntaxError.
	fx = newFixture(t, deepgramSettings(""), ok(``))
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Unexpected end of JSON input"}`)
	fx = newFixture(t, deepgramSettings(""), ok(`null`))
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Cannot read properties of null (reading 'results')"}`)
}

// deepgram.test.ts: a Flux model is refused before anything is sent, and errors read.
func TestG193Deepgram(t *testing.T) {
	fx := newFixture(t, `{"whisper":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":"k","sttModel":" flux-general-en "}}}`)
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Deepgram: flux-general-en is a Flux model, which Deepgram serves only as a live stream (/v2/listen), not for a finished recording. Use a Nova model such as nova-3 for speech input."}`)
	if len(fx.f.calls) != 0 {
		t.Fatal(fx.f.urls())
	}
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{400, `{"category":"INVALID_QUERY_PARAMETER","message":"No such model"}`, "HTTP 400 INVALID_QUERY_PARAMETER: No such model"},
		{402, `{"details":"Out of credit"}`, "HTTP 402 Out of credit"},
		{500, `  boom  `, "HTTP 500 boom"},
		{503, ``, "HTTP 503"},
		{400, `{"other":1}`, `HTTP 400 {"other":1}`},
		{400, strings.Repeat("x", 301), "HTTP 400 " + strings.Repeat("x", 300) + "…"},
	} {
		err := deepgramError(&providers.FetchResult{Status: c.status, Body: []byte(c.body)})
		if err.Error() != "Deepgram: "+c.want {
			t.Errorf("%s: %q", c.body, err)
		}
	}
}

// soniox.test.ts 'uploads, transcribes, polls, reads the transcript and deletes both'.
func TestG193Soniox(t *testing.T) {
	fx := newFixture(t, `{"whisper":{"provider":"soniox","language":"zh-CN"},"speechProviders":{"soniox":{"apiKey":"sx-key"}}}`,
		reply{status: 201, body: `{"id":"file-1"}`},
		reply{status: 201, body: `{"id":"tr-1","status":"queued"}`},
		ok(`{"id":"tr-1","status":"processing"}`),
		ok(`{"id":"tr-1","status":"completed"}`),
		ok(`{"id":"tr-1","text":" 你好 ","tokens":[{"text":"hi","language":"en"},{"text":"你","language":"zh"},{"text":"好","language":"zh"}]}`),
		reply{status: 204},
		reply{status: 204},
	)
	fx.want(t, "/api/speech/transcribe", ogg, 200, `{"text":"你好","language":"zh"}`, "Content-Type", "audio/ogg")
	want := []string{
		"POST https://api.soniox.com/v1/files",
		"POST https://api.soniox.com/v1/transcriptions",
		"GET https://api.soniox.com/v1/transcriptions/tr-1",
		"GET https://api.soniox.com/v1/transcriptions/tr-1",
		"GET https://api.soniox.com/v1/transcriptions/tr-1/transcript",
		"DELETE https://api.soniox.com/v1/transcriptions/tr-1",
		"DELETE https://api.soniox.com/v1/files/file-1",
	}
	if got := fx.f.urls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("urls %q", got)
	}
	for _, c := range fx.f.calls {
		if c.Headers["authorization"] != "Bearer sx-key" {
			t.Fatalf("auth %+v", c)
		}
	}
	if fx.sleeps != 2 {
		t.Fatalf("slept %d", fx.sleeps)
	}
	// The upload is one file part, typed as the recording.
	up := fx.f.calls[0]
	mt, params, err := mime.ParseMediaType(up.Headers["content-type"])
	if err != nil || mt != "multipart/form-data" {
		t.Fatalf("upload type %q", up.Headers["content-type"])
	}
	p, err := multipart.NewReader(bytes.NewReader(up.Body), params["boundary"]).NextPart()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(p)
	if p.FormName() != "file" || p.FileName() != "speech.wav" || p.Header.Get("Content-Type") != "audio/ogg" || !bytes.Equal(data, ogg) {
		t.Fatalf("part %q %q %q %q", p.FormName(), p.FileName(), p.Header.Get("Content-Type"), data)
	}
	if got := jsonx.MarshalString(bodyJSON(t, fx.f.calls[1])); got != `{"model":"stt-async-v6","file_id":"file-1","language_hints":["zh"]}` {
		t.Fatal(got)
	}

	// 'sends no language hints for auto and cleans up after an error status'.
	fx = newFixture(t, `{"whisper":{"provider":"soniox","language":"auto"},"speechProviders":{"soniox":{"apiKey":"k","sttModel":"stt-async-v5"}}}`,
		ok(`{"id":"file-2"}`),
		ok(`{"id":"tr-2","status":"error","error_type":"invalid_audio","error_message":"Audio could not be decoded"}`),
		reply{status: 204},
		reply{status: 204},
	)
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Soniox: invalid_audio: Audio could not be decoded"}`)
	if got := jsonx.MarshalString(bodyJSON(t, fx.f.calls[1])); got != `{"model":"stt-async-v5","file_id":"file-2"}` {
		t.Fatal(got)
	}
	if got := fx.f.urls()[2:]; !reflect.DeepEqual(got, []string{"DELETE https://api.soniox.com/v1/transcriptions/tr-2", "DELETE https://api.soniox.com/v1/files/file-2"}) {
		t.Fatalf("cleanup %q", got)
	}

	// 'fails on a rejected upload without deleting anything'.
	fx = newFixture(t, `{"whisper":{"provider":"soniox"},"speechProviders":{"soniox":{"apiKey":"bad"}}}`, reply{status: 401, body: `{"message":"Invalid API key"}`})
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Soniox: HTTP 401 {\"message\":\"Invalid API key\"}"}`)
	if len(fx.f.calls) != 1 {
		t.Fatal(fx.f.urls())
	}

	// Two minutes of polling, then a time-out; the file is still deleted, as
	// is the transcription, even when the delete itself fails.
	replies := []reply{ok(`{"id":"f"}`), ok(`{"id":"t","status":"queued"}`)}
	for i := 0; i < 241; i++ {
		replies = append(replies, ok(`{"id":"t","status":"processing"}`))
	}
	replies = append(replies, reply{err: errors.New("fetch failed")}, reply{status: 204})
	fx = newFixture(t, `{"whisper":{"provider":"soniox"},"speechProviders":{"soniox":{"apiKey":"k"}}}`, replies...)
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Soniox: transcription timed out"}`)
	if n := len(fx.f.calls); n != 245 || fx.f.calls[n-1].Method != "DELETE" {
		t.Fatalf("%d calls", n)
	}
}

func TestG193DominantLanguage(t *testing.T) {
	tok := func(ls ...string) any {
		var out []any
		for _, l := range ls {
			o := jsonx.NewObject()
			o.Set("language", l)
			out = append(out, o)
		}
		return out
	}
	for _, c := range []struct {
		tokens any
		want   string
	}{
		{tok("en", "zh", "zh"), "zh"},
		{tok("en", "zh"), "en"},
		{tok("ja-JP", "", "ja"), "ja"},
		{nil, ""},
		{"nope", ""},
	} {
		if got := dominantTokenLanguage(c.tokens); got != c.want {
			t.Errorf("%v: %q", c.tokens, got)
		}
	}
}

func TestG193AssemblyAI(t *testing.T) {
	fx := newFixture(t, `{"whisper":{"provider":"assemblyai","language":"de"},"speechProviders":{"assemblyai":{"apiKey":"aa-key","sttModel":" universal-2 , ,slam-1"}}}`,
		ok(`{"upload_url":"https://cdn.example.invalid/u1"}`),
		ok(`{"id":"t1","status":"queued"}`),
		ok(`{"id":"t1","status":"completed","text":" Hallo ","language_code":"de_ch"}`),
		ok(`{}`),
	)
	fx.want(t, "/api/speech/transcribe", ogg, 200, `{"text":"Hallo","language":"de"}`)
	want := []string{
		"POST https://api.assemblyai.com/v2/upload",
		"POST https://api.assemblyai.com/v2/transcript",
		"GET https://api.assemblyai.com/v2/transcript/t1",
		"DELETE https://api.assemblyai.com/v2/transcript/t1",
	}
	if got := fx.f.urls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("urls %q", got)
	}
	if c := fx.f.calls[0]; c.Headers["authorization"] != "aa-key" || c.Headers["content-type"] != "application/octet-stream" || !bytes.Equal(c.Body, ogg) {
		t.Fatalf("upload %+v", c)
	}
	if got := jsonx.MarshalString(bodyJSON(t, fx.f.calls[1])); got != `{"audio_url":"https://cdn.example.invalid/u1","speech_models":["universal-2","slam-1"],"language_code":"de"}` {
		t.Fatal(got)
	}

	fx = newFixture(t, `{"whisper":{"provider":"assemblyai"},"speechProviders":{"assemblyai":{"apiKey":"k"}}}`,
		ok(`{"upload_url":"u"}`),
		ok(`{"id":"t2","status":"error","error":"Audio duration is too short."}`),
		ok(`{}`),
	)
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"AssemblyAI: Audio duration is too short."}`)
	if got := jsonx.MarshalString(bodyJSON(t, fx.f.calls[1])); got != `{"audio_url":"u","speech_models":["assemblyai-stt-3-7","universal-2"],"language_detection":true}` {
		t.Fatal(got)
	}
	if fx.f.calls[2].Method != "DELETE" {
		t.Fatal(fx.f.urls())
	}

	fx = newFixture(t, `{"whisper":{"provider":"assemblyai"},"speechProviders":{"assemblyai":{"apiKey":"k"}}}`, reply{status: 401, body: `{"error":" Authentication error "}`})
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"AssemblyAI: HTTP 401 Authentication error"}`)
	fx = newFixture(t, `{"whisper":{"provider":"assemblyai"},"speechProviders":{"assemblyai":{"apiKey":"k"}}}`, ok(`{}`))
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"AssemblyAI: upload returned no url"}`)
}

func TestG193Gladia(t *testing.T) {
	fx := newFixture(t, `{"whisper":{"provider":"gladia","language":"fr"},"speechProviders":{"gladia":{"apiKey":"gl-key"}}}`,
		ok(`{"audio_url":"https://api.gladia.io/file/a1"}`),
		reply{status: 201, body: `{"id":"j1"}`},
		ok(`{"status":"processing"}`),
		ok(`{"status":"done","result":{"transcription":{"full_transcript":" Bonjour ","languages":["fr"]}}}`),
		ok(`{}`),
	)
	fx.want(t, "/api/speech/transcribe", ogg, 200, `{"text":"Bonjour","language":"fr"}`, "Content-Type", "AUDIO/OGG")
	want := []string{
		"POST https://api.gladia.io/v2/upload",
		"POST https://api.gladia.io/v2/pre-recorded",
		"GET https://api.gladia.io/v2/pre-recorded/j1",
		"GET https://api.gladia.io/v2/pre-recorded/j1",
		"DELETE https://api.gladia.io/v2/pre-recorded/j1",
	}
	if got := fx.f.urls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("urls %q", got)
	}
	for _, c := range fx.f.calls {
		if c.Headers["x-gladia-key"] != "gl-key" {
			t.Fatalf("key %+v", c)
		}
	}
	if !bytes.Contains(fx.f.calls[0].Body, []byte("Content-Disposition: form-data; name=\"audio\"; filename=\"speech.wav\"\r\nContent-Type: audio/ogg\r\n")) {
		t.Fatalf("form %q", fx.f.calls[0].Body)
	}
	if got := jsonx.MarshalString(bodyJSON(t, fx.f.calls[1])); got != `{"audio_url":"https://api.gladia.io/file/a1","model":"solaria-1","language_config":{"languages":["fr"],"code_switching":false}}` {
		t.Fatal(got)
	}
	if fx.sleeps != 2 {
		t.Fatalf("slept %d", fx.sleeps)
	}

	fx = newFixture(t, `{"whisper":{"provider":"gladia"},"speechProviders":{"gladia":{"apiKey":"k"}}}`,
		ok(`{"audio_url":"u"}`), ok(`{"id":"j2"}`), ok(`{"status":"error","error_code":422}`), ok(`{}`))
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Gladia: transcription failed (422)"}`)
	fx = newFixture(t, `{"whisper":{"provider":"gladia"},"speechProviders":{"gladia":{"apiKey":"k"}}}`,
		reply{status: 400, body: `{"message":"Invalid body","validation_errors":["audio_url must be a URL",3]}`})
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"Gladia: HTTP 400 Invalid body (audio_url must be a URL; 3)"}`)
}

// wavOf is a PCM16 WAV of the samples.
func wavOf(rate uint32, channels int, samples ...int16) []byte {
	pcm := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s))
	}
	return encodeWav(&pcmAudio{audioFormat: 1, channels: channels, sampleRate: rate, bitsPerSample: 16, data: pcm})
}

func TestG193Mimo(t *testing.T) {
	// index.test.ts 'transcribes with Xiaomi MiMo'.
	fx := newFixture(t, `{"whisper":{"provider":"mimo","language":"en"},"speechProviders":{"mimo":{"apiKey":"sk-k"}}}`,
		ok(`{"choices":[{"message":{"content":"hello"}}]}`))
	wav := pcm16ToWav(make([]byte, 3200), 16000)
	fx.want(t, "/api/speech/transcribe", wav, 200, `{"text":"hello","language":"en"}`, "Content-Type", "audio/wav")
	b := bodyJSON(t, fx.f.calls[0])
	if got := jsonx.MarshalString(b.Val("asr_options")); got != `{"language":"en"}` || b.Val("model") != "mimo-v2.5-asr" {
		t.Fatal(jsonx.MarshalString(b))
	}
	if c := fx.f.calls[0]; c.Headers["authorization"] != "Bearer sk-k" || c.Headers["content-type"] != "application/json" {
		t.Fatalf("%+v", c.Headers)
	}
	want := `[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"data:audio/wav;base64,` + base64.StdEncoding.EncodeToString(wav) + `"}}]}]`
	if got := jsonx.MarshalString(b.Val("messages")); got != want {
		t.Fatal(got[:80])
	}

	// A stereo 8 kHz WAV goes as 16 kHz mono; a language other than zh/en is auto.
	fx = newFixture(t, `{"whisper":{"provider":"mimo","language":"ja"},"speechProviders":{"mimo":{"apiKey":"k"}}}`, ok(`{"choices":[]}`))
	fx.want(t, "/api/speech/transcribe", wavOf(8000, 2, 100, 300, 1000, 1000), 200, `{"text":"","language":"ja"}`)
	b = bodyJSON(t, fx.f.calls[0])
	if got := jsonx.MarshalString(b.Val("asr_options")); got != `{"language":"auto"}` {
		t.Fatal(got)
	}
	data := jsonx.MarshalString(b.Val("messages"))
	sent, _ := base64.StdEncoding.DecodeString(data[strings.Index(data, "base64,")+7 : strings.Index(data, `"}}]}]`)])
	w, err := parseWav(sent)
	if err != nil || w.sampleRate != 16000 || w.channels != 1 {
		t.Fatalf("%v %+v", err, w)
	}
	if got := []int16{int16(binary.LittleEndian.Uint16(w.data)), int16(binary.LittleEndian.Uint16(w.data[2:])), int16(binary.LittleEndian.Uint16(w.data[4:])), int16(binary.LittleEndian.Uint16(w.data[6:]))}; !reflect.DeepEqual(got, []int16{200, 600, 1000, 1000}) {
		t.Fatalf("samples %v", got)
	}

	// The route names every recording speech.wav, so MiMo reads it as a WAV
	// (as Node does); an MP3 goes as it is, anything else is refused before
	// it is sent.
	fx = newFixture(t, `{"whisper":{"provider":"mimo"},"speechProviders":{"mimo":{"apiKey":"k"}}}`)
	fx.want(t, "/api/speech/transcribe", []byte("ID3x"), 502, `{"error":"not a WAV file"}`, "Content-Type", "audio/mpeg")
	fx.want(t, "/api/speech/transcribe", []byte("RIFFxxxxWAVE"), 502, `{"error":"WAV has no data chunk"}`)
	if mt, data, err := mimoAudio(&Request{Audio: []byte("ID3x"), MimeType: "audio/mpeg", FileName: "v.mp3"}); err != nil || mt != "audio/mpeg" || string(data) != "ID3x" {
		t.Fatal(mt, err)
	}
	if _, _, err := mimoAudio(&Request{Audio: ogg, MimeType: "audio/ogg", FileName: "v.ogg"}); err == nil || err.Error() != "Xiaomi MiMo: MiMo speech input takes WAV or MP3 recordings, not audio/ogg" {
		t.Fatal(err)
	}
	if _, _, err := mimoAudio(&Request{Audio: ogg, FileName: "v.ogg"}); err == nil || !strings.HasSuffix(err.Error(), "not v.ogg") {
		t.Fatal(err)
	}
	fx = newFixture(t, `{"whisper":{"provider":"mimo"},"speechProviders":{"mimo":{"apiKey":"k"}}}`, ok(`{"choices":[{"message":{"content":" 你好 "}}]}`))
	fx.want(t, "/api/speech/transcribe", wavOf(16000, 1, 1, 2), 200, `{"text":"你好","language":null}`)

	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{401, `{"error":{"code":"401","message":"Invalid API Key"}}`, "HTTP 401 401: Invalid API Key (a Token Plan key needs its cluster: Settings → Voice → Advanced → Region)"},
		{404, `{"error":"no such model"}`, "HTTP 404 no such model (model mimo-v2.5-asr)"},
		{500, `{"message":"busy"}`, "HTTP 500 busy"},
		{500, `{}`, "HTTP 500"},
		{502, ` bad gateway `, "HTTP 502 bad gateway"},
		{502, `null`, "HTTP 502 null"},
	} {
		err := mimoError(&providers.FetchResult{Status: c.status, Body: []byte(c.body)}, "mimo-v2.5-asr")
		if err.Error() != "Xiaomi MiMo: "+c.want {
			t.Errorf("%s: %q", c.body, err)
		}
	}
}

func TestG193TestRoute(t *testing.T) {
	post := func(fx *fixture, body string, status int, want string) {
		t.Helper()
		fx.want(t, "/api/speech/test", []byte(body), status, want, "Content-Type", "application/json")
	}
	// 'transcribes a sample and answers what was heard'.
	wav := pcm16ToWav(make([]byte, 64), 16000)
	fx := newFixture(t, "", ok(`{"results":{"channels":[{"alternatives":[{"transcript":" 希望你以后能够做得比我还好 "}]}]}}`))
	post(fx, `{"provider":"deepgram","config":{"apiKey":"k"},"audio":"`+base64.StdEncoding.EncodeToString(wav)+`","language":"zh"}`, 200, `{"ok":true,"text":"希望你以后能够做得比我还好"}`)
	if c := fx.f.calls[0]; !strings.Contains(c.URL, "language=zh") || !bytes.Equal(c.Body, wav) || c.Headers["content-type"] != "audio/wav" {
		t.Fatalf("%s %d", c.URL, len(c.Body))
	}

	// Silence through the saved provider, with the typed keys over the saved ones.
	fx = newFixture(t, `{"whisper":{"provider":"deepgram","language":"ja"},"speechProviders":{"deepgram":{"apiKey":"old"}}}`, ok(`{}`), ok(`{}`))
	post(fx, `{"config":{"apiKey":"new"}}`, 200, `{"ok":true}`)
	c := fx.f.calls[0]
	if c.Headers["authorization"] != "Token new" || !strings.HasSuffix(c.URL, "detect_language=true") {
		t.Fatalf("%+v", c)
	}
	if w, err := parseWav(c.Body); err != nil || w.sampleRate != 16000 || len(w.data) != 16000 {
		t.Fatalf("silence %v", err)
	}
	// An empty body tests the saved keys.
	fx.want(t, "/api/speech/test", nil, 200, `{"ok":true}`)
	if fx.f.calls[1].Headers["authorization"] != "Token old" {
		t.Fatal(fx.f.calls[1].Headers)
	}

	// 'needs a provider and a key'.
	fx = newFixture(t, `{"whisper":{"provider":"local"}}`)
	post(fx, `{}`, 200, `{"ok":false,"error":"No speech provider is picked"}`)
	post(fx, `{"provider":"murf","config":{"apiKey":"mk"}}`, 200, `{"ok":false,"error":"No speech provider is picked"}`)
	post(fx, `{"provider":"deepgram","config":{"apiKey":" "}}`, 200, `{"ok":false,"error":"No API key"}`)
	post(fx, `{"provider":"deepgram","config":"k"}`, 200, `{"ok":false,"error":"No API key"}`)
	post(fx, `{"provider":"doubao"}`, 200, `{"ok":false,"error":"No API key"}`)
	if len(fx.f.calls) != 0 {
		t.Fatal(fx.f.urls())
	}

	// A refusal is the answer, not a failure.
	fx = newFixture(t, "", reply{status: 403, body: `{"err_code":"FORBIDDEN","err_msg":"Insufficient permissions."}`})
	post(fx, `{"provider":"deepgram","config":{"apiKey":"k"}}`, 200, `{"ok":false,"error":"Deepgram: HTTP 403 FORBIDDEN: Insufficient permissions."}`)

	// What Go does not read as Node does stays Node's.
	fx = newFixture(t, "")
	node := func(body string, kv ...string) { t.Helper(); fx.deferred(t, "/api/speech/test", []byte(body), kv...) }
	node(`{"provider":"deepgram","config":{"apiKey":"k"},"audio":"a b"}`, "Content-Type", "application/json")
	node(`[1]`, "Content-Type", "application/json")
	node(`{"provider":"\ud800"}`, "Content-Type", "application/json")
	node(`provider=deepgram`, "Content-Type", "application/x-www-form-urlencoded")
}

func TestG193Wav(t *testing.T) {
	for _, c := range []struct {
		in   []byte
		want string
	}{
		{[]byte("OggS"), "not a WAV file"},
		{append([]byte("RIFF\x00\x00\x00\x00WAVEdata\x04\x00\x00\x00"), 1, 2, 3, 4), "WAV data before fmt"},
		{[]byte("RIFF\x00\x00\x00\x00WAVE"), "WAV has no data chunk"},
	} {
		if _, err := parseWav(c.in); err == nil || err.Error() != c.want {
			t.Errorf("%q: %v", c.in, err)
		}
	}
	// A data size of 0 or past the end reads to the end, cut to whole frames.
	w := wavOf(16000, 2, 1, 2, 3, 4)
	binary.LittleEndian.PutUint32(w[40:], 0)
	w = append(w, 9)
	a, err := parseWav(w)
	if err != nil || len(a.data) != 8 || a.channels != 2 {
		t.Fatalf("%v %+v", err, a)
	}
	// Odd chunks are padded; a high bit is dropped from the ids (ascii).
	odd := append([]byte("RIFF\x00\x00\x00\x00WAVE"), []byte("LIST\x01\x00\x00\x00x\x00")...)
	odd = append(odd, wavOf(8000, 1, 5)[12:]...)
	odd[0] |= 0x80
	if a, err := parseWav(odd); err != nil || len(a.data) != 2 || a.sampleRate != 8000 {
		t.Fatalf("%v %+v", err, a)
	}
	// 12 bits by 1 channel is not whole bytes: Node's.
	bad := wavOf(8000, 1, 5)
	binary.LittleEndian.PutUint16(bad[34:], 12)
	if _, err := parseWav(bad); !errors.Is(err, errExoticWAV) {
		t.Fatal(err)
	}
	// Downsampling: 48 kHz to 16 kHz takes every third, clamped.
	pcm := make([]byte, 12)
	for i, v := range []int16{-32768, 7, 7, 32767, 0, 0} {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	out, err := pcm16Mono(pcm, 48000, 1, 16000)
	if err != nil || len(out) != 4 || int16(binary.LittleEndian.Uint16(out)) != -32768 || int16(binary.LittleEndian.Uint16(out[2:])) != 32767 {
		t.Fatalf("%v %v", err, out)
	}
	if _, err := pcm16Mono(pcm, 0, 1, 16000); !errors.Is(err, errExoticWAV) {
		t.Fatal(err)
	}
}

func TestG193Helpers(t *testing.T) {
	if got := formEncode("a b+c/é~*-._"); got != "a+b%2Bc%2F%C3%A9%7E*-._" {
		t.Fatal(got)
	}
	for in, want := range map[any]string{" zh-CN ": "zh", "PT_br": "pt", "": "", "  ": "", float64(1): "", nil: ""} {
		if got := primaryLanguage(in); got != want {
			t.Errorf("%v: %q", in, got)
		}
	}
	// 300 UTF-16 units; a pair across the cut is left out.
	if got := cut300(strings.Repeat("a", 299) + "😀"); got != strings.Repeat("a", 299)+"…" {
		t.Fatal(got)
	}
	if got := cut300(strings.Repeat("😀", 150)); got != strings.Repeat("😀", 150) {
		t.Fatal(got)
	}
	if blobType("Audio/OGG") != "audio/ogg" || blobType("audio/oggé") != "" || blobType("a\tb") != "" {
		t.Fatal("blobType")
	}
	if _, _, err := formFile("file", &Request{FileName: `a"b`}); !errors.Is(err, errDefer) {
		t.Fatal(err)
	}
	for v, want := range map[any]string{"x": "x", float64(12): "12", float64(0): "", nil: "", false: ""} {
		if got := idOf(v); got != want {
			t.Errorf("%v: %q", v, got)
		}
	}
}
