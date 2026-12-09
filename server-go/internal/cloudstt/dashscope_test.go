package cloudstt

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// G195: dashscope.test.ts's speech-input cases. No test reaches DashScope:
// requests go to fakeFetch, sockets to dsFake, and the keys are made up.

type dsMsg struct {
	binary bool
	data   []byte
}

// dsFake is a DashScope socket: inbox is what it has to say, reply what
// it answers each text message with.
type dsFake struct {
	url     string
	headers map[string]string
	mu      sync.Mutex
	sent    []dsMsg
	inbox   []string
	reply   func(ev any) []string
	// closes: the socket closes once the inbox is read; else it is silent.
	closes bool
	closed bool
}

func (f *dsFake) Write(_ context.Context, binary bool, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, dsMsg{binary, append([]byte{}, data...)})
	if !binary && f.reply != nil {
		ev, _ := jsonx.Parse(data)
		f.inbox = append(f.inbox, f.reply(ev)...)
	}
	return nil
}

func (f *dsFake) Read(ctx context.Context) (bool, []byte, error) {
	f.mu.Lock()
	if len(f.inbox) > 0 {
		b := f.inbox[0]
		f.inbox = f.inbox[1:]
		f.mu.Unlock()
		return false, []byte(b), nil
	}
	closes := f.closes
	f.mu.Unlock()
	if closes {
		return false, nil, errSocketClosed
	}
	<-ctx.Done()
	return false, nil, ctx.Err()
}

func (f *dsFake) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

func (f *dsFake) texts(t *testing.T) []*jsonx.Object {
	t.Helper()
	var out []*jsonx.Object
	for _, m := range f.sent {
		if !m.binary {
			v, err := jsonx.Parse(m.data)
			if err != nil {
				t.Fatal(err)
			}
			o, _ := jsonx.AsObject(v)
			out = append(out, o)
		}
	}
	return out
}

func (f *dsFake) binaries() []byte {
	var out []byte
	for _, m := range f.sent {
		if m.binary {
			out = append(out, m.data...)
		}
	}
	return out
}

func (f *dsFake) open(_ context.Context, url string, headers []providers.Header) (DashscopeSocket, error) {
	f.url = url
	f.headers = map[string]string{}
	for _, h := range headers {
		f.headers[h.Name] = h.Value
	}
	return f, nil
}

func dsClient(t *testing.T, f *fakeFetch, open DashscopeOpener) *client {
	now := time.Unix(1_800_000_000, 0)
	if open == nil {
		open = func(_ context.Context, url string, _ []providers.Header) (DashscopeSocket, error) {
			t.Fatalf("unexpected dial %s", url)
			return nil, nil
		}
	}
	return &client{
		fetch: f.fetch, sleep: func(d time.Duration) { now = now.Add(d) }, now: func() time.Time { return now },
		timeout: 120 * time.Second, dsOpen: open, dsTimeout: 60 * time.Second,
	}
}

func dsJSON(t *testing.T, v any) string {
	t.Helper()
	return jsonx.MarshalString(v)
}

func wavInfo(t *testing.T, b []byte) (rate uint32, channels int, size int) {
	t.Helper()
	w, err := parseWav(b)
	if err != nil {
		t.Fatal(err)
	}
	return w.sampleRate, w.channels, len(w.data)
}

func TestG195Routes(t *testing.T) {
	for model, want := range map[string]string{
		"":                           "qwen-asr",
		"qwen3-asr-flash":            "qwen-asr",
		"qwen-audio-asr":             "qwen-asr",
		"qwen-audio-3.1-asr-flash":   "qwen-audio-asr",
		"qwen3-asr-flash-realtime":   "realtime",
		"Qwen3-ASR-Flash-Realtime":   "realtime",
		"paraformer-realtime-v2":     "stream",
		"gummy-realtime-v1":          "stream",
		"fun-asr-realtime":           "stream",
		"paraformer-v2":              "file",
		"fun-asr":                    "file",
		"sensevoice-v1":              "file",
		"qwen3-asr-flash-filetrans":  "file",
		"fun-asr-flash-8k-realtime":  "stream",
		"paraformer-8k-v2-realtime ": "stream",
	} {
		if got := dashscopeSTTRoute(model); got != want {
			t.Errorf("%q: %s, want %s", model, got, want)
		}
	}
	if got := joinSentences([]string{" 今天 ", "天气。", "Hello", "world", "", "好"}); got != "今天天气。Hello world好" {
		t.Fatal(got)
	}
}

func TestG195QwenASR(t *testing.T) {
	audio := []byte("OggS-voice")
	f := &fakeFetch{t: t, replies: []reply{ok(`{"output":{"choices":[{"message":{"content":[{"text":"欢迎使用阿里云。"}],"annotations":[{"language":"zh","type":"audio_info"}]}}]}}`)}}
	out, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "sk-ds"}, &Request{Audio: audio, MimeType: "audio/ogg", FileName: "v.ogg"})
	if err != nil || *out != (Result{Text: "欢迎使用阿里云。", Language: "zh"}) {
		t.Fatalf("%+v %v", out, err)
	}
	c := f.calls[0]
	if c.URL != "https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation" || c.Headers["authorization"] != "Bearer sk-ds" || c.Headers["content-type"] != "application/json" {
		t.Fatalf("%+v", c)
	}
	want := `{"model":"qwen3-asr-flash","input":{"messages":[{"role":"user","content":[{"audio":"data:audio/ogg;base64,` + base64.StdEncoding.EncodeToString(audio) + `"}]}]},"parameters":{"asr_options":{"enable_itn":false}}}`
	if string(c.Body) != want {
		t.Fatalf("%s", c.Body)
	}

	// The international endpoint, a language asked for.
	f = &fakeFetch{t: t, replies: []reply{ok(`{"output":{"choices":[{"message":{"content":[{"text":" hi "}]}}]}}`)}}
	out, err = dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "sk-ds", Region: "intl"}, &Request{Audio: audio, MimeType: "audio/ogg", Language: "en"})
	if err != nil || *out != (Result{Text: "hi", Language: "en"}) {
		t.Fatalf("%+v %v", out, err)
	}
	if c := f.calls[0]; c.URL != dashscopeIntl+dashscopePath || dsJSON(t, bodyJSON(t, c).Val("parameters")) != `{"asr_options":{"enable_itn":false,"language":"en"}}` {
		t.Fatalf("%+v %s", c, c.Body)
	}

	// A refused key.
	f = &fakeFetch{t: t, replies: []reply{{status: 401, body: `{"code":"InvalidApiKey","message":"Invalid API-key provided."}`}}}
	_, err = dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "bad"}, &Request{Audio: audio, MimeType: "audio/ogg"})
	var pe *ProviderError
	if !errors.As(err, &pe) || err.Error() != "DashScope: HTTP 401 InvalidApiKey: Invalid API-key provided." || pe.Status != 401 {
		t.Fatalf("%v", err)
	}
	// A model the endpoint refuses is named; a body that is not JSON is quoted.
	for body, want := range map[string]string{
		`{"code":"InvalidParameter","message":"Model not exist."}`: "DashScope: HTTP 400 InvalidParameter: Model not exist. (model qwen3-asr-flash)",
		" upstream down ": "DashScope: HTTP 400 upstream down",
		`null`:            "DashScope: HTTP 400 null",
		``:                "DashScope: HTTP 400",
	} {
		f = &fakeFetch{t: t, replies: []reply{{status: 400, body: body}}}
		if _, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "k"}, &Request{Audio: audio}); err == nil || err.Error() != want {
			t.Errorf("%q: %v", body, err)
		}
	}
	// outputText's other shapes.
	for body, want := range map[string]string{
		`{"output":{"text":" plain "}}`:                                       "plain",
		`{"output":{"sentence":[{"text":"今天"},{"text":"好。"},{"text":"OK"}]}}`: "今天好。OK",
		`{"output":{"sentence":{"text":"one"}}}`:                              "one",
		`{"output":{}}`:                                                       "",
	} {
		f = &fakeFetch{t: t, replies: []reply{ok(body)}}
		out, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "k"}, &Request{Audio: audio})
		if err != nil || out.Text != want {
			t.Errorf("%s: %+v %v", body, out, err)
		}
	}
	f = &fakeFetch{t: t, replies: []reply{ok(`null`)}}
	if _, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "k"}, &Request{Audio: audio}); err == nil || err.Error() != "Cannot read properties of null (reading 'output')" {
		t.Fatal(err)
	}
}

func TestG195QwenAudio(t *testing.T) {
	// A 48 kHz stereo WAV goes as 16 kHz mono, with its rate.
	wav := stereoWav(48000, 48000, 2)
	f := &fakeFetch{t: t, replies: []reply{ok(`{"output":{"text":"你好，阿里云。","sentence":{"text":"x"}}}`)}}
	out, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "sk-ds", STTModel: "qwen-audio-3.1-asr-flash"}, &Request{Audio: wav, MimeType: "audio/wav", Language: "zh"})
	if err != nil || *out != (Result{Text: "你好，阿里云。", Language: "zh"}) {
		t.Fatalf("%+v %v", out, err)
	}
	b := bodyJSON(t, f.calls[0])
	if dsJSON(t, b.Val("parameters")) != `{"format":"wav","sample_rate":"16000","language_hints":["zh"]}` || b.Val("model") != "qwen-audio-3.1-asr-flash" {
		t.Fatalf("%s", f.calls[0].Body)
	}
	item := opt(first(opt(first(opt(b.Val("input"), "messages")), "content")), "input_audio")
	data, _ := opt(item, "data").(string)
	if opt(first(opt(first(opt(b.Val("input"), "messages")), "content")), "type") != "input_audio" || !strings.HasPrefix(data, "data:audio/wav;base64,") {
		t.Fatalf("%s", f.calls[0].Body)
	}
	sent, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(data, "data:audio/wav;base64,"))
	if rate, ch, n := wavInfo(t, sent); rate != 16000 || ch != 1 || n != 32000 {
		t.Fatalf("%d %d %d", rate, ch, n)
	}

	// An MP3 refused inline goes through temporary storage.
	mp3 := []byte("ID3-mp3-bytes")
	f = &fakeFetch{t: t, replies: []reply{
		{status: 400, body: `{"code":"InvalidParameter","message":"too large"}`},
		ok(`{"data":{"policy":"pol","signature":"sig","upload_dir":"dashscope-instant/x/2026-12-09/y","upload_host":"https://example.invalid/oss","expire_in_seconds":300,"max_file_size_mb":100,"capacity_limit_mb":999,"oss_access_key_id":"LTA","x_oss_object_acl":"private","x_oss_forbid_overwrite":"true"}}`),
		ok(``),
		ok(`{"output":{"text":"hello"}}`),
	}}
	out, err = dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "sk-ds", STTModel: "qwen-audio-3.0-asr-flash"}, &Request{Audio: mp3, MimeType: "audio/mpeg", FileName: "v.mp3"})
	if err != nil || out.Text != "hello" {
		t.Fatalf("%+v %v", out, err)
	}
	if got := f.urls(); !reflect.DeepEqual(got, []string{
		"POST " + dashscopeCN + dashscopePath,
		"GET https://dashscope.aliyuncs.com/api/v1/uploads?action=getPolicy&model=qwen-audio-3.0-asr-flash",
		"POST https://example.invalid/oss",
		"POST " + dashscopeCN + dashscopePath,
	}) {
		t.Fatalf("%q", got)
	}
	if f.calls[1].Headers["authorization"] != "Bearer sk-ds" || f.calls[2].Headers["authorization"] != "" {
		t.Fatalf("%+v %+v", f.calls[1], f.calls[2])
	}
	keys, values, files := dsForm(t, f.calls[2])
	if !reflect.DeepEqual(keys, []string{"OSSAccessKeyId", "Signature", "policy", "x-oss-object-acl", "x-oss-forbid-overwrite", "key", "success_action_status", "file"}) {
		t.Fatal(keys)
	}
	key := values["key"]
	if !regexp.MustCompile(`^dashscope-instant/x/2026-12-09/y/alma-[0-9a-f-]{36}\.mp3$`).MatchString(key) || values["OSSAccessKeyId"] != "LTA" || values["Signature"] != "sig" || values["policy"] != "pol" || values["x-oss-object-acl"] != "private" || values["x-oss-forbid-overwrite"] != "true" || values["success_action_status"] != "200" {
		t.Fatalf("%v", values)
	}
	if fl := files["file"]; fl.name != key[strings.LastIndex(key, "/")+1:] || fl.ctype != "audio/mpeg" || !bytes.Equal(fl.data, mp3) {
		t.Fatalf("%+v", fl)
	}
	last := f.calls[3]
	lb := bodyJSON(t, last)
	if last.Headers["x-dashscope-ossresourceresolve"] != "enable" || dsJSON(t, lb.Val("parameters")) != `{"format":"mp3"}` ||
		opt(opt(first(opt(first(opt(lb.Val("input"), "messages")), "content")), "input_audio"), "data") != "oss://"+key {
		t.Fatalf("%+v %s", last, last.Body)
	}

	// What it cannot take.
	_, err = dsClient(t, &fakeFetch{t: t}, nil).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "qwen-audio-3.1-asr-flash"}, &Request{Audio: []byte("x"), MimeType: "audio/webm"})
	if err == nil || err.Error() != "DashScope: qwen-audio-3.1-asr-flash takes WAV, MP3 or Ogg/Opus recordings, not audio/webm; qwen3-asr-flash takes any" {
		t.Fatal(err)
	}
	// An upload without a policy.
	f = &fakeFetch{t: t, replies: []reply{{status: 400, body: `{}`}, ok(`{"data":{"upload_host":"https://example.invalid/oss"}}`)}}
	if _, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "qwen-audio-3.1-asr-flash"}, &Request{Audio: mp3, MimeType: "audio/mpeg"}); err == nil || err.Error() != "DashScope: no upload policy in the answer" {
		t.Fatal(err)
	}
}

type dsFile struct {
	name, ctype string
	data        []byte
}

func dsForm(t *testing.T, c call) ([]string, map[string]string, map[string]dsFile) {
	t.Helper()
	_, params, err := mime.ParseMediaType(c.Headers["content-type"])
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(bytes.NewReader(c.Body), params["boundary"])
	var keys []string
	values := map[string]string{}
	files := map[string]dsFile{}
	for {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		keys = append(keys, p.FormName())
		if p.FileName() != "" {
			files[p.FormName()] = dsFile{p.FileName(), p.Header.Get("Content-Type"), b}
		} else {
			values[p.FormName()] = string(b)
		}
	}
	return keys, values, files
}

const dsPolicy = `{"data":{"policy":"pol","signature":"sig","upload_dir":"d/x","upload_host":"https://example.invalid/oss","oss_access_key_id":"LTA","x_oss_object_acl":"private","x_oss_forbid_overwrite":"true"}}`

func TestG195File(t *testing.T) {
	wav := stereoWav(160, 16000, 1)
	f := &fakeFetch{t: t, replies: []reply{
		ok(dsPolicy), ok(``),
		ok(`{"output":{"task_id":"t-1","task_status":"PENDING"},"request_id":"r"}`),
		ok(`{"output":{"task_id":"t-1","task_status":"PENDING"}}`),
		ok(`{"output":{"task_id":"t-1","task_status":"RUNNING"}}`),
		ok(`{"output":{"task_id":"t-1","task_status":"SUCCEEDED","results":[{"file_url":"oss://x","transcription_url":"https://example.invalid/r.json","subtask_status":"SUCCEEDED"}]}}`),
		ok(`{"transcripts":[{"channel_id":0,"text":"Hello world,"},{"channel_id":1,"text":" this is Alma. "}]}`),
	}}
	c := dsClient(t, f, nil)
	out, err := c.dashscope(context.Background(), &Config{APIKey: "sk-ds", STTModel: "paraformer-v2"}, &Request{Audio: wav, MimeType: "audio/wav", FileName: "a.wav", Language: "en"})
	if err != nil || *out != (Result{Text: "Hello world, this is Alma.", Language: "en"}) {
		t.Fatalf("%+v %v", out, err)
	}
	_, values, _ := dsForm(t, f.calls[1])
	key := values["key"]
	if !strings.HasSuffix(key, ".wav") {
		t.Fatal(key)
	}
	sub := f.calls[2]
	if sub.URL != dashscopeCN+dashscopeFilePath || sub.Headers["x-dashscope-async"] != "enable" || sub.Headers["x-dashscope-ossresourceresolve"] != "enable" || sub.Headers["authorization"] != "Bearer sk-ds" ||
		string(sub.Body) != `{"model":"paraformer-v2","input":{"file_urls":["oss://`+key+`"]},"parameters":{"language_hints":["en"]}}` {
		t.Fatalf("%+v %s", sub, sub.Body)
	}
	for _, p := range f.calls[3:6] {
		if p.Method != "GET" || p.URL != "https://dashscope.aliyuncs.com/api/v1/tasks/t-1" || p.Headers["authorization"] != "Bearer sk-ds" || p.Headers["content-type"] != "" {
			t.Fatalf("%+v", p)
		}
	}
	if r := f.calls[6]; r.URL != "https://example.invalid/r.json" || len(r.Headers) != 0 {
		t.Fatalf("%+v", r)
	}

	// Qwen's file model: one file_url, the result under output.result.
	f = &fakeFetch{t: t, replies: []reply{
		ok(dsPolicy), ok(``), ok(`{"output":{"task_id":"t-2"}}`),
		ok(`{"output":{"task_status":"SUCCEEDED","result":{"transcription_url":"https://example.invalid/q.json"}}}`),
		ok(`{"transcripts":[{"text":"你好。"}]}`),
	}}
	out, err = dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "qwen3-asr-flash-filetrans", Region: "intl"}, &Request{Audio: []byte("OggS"), MimeType: "audio/ogg"})
	if err != nil || out.Text != "你好。" {
		t.Fatalf("%+v %v", out, err)
	}
	if b := string(f.calls[2].Body); f.calls[0].URL != "https://dashscope-intl.aliyuncs.com/api/v1/uploads?action=getPolicy&model=qwen3-asr-flash-filetrans" ||
		!regexp.MustCompile(`^\{"model":"qwen3-asr-flash-filetrans","input":\{"file_url":"oss://d/x/alma-[0-9a-f-]{36}\.ogg"\},"parameters":\{"channel_id":\[0\],"enable_itn":false\}\}$`).MatchString(b) {
		t.Fatal(b)
	}

	// No speech, a failed task, and a task that never ends.
	for _, tc := range []struct {
		status, want string
	}{
		{`{"output":{"task_status":"SUCCEEDED","results":[{"code":"SUCCESS_WITH_NO_VALID_FRAGMENT","subtask_status":"FAILED"}]}}`, ""},
		{`{"output":{"task_status":"FAILED","results":[{"subtask_status":"SUCCEEDED"},{"code":"SUCCESS_WITH_NO_VALID_FRAGMENT"}]}}`, ""},
		{`{"output":{"task_status":"FAILED","code":"InvalidFile.DecodeFailed","message":"decode failed"}}`, "DashScope: InvalidFile.DecodeFailed: decode failed"},
		{`{"output":{"task_status":"FAILED","results":[{"subtask_status":"FAILED","code":"InvalidFile.DecodeFailed","message":"decode failed"}]}}`, "DashScope: InvalidFile.DecodeFailed: decode failed"},
		{`{"output":{"task_status":"FAILED"}}`, "DashScope: task FAILED"},
		{`{"output":{"task_status":"CANCELED"}}`, "DashScope: task CANCELED"},
	} {
		f = &fakeFetch{t: t, replies: []reply{ok(dsPolicy), ok(``), ok(`{"output":{"task_id":"t-3"}}`), ok(tc.status)}}
		out, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "fun-asr"}, &Request{Audio: []byte("OggS"), MimeType: "audio/ogg"})
		got := ""
		if err != nil {
			got = err.Error()
		} else if out.Text != "" {
			got = "text " + out.Text
		}
		if got != tc.want {
			t.Errorf("%s: %q", tc.status, got)
		}
	}
	var replies []reply
	replies = append(replies, ok(dsPolicy), ok(``), ok(`{"output":{"task_id":"t-4"}}`))
	for range 121 {
		replies = append(replies, ok(`{"output":{"task_status":"RUNNING"}}`))
	}
	f = &fakeFetch{t: t, replies: replies}
	if _, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "fun-asr"}, &Request{Audio: []byte("OggS"), MimeType: "audio/ogg"}); err == nil || err.Error() != "DashScope: transcription timed out" {
		t.Fatal(err)
	}
	if n := len(f.calls) - 3; n != 121 {
		t.Fatalf("%d polls", n)
	}
	// No task id.
	f = &fakeFetch{t: t, replies: []reply{ok(dsPolicy), ok(``), ok(`{"output":{}}`)}}
	if _, err := dsClient(t, f, nil).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "fun-asr"}, &Request{Audio: []byte("OggS"), MimeType: "audio/ogg"}); err == nil || err.Error() != "DashScope: no task id in the answer" {
		t.Fatal(err)
	}
}

// inference answers run-task and finish-task as Paraformer does.
func inference(finished func() []string) func(ev any) []string {
	return func(ev any) []string {
		switch opt(opt(ev, "header"), "action") {
		case "run-task":
			return []string{`{"header":{"event":"task-started","task_id":"x"},"payload":{}}`}
		case "finish-task":
			return finished()
		}
		return nil
	}
}

func dsSentence(s string) string {
	return `{"header":{"event":"result-generated"},"payload":{"output":{"sentence":` + s + `}}}`
}

func TestG195Stream(t *testing.T) {
	wav := stereoWav(48000, 48000, 2)
	fake := &dsFake{reply: inference(func() []string {
		return []string{
			dsSentence(`{"begin_time":0,"text":"今天"}`),
			dsSentence(`{"heartbeat":true}`),
			dsSentence(`{"begin_time":0,"text":"今天天气很好。"}`),
			dsSentence(`{"begin_time":1200,"text":"出去走走。"}`),
			`not json`,
			`{"header":{"event":"task-finished"}}`,
		}
	})}
	out, err := dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "sk-ds", Region: "intl", STTModel: "paraformer-realtime-v2"}, &Request{Audio: wav, MimeType: "audio/wav", Language: "zh"})
	if err != nil || *out != (Result{Text: "今天天气很好。出去走走。", Language: "zh"}) {
		t.Fatalf("%+v %v", out, err)
	}
	if fake.url != "wss://dashscope-intl.aliyuncs.com/api-ws/v1/inference/" || fake.headers["Authorization"] != "Bearer sk-ds" || !fake.closed {
		t.Fatalf("%s %v %v", fake.url, fake.headers, fake.closed)
	}
	ev := fake.texts(t)
	if len(ev) != 2 {
		t.Fatalf("%d", len(ev))
	}
	taskID, _ := opt(ev[0].Val("header"), "task_id").(string)
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(taskID) ||
		dsJSON(t, ev[0]) != `{"header":{"action":"run-task","task_id":"`+taskID+`","streaming":"duplex"},"payload":{"task_group":"audio","task":"asr","function":"recognition","model":"paraformer-realtime-v2","parameters":{"format":"pcm","sample_rate":16000,"language_hints":["zh"]},"input":{}}}` ||
		dsJSON(t, ev[1]) != `{"header":{"action":"finish-task","task_id":"`+taskID+`","streaming":"duplex"},"payload":{"input":{}}}` {
		t.Fatalf("%s %s", dsJSON(t, ev[0]), dsJSON(t, ev[1]))
	}
	if n := len(fake.binaries()); n != 32000 || len(fake.sent[1].data) != dashscopePacket {
		t.Fatalf("%d", n)
	}

	// 8 kHz models; sentences by id.
	fake = &dsFake{reply: inference(func() []string {
		return []string{dsSentence(`{"sentence_id":1,"text":"hello"}`), dsSentence(`{"sentence_id":2,"text":"there"}`), dsSentence(`{"sentence_id":1,"text":"hello there"}`), dsSentence(`{"sentence_id":2,"text":"bye"}`), `{"header":{"event":"task-finished"}}`}
	})}
	out, err = dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "fun-asr-flash-8k-realtime"}, &Request{Audio: wav})
	if err != nil || out.Text != "hello there bye" || fake.url != "wss://dashscope.aliyuncs.com/api-ws/v1/inference/" {
		t.Fatalf("%+v %v", out, err)
	}
	if p := dsJSON(t, opt(fake.texts(t)[0].Val("payload"), "parameters")); p != `{"format":"pcm","sample_rate":8000}` || len(fake.binaries()) != 16000 {
		t.Fatalf("%s %d", p, len(fake.binaries()))
	}

	// Ogg/Opus as it is.
	oggData := append([]byte("OggS"), bytes.Repeat([]byte{7}, 5000)...)
	fake = &dsFake{reply: inference(func() []string { return []string{`{"header":{"event":"task-finished"}}`} })}
	out, err = dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "fun-asr-realtime"}, &Request{Audio: oggData, MimeType: "audio/ogg"})
	if err != nil || out.Text != "" || dsJSON(t, opt(fake.texts(t)[0].Val("payload"), "parameters")) != `{"format":"opus","sample_rate":16000}` || !bytes.Equal(fake.binaries(), oggData) {
		t.Fatalf("%+v %v", out, err)
	}

	// A failed task; a refused key; a socket that closes; one that says nothing.
	fake = &dsFake{reply: func(ev any) []string {
		return []string{`{"header":{"event":"task-failed","error_code":"InvalidParameter","error_message":"Model not found"}}`}
	}}
	if _, err := dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "paraformer-realtime-v9"}, &Request{Audio: wav}); err == nil || err.Error() != "DashScope: InvalidParameter: Model not found" {
		t.Fatal(err)
	}
	refuse := func(status int) DashscopeOpener {
		return func(context.Context, string, []providers.Header) (DashscopeSocket, error) {
			return nil, &HandshakeError{status}
		}
	}
	var pe *ProviderError
	if _, err := dsClient(t, &fakeFetch{t: t}, refuse(401)).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "paraformer-realtime-v2"}, &Request{Audio: wav}); !errors.As(err, &pe) || err.Error() != "DashScope: HTTP 401: the key was refused (is it for this region?)" || pe.Status != 401 {
		t.Fatal(err)
	}
	if _, err := dsClient(t, &fakeFetch{t: t}, refuse(500)).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "paraformer-realtime-v2"}, &Request{Audio: wav}); err == nil || err.Error() != "DashScope: Unexpected server response: 500" {
		t.Fatal(err)
	}
	fake = &dsFake{closes: true}
	if _, err := dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "paraformer-realtime-v2"}, &Request{Audio: wav}); err == nil || err.Error() != "DashScope: paraformer-realtime-v2 closed without a result" || !fake.closed {
		t.Fatal(err)
	}
	fake = &dsFake{}
	c := dsClient(t, &fakeFetch{t: t}, fake.open)
	c.dsTimeout = 20 * time.Millisecond
	if _, err := c.dashscope(context.Background(), &Config{APIKey: "k", STTModel: "paraformer-realtime-v2"}, &Request{Audio: wav}); err == nil || err.Error() != "DashScope: no answer from paraformer-realtime-v2" {
		t.Fatal(err)
	}
	// A WAV that is not 16-bit PCM; nothing is dialed.
	float := encodeWav(&pcmAudio{audioFormat: 3, channels: 1, sampleRate: 16000, bitsPerSample: 32, data: make([]byte, 8)})
	if _, err := dsClient(t, &fakeFetch{t: t}, nil).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "paraformer-realtime-v2"}, &Request{Audio: float}); err == nil || err.Error() != "DashScope: paraformer-realtime-v2 takes 16-bit PCM WAV, not format 3 at 32 bits" {
		t.Fatal(err)
	}
}

func TestG195Realtime(t *testing.T) {
	wav := stereoWav(48000, 48000, 2)
	fake := &dsFake{inbox: []string{`{"type":"session.created","session":{}}`}, reply: func(ev any) []string {
		if opt(ev, "type") == "session.finish" {
			return []string{
				`{"type":"conversation.item.input_audio_transcription.completed","transcript":"你好。"}`,
				`{"type":"session.finished"}`,
			}
		}
		return nil
	}}
	out, err := dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "sk-ds", STTModel: "qwen3-asr-flash-realtime"}, &Request{Audio: wav, MimeType: "audio/wav", Language: "zh"})
	if err != nil || *out != (Result{Text: "你好。", Language: "zh"}) {
		t.Fatalf("%+v %v", out, err)
	}
	if fake.url != "wss://dashscope.aliyuncs.com/api-ws/v1/realtime?model=qwen3-asr-flash-realtime" || fake.headers["Authorization"] != "Bearer sk-ds" || fake.headers["OpenAI-Beta"] != "realtime=v1" || !fake.closed {
		t.Fatalf("%s %v", fake.url, fake.headers)
	}
	ev := fake.texts(t)
	n := len(ev)
	if n < 4 || ev[0].Val("type") != "session.update" || ev[n-2].Val("type") != "input_audio_buffer.commit" || ev[n-1].Val("type") != "session.finish" {
		t.Fatalf("%d events", n)
	}
	if s := dsJSON(t, ev[0].Val("session")); s != `{"modalities":["text"],"input_audio_format":"pcm","sample_rate":16000,"input_audio_transcription":{"language":"zh"},"turn_detection":null}` {
		t.Fatal(s)
	}
	if id, _ := ev[0].Val("event_id").(string); !regexp.MustCompile(`^event_[0-9a-f]{32}$`).MatchString(id) {
		t.Fatal(id)
	}
	var pcm []byte
	for _, e := range ev[1 : n-2] {
		b, err := base64.StdEncoding.DecodeString(e.Val("audio").(string))
		if e.Val("type") != "input_audio_buffer.append" || err != nil {
			t.Fatalf("%s", dsJSON(t, e))
		}
		pcm = append(pcm, b...)
	}
	if len(pcm) != 32000 || int16(binary.LittleEndian.Uint16(pcm)) != 0x0101 {
		t.Fatalf("%d", len(pcm))
	}

	// A failure; a socket that closes after a transcript.
	fake = &dsFake{inbox: []string{`{"type":"error","error":{"code":"invalid_value","message":"bad audio"}}`}}
	if _, err := dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "qwen3-asr-flash-realtime"}, &Request{Audio: wav}); err == nil || err.Error() != "DashScope: invalid_value: bad audio" {
		t.Fatal(err)
	}
	fake = &dsFake{inbox: []string{`{"type":"conversation.item.input_audio_transcription.failed"}`}}
	if _, err := dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "qwen3-asr-flash-realtime"}, &Request{Audio: wav}); err == nil || err.Error() != "DashScope: conversation.item.input_audio_transcription.failed" {
		t.Fatal(err)
	}
	fake = &dsFake{closes: true, inbox: []string{`{"type":"conversation.item.input_audio_transcription.completed","transcript":"one"}`, `{"type":"conversation.item.input_audio_transcription.completed","transcript":"two"}`}}
	if out, err := dsClient(t, &fakeFetch{t: t}, fake.open).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "qwen3-asr-flash-realtime"}, &Request{Audio: wav}); err != nil || out.Text != "one two" {
		t.Fatalf("%+v %v", out, err)
	}
	// Only a WAV.
	if _, err := dsClient(t, &fakeFetch{t: t}, nil).dashscope(context.Background(), &Config{APIKey: "k", STTModel: "qwen3-asr-flash-realtime"}, &Request{Audio: []byte("OggS"), MimeType: "audio/ogg"}); err == nil || err.Error() != "DashScope: qwen3-asr-flash-realtime takes WAV recordings, not audio/ogg; qwen3-asr-flash takes any" {
		t.Fatal(err)
	}
}

// The route: a Qwen recording in Go, the socket faked.
func TestG195Route(t *testing.T) {
	fx := newFixture(t, `{"whisper":{"provider":"dashscope","language":"zh-CN"},"speechProviders":{"dashscope":{"apiKey":"k","sttModel":"qwen3-asr-flash-realtime"}}}`)
	fake := &dsFake{inbox: []string{`{"type":"session.created"}`}, reply: func(ev any) []string {
		if opt(ev, "type") == "session.finish" {
			return []string{`{"type":"conversation.item.input_audio_transcription.completed","transcript":"好"}`, `{"type":"session.finished"}`}
		}
		return nil
	}}
	fx.dsOpen = fake.open
	fx.want(t, "/api/speech/transcribe", stereoWav(1600, 16000, 1), 200, `{"text":"好","language":"zh"}`, "Content-Type", "audio/wav")
	if len(fx.f.calls) != 0 {
		t.Fatal(fx.f.urls())
	}
}
