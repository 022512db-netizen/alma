package presentations

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type fakeBridge struct {
	mu    sync.Mutex
	calls []string
	ans   *jsonx.Object
	err   error
}

func (f *fakeBridge) MediaCall(_ context.Context, op string, body *jsonx.Object) (*jsonx.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, op+" "+jsonx.MarshalString(body))
	return f.ans, f.err
}

func setup(t *testing.T) (*router.Registry, *fakeBridge, string) {
	db := routetest.DB(t, `CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT NOT NULL, remote_host_id TEXT);`)
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "deck.pptx"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644)
	db.Exec(`INSERT INTO workspaces VALUES ('w', ?, NULL), ('r', '/x', 'host1'), ('rel', 'some/dir', NULL)`, root)
	fb := &fakeBridge{ans: jsonx.NewObject()}
	reg := router.New("")
	(&Service{DB: func() *sql.DB { return db }, Bridge: fb}).Register(reg)
	return reg, fb, root
}

func check(t *testing.T, reg *router.Registry, path, body string, status int, want string) {
	t.Helper()
	if got := jsonx.MarshalString(routetest.Obj(t, reg, "POST", path, body, status)); got != want {
		t.Fatalf("%s %s: %s", path, body, got)
	}
}

func deferred(t *testing.T, reg *router.Registry, path, body string) {
	t.Helper()
	if _, err := routetest.Do(t, reg, "POST", path, body); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("%s %s: want defer, got %v", path, body, err)
	}
}

func TestPreviewLadder(t *testing.T) {
	reg, fb, root := setup(t)
	const p = "/api/presentations/preview"
	check(t, reg, p, `{}`, 400, `{"error":"filePath is required"}`)
	check(t, reg, p, `{"filePath":1}`, 400, `{"error":"filePath is required"}`)
	for _, si := range []string{`null`, `-1`, `1.5`, `"1"`} {
		check(t, reg, p, `{"filePath":"a","slideIndex":`+si+`}`, 400, `{"error":"slideIndex must be a non-negative integer"}`)
	}
	long := strings.Repeat("😀", 101) // 202 UTF-16 units
	check(t, reg, p, `{"filePath":"a","previewSessionId":"`+long+`"}`, 400, `{"error":"previewSessionId must be a string no longer than 200 characters"}`)
	check(t, reg, p, `{"filePath":"a","previewSessionId":null}`, 400, `{"error":"previewSessionId must be a string no longer than 200 characters"}`)
	check(t, reg, p, `{"filePath":"a","isExternal":1}`, 400, `{"error":"External presentation path must be absolute"}`)
	check(t, reg, p, `{"filePath":"a"}`, 400, `{"error":"workspaceId is required"}`)
	deferred(t, reg, p, `{"filePath":"a","workspaceId":7}`)
	check(t, reg, p, `{"filePath":"a","workspaceId":"nope"}`, 404, `{"error":"Workspace not found"}`)
	check(t, reg, p, `{"filePath":"a","workspaceId":"r"}`, 422, `{"error":"Authoritative PowerPoint preview is not available for remote workspaces yet"}`)
	deferred(t, reg, p, `{"filePath":"a.pptx","workspaceId":"rel"}`)
	check(t, reg, p, `{"filePath":"../x.pptx","workspaceId":"w"}`, 403, `{"error":"Access denied"}`)
	check(t, reg, p, `{"filePath":"..x.pptx","workspaceId":"w"}`, 403, `{"error":"Access denied"}`)
	check(t, reg, p, `{"filePath":"/etc/x.pptx","workspaceId":"w"}`, 403, `{"error":"Access denied"}`)
	check(t, reg, p, `{"filePath":"notes.txt","workspaceId":"w"}`, 400, `{"error":"Only .pptx files can be previewed"}`)
	check(t, reg, p, `{"filePath":".pptx","workspaceId":"w"}`, 400, `{"error":"Only .pptx files can be previewed"}`)
	check(t, reg, p, `{"filePath":"missing.PPTX","workspaceId":"w"}`, 404, `{"error":"File not found"}`)
	if len(fb.calls) != 0 {
		t.Fatal(fb.calls)
	}

	res := jsonx.NewObject()
	res.Set("slideCount", 3.0)
	fb.ans.Set("result", res)
	check(t, reg, p, `{"filePath":"sub/../deck.pptx","workspaceId":"w","slideIndex":0,"previewSessionId":"s"}`, 200, `{"slideCount":3}`)
	if want := `presentations/preview {"presentationPath":` + jsonx.MarshalString(filepath.Join(root, "deck.pptx")) + `,"slideIndex":0,"previewSessionId":"s"}`; fb.calls[0] != want {
		t.Fatal(fb.calls[0])
	}
	check(t, reg, p, `{"filePath":`+jsonx.MarshalString(filepath.Join(root, "deck.pptx"))+`,"isExternal":true}`, 200, `{"slideCount":3}`)

	fb.err = errors.New("bridge down")
	deferred(t, reg, p, `{"filePath":"deck.pptx","workspaceId":"w"}`)
}

func TestPreviewStatus(t *testing.T) {
	cases := []struct {
		name, msg string
		status    int
		text      string
	}{
		{"AbortError", "superseded", 409, "superseded"},
		{"Error", "file too large", 413, "file too large"},
		{"Error", "too many slides (500)", 413, "too many slides (500)"},
		{"Error", "PowerPoint renderer is unavailable: x", 503, "PowerPoint renderer is unavailable: x"},
		{"Error", "time limit exceeded", 504, "time limit exceeded"},
		{"Error", "renderer terminated", 504, "renderer terminated"},
		{"", "boom", 500, "Failed to render presentation preview: boom"},
	}
	for _, c := range cases {
		if s, m := previewStatus(c.name, c.msg); s != c.status || m != c.text {
			t.Errorf("%v: %d %q", c, s, m)
		}
	}
	reg, fb, _ := setup(t)
	e := jsonx.NewObject()
	e.Set("name", "Error")
	e.Set("message", "renderer is unavailable")
	fb.ans.Set("error", e)
	check(t, reg, "/api/presentations/preview", `{"filePath":"deck.pptx","workspaceId":"w"}`, 503, `{"error":"renderer is unavailable"}`)
}

func TestModel(t *testing.T) {
	reg, fb, root := setup(t)
	t.Setenv(ModelEnv, "1") // the bridge path
	const p = "/api/presentations/model"
	check(t, reg, p, `{}`, 400, `{"error":"workspaceId is required"}`)
	check(t, reg, p, `{"workspaceId":7}`, 400, `{"error":"workspaceId is required"}`)
	check(t, reg, p, `{"workspaceId":"w"}`, 400, `{"error":"filePath is required"}`)
	check(t, reg, p, `{"workspaceId":"nope","filePath":"a"}`, 404, `{"error":"Workspace not found"}`)
	check(t, reg, p, `{"workspaceId":"r","filePath":"a"}`, 200, `{"presentation":null}`)
	deferred(t, reg, p, `{"workspaceId":"rel","filePath":"a"}`)
	check(t, reg, p, `{"workspaceId":"w","filePath":"../a"}`, 403, `{"error":"Access denied"}`)
	check(t, reg, p, `{"workspaceId":"w","filePath":"a","isExternal":"yes"}`, 400, `{"error":"External presentation path must be absolute"}`)
	if len(fb.calls) != 0 {
		t.Fatal(fb.calls)
	}
	fb.ans.Set("presentation", nil)
	check(t, reg, p, `{"workspaceId":"w","filePath":"deck.pptx","presentationId":"p1"}`, 200, `{"presentation":null}`)
	if want := `presentations/model {"workspaceRoot":` + jsonx.MarshalString(root) + `,"resolvedPath":` + jsonx.MarshalString(filepath.Join(root, "deck.pptx")) + `,"presentationId":"p1"}`; fb.calls[0] != want {
		t.Fatal(fb.calls[0])
	}
	fb.ans = jsonx.NewObject()
	fb.ans.Set("error", "bad state")
	elsewhere := "/elsewhere/deck.pptx"
	if runtime.GOOS == "windows" {
		// G302: a rooted \x takes the cwd's drive in Node.
		deferred(t, reg, p, `{"workspaceId":"w","filePath":"/elsewhere/deck.pptx","isExternal":true}`)
		elsewhere = `C:\elsewhere\deck.pptx`
	}
	check(t, reg, p, `{"workspaceId":"w","filePath":`+jsonx.MarshalString(elsewhere)+`,"isExternal":true}`, 500, `{"error":"Failed to load presentation model: bad state"}`)
}

func TestPathHelpers(t *testing.T) {
	if runtime.GOOS == "windows" {
		// G302: path.win32.resolve and relative.
		for _, c := range [][3]string{
			{`C:\w`, `\abs\..\x`, `C:\x`}, {`C:\w`, `a//b/./c/`, `C:\w\a\b\c`}, {`C:\w`, `C:x`, `C:\w\x`},
			{`\\s\h\w`, `..\..`, `\\s\h\`}, {`C:\w`, `D:x`, ""}, {`C:\w`, `\\?\C:\w\x`, ""}, {`C:\w`, `\\.\pipe\x`, ""},
		} {
			if got, ok := resolveIn(c[0], c[1]); got != c[2] || ok != (c[2] != "") {
				t.Errorf("resolveIn(%q, %q) = %q %v", c[0], c[1], got, ok)
			}
		}
		if _, ok := resolveAbs(`\x`); ok {
			t.Error("a rooted path takes the cwd's drive")
		}
		if outside(`C:\w`, `c:\W\a`) || !outside(`C:\w`, `D:\w`) || !outside(`C:\w`, `C:\wa`) || outside(`C:\`, `C:\x`) {
			t.Error("outside")
		}
		if !extIsPptx(`C:\a\B.PpTx`) || extIsPptx(`C:\a\.pptx`) {
			t.Error("extIsPptx")
		}
		return
	}
	for p, want := range map[string]bool{"/a/b.pptx": true, "/a/B.PpTx": true, "/a/.pptx": false, "/a/..pptx": true, "/a/x.pptx.bak": false, "/a/x.pptK": false} {
		if extIsPptx(p) != want {
			t.Errorf("%s: %v", p, !want)
		}
	}
	if extIsPptx("/a/x.pptKx") {
		t.Error("Kelvin sign is not k")
	}
	if outside("/w", "/w") || outside("/w", "/w/a") || !outside("/w", "/wa") || !outside("/w", "/x") || outside("/", "/x") || !outside("/w", "/w/..x") == true {
		t.Error("outside")
	}
	if r, _ := resolveIn("/w", "/abs/../x"); r != "/x" {
		t.Error("resolveIn")
	}
	if r, _ := resolveIn("/w", "a//b/./c/"); r != "/w/a/b/c" {
		t.Error("resolveIn")
	}
	if utf16Len("a😀") != 3 {
		t.Error("utf16Len")
	}
}
