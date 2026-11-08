package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGc1TTSEnginesClient(t *testing.T) {
	var calls []string
	var upload map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/api/tts/speech/engines":
			io.WriteString(w, `{"supported":true,"engine":"cosyvoice3","override":null,"active":"sherpa","engines":[{"id":"cosyvoice3","installable":true,"installed":false,"installing":{"phase":"download","downloaded":5,"total":10},"approxBytes":2147483648,"running":false}]}`)
		case "/api/tts/speech/reference-voice":
			_ = json.NewDecoder(r.Body).Decode(&upload)
			io.WriteString(w, `{"path":"/data/tts/ref.wav"}`)
		case "/api/tts/speech/engines/qwen3/install":
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"Unsupported engine"}`)
		default:
			io.WriteString(w, `{"ok":true}`)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL)
	ctx := context.Background()

	e, err := c.TTSEngines(ctx)
	if err != nil || !e.Supported || e.Engine != "cosyvoice3" || e.Override != nil || len(e.Engines) != 1 {
		t.Fatalf("engines %+v %v", e, err)
	}
	if in := e.Engines[0].Installing; in == nil || in.Phase != "download" || in.Total != 10 {
		t.Fatalf("installing %+v", in)
	}
	if err := c.TTSInstallEngine(ctx, "cosyvoice3"); err != nil {
		t.Fatal(err)
	}
	if err := c.TTSCancelEngineInstall(ctx, "cosyvoice3"); err != nil {
		t.Fatal(err)
	}
	if err := c.TTSRemoveEngine(ctx, "cosyvoice3"); err != nil {
		t.Fatal(err)
	}
	err = c.TTSInstallEngine(ctx, "qwen3")
	if ae, ok := err.(*Error); !ok || ae.Status != 400 || ae.Message != "Unsupported engine" {
		t.Fatalf("install error %v", err)
	}
	p, err := c.TTSUploadReferenceVoice(ctx, "me.wav", []byte("RIFF"))
	if err != nil || p != "/data/tts/ref.wav" {
		t.Fatalf("upload %q %v", p, err)
	}
	if upload["name"] != "me.wav" || upload["data"] != base64.StdEncoding.EncodeToString([]byte("RIFF")) {
		t.Fatalf("upload body %v", upload)
	}
	want := "GET /api/tts/speech/engines|POST /api/tts/speech/engines/cosyvoice3/install|POST /api/tts/speech/engines/cosyvoice3/cancel|POST /api/tts/speech/engines/cosyvoice3/remove|POST /api/tts/speech/engines/qwen3/install|POST /api/tts/speech/reference-voice"
	if got := strings.Join(calls, "|"); got != want {
		t.Fatalf("calls\n%s\nwant\n%s", got, want)
	}
}

func TestGc1TTSEngineEventDecode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"engine-progress\",\"engine\":\"cosyvoice2\",\"phase\":\"runtime\",\"downloaded\":0,\"total\":0}\n\n")
		io.WriteString(w, "data: {\"type\":\"engine-error\",\"engine\":\"cosyvoice2\",\"message\":\"boom\"}\n\n")
	}))
	defer srv.Close()
	var got []TTSEvent
	_ = NewClient(srv.URL).TTSEvents(context.Background(), func(ev TTSEvent) { got = append(got, ev) })
	if len(got) != 2 || got[0].Engine != "cosyvoice2" || got[0].Phase != "runtime" || got[1].Message != "boom" || got[1].Lang != "" {
		t.Fatalf("events %+v", got)
	}
}

// The Discord report (0.4.506, macOS 27.2): CosyVoice read fine while the
// page said "not available" — model-status now answers for the MLX engine.
func TestTTSModelStatusMlxEngine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"zh":true,"en":true,"available":true,"engine":"cosyvoice2"}`)
	}))
	defer srv.Close()
	s, err := NewClient(srv.URL).TTSModelStatus(context.Background())
	if err != nil || !s.Zh || !s.En || !s.Available || s.Engine != "cosyvoice2" {
		t.Fatalf("status %+v %v", s, err)
	}
}
