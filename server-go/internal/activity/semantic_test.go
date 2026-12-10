package activity

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
)

// semVec is the fake model: a fixed vector per text.
var semVec = map[string][]float32{
	"hello":   {1, 0, 0, 0},
	"up":      {0, 1, 0, 0},
	"zero":    {0, 0, 0, 0},
	"pending": {0.8, 0.6, 0, 0},
}

// G266: search/semantic in Go, with a fake model and a temp database.
func TestSemanticSearchInGo(t *testing.T) {
	f := &fixture{db: setup(t).db, st: &State{Store: true}, ensure: new(int)}
	var queries []string
	var run *SemanticRun
	embed := func(_ context.Context, text string) ([]float32, error) {
		queries = append(queries, text)
		v, ok := semVec[text]
		if !ok {
			return nil, errors.New("no vector")
		}
		return v, nil
	}
	run = &SemanticRun{Embed: embed, Drain: func(ctx context.Context) error {
		for {
			n, err := EmbedPass(ctx, f.db, embed, func(time.Duration) {}, t.Logf)
			if err != nil || n == 0 {
				return err
			}
		}
	}}
	f.reg = router.New("")
	(&Service{
		DB: func() *sql.DB { return f.db },
		State: func(_ context.Context, ensure bool) (State, error) {
			if ensure {
				*f.ensure++
			}
			return *f.st, nil
		},
		SemanticGo: func() *SemanticRun { return run },
	}).Register(f.reg)
	f.exec(t, `INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, embedding, embedding_dim, created_at) VALUES
		('o1','p1','s1','one',?,4,10),('o2','p2','s1','two',?,4,20),('o3','p3','s2','pending',NULL,NULL,30),
		('o4','p4','s2','three',?,3,40),('o5','p5','s3','up there',?,4,5)`,
		relBlob(2, 0, 0, 0), relBlob(0.6, 0.8, 0, 0), relBlob(1, 0, 0), relBlob(0, 3, 0, 0))

	// The pending frame is embedded first; other dims are left out.
	got := f.get(t, "/api/activity-recorder/search/semantic?q=%20up%20&limit=5", 200)
	for _, id := range []string{`"o5"`, `"o2"`, `"o3"`, `"o1"`} {
		i := strings.Index(got, id)
		if i < 0 {
			t.Fatalf("%s missing: %s", id, got)
		}
		got = got[i:]
	}
	if strings.Contains(got, `"o4"`) || *f.ensure != 1 {
		t.Fatalf("%s %d", got, *f.ensure)
	}
	var dim int
	if err := f.db.QueryRow(`SELECT embedding_dim FROM activity_ocr_frames WHERE id = 'o3'`).Scan(&dim); err != nil || dim != 4 {
		t.Fatalf("o3 not embedded: %d %v", dim, err)
	}
	if strings.Join(queries, ",") != "pending,up" {
		t.Fatalf("queries %q", queries)
	}
	if got := f.get(t, "/api/activity-recorder/search/semantic?q=hello&limit=1", 200); got != `{"results":[{"id":"o1","sessionId":"s1","snapshotId":"p1","text":"one","score":1,"createdAt":10}]}` {
		t.Fatal(got)
	}
	// parseInt, then clamped to 1..100.
	if got := f.get(t, "/api/activity-recorder/search/semantic?q=up&limit=-7", 200); strings.Count(got, `"id"`) != 1 || !strings.Contains(got, `"o5"`) {
		t.Fatal(got)
	}
	if got := f.get(t, "/api/activity-recorder/search/semantic?q=up&limit=2x", 200); strings.Count(got, `"id"`) != 2 {
		t.Fatal(got)
	}
	if got := f.get(t, "/api/activity-recorder/search/semantic?q=up", 200); strings.Count(got, `"id"`) != 4 {
		t.Fatal(got)
	}
	if got := f.get(t, "/api/activity-recorder/search/semantic?q=up&limit=abc", 500); got != `{"error":"Invalid array length"}` {
		t.Fatal(got)
	}
	// A zero query vector finds nothing, NaN limit or not.
	if got := f.get(t, "/api/activity-recorder/search/semantic?q=zero&limit=abc", 200); got != `{"results":[]}` {
		t.Fatal(got)
	}
	if got := f.get(t, "/api/activity-recorder/search/semantic?q=%20", 200); got != `{"results":[]}` {
		t.Fatal(got)
	}
	f.deferred(t, "/api/activity-recorder/search/semantic?q=up&limit=99999999999999999999")
	f.deferred(t, "/api/activity-recorder/search/semantic?q=nope") // the query does not embed

	// A pending frame the model cannot load for is Node's.
	f.exec(t, `INSERT INTO activity_ocr_frames (id, snapshot_id, session_id, text, created_at) VALUES ('o6','p6','s3','unknown',50)`)
	f.deferred(t, "/api/activity-recorder/search/semantic?q=up")
	f.exec(t, `DELETE FROM activity_ocr_frames WHERE id = 'o6'`)
	f.exec(t, `UPDATE activity_ocr_frames SET embedding = x'000000' WHERE id = 'o1'`)
	f.deferred(t, "/api/activity-recorder/search/semantic?q=up") // a blob that is not float32s
	f.exec(t, `UPDATE activity_ocr_frames SET embedding = ? WHERE id = 'o1'`, relBlob(2, 0, 0, 0))

	// No model in Go: Node's; the empty query stays Go's.
	run = nil
	f.deferred(t, "/api/activity-recorder/search/semantic?q=up")
	if got := f.get(t, "/api/activity-recorder/search/semantic?q=", 200); got != `{"results":[]}` {
		t.Fatal(got)
	}
}
