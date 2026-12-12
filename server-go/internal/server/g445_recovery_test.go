package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// G445: a lone surrogate in a message's text or a task's output does not
// keep startup recovery from Go; what still does says why in fixed words.
func TestG445RecoveryLoose(t *testing.T) {
	db := routetest.DB(t, strings.Split(g49Schema, "INSERT")[0])
	now := time.Now()
	iso := now.Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	db.Exec(`INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES ('s1', 'S', 'x', ?)`, iso)
	db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES ('s1a', 's1', ?, ?, 'x', 'x')`,
		`{"role":"assistant","parts":[{"type":"text","text":"cut \ud83d"},{"type":"tool-Bash","state":"input-available","input":{"c":"\udc00"}}]}`, iso)
	got, err := recoveryThreads(context.Background(), db, nil, now)
	if err != nil || len(got) != 1 || got[0].id != "s1" {
		t.Fatalf("loose pick: %v %v", got, err)
	}
	// the recovery text still reads it strictly
	if _, why := recoveryText(context.Background(), db, "s1"); why != "last message lone surrogate" {
		t.Errorf("text why %q", why)
	}
	db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES ('s1b', 's1', 'null', ?, 'x', 'x')`, now.UTC().Format("2006-01-02T15:04:05.000Z"))
	_, err = recoveryThreads(context.Background(), db, nil, now)
	var re recoveryErr
	if !errors.As(err, &re) || re != "last message null" {
		t.Errorf("null why %v", err)
	}

	p := filepath.Join(t.TempDir(), "tasks.json")
	old := idleTaskFile
	idleTaskFile = func() (string, error) { return p, nil }
	defer func() { idleTaskFile = old }()
	for in, want := range map[string][2]string{
		`[{"id":"s","output":"\ud800"}]`:         {"tasks file lone surrogate", ""},
		`[{"id":"s\ud800"}]`:                     {"tasks file lone surrogate", "tasks file lone surrogate"},
		`[{"id":"s","parentThreadId":"\udfff"}]`: {"tasks file lone surrogate", "tasks file lone surrogate"},
		`[{"id":"s","resumeFrom":"r"}]`:          {"", ""},
	} {
		os.WriteFile(p, []byte(in), 0o644)
		_, _, _, strict := readIdleTaskFileWhy()
		_, _, recs, loose := readTaskFileWhy(true)
		if strict != want[0] || loose != want[1] || (loose == "" && len(recs) != 1) {
			t.Errorf("%s: strict %q loose %q (%d recs)", in, strict, loose, len(recs))
		}
	}

	if _, clean := cleanWakeReason("startup recovery: tasks.json unreadable"); clean != "startup recovery: tasks.json unreadable" {
		t.Errorf("cleaned %q", clean)
	}
}
