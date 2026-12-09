package tts

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// G196: the cloud voice speaks in Go; its failure goes to Node as
// cloudFailed. The voice is a fake: no provider is reached.
type fakeCloud struct {
	texts  []string
	abouts []string
	wav    []byte
	node   bool
	err    string
}

func (f *fakeCloud) speak(_ context.Context, text, about string) ([]byte, bool, error) {
	f.texts = append(f.texts, text)
	f.abouts = append(f.abouts, about)
	switch {
	case f.node:
		return nil, false, nil
	case f.err != "":
		return nil, true, errors.New(f.err)
	}
	return f.wav, true, nil
}

func TestG196CloudSynthesize(t *testing.T) {
	e := newEnv(t)
	c := &fakeCloud{wav: []byte("RIFF")}
	e.s.Cloud = c.speak
	e.node.answers = map[string]string{"synthesize": `{"audio":"bm9kZQ=="}`}
	// The voice gets the text cleaned of markdown; Node is not asked.
	eq(t, get(t, e, "POST", "/api/tts/speech/synthesize", `{"text":"**Hi** there","context":"x"}`, 200), `{"audio":"UklGRg=="}`)
	eq(t, strings.Join(c.texts, "|"), "Hi there")
	eq(t, strings.Join(c.abouts, "|"), "x")
	eq(t, strings.Join(e.node.calls, "|"), "")
	// G197: the message it is part of, cleaned too, for a derived style.
	c.texts, c.abouts = nil, nil
	eq(t, get(t, e, "POST", "/api/tts/speech/synthesize", `{"text":"Hi","context":"# Good *night*"}`, 200), `{"audio":"UklGRg=="}`)
	eq(t, strings.Join(c.abouts, "|"), "Good night")
	c.abouts = nil
	eq(t, get(t, e, "POST", "/api/tts/speech/synthesize", `{"text":"Hi","context":7}`, 200), `{"audio":"UklGRg=="}`)
	eq(t, strings.Join(c.abouts, "|"), "")
	// Nothing left to say once cleaned.
	eq(t, get(t, e, "POST", "/api/tts/speech/synthesize", `{"text":"https://example.invalid/x"}`, 500), `{"error":"no speakable text"}`)
	// A failure: Node reads on device (or rethrows) with it.
	c.err = "Murf: HTTP 401"
	eq(t, get(t, e, "POST", "/api/tts/speech/synthesize", `{"text":"hi","context":"x"}`, 200), `{"audio":"bm9kZQ=="}`)
	eq(t, strings.Join(e.node.calls, "|"), `synthesize {"text":"hi","context":"x","cloudFailed":"Murf: HTTP 401"}`)
	// Not Go's voice: Node, as before.
	c.err, c.node, e.node.calls = "", true, nil
	eq(t, get(t, e, "POST", "/api/tts/speech/synthesize", `{"text":"hi"}`, 200), `{"audio":"bm9kZQ=="}`)
	eq(t, strings.Join(e.node.calls, "|"), `synthesize {"text":"hi"}`)
}

func TestG196CloudGenerate(t *testing.T) {
	e := newEnv(t)
	c := &fakeCloud{wav: []byte("RIFFwav")}
	e.s.Cloud = c.speak
	e.node.answers = map[string]string{"generate": `{"audio":"UklGRg=="}`}
	w, err := routetest.Do(t, e.r, "POST", "/api/tts/generate", `{"text":"# Hi"}`)
	if err != nil || w.Code != 200 || w.Header().Get("Content-Type") != "audio/wav" || w.Body.String() != "RIFFwav" || len(e.node.calls) != 0 {
		t.Fatal(err, w.Code, w.Body, e.node.calls)
	}
	eq(t, strings.Join(c.texts, "|"), "Hi")
	eq(t, strings.Join(c.abouts, "|"), "")
	// Past 4000 UTF-16 units: cut, then "...".
	c.texts = nil
	long := strings.Repeat("𠀀", 1999) + "abc"
	if _, err := routetest.Do(t, e.r, "POST", "/api/tts/generate", `{"text":"`+long+`"}`); err != nil {
		t.Fatal(err)
	}
	eq(t, strings.Join(c.texts, "|"), strings.Repeat("𠀀", 1999)+"ab...")
	// A cut through a surrogate pair is Node's.
	c.texts = nil
	if _, err := routetest.Do(t, e.r, "POST", "/api/tts/generate", `{"text":"a`+strings.Repeat("𠀀", 2000)+`"}`); err != nil {
		t.Fatal(err)
	}
	if len(c.texts) != 0 || !strings.HasPrefix(e.node.calls[0], `generate {"text":"a`) {
		t.Fatal(c.texts, len(e.node.calls))
	}
	// A failure goes to Node with the text as it came.
	c.err, e.node.calls = "Deepgram: HTTP 400", nil
	if w, err := routetest.Do(t, e.r, "POST", "/api/tts/generate", `{"text":"[x](y)"}`); err != nil || w.Code != 200 || w.Body.String() != "RIFF" {
		t.Fatal(err)
	}
	eq(t, strings.Join(e.node.calls, "|"), `generate {"text":"[x](y)","cloudFailed":"Deepgram: HTTP 400"}`)
	// The test voice file stays Node's.
	e.vars["ALMA_TEST_AUTH_BASE"] = "http://127.0.0.1:1"
	c.texts, e.node.calls = nil, nil
	if _, err := routetest.Do(t, e.r, "POST", "/api/tts/generate", `{"text":"hi"}`); err != nil {
		t.Fatal(err)
	}
	if len(c.texts) != 0 || strings.Join(e.node.calls, "|") != `generate {"text":"hi"}` {
		t.Fatal(c.texts, e.node.calls)
	}
}

// Generate is the bots' textToSpeech.
func TestG196CloudGenerateForBots(t *testing.T) {
	e := newEnv(t)
	c := &fakeCloud{wav: []byte("RIFFwav")}
	e.s.Cloud = c.speak
	e.node.answers = map[string]string{"generate": `{"audio":"UklGRg=="}`}
	if b, err := e.s.Generate(context.Background(), "hi"); err != nil || string(b) != "RIFFwav" || len(e.node.calls) != 0 {
		t.Fatal(string(b), err)
	}
	c.err = "Soniox: HTTP 500"
	if b, err := e.s.Generate(context.Background(), "hi"); err != nil || string(b) != "RIFF" {
		t.Fatal(string(b), err)
	}
	eq(t, strings.Join(e.node.calls, "|"), `generate {"text":"hi","cloudFailed":"Soniox: HTTP 500"}`)
	// Canceled while the voice failed: Node is not asked.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.node.calls = nil
	if _, err := e.s.Generate(ctx, "hi"); !errors.Is(err, context.Canceled) || len(e.node.calls) != 0 {
		t.Fatal(err, e.node.calls)
	}
	// No voice: Node's answer, null as nothing.
	c.err, c.node = "", true
	e.node.answers["generate"] = `{"audio":null}`
	if b, err := e.s.Generate(context.Background(), "hi"); err != nil || len(b) != 0 {
		t.Fatal(b, err)
	}
	e.s.Cloud = nil
	e.node.calls = nil
	if _, err := e.s.Generate(context.Background(), "hi"); err != nil || strings.Join(e.node.calls, "|") != `generate {"text":"hi"}` {
		t.Fatal(err, e.node.calls)
	}
}
