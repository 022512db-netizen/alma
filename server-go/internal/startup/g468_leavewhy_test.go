package startup

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const g468Image = `{"id":"m-img","role":"assistant","parts":[{"type":"file","mediaType":"image/png","url":"http://localhost:1/api/gallery/cache/a.png"},{"type":"tool-Bash","toolCallId":"c9","state":"input-available","input":{"command":"ls"}}]}`

func g468Insert(t *testing.T, db *sql.DB, id, body string) {
	t.Helper()
	ts := time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, metadata, created_at, updated_at) VALUES (?, 't-gen-recent', ?, ?, '{}', ?, ?)`, id, body, ts, ts, ts); err != nil {
		t.Fatal(err)
	}
}

func TestG468LeaveWhy(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct{ body, why string }{
		{g468Image, "gallery images"},
		{`{"id":"m-u","role":"user","parts":[{"type":"tool-Bash","toolCallId":"c9","state":"input-available"}]}`, "not assistant"},
		{`{"id":"m-n","role":"assistant","parts":"x","state":"input-available"}`, "parts not an array"},
		{`{"id":"m-s","role":"assistant","parts":[{"type":"text","text":"\ud800"},{"type":"tool-Bash","state":"input-available"}]}`, "lone surrogate"},
	} {
		db := seeded(t)
		g468Insert(t, db, "m-x", c.body)
		res := Run(ctx, db, time.Now())
		if len(res.Left) == 0 || res.Left[0] != "cleanupStaleToolStates" || res.Why != c.why {
			t.Fatalf("%s: %+v", c.why, res)
		}
	}
	if leaveWhyOf(errLeave) != "" || leaveWhyOf(leave("x")) != "x" {
		t.Fatal("leaveWhyOf")
	}
}

// With the server's row-image write, the row is Go's.
func TestG468GalleryImages(t *testing.T) {
	ctx := context.Background()
	db := seeded(t)
	g468Insert(t, db, "m-img", g468Image)
	var got []string
	opts := Options{Images: func(ctx context.Context, tx *sql.Tx, threadID, id string, msg *jsonx.Object, updatedAt string) (bool, error) {
		got = append(got, threadID+" "+id)
		_, err := tx.ExecContext(ctx, `UPDATE chat_messages SET message = ?, updated_at = ? WHERE id = ?`, jsonx.MarshalString(msg), updatedAt, id)
		return err == nil, err
	}}
	res := RunWith(ctx, db, time.Now(), opts)
	if len(res.Left) > 0 || strings.Join(got, ",") != "t-gen-recent m-img" {
		t.Fatalf("%+v %v", res, got)
	}
	var s string
	if err := db.QueryRow(`SELECT message FROM chat_messages WHERE id = 'm-img'`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s, `"state":"output-error"`) || !strings.Contains(s, `"errorText":"Interrupted (app restarted)"`) {
		t.Fatal(s)
	}
	// A row the image code declines is left, unwritten.
	db = seeded(t)
	g468Insert(t, db, "m-img", g468Image)
	opts.Images = func(context.Context, *sql.Tx, string, string, *jsonx.Object, string) (bool, error) { return false, nil }
	if res := RunWith(ctx, db, time.Now(), opts); res.Why != "gallery images" {
		t.Fatalf("%+v", res)
	}
	if err := db.QueryRow(`SELECT message FROM chat_messages WHERE id = 'm-img'`).Scan(&s); err != nil || s != g468Image {
		t.Fatal(s, err)
	}
}
