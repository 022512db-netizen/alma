package afterturn

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/store"
)

// Zedric (Discord): the card asking to save a skill kept coming back. A
// dismissal holds the next one off, longer each time; creating one starts
// over; the chat it was dismissed in is not asked again.
func TestSkillQuietAfterDismissals(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT);
		CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT, message TEXT, metadata TEXT);
		INSERT INTO chat_messages VALUES
			('a', 'no', '{}', '{"extractedSkill":{"suggested":false,"dismissed":true}}'),
			('b', 'no', '{}', NULL),
			('c', 'yes', '{}', 'not json'),
			('d', 'yes', '{}', '{"dismissed":true,"extractedSkill":{"name":"x"}}')`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := &Service{SkillAnswersFile: filepath.Join(t.TempDir(), "sub", "skill-suggestions.json")}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	quiet := func(thread string, at time.Time) bool { return s.skillQuiet(ctx, db, thread, at) }

	if quiet("yes", now) {
		t.Fatal("quiet before anything was dismissed")
	}
	if !quiet("no", now) {
		t.Fatal("asked again in a chat whose suggestion was dismissed")
	}
	for i, days := range []int{1, 3, 7, 14, 30, 30} {
		s.skillAnswered(false, now)
		if !quiet("yes", now.AddDate(0, 0, days).Add(-time.Minute)) {
			t.Errorf("dismissal %d: suggested within %d days", i+1, days)
		}
		if quiet("yes", now.AddDate(0, 0, days)) {
			t.Errorf("dismissal %d: still quiet after %d days", i+1, days)
		}
	}
	s.skillAnswered(true, now)
	if quiet("yes", now) {
		t.Error("quiet after a skill was created")
	}
	s.skillAnswered(false, now)
	if quiet("yes", now.AddDate(0, 0, 1)) {
		t.Error("the count did not start over after a skill was created")
	}

	// Saved without asking: nothing to hold back.
	if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', '{"skillExtraction":{"autoSave":true}}')`); err != nil {
		t.Fatal(err)
	}
	if quiet("no", now) {
		t.Error("autoSave held back")
	}

	// A broken file suggests as if nothing was answered.
	os.WriteFile(s.SkillAnswersFile, []byte("{"), 0o600)
	if a := s.skillAnswersRead(); a.Dismissed != 0 {
		t.Errorf("broken file read as %+v", a)
	}
}
