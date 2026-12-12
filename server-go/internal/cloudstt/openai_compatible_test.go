package cloudstt

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"testing"
)

// formOf reads a multipart body into its fields; a file field's value is
// "filename|content-type|bytes".
func formOf(t *testing.T, c call) map[string]string {
	t.Helper()
	_, params, err := mime.ParseMediaType(c.Headers["content-type"])
	if err != nil {
		t.Fatalf("content-type %q: %v", c.Headers["content-type"], err)
	}
	r := multipart.NewReader(bytes.NewReader(c.Body), params["boundary"])
	out := map[string]string{}
	var order []string
	for {
		p, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		v := string(b)
		if p.FileName() != "" {
			v = p.FileName() + "|" + p.Header.Get("Content-Type") + "|" + v
		}
		out[p.FormName()] = v
		order = append(order, p.FormName())
	}
	out["#order"] = ""
	for _, n := range order {
		out["#order"] += n + ","
	}
	return out
}

// openai-compatible.test.ts (X: @Oxidane1).
func TestOpenAICompatible(t *testing.T) {
	// Keyless: no Authorization; the file, model and language as multipart.
	fx := newFixture(t, `{"whisper":{"provider":"openai-compatible","language":"zh"},"speechProviders":{"openai-compatible":{"baseUrl":" http://localhost:8000/v1/ ","sttModel":"large-v3"}}}`,
		ok(`{"text":" 你好，世界 "}`))
	fx.want(t, "/api/speech/transcribe", []byte("RIFF-voice"), 200, `{"text":"你好，世界","language":"zh"}`, "Content-Type", "audio/wav")
	c := fx.f.calls[0]
	if c.Method != "POST" || c.URL != "http://localhost:8000/v1/audio/transcriptions" {
		t.Fatalf("%s %s", c.Method, c.URL)
	}
	if _, has := c.Headers["authorization"]; has {
		t.Fatalf("authorization %q", c.Headers["authorization"])
	}
	f := formOf(t, c)
	if f["file"] != "speech.wav|audio/wav|RIFF-voice" || f["model"] != "large-v3" || f["language"] != "zh" || f["#order"] != "file,model,language," {
		t.Fatalf("form %q", f)
	}

	// A key is a bearer token; whisper-1 by default; no language asked when detecting.
	fx = newFixture(t, `{"whisper":{"provider":"openai-compatible"},"speechProviders":{"openai-compatible":{"baseUrl":"https://api.example.com/v1","apiKey":"sk-x"}}}`,
		ok(`{"text":"hello","language":"en"}`), ok(" plain words \n"), ok(`{"text":"bonjour","language":"french"}`))
	fx.want(t, "/api/speech/transcribe", ogg, 200, `{"text":"hello","language":"en"}`, "Content-Type", "audio/ogg")
	c = fx.f.calls[0]
	if c.Headers["authorization"] != "Bearer sk-x" {
		t.Fatal(c.Headers)
	}
	if f := formOf(t, c); f["model"] != "whisper-1" || f["#order"] != "file,model," {
		t.Fatalf("form %q", f)
	}
	// response_format=text, and a verbose_json language named in full.
	fx.want(t, "/api/speech/transcribe", ogg, 200, `{"text":"plain words","language":null}`, "Content-Type", "audio/ogg")
	fx.want(t, "/api/speech/transcribe?language=fr", ogg, 200, `{"text":"bonjour","language":"fr"}`, "Content-Type", "audio/ogg")

	// Errors: the server's own message.
	fx = newFixture(t, `{"whisper":{"provider":"openai-compatible"},"speechProviders":{"openai-compatible":{"baseUrl":"http://h/v1"}}}`,
		reply{status: 401, body: `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error"}}`},
		reply{status: 500, body: "Internal Server Error"},
		reply{status: 404, body: `{"detail":"Model large-v9 not found"}`})
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"OpenAI Compatible: HTTP 401 Incorrect API key provided"}`)
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"OpenAI Compatible: HTTP 500 Internal Server Error"}`)
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"OpenAI Compatible: HTTP 404 Model large-v9 not found"}`)

	// A base URL that is not http(s) is refused before anything is sent.
	fx = newFixture(t, `{"whisper":{"provider":"openai-compatible"},"speechProviders":{"openai-compatible":{"baseUrl":"localhost:8000/v1"}}}`)
	fx.want(t, "/api/speech/transcribe", ogg, 502, `{"error":"OpenAI Compatible: the Base URL must start with http:// or https://"}`)

	// Picked only with a base URL; a key alone is not enough.
	fx = newFixture(t, `{"whisper":{"provider":"openai-compatible"},"speechProviders":{"openai-compatible":{"apiKey":"k"}}}`)
	fx.want(t, "/api/speech/transcribe", ogg, 400, `{"error":"No speech provider is set up"}`, "Content-Type", "audio/ogg")

	// Test Recognition with the fields as typed.
	wav := pcm16ToWav(make([]byte, 64), 16000)
	fx = newFixture(t, `{"whisper":{"provider":"local"}}`, ok(`{"text":" 测试 "}`))
	post := func(body, want string) {
		t.Helper()
		fx.want(t, "/api/speech/test", []byte(body), 200, want, "Content-Type", "application/json")
	}
	post(`{"provider":"openai-compatible","config":{"baseUrl":"http://h/v1"},"audio":"`+base64.StdEncoding.EncodeToString(wav)+`","language":"zh"}`, `{"ok":true,"text":"测试"}`)
	if f := formOf(t, fx.f.calls[0]); f["file"] != "test.wav|audio/wav|"+string(wav) || f["language"] != "zh" {
		t.Fatalf("form %q", f)
	}
	post(`{"provider":"openai-compatible","config":{"apiKey":"k"}}`, `{"ok":false,"error":"No Base URL"}`)

	for in, want := range map[string]string{
		" http://10.0.0.2:9000/v1/audio/transcriptions/ ": "http://10.0.0.2:9000/v1/audio/transcriptions",
		"https://x.dev":     "https://x.dev/audio/transcriptions",
		"HTTP://X.dev/v1//": "HTTP://X.dev/v1/audio/transcriptions",
		"localhost:8000/v1": "",
		"":                  "",
	} {
		if got := openaiCompatibleEndpoint(in); got != want {
			t.Errorf("endpoint(%q) = %q, want %q", in, got, want)
		}
	}
}
