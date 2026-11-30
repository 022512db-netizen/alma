package server

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

// X: @AnderLu29 — the recorder is opt-in now; an install that has been
// recording with no choice stored is written down as opted in, once.
func TestLegacyRecorderOptIn(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if hasActivityRecords(ctx, db) {
		t.Fatal("no table: no records")
	}
	if _, err := db.Exec(`CREATE TABLE activity_sessions (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if hasActivityRecords(ctx, db) {
		t.Fatal("empty table: no records")
	}
	if _, err := db.Exec(`INSERT INTO activity_sessions (id) VALUES ('a')`); err != nil {
		t.Fatal(err)
	}
	if !hasActivityRecords(ctx, db) {
		t.Fatal("a session: records")
	}

	obj := func(src string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(src))
		o, ok := jsonx.AsObject(v)
		if err != nil || !ok {
			t.Fatalf("%s: not an object", src)
		}
		return o
	}
	for _, c := range []struct {
		goos    string
		ar      *jsonx.Object
		records bool
		want    bool
	}{
		{"darwin", nil, true, true},
		{"windows", obj(`{"captureInterval":60000}`), true, true},
		{"darwin", nil, false, false},                     // a new install stays off
		{"darwin", obj(`{"enabled":false}`), true, false}, // a choice stands
		{"darwin", obj(`{"enabled":true}`), true, false},  // already written down
		{"linux", nil, true, false},                       // was opt-in there already
	} {
		if got := legacyRecorderOptIn(c.goos, c.ar, c.records); got != c.want {
			t.Errorf("%s %v records=%v: %v, want %v", c.goos, c.ar, c.records, got, c.want)
		}
	}
	s := &Server{nodeEnv: []string{"ALMA_NATIVE_BUNDLE=1"}}
	if s.recorderAutoStart(nil) || s.recorderAutoStart(obj(`{}`)) || !s.recorderAutoStart(obj(`{"enabled":true}`)) {
		t.Fatal("auto-start is only an explicit enabled=true")
	}
}
