package cloudstt

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// doubao.test.ts and doubao-stream.test.ts. No test reaches Volcengine:
// the flash API is fakeFetch and the streaming recognizer fakeSocket.

func serverResult(t *testing.T, js string, last, gz bool) []byte {
	t.Helper()
	payload := []byte(js)
	if gz {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		_, _ = w.Write(payload)
		_ = w.Close()
		payload = b.Bytes()
	}
	flags, comp := byte(0b0001), byte(0)
	if last {
		flags = 0b0011
	}
	if gz {
		comp = 1
	}
	out := []byte{0x11, 0b1001<<4 | flags, 1<<4 | comp, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	seq := int32(1)
	if last {
		seq = -2
	}
	binary.BigEndian.PutUint32(out[4:], uint32(seq))
	binary.BigEndian.PutUint32(out[8:], uint32(len(payload)))
	return append(out, payload...)
}

func serverError(code uint32, msg string) []byte {
	out := []byte{0x11, 0b1111 << 4, 1 << 4, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(out[4:], code)
	binary.BigEndian.PutUint32(out[8:], uint32(len(msg)))
	return append(out, msg...)
}

// fakeSocket records frames and answers the last audio frame with reply.
type fakeSocket struct {
	url     string
	headers map[string]string
	mu      sync.Mutex
	sent    [][]byte
	inbox   [][]byte
	reply   func(sent [][]byte) [][]byte
	// closes: the socket closes once the inbox is read.
	closes bool
	closed bool
}

func (f *fakeSocket) Write(_ context.Context, b []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, append([]byte{}, b...))
	if b[1]&0x0f == 0b0010 && f.reply != nil {
		f.inbox = append(f.inbox, f.reply(f.sent)...)
	}
	return nil
}

func (f *fakeSocket) Read(ctx context.Context) ([]byte, error) {
	f.mu.Lock()
	if len(f.inbox) > 0 {
		b := f.inbox[0]
		f.inbox = f.inbox[1:]
		f.mu.Unlock()
		return b, nil
	}
	closes := f.closes
	f.mu.Unlock()
	if closes {
		return nil, errSocketClosed
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f *fakeSocket) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

type fakeServer struct {
	mu     sync.Mutex
	opened []*fakeSocket
	reply  func(sent [][]byte) [][]byte
	refuse func(resource string) int
	closes bool
}

func (s *fakeServer) open(_ context.Context, url string, headers []providers.Header) (DoubaoSocket, error) {
	h := map[string]string{}
	for _, x := range headers {
		h[x.Name] = x.Value
	}
	f := &fakeSocket{url: url, headers: h, reply: s.reply, closes: s.closes}
	s.mu.Lock()
	s.opened = append(s.opened, f)
	s.mu.Unlock()
	if s.refuse != nil {
		if st := s.refuse(h["X-Api-Resource-Id"]); st != 0 {
			return nil, &HandshakeError{st}
		}
	}
	return f, nil
}

func (s *fakeServer) resources() []string {
	var out []string
	for _, f := range s.opened {
		out = append(out, f.headers["X-Api-Resource-Id"])
	}
	return out
}

func answering(t *testing.T, text string) *fakeServer {
	return &fakeServer{reply: func([][]byte) [][]byte {
		return [][]byte{serverResult(t, `{"result":{"text":`+jsonx.MarshalString(text)+`}}`, true, false)}
	}}
}

func testClient(f *fakeFetch, open DoubaoOpener) *client {
	return &client{fetch: f.fetch, sleep: func(time.Duration) {}, now: time.Now, open: open, streamTimeout: 30 * time.Second}
}

func doubaoHeader(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return h
}

func forgetStreamKeys() {
	streamResourceByKey.Lock()
	streamResourceByKey.m = map[string]string{}
	streamResourceByKey.Unlock()
}

var uuidRE = regexp.MustCompile(`^[0-9a-f-]{36}$`)

// stereoWav is pcm16ToWav(Buffer.alloc(samples*2*channels, 1), rate, channels).
func stereoWav(samples int, rate uint32, channels int) []byte {
	data := bytes.Repeat([]byte{1}, samples*2*channels)
	return encodeWav(&pcmAudio{audioFormat: 1, channels: channels, sampleRate: rate, bitsPerSample: 16, data: data})
}

func TestG194DoubaoFlash(t *testing.T) {
	forgetStreamKeys()
	t.Cleanup(forgetStreamKeys)
	okHdr := doubaoHeader("X-Api-Status-Code", "20000000", "X-Api-Message", "OK")
	audio := []byte("OggS-voice")
	req := func() *Request { return &Request{Audio: audio, MimeType: "audio/ogg", FileName: "v.ogg"} }

	// App ID + Access Token.
	f := &fakeFetch{t: t, replies: []reply{{status: 200, body: `{"audio_info":{"duration":2499},"result":{"text":"关闭透传。","utterances":[]}}`, header: okHdr}}}
	out, err := testClient(f, nil).doubao(context.Background(), &Config{AppID: "1234", APIKey: "tok"}, req())
	if err != nil || *out != (Result{Text: "关闭透传。"}) {
		t.Fatalf("%+v %v", out, err)
	}
	c := f.calls[0]
	if c.Method != "POST" || c.URL != "https://openspeech.bytedance.com/api/v3/auc/bigmodel/recognize/flash" || c.Headers["x-api-app-key"] != "1234" || c.Headers["x-api-access-key"] != "tok" || c.Headers["x-api-resource-id"] != "volc.bigasr.auc_turbo" || c.Headers["x-api-sequence"] != "-1" || c.Headers["content-type"] != "application/json" || !uuidRE.MatchString(c.Headers["x-api-request-id"]) {
		t.Fatalf("%+v", c)
	}
	if _, has := c.Headers["x-api-key"]; has {
		t.Fatal(c.Headers)
	}
	if got := string(c.Body); got != `{"user":{"uid":"alma"},"audio":{"data":"`+base64.StdEncoding.EncodeToString(audio)+`"},"request":{"model_name":"bigmodel"}}` {
		t.Fatal(got)
	}

	// X-Api-Key without an App ID; the request's language comes back.
	f = &fakeFetch{t: t, replies: []reply{{status: 200, body: `{"result":{"text":" hi "}}`, header: okHdr}}}
	r := req()
	r.Language = "ja"
	if out, err := testClient(f, nil).doubao(context.Background(), &Config{APIKey: "new-key"}, r); err != nil || *out != (Result{Text: "hi", Language: "ja"}) {
		t.Fatalf("%+v %v", out, err)
	}
	if h := f.calls[0].Headers; h["x-api-key"] != "new-key" || h["x-api-app-key"] != "" || h["x-api-access-key"] != "" {
		t.Fatal(h)
	}

	// Silence.
	f = &fakeFetch{t: t, replies: []reply{{status: 200, body: `{}`, header: doubaoHeader("X-Api-Status-Code", "20000003", "X-Api-Message", "silence")}}}
	if out, err := testClient(f, nil).doubao(context.Background(), &Config{APIKey: "k"}, req()); err != nil || *out != (Result{}) {
		t.Fatalf("%+v %v", out, err)
	}

	// A refusal the streaming recognizer shares.
	refuse := &fakeServer{refuse: func(string) int { return 403 }}
	f = &fakeFetch{t: t, replies: []reply{{status: 403, body: `{}`, header: doubaoHeader("X-Api-Status-Code", "45000010", "X-Api-Message", "requested resource not granted")}}}
	_, err = testClient(f, refuse.open).doubao(context.Background(), &Config{APIKey: "k"}, req())
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.Status != 403 || err.Error() != "Doubao: HTTP 403 45000010 requested resource not granted; streaming: HTTP 403 for volc.seedasr.sauc.duration" {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(refuse.resources(), doubaoStreamResources) {
		t.Fatal(refuse.resources())
	}

	// No status header, the body as the message; a 200 the status refuses.
	f = &fakeFetch{t: t, replies: []reply{{status: 500, body: "  bad\n\tgateway  "}}}
	if _, err := testClient(f, nil).doubao(context.Background(), &Config{APIKey: "k"}, req()); err == nil || err.Error() != "Doubao: HTTP 500 bad gateway" {
		t.Fatal(err)
	}
	f = &fakeFetch{t: t, replies: []reply{{status: 200, body: `{}`, header: doubaoHeader("X-Api-Status-Code", "45000001", "X-Api-Message", "invalid")}}}
	if _, err := testClient(f, nil).doubao(context.Background(), &Config{APIKey: "k"}, req()); err == nil || err.Error() != "Doubao: HTTP 200 45000001 invalid" {
		t.Fatal(err)
	}
	// result.text a number: the trim throws.
	f = &fakeFetch{t: t, replies: []reply{{status: 200, body: `{"result":{"text":5}}`, header: okHdr}}}
	if _, err := testClient(f, nil).doubao(context.Background(), &Config{APIKey: "k"}, req()); err == nil {
		t.Fatal("no error")
	}
	f = &fakeFetch{t: t, replies: []reply{{status: 200, body: `null`, header: okHdr}}}
	if _, err := testClient(f, nil).doubao(context.Background(), &Config{APIKey: "k"}, req()); err == nil || !strings.Contains(err.Error(), "reading 'result'") {
		t.Fatal(err)
	}
}

func TestG194DoubaoWithoutFlash(t *testing.T) {
	forgetStreamKeys()
	t.Cleanup(forgetStreamKeys)
	wav := pcm16ToWav(make([]byte, 3200), 16000)
	req := func() *Request { return &Request{Audio: wav, MimeType: "audio/wav", FileName: "a.wav"} }

	// Refused by flash: streaming, and straight there next time.
	s := answering(t, "打开设置。")
	f := &fakeFetch{t: t, replies: []reply{{status: 403, body: `{}`, header: doubaoHeader("X-Api-Status-Code", "45000030", "X-Api-Message", "requested resource not granted")}}}
	for i := 0; i < 2; i++ {
		out, err := testClient(f, s.open).doubao(context.Background(), &Config{APIKey: "new"}, req())
		if err != nil || *out != (Result{Text: "打开设置。"}) {
			t.Fatalf("%d: %+v %v", i, out, err)
		}
	}
	if len(f.calls) != 1 || !reflect.DeepEqual(s.resources(), []string{"volc.seedasr.sauc.duration", "volc.seedasr.sauc.duration"}) {
		t.Fatal(f.urls(), s.resources())
	}
	// The remembered resource refused: back to flash.
	s.refuse = func(string) int { return 401 }
	f.replies = []reply{{status: 200, body: `{"result":{"text":"flash"}}`, header: doubaoHeader("X-Api-Status-Code", "20000000")}}
	if out, err := testClient(f, s.open).doubao(context.Background(), &Config{APIKey: "new"}, req()); err != nil || out.Text != "flash" || knownStreamResource(&Config{APIKey: "new"}) != "" {
		t.Fatalf("%+v %v", out, err)
	}

	// Any other flash failure is not retried over streaming.
	s = answering(t, "x")
	f = &fakeFetch{t: t, replies: []reply{{status: 500, body: `{}`, header: doubaoHeader("X-Api-Status-Code", "55000000", "X-Api-Message", "internal")}}}
	if _, err := testClient(f, s.open).doubao(context.Background(), &Config{APIKey: "k"}, req()); err == nil || err.Error() != "Doubao: HTTP 500 55000000 internal" || len(s.opened) != 0 {
		t.Fatal(err)
	}

	// A WAV only Node reads: Node's, before anything is sent.
	odd := encodeWav(&pcmAudio{audioFormat: 1, channels: 1, sampleRate: 16000, bitsPerSample: 12, data: make([]byte, 6)})
	f = &fakeFetch{t: t}
	if _, err := testClient(f, nil).doubao(context.Background(), &Config{APIKey: "k"}, &Request{Audio: odd, MimeType: "audio/wav", FileName: "a.wav"}); !errors.Is(err, errDefer) {
		t.Fatal(err)
	}
	// A WebM flash refuses: the stream cannot take it either.
	f = &fakeFetch{t: t, replies: []reply{{status: 403, body: "no"}}}
	if _, err := testClient(f, nil).doubao(context.Background(), &Config{APIKey: "k"}, &Request{Audio: []byte("x"), MimeType: "audio/webm", FileName: "v.webm"}); err == nil || err.Error() != "Doubao: HTTP 403 no; streaming: streaming recognition takes WAV, Ogg/Opus or MP3, not audio/webm" {
		t.Fatal(err)
	}
}

func TestG194DoubaoStream(t *testing.T) {
	wav := func(samples int) []byte { return stereoWav(samples, 16000, 1) }
	stream := func(s *fakeServer, cfg *Config, audio []byte, resources []string) (string, string, error) {
		a, err := doubaoStreamAudio(&Request{Audio: audio, MimeType: "audio/wav", FileName: "a.wav"})
		return testClient(&fakeFetch{t: t}, s.open).doubaoStream(context.Background(), cfg, a, err, resources)
	}

	// The setup, then 200 ms packets with the last flagged; the settled text.
	s := &fakeServer{reply: func([][]byte) [][]byte {
		return [][]byte{serverResult(t, `{"result":{"text":"你好"}}`, false, false), serverResult(t, `{"result":{"text":"你好，世界。"}}`, true, false)}
	}}
	text, resource, err := stream(s, &Config{AppID: "1234", APIKey: "tok"}, wav(8000), nil)
	if err != nil || text != "你好，世界。" || resource != "volc.seedasr.sauc.duration" {
		t.Fatal(text, resource, err)
	}
	c := s.opened[0]
	if c.url != "wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_nostream" || c.headers["X-Api-App-Key"] != "1234" || c.headers["X-Api-Access-Key"] != "tok" || c.headers["X-Api-Key"] != "" || c.headers["X-Api-Sequence"] != "-1" || !uuidRE.MatchString(c.headers["X-Api-Connect-Id"]) || !c.closed {
		t.Fatalf("%+v", c)
	}
	setup, audio := c.sent[0], c.sent[1:]
	if !bytes.Equal(setup[:4], []byte{0x11, 0x10, 0x10, 0}) {
		t.Fatal(setup[:4])
	}
	if got := string(setup[8:]); got != `{"user":{"uid":"alma"},"audio":{"format":"pcm","codec":"raw","rate":16000,"bits":16,"channel":1},"request":{"model_name":"bigmodel","enable_itn":true,"enable_punc":true,"enable_ddc":true,"result_type":"full"}}` {
		t.Fatal(got)
	}
	var sizes []uint32
	var flags []byte
	for _, f := range audio {
		sizes = append(sizes, binary.BigEndian.Uint32(f[4:]))
		flags = append(flags, f[1])
	}
	if !reflect.DeepEqual(sizes, []uint32{6400, 6400, 3200}) || !bytes.Equal(flags, []byte{0x20, 0x20, 0x22}) {
		t.Fatal(sizes, flags)
	}

	// The next resource after a refusal; X-Api-Key alone; a gzipped answer.
	s = &fakeServer{
		reply:  func([][]byte) [][]byte { return [][]byte{serverResult(t, `{"result":{"text":" ok "}}`, true, true)} },
		refuse: func(r string) int { return map[bool]int{true: 403}[strings.HasPrefix(r, "volc.seedasr")] },
	}
	text, resource, err = stream(s, &Config{APIKey: "new"}, wav(100), nil)
	if err != nil || text != "ok" || resource != "volc.bigasr.sauc.duration" {
		t.Fatal(text, resource, err)
	}
	if !reflect.DeepEqual(s.resources(), []string{"volc.seedasr.sauc.duration", "volc.bigasr.sauc.duration"}) || s.opened[0].headers["X-Api-Key"] != "new" || s.opened[0].headers["X-Api-App-Key"] != "" {
		t.Fatal(s.resources())
	}

	// Empty audio is silence; other errors fail.
	s = &fakeServer{reply: func([][]byte) [][]byte { return [][]byte{serverError(45000002, "empty audio")} }}
	if text, _, err := stream(s, &Config{APIKey: "k"}, wav(10), nil); err != nil || text != "" {
		t.Fatal(text, err)
	}
	s = &fakeServer{reply: func([][]byte) [][]byte { return [][]byte{serverError(45000151, "invalid audio format")} }}
	if _, _, err := stream(s, &Config{APIKey: "k"}, wav(10), nil); err == nil || err.Error() != "Doubao: 45000151 invalid audio format" {
		t.Fatal(err)
	}
	// A handshake status other than a refusal stops the round.
	s = &fakeServer{refuse: func(string) int { return 500 }}
	if _, _, err := stream(s, &Config{APIKey: "k"}, wav(10), nil); err == nil || err.Error() != "Doubao: Unexpected server response: 500" || len(s.opened) != 1 {
		t.Fatal(err)
	}

	// A close: the text so far, or a failure without any.
	s = &fakeServer{closes: true, reply: func([][]byte) [][]byte { return [][]byte{serverResult(t, `{"result":{"text":"part"}}`, false, false)} }}
	if text, _, err := stream(s, &Config{APIKey: "k"}, wav(10), nil); err != nil || text != "part" {
		t.Fatal(text, err)
	}
	s = &fakeServer{closes: true}
	if _, _, err := stream(s, &Config{APIKey: "k"}, wav(10), nil); err == nil || err.Error() != "Doubao: the streaming recognizer closed without a result" {
		t.Fatal(err)
	}
	// No last frame in time: the text so far, or a failure without any.
	short := func(s *fakeServer) (string, error) {
		a, _ := doubaoStreamAudio(&Request{Audio: wav(10), MimeType: "audio/wav", FileName: "a.wav"})
		c := testClient(&fakeFetch{t: t}, s.open)
		c.streamTimeout = 20 * time.Millisecond
		text, _, err := c.doubaoStream(context.Background(), &Config{APIKey: "k"}, a, nil, nil)
		return text, err
	}
	if text, err := short(&fakeServer{reply: func([][]byte) [][]byte {
		return [][]byte{serverResult(t, `{"result":{"text":"so far"}}`, false, false)}
	}}); err != nil || text != "so far" {
		t.Fatal(text, err)
	}
	if _, err := short(&fakeServer{}); err == nil || err.Error() != "Doubao: no answer from the streaming recognizer" {
		t.Fatal(err)
	}
}

func TestG194DoubaoStreamAudio(t *testing.T) {
	a, err := doubaoStreamAudio(&Request{Audio: stereoWav(48000, 48000, 2), MimeType: "audio/wav", FileName: "a.wav"})
	n := 0
	for _, p := range a.packets {
		n += len(p)
	}
	if err != nil || a.format != "pcm" || a.codec != "raw" || n != 32000 {
		t.Fatal(a.format, n, err)
	}
	a, err = doubaoStreamAudio(&Request{Audio: []byte("OggS-voice"), MimeType: "audio/ogg", FileName: "v.ogg"})
	if err != nil || a.format != "ogg" || a.codec != "opus" || len(a.packets) != 1 {
		t.Fatal(a, err)
	}
	if a, err := doubaoStreamAudio(&Request{Audio: []byte("ID3"), MimeType: "audio/mpeg", FileName: "v.mp3"}); err != nil || a.format != "mp3" {
		t.Fatal(a, err)
	}
	if a, err := doubaoStreamAudio(&Request{Audio: []byte{}, MimeType: "", FileName: "v.oga"}); err != nil || a.format != "ogg" || len(a.packets) != 1 || len(a.packets[0]) != 0 {
		t.Fatal(a, err)
	}
	if _, err := doubaoStreamAudio(&Request{Audio: []byte("x"), MimeType: "audio/webm", FileName: "v.webm"}); err == nil || !strings.Contains(err.Error(), "WAV, Ogg/Opus or MP3") {
		t.Fatal(err)
	}
	float := encodeWav(&pcmAudio{audioFormat: 3, channels: 1, sampleRate: 16000, bitsPerSample: 32, data: make([]byte, 8)})
	if _, err := doubaoStreamAudio(&Request{Audio: float, MimeType: "audio/wav", FileName: "a.wav"}); err == nil || err.Error() != "Doubao: streaming recognition takes 16-bit PCM WAV, not format 3 at 32 bits" {
		t.Fatal(err)
	}
}

func TestG194DoubaoFrames(t *testing.T) {
	if f := doubaoFrame(0b0010, 0b0010, 0, []byte{1, 2}); !bytes.Equal(f, []byte{0x11, 0x22, 0, 0, 0, 0, 0, 2, 1, 2}) {
		t.Fatal(f)
	}
	r := parseDoubaoReply(serverResult(t, `{"result":{"text":"x"}}`, true, false))
	if r == nil || r.isError || r.text == nil || *r.text != "x" || !r.last {
		t.Fatalf("%+v", r)
	}
	if r := parseDoubaoReply(serverError(55000031, "busy")); r == nil || !r.isError || r.code != 55000031 || r.message != "busy" {
		t.Fatalf("%+v", r)
	}
	if parseDoubaoReply([]byte{1}) != nil || parseDoubaoReply([]byte{0x11, 0x20, 0, 0}) != nil {
		t.Fatal("not nil")
	}
	// No JSON, or no string text: a result with none.
	if r := parseDoubaoReply(serverResult(t, `nope`, false, false)); r == nil || r.text != nil || r.last {
		t.Fatalf("%+v", r)
	}
	if r := parseDoubaoReply(serverResult(t, `{"result":{"text":1}}`, true, false)); r == nil || r.text != nil {
		t.Fatalf("%+v", r)
	}
	// A size past the end.
	b := serverResult(t, `{"result":{"text":"x"}}`, true, false)
	if r := parseDoubaoReply(b[:len(b)-1]); r == nil || r.text != nil {
		t.Fatalf("%+v", r)
	}
}

// The routes: a Doubao failure in Test names the services its key needs.
func TestG194DoubaoRoutes(t *testing.T) {
	forgetStreamKeys()
	t.Cleanup(forgetStreamKeys)
	fx := newFixture(t, `{"whisper":{"provider":"doubao","language":"zh-CN"},"speechProviders":{"doubao":{"apiKey":"k","appId":" 42 "}}}`,
		reply{status: 200, body: `{"result":{"text":"你好"}}`, header: doubaoHeader("X-Api-Status-Code", "20000000")},
		reply{status: 403, body: "", header: doubaoHeader("X-Api-Message", "denied")},
	)
	w, err := fx.post(t, "/api/speech/transcribe", ogg, "Content-Type", "audio/ogg")
	if err != nil || w.Code != 200 || w.Body.String() != `{"text":"你好","language":"zh"}` {
		t.Fatal(err, w.Code, w.Body)
	}
	if h := fx.f.calls[0].Headers; h["x-api-app-key"] != "42" || h["x-api-access-key"] != "k" {
		t.Fatal(h)
	}
	fx.open = (&fakeServer{refuse: func(string) int { return 403 }}).open
	w, err = fx.post(t, "/api/speech/test", []byte(`{"provider":"doubao"}`), "Content-Type", "application/json")
	if err != nil || w.Code != 200 || w.Body.String() != `{"ok":false,"error":"Doubao: HTTP 403 denied; streaming: HTTP 403 for volc.seedasr.sauc.duration`+doubaoRefusalHint+`"}` {
		t.Fatal(err, w.Code, w.Body)
	}
}
