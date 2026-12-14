package herdrtranscript

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

func TestAgySessionTitle(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "conversation_summaries.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE conversation_summaries (
		conversation_id TEXT PRIMARY KEY,
		title TEXT,
		workspace_uris TEXT,
		step_count INTEGER,
		last_modified_time TEXT
	)`)
	if err != nil {
		t.Fatal(err)
	}
	id1 := "427f323a-977b-4b49-8d2f-587c294bbb71"
	id2 := "10c06ae6-f7bc-42b5-a4c6-c45a7ec0649e"
	id3 := "59126241-cd45-49e5-8d5a-eb7c103f8584"
	_, err = db.Exec(`INSERT INTO conversation_summaries VALUES
		(?, 'Discord Bug Polling And Fixing', '[]', 5, '2026-12-14 09:12:55+00:00'),
		(?, 'Old DB Title', '[]', 2, '2026-12-14 08:00:00+00:00')`, id1, id2)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// DB-only title.
	if got := AgySessionTitle(id1, []string{root}); got != "Discord Bug Polling And Fixing" {
		t.Fatalf("db title = %q", got)
	}
	// Unknown / non-UUID returns empty.
	if got := AgySessionTitle("not-a-uuid", []string{root}); got != "" {
		t.Fatalf("bad uuid = %q", got)
	}
	if got := AgySessionTitle(id3, []string{root}); got != "" {
		t.Fatalf("missing = %q", got)
	}

	// Metadata cache overrides DB when UpdatedAt is newer, and fills entries not in DB yet.
	cacheDir := filepath.Join(root, "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	metaPath := filepath.Join(cacheDir, "conversation_metadata.json")
	metaJSON := `{"conversations":{` +
		`"` + id1 + `":{"summary":{"Title":"Stale Meta Title","UpdatedAt":"2026-12-14T07:00:00Z"}},` +
		`"` + id2 + `":{"summary":{"Title":"Newer Meta Title","UpdatedAt":"2026-12-14T10:00:00Z"}},` +
		`"` + id3 + `":{"summary":{"Title":"Fresh Meta Only","UpdatedAt":"2026-12-14T11:00:00Z"}}` +
		`}}`
	if err := os.WriteFile(metaPath, []byte(metaJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	// id1: DB (09:12) is newer than meta (07:00) -> keeps DB title.
	if got := AgySessionTitle(id1, []string{root}); got != "Discord Bug Polling And Fixing" {
		t.Fatalf("id1 newer db = %q", got)
	}
	// id2: meta (10:00) is newer than DB (08:00) -> takes meta title.
	if got := AgySessionTitle(id2, []string{root}); got != "Newer Meta Title" {
		t.Fatalf("id2 newer meta = %q", got)
	}
	// id3: meta-only -> takes meta title.
	if got := AgySessionTitle(id3, []string{root}); got != "Fresh Meta Only" {
		t.Fatalf("id3 meta only = %q", got)
	}

	// Updating DB invalidates the stamp cache.
	db, err = sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`UPDATE conversation_summaries SET title = 'Renamed In DB', last_modified_time = '2026-12-14 12:00:00+00:00' WHERE conversation_id = ?`, id2)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(dbPath, future, future)
	if got := AgySessionTitle(id2, []string{root}); got != "Renamed In DB" {
		t.Fatalf("id2 updated db = %q", got)
	}
}

func TestPiSessionTitle(t *testing.T) {
	dir := t.TempDir()

	// omp file with line-0 title and multiple title_change records: latest wins.
	ompFile := filepath.Join(dir, "2026-12-14T14-12-58-590Z_01a274e6-485e-7236-930c-577585f86208.jsonl")
	ompBody := strings.Join([]string{
		`{"type":"title","title":"💬 DISC: Initial"}`,
		`{"type":"session","id":"01a274e6-485e-7236-930c-577585f86208"}`,
		`{"type":"title_change","title":"💬 DISC: 轮询 Discord","source":"auto"}`,
		`{"type":"title_change","title":"💬 DISC: Poll Discord and fix user bugs","source":"manual"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(ompFile, []byte(ompBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := PiSessionTitle(ompFile); got != "💬 DISC: Poll Discord and fix user bugs" {
		t.Fatalf("omp title = %q", got)
	}

	// Appending a new title_change invalidates cache and returns the new name.
	f, err := os.OpenFile(ompFile, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"title_change","title":"📡 MONIT: Renamed","source":"manual"}` + "\n")
	_ = f.Close()
	if got := PiSessionTitle(ompFile); got != "📡 MONIT: Renamed" {
		t.Fatalf("omp renamed = %q", got)
	}

	// Untitled omp file returns empty.
	untitled := filepath.Join(dir, "untitled.jsonl")
	if err := os.WriteFile(untitled, []byte(`{"type":"title","title":""}`+"\n"+`{"type":"session","id":"u1"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := PiSessionTitle(untitled); got != "" {
		t.Fatalf("untitled = %q", got)
	}

	// Standard pi file using session_info name.
	piFile := filepath.Join(dir, "pi.jsonl")
	if err := os.WriteFile(piFile, []byte(`{"type":"session","id":"p1"}`+"\n"+`{"type":"session_info","name":"Fix login flow"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := PiSessionTitle(piFile); got != "Fix login flow" {
		t.Fatalf("pi title = %q", got)
	}

	// Large file (> 512 KiB): still reads line-0 title and tail title_change.
	bigFile := filepath.Join(dir, "big.jsonl")
	padLine := `{"type":"message","text":"` + strings.Repeat("a", 4000) + `"}` + "\n"
	var b strings.Builder
	b.WriteString(`{"type":"title","title":"Header Title"}` + "\n")
	for i := 0; i < 160; i++ {
		b.WriteString(padLine)
	}
	b.WriteString(`{"type":"title_change","title":"Tail Renamed Title","source":"manual"}` + "\n")
	if err := os.WriteFile(bigFile, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := PiSessionTitle(bigFile); got != "Tail Renamed Title" {
		t.Fatalf("big file title = %q", got)
	}
}
