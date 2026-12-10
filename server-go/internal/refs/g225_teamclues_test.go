package refs_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G225: readTeamPostClues in Go, with a fake tool model.
func TestG225TeamPostClues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	calls := 0
	answer, ok, inGo := `[{"expression":"明天","date":"2031-07-03"}]`, true, true
	small := func(context.Context, string, string) (string, bool, bool) {
		calls++
		return answer, ok, inGo
	}
	const stamp = "2031-07-02T04:00:00.000Z"
	post := refs.TeamPost{ID: "p1", ThreadID: "ch1", SlotID: "s1", Author: "Ann", Text: "@Been 明天开会", Timestamp: stamp, Stamp: stamp, Zone: "Asia/Shanghai", Hash: "h1", Addressed: true}

	res, err := refs.IndexTeamPostClues(ctx, db, small, post, "General")
	if err != nil || res.Count != 1 || res.Parser != "model" || calls != 1 {
		t.Fatalf("first read: %+v %v calls=%d", res, err, calls)
	}
	var id, thread, slot, title, author, sentAt, zone, date, clue string
	if err := db.QueryRow(`SELECT id, thread_id, slot_id, channel_title, author, sent_at, time_zone, date, clue FROM team_time_clues WHERE message_id='p1'`).
		Scan(&id, &thread, &slot, &title, &author, &sentAt, &zone, &date, &clue); err != nil {
		t.Fatal(err)
	}
	if thread != "ch1" || slot != "s1" || title != "General" || author != "Ann" || sentAt != stamp || zone != "Asia/Shanghai" || date != "2031-07-03" {
		t.Fatalf("row %s %s %s %s %s %s %s", thread, slot, title, author, sentAt, zone, date)
	}
	sum := sha256.Sum256([]byte(`["team","p1","` + stamp + `","Asia/Shanghai",` + clue + `]`))
	if id != hex.EncodeToString(sum[:]) {
		t.Fatalf("clue id %s for %s", id, clue)
	}
	if cur, err := refs.TeamPostCurrent(ctx, db, "p1", "h1"); err != nil || !cur {
		t.Fatalf("current %v %v", cur, err)
	}

	// The same version again: no model call; a renamed channel is kept.
	res, err = refs.IndexTeamPostClues(ctx, db, small, post, "Renamed")
	if err != nil || res.Count != 1 || calls != 1 {
		t.Fatalf("again: %+v %v calls=%d", res, err, calls)
	}
	if err := db.QueryRow(`SELECT channel_title FROM team_time_clues WHERE message_id='p1'`).Scan(&title); err != nil || title != "Renamed" {
		t.Fatalf("title %q %v", title, err)
	}

	// An edit that drops the mention drops the row and its receipt.
	if _, err := db.Exec(`INSERT INTO time_clue_seen(day, clue_id) VALUES('2031-07-03', ?)`, id); err != nil {
		t.Fatal(err)
	}
	edited := post
	edited.Text, edited.Hash, edited.Addressed = "明天开会", "h2", false
	res, err = refs.IndexTeamPostClues(ctx, db, small, edited, "Renamed")
	if err != nil || res.Count != 0 || res.Parser != "model" || calls != 1 {
		t.Fatalf("edited: %+v %v calls=%d", res, err, calls)
	}
	if n := g225Count(t, db, `SELECT COUNT(*) FROM team_time_clues`) + g225Count(t, db, `SELECT COUNT(*) FROM time_clue_seen`); n != 0 {
		t.Fatalf("%d rows left", n)
	}

	// No tool model: the grammar, and the next catch-up reads it again.
	answer, ok = "", false
	p2 := post
	p2.ID, p2.Hash = "p2", "h3"
	res, err = refs.IndexTeamPostClues(ctx, db, small, p2, "General")
	if err != nil || res.Count != 1 || res.Parser != "grammar" {
		t.Fatalf("grammar: %+v %v", res, err)
	}
	if cur, _ := refs.TeamPostCurrent(ctx, db, "p2", "h3"); cur {
		t.Fatal("a grammar reading is current")
	}

	// A model Go does not build, or an anchor Go does not parse: Node's,
	// nothing written.
	inGo = false
	p3 := post
	p3.ID, p3.Hash = "p3", "h4"
	if _, err := refs.IndexTeamPostClues(ctx, db, small, p3, "General"); !errors.Is(err, refs.ErrTimeCluesNode) {
		t.Fatalf("plugin model: %v", err)
	}
	inGo = true
	p3.Timestamp = "July 2"
	if _, err := refs.IndexTeamPostClues(ctx, db, small, p3, "General"); !errors.Is(err, refs.ErrTimeCluesNode) {
		t.Fatalf("odd anchor: %v", err)
	}
	if n := g225Count(t, db, `SELECT COUNT(*) FROM time_clue_index_state WHERE message_id='team:p3'`); n != 0 {
		t.Fatalf("state written on a fallback")
	}
}

func g225Count(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
