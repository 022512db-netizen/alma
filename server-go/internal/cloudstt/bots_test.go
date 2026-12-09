package cloudstt

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestG193bTranscribeFile(t *testing.T) {
	fx := newFixture(t, deepgramSettings(`,"language":"de-AT"`), ok(`{"results":{"channels":[{"alternatives":[{"transcript":" hallo "}]}]}}`))
	s := &Service{DB: func() *sql.DB { return fx.db }, Fetch: fx.f.fetch, Sleep: func(time.Duration) {}, Now: func() time.Time { return fx.now }}
	dir := t.TempDir()
	path := filepath.Join(dir, "Voice.M4A")
	if err := os.WriteFile(path, []byte("m4a"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := s.TranscribeFile(context.Background(), path)
	if err != nil || out.Text != "hallo" || out.Language != "de" {
		t.Fatalf("%+v %v", out, err)
	}
	if c := fx.f.calls[0]; c.URL != "https://api.deepgram.com/v1/listen?model=nova-3&smart_format=true&language=de" || c.Headers["content-type"] != "audio/mp4" || string(c.Body) != "m4a" {
		t.Fatalf("%+v", c)
	}
	// A file Go cannot read is Node's.
	if _, err := s.TranscribeFile(context.Background(), filepath.Join(dir, "gone.ogg")); !errors.Is(err, ErrDefer) {
		t.Fatal(err)
	}
	// No provider picked: nil, nothing sent.
	if _, err := fx.db.Exec(`UPDATE app_settings SET settings_data = '{"whisper":{"provider":"local"}}'`); err != nil {
		t.Fatal(err)
	}
	if out, err := s.Transcribe(context.Background(), []byte("x"), "audio/ogg", "voice.ogg"); out != nil || err != nil {
		t.Fatalf("%+v %v", out, err)
	}
	// A key list is Node's.
	if _, err := fx.db.Exec(`UPDATE app_settings SET settings_data = '{"whisper":{"provider":"dashscope"},"speechProviders":{"dashscope":{"apiKey":"k1,k2"}}}'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transcribe(context.Background(), []byte("x"), "audio/ogg", "voice.ogg"); !errors.Is(err, ErrDefer) {
		t.Fatal(err)
	}
	if len(fx.f.calls) != 1 {
		t.Fatal(fx.f.urls())
	}
	for name, want := range map[string]string{"a.wav": "audio/wav", "a.MP3": "audio/mpeg", "a.aac": "audio/mp4", "a.mp4": "audio/mp4", "a.webm": "audio/webm", "a.flac": "audio/flac", "a.amr": "audio/amr", "a.oga": "audio/ogg", "wav": "audio/wav", "a.": "audio/ogg"} {
		if got := audioMimeType(name); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}
