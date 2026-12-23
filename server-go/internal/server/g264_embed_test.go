package server

import (
	"context"
	"encoding/binary"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/activity"
	"github.com/yetone/alma/server-go/internal/embedrun"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/localembed"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/store"
)

// G264: with the multilingual model downloaded, a scheduled embed pass runs
// in Go and nothing comes due for Node; without it, the pass stays Node's.
func TestG264EmbedPassInGo(t *testing.T) {
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "")
	db, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE activity_ocr_frames (id TEXT PRIMARY KEY, snapshot_id TEXT NOT NULL, session_id TEXT NOT NULL,
		text TEXT NOT NULL, embedding BLOB, embedding_model TEXT, embedding_dim INTEGER, created_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, created_at) VALUES ('a','p','s','hello world',1),('b','p','s','你好',2)`); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	s := &Server{db: db, embedSleep: func(time.Duration) {},
		localEmbed: &localembed.Runner{CacheDir: cache, After: func(time.Duration, func()) {}}}
	s.embedTick()
	if !s.recGo.embedDue {
		t.Fatal("not downloaded: Node's pass, due")
	}
	s.recGo.embedDue = false

	g264Model(t, cache)
	s.embedTick()
	var n, dims int
	if err := db.QueryRow(`SELECT COUNT(*), MIN(embedding_dim) FROM activity_ocr_frames WHERE embedding_model = 'multilingual-e5-small' AND length(embedding) = 4 * embedding_dim`).Scan(&n, &dims); err != nil || n != 2 || dims != 16 {
		t.Fatal(n, dims, err)
	}
	if s.recGo.embedDue {
		t.Fatal("Go ran the pass: nothing due")
	}
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "1")
	_, _ = db.Exec(`UPDATE activity_ocr_frames SET embedding = NULL`)
	s.embedTick()
	if !s.recGo.embedDue {
		t.Fatal("kill switch: Node's")
	}
}

// g264Model puts the tiny synthetic model where the multilingual one goes.
func g264Model(t *testing.T, cache string) {
	t.Helper()
	dir := filepath.Join(cache, "Xenova", "multilingual-e5-small")
	for from, to := range map[string]string{"tiny.onnx": embedrun.ModelFile, "tinytok/tokenizer.json": "tokenizer.json",
		"tinytok/tokenizer_config.json": "tokenizer_config.json"} {
		b, err := os.ReadFile(filepath.Join("..", "embedrun", "testdata", filepath.FromSlash(from)))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, to)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, to), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// G264: with Go's model loaded, a turn's relevant activity is searched in
// Go, and a Node that is up keeps the answer for its own prepareTurnRequest;
// with no model in Go, Node's embedder is asked as before.
func TestG264RelevantInGo(t *testing.T) {
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "")
	defer func(d time.Duration) { relevantTimeout = d }(relevantTimeout)
	relevantTimeout = 10 * time.Second
	db := routetest.DB(t, g212Schema+`
CREATE TABLE activity_ocr_frames (id TEXT PRIMARY KEY, snapshot_id TEXT NOT NULL, session_id TEXT NOT NULL,
 text TEXT NOT NULL, embedding BLOB, embedding_model TEXT, embedding_dim INTEGER, created_at INTEGER NOT NULL);`)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)
	ms := now.UnixMilli()
	if _, err := db.Exec(`INSERT INTO activity_sessions (id, started_at, app_names, analysis_status, analysis_title, created_at, updated_at) VALUES ('S', ?, '[]', 'analyzed', 'Fix build', 0, 0)`, ms-10*60000); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	g264Model(t, cache)
	run := &localembed.Runner{CacheDir: cache, After: func(time.Duration, func()) {}}
	ctx := context.Background()
	v, err := run.Embed(ctx, activity.EmbedModel, "fix the build")
	if err != nil || len(v) != 16 {
		t.Fatal(len(v), err)
	}
	blob := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(blob[4*i:], math.Float32bits(x))
	}
	if _, err := db.Exec(`INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, embedding, created_at) VALUES ('a', 'p', 'S', 'fix the build', ?, ?)`, blob, ms-60000); err != nil {
		t.Fatal(err)
	}

	var asked []string
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked = append(asked, string(b))
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"relevant":"## from Node"}`)
	}))
	t.Cleanup(node.Close)
	s := &Server{
		Child:       nodechild.New(nodechild.Config{}),
		Bridge:      nodebridge.New(func() string { return strings.TrimPrefix(node.URL, "http://") }, "s"),
		activityNow: func() time.Time { return now },
		localEmbed:  run,
	}
	user := g212Msgs(t, `[{"id":"u","role":"user","parts":[{"type":"text","text":"fix the build"}]}]`)
	want := "## Relevant past activity (matched to your message)\n- 10m ago, ~0m: **Fix build** —  _(score 1.00)_"
	part, why := s.turnActivityPart(ctx, db, user)
	if why != "" || part != "\n\n"+want || len(asked) != 1 ||
		asked[0] != `{"op":"relevant","userInput":"fix the build","answer":`+string(jsonx.Marshal(want))+`}` {
		t.Fatalf("%q %q %q", part, why, asked)
	}

	// Nothing over the bar: Node keeps that too.
	if _, err := db.Exec(`UPDATE activity_ocr_frames SET embedding = NULL`); err != nil {
		t.Fatal(err)
	}
	if part, why := s.turnActivityPart(ctx, db, user); part != "" || why != "" || len(asked) != 2 || asked[1] != `{"op":"relevant","userInput":"fix the build","answer":null}` {
		t.Fatalf("%q %q %q", part, why, asked)
	}

	// Node not up: Go's answer, no handoff.
	idle := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), Bridge: s.Bridge, activityNow: s.activityNow, localEmbed: run}
	if _, err := db.Exec(`UPDATE activity_ocr_frames SET embedding = ?`, blob); err != nil {
		t.Fatal(err)
	}
	if part, why := idle.turnActivityPart(ctx, db, user); part != "\n\n"+want || why != "" || len(asked) != 2 {
		t.Fatalf("idle: %q %q %d", part, why, len(asked))
	}

	// Kill switch: Node's embedder, as before.
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "1")
	if part, why := s.turnActivityPart(ctx, db, user); part != "\n\n## from Node" || why != "" || len(asked) != 3 || asked[2] != `{"op":"relevant","userInput":"fix the build"}` {
		t.Fatalf("kill switch: %q %q %q", part, why, asked)
	}
}

// A search the turn no longer waits for stops: it used to run to its end
// for nobody (postmortem/417).
func TestRelevantSearchStopsWithTheWait(t *testing.T) {
	t.Setenv("ALMA_NODE_LOCAL_EMBED", "")
	defer func(d time.Duration) { relevantTimeout = d }(relevantTimeout)
	relevantTimeout = 20 * time.Millisecond
	db := routetest.DB(t, `CREATE TABLE activity_ocr_frames (id TEXT, session_id TEXT, embedding BLOB, created_at INTEGER)`)
	cache := t.TempDir()
	g264Model(t, cache)
	run := &localembed.Runner{CacheDir: cache, After: func(time.Duration, func()) {}}
	ctx := context.Background()
	if _, err := run.Embed(ctx, activity.EmbedModel, "x"); err != nil {
		t.Fatal(err)
	}
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), localEmbed: run}
	// The only connection is taken for good, so the search can end only by
	// being told to.
	db.SetMaxOpenConns(1)
	held, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if rel, ok := s.goRelevant(ctx, db, "fix the build"); rel != "" || !ok {
		t.Fatal(rel, ok)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		buf := make([]byte, 1<<20)
		if !strings.Contains(string(buf[:runtime.Stack(buf, true)]), "activity.RelevantContext") {
			return
		}
		if time.Now().After(end) {
			t.Fatal("still searching")
		}
	}
}
