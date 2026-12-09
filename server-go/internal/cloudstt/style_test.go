package cloudstt

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// G197: the derived speaking style. The small model is a fake: no model is
// ever asked.
type fakeStyle struct {
	mu     sync.Mutex
	asked  []string // system|prompt
	answer string
	ok     bool
	node   bool
	hold   chan struct{} // nil = answer at once
	called chan struct{} // gets a value per call when set
}

func (f *fakeStyle) style(_ context.Context, system, prompt string) (string, bool, bool) {
	f.mu.Lock()
	f.asked = append(f.asked, system+"|"+prompt)
	hold, called := f.hold, f.called
	f.mu.Unlock()
	if called != nil {
		called <- struct{}{}
	}
	if hold != nil {
		<-hold
	}
	if f.node {
		return "", false, false
	}
	return f.answer, f.ok, true
}

func (f *fakeStyle) prompts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.asked))
	for i, a := range f.asked {
		_, p, _ := strings.Cut(a, "|")
		out[i] = p
	}
	return out
}

func TestG197CleanStyle(t *testing.T) {
	for in, want := range map[string]string{
		"  「温柔，慢一点」  ":                         "温柔，慢一点",
		"":                                     "",
		"\"Warm and calm, unhurried.\"\nextra": "Warm and calm, unhurried.",
		"“”":                                   "",
		"'quiet' ":                             "quiet",
	} {
		if got := cleanStyle(in); got != want {
			t.Fatalf("%q: %q", in, got)
		}
	}
	if got := []rune(cleanStyle(strings.Repeat("字", 300))); len(got) != 200 {
		t.Fatal(len(got))
	}
}

func TestG197DeriveStyle(t *testing.T) {
	ctx := context.Background()
	// No small model here: Node's.
	s := &Service{}
	if st, inGo := s.deriveStyle(ctx, "text"); st != "" || inGo {
		t.Fatal(st, inGo)
	}
	// Nothing to hear a tone in: no style, nobody asked.
	f := &fakeStyle{answer: "x", ok: true}
	s = &Service{Style: f.style}
	if st, inGo := s.deriveStyle(ctx, " \n "); st != "" || !inGo || len(f.asked) != 0 {
		t.Fatal(st, inGo)
	}
	// Asked once per text (trimmed), the call in flight shared.
	f = &fakeStyle{answer: "\"Warm and calm, unhurried.\"\nextra line", ok: true, hold: make(chan struct{}), called: make(chan struct{}, 4)}
	s = &Service{Style: f.style}
	type res struct {
		st   string
		inGo bool
	}
	got := make(chan res, 2)
	go func() { st, inGo := s.deriveStyle(ctx, "  A long goodnight story.  "); got <- res{st, inGo} }()
	<-f.called
	go func() { st, inGo := s.deriveStyle(ctx, "A long goodnight story."); got <- res{st, inGo} }()
	close(f.hold)
	for range 2 {
		if r := <-got; r.st != "Warm and calm, unhurried." || !r.inGo {
			t.Fatal(r)
		}
	}
	if st, _ := s.deriveStyle(ctx, "A long goodnight story."); st != "Warm and calm, unhurried." {
		t.Fatal(st)
	}
	if len(f.asked) != 1 || f.asked[0] != SpeechStyleSystem+"|A long goodnight story." {
		t.Fatal(f.asked)
	}
	// No answer is not kept: the next read asks again.
	f = &fakeStyle{ok: false}
	s = &Service{Style: f.style}
	for range 2 {
		if st, inGo := s.deriveStyle(ctx, "text"); st != "" || !inGo {
			t.Fatal(st, inGo)
		}
	}
	f.answer, f.ok = "  ", true // nothing once cleaned
	if st, _ := s.deriveStyle(ctx, "text"); st != "" || len(f.asked) != 3 {
		t.Fatal(st, f.asked)
	}
	// A model Go does not build: Node's, and not kept either.
	f = &fakeStyle{node: true}
	s = &Service{Style: f.style}
	for range 2 {
		if st, inGo := s.deriveStyle(ctx, "text"); st != "" || inGo {
			t.Fatal(st, inGo)
		}
	}
	if len(f.asked) != 2 {
		t.Fatal(f.asked)
	}
	// Past 8 s: no style, asked again next time.
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f = &fakeStyle{hold: release, called: make(chan struct{}, 4)}
	fire := make(chan time.Time)
	var waited []time.Duration
	s = &Service{Style: f.style, After: func(d time.Duration) <-chan time.Time {
		waited = append(waited, d)
		return fire
	}}
	timeout := func() {
		<-f.called
		fire <- time.Time{}
	}
	go timeout()
	if st, inGo := s.deriveStyle(ctx, "slow"); st != "" || !inGo {
		t.Fatal(st, inGo)
	}
	if fmt.Sprint(waited) != "[8s]" {
		t.Fatal(waited)
	}
	go timeout()
	if st, _ := s.deriveStyle(ctx, "slow"); st != "" || len(f.prompts()) != 2 {
		t.Fatal(st, f.prompts())
	}
	// The first 2000 UTF-16 units are asked about; a cut through a
	// surrogate pair is Node's.
	f = &fakeStyle{answer: "calm", ok: true}
	s = &Service{Style: f.style}
	long := strings.Repeat("a", 1998) + "𠀀b"
	if st, _ := s.deriveStyle(ctx, long); st != "calm" || f.prompts()[0] != strings.Repeat("a", 1998)+"𠀀" {
		t.Fatal(st, len(f.prompts()[0]))
	}
	if st, inGo := s.deriveStyle(ctx, strings.Repeat("a", 1999)+"𠀀"); st != "" || inGo || len(f.asked) != 1 {
		t.Fatal(st, inGo)
	}
	// The newest 32 are kept.
	f = &fakeStyle{answer: "calm", ok: true}
	s = &Service{Style: f.style}
	for i := range 33 {
		s.deriveStyle(ctx, fmt.Sprint("t", i))
	}
	s.deriveStyle(ctx, "t32")
	s.deriveStyle(ctx, "t1")
	if len(f.asked) != 33 {
		t.Fatal(len(f.asked))
	}
	s.deriveStyle(ctx, "t0")
	if len(f.asked) != 34 {
		t.Fatal(len(f.asked))
	}
}

// Speak with ttsAutoInstructions: the derived style is the voice's, the
// configured one when none comes.
func TestG197SpeakAuto(t *testing.T) {
	w := wavOf(24000, 1, 9)
	audio := `{"choices":[{"message":{"audio":{"data":"` + base64.StdEncoding.EncodeToString(w) + `"}}}]}`
	mimo := `{"tts":{"provider":"mimo"},"speechProviders":{"mimo":{"apiKey":"mm-fake","ttsAutoInstructions":true,"ttsInstructions":"Slowly."}}}`
	run := func(fx *fixture, f *fakeStyle, text, about string) ([]byte, bool, error) {
		s := speaker(t, fx)
		s.Style = f.style
		return s.Speak(context.Background(), text, about)
	}
	// The style is heard in the whole message.
	fx := newFixture(t, mimo, ok(audio))
	f := &fakeStyle{answer: "Warm and calm, unhurried.", ok: true}
	wav, done, err := run(fx, f, "Good night.", "  Once upon a time. Good night.  ")
	if !done {
		t.Fatal("deferred")
	}
	wantWav(t, wav, err, w)
	if fmt.Sprint(f.prompts()) != "[Once upon a time. Good night.]" ||
		!strings.Contains(string(fx.f.calls[0].Body), `{"role":"user","content":"Warm and calm, unhurried."}`) {
		t.Fatal(f.prompts(), string(fx.f.calls[0].Body))
	}
	// No message: the text itself.
	fx = newFixture(t, mimo, ok(audio))
	f = &fakeStyle{answer: "Brisk.", ok: true}
	if _, done, err := run(fx, f, "Wake up!", ""); !done || err != nil || fmt.Sprint(f.prompts()) != "[Wake up!]" {
		t.Fatal(done, err, f.prompts())
	}
	// None derived: the configured style.
	fx = newFixture(t, mimo, ok(audio))
	f = &fakeStyle{ok: false}
	if _, done, err := run(fx, f, "Hi", ""); !done || err != nil ||
		!strings.Contains(string(fx.f.calls[0].Body), `{"role":"user","content":"Slowly."}`) {
		t.Fatal(done, err)
	}
	// A small model Go does not build: the whole voice is Node's.
	fx = newFixture(t, mimo)
	f = &fakeStyle{node: true}
	if wav, done, err := run(fx, f, "Hi", ""); done || wav != nil || err != nil || len(fx.f.calls) != 0 {
		t.Fatal(done, err)
	}
	// A voice that takes no style: never asked.
	fx = newFixture(t, `{"tts":{"provider":"deepgram"},"speechProviders":{"deepgram":{"apiKey":"dg-fake","ttsAutoInstructions":true}}}`, ok(string(w)))
	f = &fakeStyle{answer: "x", ok: true}
	if _, done, err := run(fx, f, "Hi", "Hi there"); !done || err != nil || len(f.asked) != 0 {
		t.Fatal(done, err, f.asked)
	}
	// Nothing to say: the error comes first, nobody asked.
	fx = newFixture(t, mimo)
	f = &fakeStyle{answer: "x", ok: true}
	if _, done, err := run(fx, f, "  ", "context"); !done || err == nil || err.Error() != "no speakable text" || len(f.asked) != 0 {
		t.Fatal(done, err, f.asked)
	}
}
