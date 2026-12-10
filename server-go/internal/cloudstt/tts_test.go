package cloudstt

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// G196: read aloud with a cloud voice in Go. No provider is reached: the
// fetch and the sockets are fakes, the keys made up.

// speaker is a Service over fx's settings, fetch and DashScope sockets.
func speaker(t *testing.T, fx *fixture) *Service {
	return &Service{
		DB:    func() *sql.DB { return fx.db },
		Fetch: fx.f.fetch,
		DashscopeOpen: func(ctx context.Context, url string, headers []providers.Header) (DashscopeSocket, error) {
			if fx.dsOpen == nil {
				t.Fatalf("unexpected dial %s", url)
			}
			return fx.dsOpen(ctx, url, headers)
		},
		DoubaoOpen: func(_ context.Context, url string, _ []providers.Header) (DoubaoSocket, error) {
			t.Fatalf("unexpected dial %s", url)
			return nil, nil
		},
	}
}

// voiceSock is a DashScope socket that also sends binary frames.
type voiceSock struct {
	url     string
	headers map[string]string
	mu      sync.Mutex
	sent    []dsMsg
	inbox   []dsMsg
	reply   func(ev any) []dsMsg
	closes  bool
}

func (f *voiceSock) Write(_ context.Context, bin bool, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, dsMsg{bin, append([]byte{}, data...)})
	if !bin && f.reply != nil {
		ev, _ := jsonx.Parse(data)
		f.inbox = append(f.inbox, f.reply(ev)...)
	}
	return nil
}

func (f *voiceSock) Read(ctx context.Context) (bool, []byte, error) {
	f.mu.Lock()
	if len(f.inbox) > 0 {
		m := f.inbox[0]
		f.inbox = f.inbox[1:]
		f.mu.Unlock()
		return m.binary, m.data, nil
	}
	closes := f.closes
	f.mu.Unlock()
	if closes {
		return false, nil, errSocketClosed
	}
	<-ctx.Done()
	return false, nil, ctx.Err()
}

func (f *voiceSock) Close() {}

func (f *voiceSock) open(_ context.Context, url string, headers []providers.Header) (DashscopeSocket, error) {
	f.url = url
	f.headers = map[string]string{}
	for _, h := range headers {
		f.headers[h.Name] = h.Value
	}
	return f, nil
}

func (f *voiceSock) texts(t *testing.T) []*jsonx.Object {
	t.Helper()
	var out []*jsonx.Object
	for _, m := range f.sent {
		v, err := jsonx.Parse(m.data)
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		out = append(out, o)
	}
	return out
}

func txt(s string) dsMsg { return dsMsg{data: []byte(s)} }

// pcmOf is little-endian 16-bit samples.
func pcmOf(samples ...int16) []byte {
	b := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(s))
	}
	return b
}

func speak(t *testing.T, s *Service, text string) ([]byte, bool, error) {
	t.Helper()
	return s.Speak(context.Background(), text, "")
}

func wantWav(t *testing.T, got []byte, err error, want []byte) {
	t.Helper()
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("wav %d bytes, %v; want %d", len(got), err, len(want))
	}
}

func TestG196Helpers(t *testing.T) {
	for _, c := range []struct {
		text  string
		limit int
		want  string
	}{
		{"  hi  ", 10, `["hi"]`},
		{"   ", 10, `[]`},
		{"One. Two! Three?", 8, `["One." "Two!" "Three?"]`},
		{"abcdefghij", 4, `["abcd" "efgh" "ij"]`},
		{"你好。世界！再见", 4, `["你好。" "世界！" "再见"]`},
		{"ab;cdefg", 4, `["ab;" "cdef" "g"]`},
	} {
		if got := fmt.Sprintf("%q", splitForProvider(c.text, c.limit)); got != c.want {
			t.Errorf("split %q %d = %s, want %s", c.text, c.limit, got, c.want)
		}
	}
	// Buffer.from(s, 'base64'): either alphabet, junk skipped, "=" ends it.
	for in, want := range map[string]string{"aGk=": "hi", "aGk": "hi", "aG k\n": "hi", "aGk=AAAA": "hi", "-_8=": "\xfb\xff", "+/8": "\xfb\xff", "a": ""} {
		if got := string(nodeBase64(in)); got != want {
			t.Errorf("base64 %q = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"":                      "",
		"  calm\n and   slow. ": "(calm and slow)",
		"温柔地说！！":                "（温柔地说）",
		"a (b)":                 "",
		strings.Repeat("x", 17): "",
		strings.Repeat("x", 16): "(" + strings.Repeat("x", 16) + ")",
		"温柔，语速慢一点。":             "（温柔 语速慢一点）",
		"悲伤、哽咽、哭腔":              "（悲伤 哽咽 哭腔）",
		" Sad,  tired ":         "(Sad tired)",
		"用极度悲伤、哽咽的语气朗读，带着哭腔，语速缓慢、气息不稳": "",
		"用极度悲伤、哽咽的语气朗读":                "",
		"温柔：慢一点":    "",
		"a b c d e": "",
	} {
		if got := mimoStyleTag(in); got != want {
			t.Errorf("tag %q = %q, want %q", in, got, want)
		}
	}
	if got := dashscopeTextPrompt("你好", "一位老人，慢慢地说。 "); got != "一位老人，慢慢地说：“你好”" {
		t.Error(got)
	}
	if got := dashscopeTextPrompt("Hi", ""); got != `A woman says, in a natural, clear voice: "Hi"` {
		t.Error(got)
	}
	if got := dashscopeTextPrompt("こんにちは", ""); got != "一位女性用自然、清晰的语气说：“こんにちは”" {
		t.Error(got)
	}
	for model, want := range map[string]string{
		"sambert-zhichu-v1": "unsupported", "qwen3-tts-flash-realtime": "realtime", "CosyVoice-v3-flash": "cosyvoice",
		"qwen-audio-3.1-tts-next": "qwen-audio-tts-next", "qwen-audio-3.1-tts-flash": "qwen-audio-tts", "qwen3-tts-flash": "qwen-tts",
	} {
		if got := dashscopeTTSRoute(model); got != want {
			t.Errorf("route %s = %s", model, got)
		}
	}
	for model, want := range map[string]bool{"qwen3-tts-instruct-flash": true, "qwen-audio-3.1-tts-flash": true, "qwen3-tts-flash": false, "qwen-audio-3.1-asr": false} {
		if dashscopeTTSTakesInstructions(model) != want {
			t.Errorf("instructions %s", model)
		}
	}
	for _, c := range [][3]string{{"cosyvoice-v3-flash", "", "longanyang"}, {"cosyvoice-v3-flash", "Cherry", "longanyang"}, {"cosyvoice-v2", "my_voice", "my_voice"}, {"qwen-audio-3.0-tts", "", "longanhuan_v3.6"}} {
		if v, err := dashscopeFamilyVoice(c[0], c[1]); err != nil || v != c[2] {
			t.Errorf("voice %v = %s %v", c, v, err)
		}
	}
	if _, err := dashscopeFamilyVoice("cosyvoice-v3.5-plus", ""); err == nil || !strings.HasPrefix(err.Error(), "DashScope: cosyvoice-v3.5-plus has no system voices: ") {
		t.Error(err)
	}
	if _, err := dashscopeFamilyVoice("qwen-audio-9-tts", ""); err == nil || err.Error() != "DashScope: qwen-audio-9-tts has no default voice: set Voice to one of its voice ids (Settings → Voice → Advanced)" {
		t.Error(err)
	}
	for _, c := range [][3]string{{"", "", "seed-tts-2.0"}, {"S_abc", "", "seed-icl-1.0"}, {"zh_male_x_moon_bigtts", "", "seed-tts-1.0"}, {"S_abc", "custom", "custom"}} {
		if got := doubaoTTSResource(&ttsConfig{Voice: c[0], Resource: c[1]}); got != c[2] {
			t.Errorf("resource %v = %s", c, got)
		}
	}
	for _, c := range [][3]string{{"en-US-natalie", "你好", "zh-CN"}, {"de-de-matthias", "Hallo", "de-DE"}, {"natalie", "Hi", "en-US"}} {
		if got := murfLocale(c[0], c[1]); got != c[2] {
			t.Errorf("locale %v = %s", c, got)
		}
	}
	objs, err := splitJSONObjects(`{"a":"}{\"x"}` + "\n" + `{"b":{"c":1}}junk`)
	if err != nil || jsonx.MarshalString(objs) != `[{"a":"}{\"x"},{"b":{"c":1}}]` {
		t.Fatalf("%s %v", jsonx.MarshalString(objs), err)
	}
	// Parts are joined only when they share a format.
	a, b := wavOf(24000, 1, 1, 2), wavOf(24000, 1, 3)
	if got, err := concatWavs([][]byte{a, b}); err != nil || !bytes.Equal(got, wavOf(24000, 1, 1, 2, 3)) {
		t.Fatal(err)
	}
	if _, err := concatWavs([][]byte{a, wavOf(16000, 1, 3)}); err == nil || err.Error() != "WAV parts differ in format" {
		t.Fatal(err)
	}
}

// Who speaks: none picked, a key list and a derived style stay Node's.
func TestG196Defers(t *testing.T) {
	for _, settings := range []string{
		``,
		`{"tts":{"provider":"sherpa"}}`,
		`{"tts":{"provider":"deepgram"}}`,
		`{"tts":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":"dg-1,dg-2"}}}`,
		`{"tts":{"provider":"mimo"},"speechProviders":{"mimo":{"apiKey":"mm-fake","ttsAutoInstructions":true}}}`,
		`{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"qwen3-tts-instruct-flash","ttsAutoInstructions":true}}}`,
	} {
		fx := newFixture(t, settings)
		if wav, ok, err := speak(t, speaker(t, fx), "Hello."); ok || wav != nil || err != nil || len(fx.f.calls) != 0 {
			t.Fatalf("%s: %v %v", settings, ok, err)
		}
	}
	// A style derived for a voice that takes none is never asked for.
	fx := newFixture(t, `{"tts":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":"dg-fake","ttsAutoInstructions":true,"ttsInstructions":"calm"}}}`, ok(string(wavOf(24000, 1, 5))))
	if _, ok, err := speak(t, speaker(t, fx), "Hello."); !ok || err != nil {
		t.Fatal(ok, err)
	}
	// A WAV Node reads with arithmetic Go does not reproduce.
	odd := wavOf(24000, 1, 5)
	binary.LittleEndian.PutUint16(odd[34:], 12) // 12-bit samples
	fx = newFixture(t, `{"tts":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":"dg-fake"}}}`, ok(string(odd)))
	if _, ok, err := speak(t, speaker(t, fx), "Hello."); ok || err != nil {
		t.Fatal(ok, err)
	}
	// Nothing to say.
	fx = newFixture(t, `{"tts":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":"dg-fake"}}}`)
	if _, ok, err := speak(t, speaker(t, fx), "  "); !ok || err == nil || err.Error() != "no speakable text" {
		t.Fatal(ok, err)
	}
}

func TestG196Deepgram(t *testing.T) {
	w1, w2 := wavOf(24000, 1, 1, 2), wavOf(24000, 1, 3)
	text := strings.Repeat("a", 1500) + ". " + strings.Repeat("b", 1000)
	fx := newFixture(t, `{"tts":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":" dg-fake "}}}`, ok(string(w1)), ok(string(w2)))
	wav, ok1, err := speak(t, speaker(t, fx), text)
	if !ok1 {
		t.Fatal("deferred")
	}
	wantWav(t, wav, err, wavOf(24000, 1, 1, 2, 3))
	c := fx.f.calls[0]
	if len(fx.f.calls) != 2 || c.URL != "https://api.deepgram.com/v1/speak?model=aura-2-thalia-en&encoding=linear16&container=wav&sample_rate=24000" ||
		c.Headers["authorization"] != "Token dg-fake" || c.Headers["content-type"] != "application/json" ||
		string(c.Body) != `{"text":"`+strings.Repeat("a", 1500)+`."}` || string(fx.f.calls[1].Body) != `{"text":"`+strings.Repeat("b", 1000)+`"}` {
		t.Fatalf("%v %s", fx.f.urls(), c.Headers)
	}
	fx = newFixture(t, `{"tts":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":"dg-fake","ttsVoice":"flux-general-en"}}}`,
		reply{status: 400, body: `{"err_code":"INVALID_MODEL","err_msg":"no such model"}`})
	if _, ok, err := speak(t, speaker(t, fx), "Hi"); !ok || err == nil || !strings.HasPrefix(err.Error(), "Deepgram: HTTP 400") ||
		fx.f.calls[0].URL != "https://api.deepgram.com/v2/speak?model=flux-general-en&encoding=linear16&container=wav&sample_rate=24000" {
		t.Fatal(ok, err, fx.f.urls())
	}
}

func TestG196Soniox(t *testing.T) {
	w := wavOf(24000, 1, 7)
	fx := newFixture(t, `{"tts":{"provider":"soniox"},"speechProviders":{"soniox":{"apiKey":"sx-fake"}}}`, ok(string(w)))
	wav, _, err := speak(t, speaker(t, fx), "你好，世界")
	wantWav(t, wav, err, w)
	c := fx.f.calls[0]
	if c.URL != "https://tts-rt.soniox.com/tts" || c.Headers["authorization"] != "Bearer sx-fake" ||
		string(c.Body) != `{"model":"tts-rt-v2","language":"zh","voice":"Adrian","audio_format":"wav","text":"你好，世界"}` {
		t.Fatalf("%s %s", c.URL, c.Body)
	}
	for body, want := range map[string]string{
		`{"error_type":"invalid_request","error_message":"bad voice"}`: "Soniox: HTTP 400 invalid_request: bad voice",
		`{"error_message":"bad voice"}`:                                "Soniox: HTTP 400 error: bad voice",
		`{"other":1}`:                                                  "Soniox: HTTP 400",
		"  plain text  ":                                               "Soniox: HTTP 400 plain text",
		`null`:                                                         "Soniox: HTTP 400 null",
		``:                                                             "Soniox: HTTP 400",
	} {
		fx := newFixture(t, `{"tts":{"provider":"soniox"},"speechProviders":{"soniox":{"apiKey":"sx-fake","ttsModel":"m","ttsVoice":"v"}}}`, reply{status: 400, body: body})
		if _, _, err := speak(t, speaker(t, fx), "Hi"); err == nil || err.Error() != want {
			t.Errorf("%q: %v", body, err)
		}
	}
}

func TestG196Doubao(t *testing.T) {
	p1, p2 := pcmOf(1, 2), pcmOf(3)
	body := `{"code":0,"message":"","data":"` + base64.StdEncoding.EncodeToString(p1) + `"}` + "\n" +
		`{"code":0,"data":"` + base64.StdEncoding.EncodeToString(p2) + `"}{"code":20000000,"message":"ok","data":null}`
	fx := newFixture(t, `{"tts":{"provider":"doubao"},"speechProviders":{"doubao":{"apiKey":"db-fake","appId":"app1"}}}`, ok(body))
	wav, _, err := speak(t, speaker(t, fx), "你好")
	wantWav(t, wav, err, pcm16ToWav(append(p1, p2...), 24000))
	c := fx.f.calls[0]
	if c.URL != "https://openspeech.bytedance.com/api/v3/tts/unidirectional" || c.Headers["x-api-app-id"] != "app1" || c.Headers["x-api-access-key"] != "db-fake" ||
		c.Headers["x-api-resource-id"] != "seed-tts-2.0" || !uuidRE.MatchString(c.Headers["x-api-request-id"]) ||
		string(c.Body) != `{"user":{"uid":"alma"},"req_params":{"text":"你好","speaker":"zh_female_vv_uranus_bigtts","audio_params":{"format":"pcm","sample_rate":24000}}}` {
		t.Fatalf("%v %s", c.Headers, c.Body)
	}
	for _, x := range []struct {
		r    reply
		want string
	}{
		{ok(`{"code":45000001,"message":"bad speaker"}`), "Doubao: 45000001 bad speaker"},
		{ok(`{"code":0}`), "Doubao: no audio in the response"},
		{ok(`{"code":null}`), "Doubao: null"},
		{reply{status: 403, body: "denied", header: doubaoHeader("X-Api-Message", "quota exceeded")}, "Doubao: HTTP 403 quota exceeded"},
		{reply{status: 500, body: ""}, "Doubao: HTTP 500"},
	} {
		fx := newFixture(t, `{"tts":{"provider":"doubao"},"speechProviders":{"doubao":{"apiKey":"db-fake","ttsVoice":"S_x"}}}`, x.r)
		if _, _, err := speak(t, speaker(t, fx), "Hi"); err == nil || err.Error() != x.want {
			t.Errorf("%v, want %s", err, x.want)
		}
		if c := fx.f.calls[0]; c.Headers["x-api-key"] != "db-fake" || c.Headers["x-api-resource-id"] != "seed-icl-1.0" {
			t.Errorf("%v", c.Headers)
		}
	}
}

func TestG196Mimo(t *testing.T) {
	w := wavOf(24000, 1, 9)
	fx := newFixture(t, `{"tts":{"provider":"mimo"},"speechProviders":{"mimo":{"apiKey":"mm-fake","ttsVoice":"mimo_default","ttsInstructions":"  温柔地说。 "}}}`,
		ok(`{"choices":[{"message":{"audio":{"data":"`+base64.StdEncoding.EncodeToString(w)+`"}}}]}`))
	wav, _, err := speak(t, speaker(t, fx), "晚安")
	wantWav(t, wav, err, w)
	c := fx.f.calls[0]
	if c.URL != "https://api.xiaomimimo.com/v1/chat/completions" || c.Headers["authorization"] != "Bearer mm-fake" ||
		string(c.Body) != `{"model":"mimo-v2.5-tts","messages":[{"role":"user","content":"温柔地说。"},{"role":"assistant","content":"（温柔地说）晚安"}],"audio":{"format":"wav","voice":"mimo_default"}}` {
		t.Fatalf("%s %s", c.URL, c.Body)
	}
	fx = newFixture(t, `{"tts":{"provider":"mimo"},"speechProviders":{"mimo":{"apiKey":"mm-fake"}}}`, ok(`{"choices":[]}`))
	if _, _, err := speak(t, speaker(t, fx), "Hi"); err == nil || err.Error() != "Xiaomi MiMo: no audio in the response" ||
		string(fx.f.calls[0].Body) != `{"model":"mimo-v2.5-tts","messages":[{"role":"assistant","content":"Hi"}],"audio":{"format":"wav"}}` {
		t.Fatal(err, string(fx.f.calls[0].Body))
	}
	fx = newFixture(t, `{"tts":{"provider":"mimo"},"speechProviders":{"mimo":{"apiKey":"mm-fake"}}}`, ok(`null`))
	if _, _, err := speak(t, speaker(t, fx), "Hi"); err == nil || err.Error() != "Cannot read properties of null (reading 'choices')" {
		t.Fatal(err)
	}
}

func TestG196Murf(t *testing.T) {
	w := wavOf(24000, 1, 4)
	fx := newFixture(t, `{"tts":{"provider":"murf"},"speechProviders":{"murf":{"apiKey":"mf-fake","ttsVoice":"de-DE-matthias"}}}`, ok(string(w)))
	wav, _, err := speak(t, speaker(t, fx), "Hallo")
	wantWav(t, wav, err, w)
	c := fx.f.calls[0]
	if c.URL != "https://api.murf.ai/v1/speech/stream" || c.Headers["api-key"] != "mf-fake" ||
		string(c.Body) != `{"text":"Hallo","voiceId":"de-DE-matthias","model":"falcon-2.1","locale":"de-DE","format":"WAV","sampleRate":24000,"channelType":"MONO"}` {
		t.Fatalf("%s %s", c.URL, c.Body)
	}
	// Gen3: the audio inline, or a link to it.
	gen3 := `{"tts":{"provider":"murf"},"speechProviders":{"murf":{"apiKey":"mf-fake","ttsModel":"GEN 3"}}}`
	fx = newFixture(t, gen3, ok(`{"encodedAudio":"`+base64.StdEncoding.EncodeToString(w)+`"}`))
	wav, _, err = speak(t, speaker(t, fx), "你好")
	wantWav(t, wav, err, w)
	c = fx.f.calls[0]
	if c.URL != "https://api.murf.ai/v1/speech/generate" || c.Headers["accept"] != "application/json" ||
		string(c.Body) != `{"text":"你好","voiceId":"en-US-natalie","locale":"zh-CN","modelVersion":"GEN3","format":"WAV","sampleRate":24000,"channelType":"MONO"}` {
		t.Fatalf("%s %s", c.URL, c.Body)
	}
	fx = newFixture(t, gen3, ok(`{"audioFile":"https://murf.example.invalid/a.wav"}`), ok(string(w)))
	wav, _, err = speak(t, speaker(t, fx), "Hi")
	wantWav(t, wav, err, w)
	if u := fx.f.urls(); len(u) != 2 || u[1] != "GET https://murf.example.invalid/a.wav" || fx.f.calls[1].Headers["api-key"] != "" {
		t.Fatal(u)
	}
	for _, x := range []struct {
		settings string
		replies  []reply
		want     string
	}{
		{gen3, []reply{ok(`not json`)}, "Murf: no audio in the reply"},
		{gen3, []reply{ok(`{"audioFile":"https://murf.example.invalid/a.wav"}`), {status: 404, body: "gone"}}, "Murf: HTTP 404 gone"},
		{gen3, []reply{{status: 401, body: `{"errorMessage":" ","message":"Invalid api key"}`}}, "Murf: HTTP 401 Invalid api key"},
		{gen3, []reply{{status: 400, body: strings.Repeat("x", 301)}}, "Murf: HTTP 400 " + strings.Repeat("x", 300) + "…"},
		{gen3, []reply{{status: 500, body: `null`}}, "Murf: HTTP 500 null"},
	} {
		fx := newFixture(t, x.settings, x.replies...)
		_, _, err := speak(t, speaker(t, fx), "Hi")
		if err == nil || err.Error() != x.want {
			t.Errorf("%v, want %s", err, x.want)
		}
		var pe *ProviderError
		if x.want == "Murf: no audio in the reply" && (!errorAs(err, &pe) || pe.Status != 502) {
			t.Errorf("status %v", err)
		}
	}
}

func errorAs(err error, pe **ProviderError) bool {
	p, ok := err.(*ProviderError)
	if ok {
		*pe = p
	}
	return ok
}

func TestG196DashscopeHTTP(t *testing.T) {
	w := wavOf(24000, 1, 6)
	link := `{"output":{"audio":{"url":"https://oss.example.invalid/a.wav?sig=1"}}}`
	fx := newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsInstructions":"calm"}}}`, ok(link), ok(string(w)))
	wav, _, err := speak(t, speaker(t, fx), "Hi")
	wantWav(t, wav, err, w)
	c := fx.f.calls[0]
	if c.URL != "https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation" || c.Headers["authorization"] != "Bearer ds-fake" ||
		string(c.Body) != `{"model":"qwen3-tts-flash","input":{"text":"Hi","voice":"Cherry"}}` ||
		fx.f.urls()[1] != "GET https://oss.example.invalid/a.wav?sig=1" || fx.f.calls[1].Headers["authorization"] != "" {
		t.Fatalf("%v %s", fx.f.urls(), c.Body)
	}
	// Instruct: the style as instructions; intl region.
	fx = newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","region":"intl","ttsModel":"qwen3-tts-instruct-flash","ttsVoice":"Ethan","ttsInstructions":"calm"}}}`, ok(link), ok(string(w)))
	if _, _, err := speak(t, speaker(t, fx), "Hi"); err != nil || fx.f.calls[0].URL != "https://dashscope-intl.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation" ||
		string(fx.f.calls[0].Body) != `{"model":"qwen3-tts-instruct-flash","input":{"text":"Hi","voice":"Ethan"},"parameters":{"instructions":"calm"}}` {
		t.Fatal(err, string(fx.f.calls[0].Body))
	}
	// Qwen-Audio TTS: the family voice and the style as instruction.
	fx = newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"qwen-audio-3.1-tts-flash","ttsVoice":"Cherry","ttsInstructions":"calm"}}}`, ok(link), ok(string(w)))
	if _, _, err := speak(t, speaker(t, fx), "Hi"); err != nil || fx.f.calls[0].URL != "https://dashscope.aliyuncs.com/api/v1/services/audio/tts/SpeechSynthesizer" ||
		string(fx.f.calls[0].Body) != `{"model":"qwen-audio-3.1-tts-flash","input":{"text":"Hi","voice":"longanhuan_v3.1","format":"wav","sample_rate":24000,"instruction":"calm"}}` {
		t.Fatal(err, string(fx.f.calls[0].Body))
	}
	// TTS-Next: a prompt instead of a voice.
	fx = newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"qwen-audio-3.1-tts-next"}}}`, ok(link), ok(string(w)))
	if _, _, err := speak(t, speaker(t, fx), "你好"); err != nil ||
		string(fx.f.calls[0].Body) != `{"model":"qwen-audio-3.1-tts-next","input":{"text_prompt":"一位女性用自然、清晰的语气说：“你好”","format":"wav","sample_rate":24000,"channels":1}}` {
		t.Fatal(err, string(fx.f.calls[0].Body))
	}
	for _, x := range []struct {
		model   string
		replies []reply
		want    string
	}{
		{"sambert-zhichu-v1", nil, "DashScope: sambert-zhichu-v1 is not supported: use qwen3-tts-flash, cosyvoice-v3-flash or qwen-audio-3.1-tts-flash"},
		{"qwen3-tts-flash", []reply{ok(`{"output":{},"message":"quota"}`)}, "DashScope: quota"},
		{"qwen3-tts-flash", []reply{ok(`{"output":{}}`)}, "DashScope: no audio url in the response"},
		{"qwen3-tts-flash", []reply{ok(`null`)}, "Cannot read properties of null (reading 'output')"},
		{"qwen3-tts-flash", []reply{ok(link), {status: 403, body: "expired"}}, "DashScope: audio download HTTP 403"},
		{"qwen3-tts-flash", []reply{{status: 401, body: `{"code":"InvalidApiKey","message":"Invalid API-key provided."}`}}, ""},
	} {
		fx := newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"`+x.model+`"}}}`, x.replies...)
		_, ok, err := speak(t, speaker(t, fx), "Hi")
		if !ok || err == nil || (x.want != "" && err.Error() != x.want) {
			t.Errorf("%s: %v %v, want %s", x.model, ok, err, x.want)
		}
	}
}

func TestG196DashscopeSockets(t *testing.T) {
	p1, p2 := pcmOf(1, 2), pcmOf(3)
	// CosyVoice over the inference socket.
	sock := &voiceSock{reply: func(ev any) []dsMsg {
		switch opt(opt(ev, "header"), "action") {
		case "run-task":
			return []dsMsg{txt(`{"header":{"event":"task-started"}}`)}
		case "finish-task":
			return []dsMsg{{binary: true, data: p1}, {binary: true, data: p2}, txt(`{"header":{"event":"task-finished"}}`)}
		}
		return nil
	}}
	fx := newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"cosyvoice-v3-flash"}}}`)
	fx.dsOpen = sock.open
	wav, _, err := speak(t, speaker(t, fx), "你好")
	wantWav(t, wav, err, pcm16ToWav(append(append([]byte{}, p1...), p2...), 24000))
	ev := sock.texts(t)
	if sock.url != "wss://dashscope.aliyuncs.com/api-ws/v1/inference/" || len(sock.headers) != 1 || sock.headers["Authorization"] != "Bearer ds-fake" || len(ev) != 3 {
		t.Fatalf("%s %v %d", sock.url, sock.headers, len(ev))
	}
	id, _ := opt(ev[0].Val("header"), "task_id").(string)
	if len(id) != 32 || strings.Contains(id, "-") {
		t.Fatal(id)
	}
	if got := jsonx.MarshalString(ev[0]); got != `{"header":{"action":"run-task","task_id":"`+id+`","streaming":"duplex"},"payload":{"task_group":"audio","task":"tts","function":"SpeechSynthesizer","model":"cosyvoice-v3-flash","parameters":{"text_type":"PlainText","voice":"longanyang","format":"pcm","sample_rate":24000,"volume":50,"rate":1,"pitch":1},"input":{}}}` {
		t.Fatal(got)
	}
	if got := jsonx.MarshalString(ev[1].Val("payload")) + jsonx.MarshalString(ev[2]); got != `{"input":{"text":"你好"}}{"header":{"action":"finish-task","task_id":"`+id+`","streaming":"duplex"},"payload":{"input":{}}}` {
		t.Fatal(got)
	}
	for _, x := range []struct {
		inbox  []dsMsg
		closes bool
		want   string
	}{
		{[]dsMsg{txt(`{"header":{"event":"task-failed","error_code":"InvalidParameter","error_message":"bad voice"}}`)}, false, "DashScope: InvalidParameter: bad voice"},
		{[]dsMsg{txt(`{"header":{"event":"task-failed"}}`)}, false, "DashScope: task failed"},
		{[]dsMsg{txt(`{"header":{"event":"task-finished"}}`)}, false, "DashScope: cosyvoice-v2 answered no audio"},
		{[]dsMsg{{binary: true, data: p1}}, true, "DashScope: cosyvoice-v2 closed without a result"},
	} {
		sock := &voiceSock{inbox: x.inbox, closes: x.closes}
		fx := newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"cosyvoice-v2"}}}`)
		fx.dsOpen = sock.open
		if _, _, err := speak(t, speaker(t, fx), "Hi"); err == nil || err.Error() != x.want {
			t.Errorf("%v, want %s", err, x.want)
		}
	}

	// Qwen-TTS-Realtime in commit mode.
	sock = &voiceSock{inbox: []dsMsg{txt(`{"type":"session.created"}`)}, reply: func(ev any) []dsMsg {
		switch opt(ev, "type") {
		case "input_text_buffer.commit":
			return []dsMsg{
				txt(`{"type":"response.audio.delta","delta":"` + base64.StdEncoding.EncodeToString(p1) + `"}`),
				txt(`{"type":"response.audio.delta","delta":"` + base64.StdEncoding.EncodeToString(p2) + `"}`),
				txt(`{"type":"response.done"}`),
			}
		case "session.finish":
			return []dsMsg{txt(`{"type":"session.finished"}`)}
		}
		return nil
	}}
	fx = newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"qwen3-tts-instruct-flash-realtime","ttsInstructions":"calm"}}}`)
	fx.dsOpen = sock.open
	wav, _, err = speak(t, speaker(t, fx), "Hi")
	wantWav(t, wav, err, pcm16ToWav(append(append([]byte{}, p1...), p2...), 24000))
	ev = sock.texts(t)
	if sock.url != "wss://dashscope.aliyuncs.com/api-ws/v1/realtime?model=qwen3-tts-instruct-flash-realtime" || len(sock.headers) != 1 || len(ev) != 4 {
		t.Fatalf("%s %v %d", sock.url, sock.headers, len(ev))
	}
	var types []string
	for _, e := range ev {
		types = append(types, jsonx.ToString(e.Val("type")))
		if id, _ := e.Val("event_id").(string); len(id) != 38 || !strings.HasPrefix(id, "event_") {
			t.Fatal(id)
		}
	}
	if strings.Join(types, " ") != "session.update input_text_buffer.append input_text_buffer.commit session.finish" ||
		jsonx.MarshalString(ev[0].Val("session")) != `{"mode":"commit","voice":"Cherry","response_format":"pcm","sample_rate":24000,"instructions":"calm"}` ||
		ev[1].Val("text") != "Hi" {
		t.Fatal(types, jsonx.MarshalString(ev[0]))
	}
	for _, x := range []struct {
		inbox  []dsMsg
		closes bool
		want   string
	}{
		{[]dsMsg{txt(`{"type":"error","error":{"code":"bad","message":"no"}}`)}, false, "DashScope: bad: no"},
		{[]dsMsg{txt(`{"type":"error"}`)}, false, "DashScope: error"},
		{[]dsMsg{txt(`{"type":"session.finished"}`)}, false, "DashScope: qwen3-tts-flash-realtime answered no audio"},
		{nil, true, "DashScope: qwen3-tts-flash-realtime closed without a result"},
	} {
		sock := &voiceSock{inbox: x.inbox, closes: x.closes}
		fx := newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"qwen3-tts-flash-realtime","ttsInstructions":"calm"}}}`)
		fx.dsOpen = sock.open
		if _, _, err := speak(t, speaker(t, fx), "Hi"); err == nil || err.Error() != x.want {
			t.Errorf("%v, want %s", err, x.want)
		}
	}
	// Audio, then the socket closes: what came is the voice.
	sock = &voiceSock{closes: true, inbox: []dsMsg{txt(`{"type":"response.audio.delta","delta":"` + base64.StdEncoding.EncodeToString(p1) + `"}`)}}
	fx = newFixture(t, `{"tts":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"ds-fake","ttsModel":"qwen3-tts-flash-realtime"}}}`)
	fx.dsOpen = sock.open
	wav, _, err = speak(t, speaker(t, fx), "Hi")
	wantWav(t, wav, err, pcm16ToWav(p1, 24000))
}
