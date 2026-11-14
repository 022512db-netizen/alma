package gallery

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE chat_messages (id TEXT PRIMARY KEY, message TEXT NOT NULL, metadata TEXT);
CREATE TABLE gallery_images (id TEXT PRIMARY KEY, message_id TEXT NOT NULL, thread_id TEXT NOT NULL, thread_title TEXT NOT NULL,
	part_index INTEGER NOT NULL, media_type TEXT NOT NULL, filename TEXT, width INTEGER, height INTEGER, aspect_ratio REAL,
	file_path TEXT, created_at TEXT NOT NULL);`

func setup(t *testing.T) (*router.Registry, *sql.DB) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	Register(reg, func() *sql.DB { return db })
	return reg, db
}

func TestList(t *testing.T) {
	reg, db := setup(t)
	f := filepath.Join(t.TempDir(), "img.png")
	os.WriteFile(f, []byte("x"), 0o644)
	db.Exec(`INSERT INTO gallery_images VALUES ('m1-0','m1','t','T',0,'image/png',NULL,10,20,0.5,?,'2024-01-02')`, f)
	db.Exec(`INSERT INTO gallery_images VALUES ('m0-0','m0','t','T',0,'image/png','a.png',NULL,NULL,NULL,'/nope/x.png','2024-01-01')`)
	all := routetest.Want(t, reg, "GET", "/api/gallery/images", "", 200).([]any)
	if len(all) != 2 {
		t.Fatal(len(all))
	}
	first := jsonx.MarshalString(all[0])
	if first != `{"id":"m1-0","messageId":"m1","threadId":"t","threadTitle":"T","partIndex":0,"mediaType":"image/png","filename":null,"width":10,"height":20,"aspectRatio":0.5,"filePath":`+jsonx.MarshalString(f)+`,"createdAt":"2024-01-02","url":"http://example.com/api/gallery/cache/img.png"}` {
		t.Fatal(first)
	}
	if all[1].(*jsonx.Object).Has("url") {
		t.Fatal("missing file has no url")
	}
	page := routetest.Obj(t, reg, "GET", "/api/gallery/images?limit=1&offset=1", "", 200)
	if page.Val("total") != 2.0 || page.Val("hasMore") != false || len(page.Val("images").([]any)) != 1 {
		t.Fatal(jsonx.MarshalString(page))
	}
	if _, err := routetest.Do(t, reg, "GET", "/api/gallery/images?limit=abc", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("NaN limit must defer")
	}
}

func TestByIDFallback(t *testing.T) {
	reg, db := setup(t)
	db.Exec(`INSERT INTO chat_messages VALUES ('m-1', '{"parts":[{"type":"text"},{"type":"file","mediaType":"image/png","url":"u0"},{"type":"tool-X","state":"input-available","output":{"image_base64":"AAAAAAAAAAAAAAAAAAAA"}},{"type":"dynamic-tool","output":{"image_base64":"AAAAAAAAAAAAAAAAAAAA","mime_type":"image/gif"}}]}', NULL)`)
	db.Exec(`INSERT INTO chat_messages VALUES ('s', '{"parts":"abc"}', NULL), ('n', '{"parts":null}', NULL), ('z', 'null', NULL)`)
	check := func(id string, status int, want string) {
		t.Helper()
		if got := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/gallery/images/"+id, "", status)); got != want {
			t.Fatalf("%s: %s", id, got)
		}
	}
	check("m-1-0", 200, `{"url":"u0"}`)
	check("m-1-%201", 200, `{"url":"data:image/gif;base64,AAAAAAAAAAAAAAAAAAAA"}`)
	check("m-1-2", 404, `{"error":"Image not found"}`)
	check("m-1-x", 400, `{"error":"Invalid part index"}`)
	check("nodash", 400, `{"error":"Invalid image id format"}`)
	check("q-0", 404, `{"error":"Message not found"}`)
	check("s-0", 404, `{"error":"Image not found"}`)
	check("n-0", 404, `{"error":"No parts in message"}`)
	if _, err := routetest.Do(t, reg, "GET", "/api/gallery/images/z-0", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("null message must defer")
	}
}
