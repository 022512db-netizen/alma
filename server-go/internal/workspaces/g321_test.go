package workspaces

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G321: the project icon on Windows, href by href, as path.win32 reads it.
func TestG321FaviconWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "img"), 0o755)
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	png := []byte("\x89PNG-g321")
	os.WriteFile(filepath.Join(root, "img", "i.png"), png, 0o644)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)

	db := prCheckoutDB(t)
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, show_in_list, is_worktree, created_at, updated_at) VALUES ('w', ?, 'P', 1, 0, 'c', 'u')`, root); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: func() *sql.DB { return db }}
	r := router.New("")
	s.Register(r)

	for _, c := range []struct {
		href string
		want any // the dataUrl, or errDefer
	}{
		{`img\i.png`, dataURL},  // src\img misses, then the project's own
		{`/img/i.png`, dataURL}, // a leading / is dropped
		{`\img\i.png`, nil},     // rooted: the drive's \img, outside the project
		{`//img/i.png`, nil},    // one / dropped, then rooted as above
		{`///srv/i.png`, errDefer},
		{`img/a:b.png`, errDefer},
		{`1:i.png`, errDefer},
	} {
		os.WriteFile(filepath.Join(root, "src", "index.html"), []byte(`<link rel="icon" href="`+c.href+`">`), 0o644)
		if err, isErr := c.want.(error); isErr {
			if _, got := routetest.Do(t, r, http.MethodGet, "/api/workspaces/w/favicon", ""); !errors.Is(got, err) {
				t.Errorf("%s: %v, want a defer", c.href, got)
			}
			continue
		}
		o := routetest.Obj(t, r, http.MethodGet, "/api/workspaces/w/favicon", "", 200)
		if got := o.Val("dataUrl"); got != c.want {
			t.Errorf("%s: %v, want %v", c.href, got, c.want)
		}
	}
}
