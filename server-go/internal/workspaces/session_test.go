package workspaces

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// sessionDB is the workspaces table with the schema's defaults, as
// createSessionWorkspace's insert leaves most columns to them.
func sessionDB(t *testing.T) *sql.DB {
	cols := make([]string, len(columns))
	for i, c := range columns {
		cols[i] = `"` + c.col + `"`
		if c.kind == 'b' && c.notNull {
			cols[i] += " INTEGER NOT NULL DEFAULT 0"
		}
	}
	return routetest.DB(t, `CREATE TABLE workspaces (`+strings.Join(cols, ", ")+`)`)
}

func TestSessionHint(t *testing.T) {
	for _, c := range []struct {
		in, want string
		ok       bool
	}{
		{"  Fix the\n\tlogin   bug  ", "Fix the login bug", true},
		{"　你会思考吗？ ", "你会思考吗？", true},
		{"", "", true},
		{strings.Repeat("a", 70), strings.Repeat("a", 60), true},
		{strings.Repeat("a", 59) + "😀", "", false}, // the cut splits the pair
		{strings.Repeat("a", 58) + "😀x", strings.Repeat("a", 58) + "😀", true},
	} {
		got, ok := SessionHint(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("%q: %q %v, want %q %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestSessionSlug(t *testing.T) {
	for in, want := range map[string]string{
		"fix-login-bug":                "fix-login-bug",
		"-a--b-":                       "a-b",
		"":                             "",
		strings.Repeat("ab", 25):       strings.Repeat("ab", 20),
		strings.Repeat("a", 39) + "-b": strings.Repeat("a", 39),
	} {
		if got := sessionSlug(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestCreateSession(t *testing.T) {
	db := sessionDB(t)
	ctx := context.Background()
	root := t.TempDir()
	day := time.Now().Format("2006-01-02")

	a, err := CreateSession(ctx, db, root, "Fix the login bug", "fix-login-bug")
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(root, day, "fix-login-bug")
	if a.Val("path") != wantPath || a.Val("name") != "Fix the login bug" || a.Val("isSession") != true ||
		a.Val("isTemporary") != false || a.Val("showInList") != false || a.Val("isWorktree") != false {
		t.Fatalf("row %s", a.String())
	}
	for _, sub := range []string{"outputs", "work", "tmp"} {
		if st, err := os.Stat(filepath.Join(wantPath, sub)); err != nil || !st.IsDir() {
			t.Fatalf("%s: %v", sub, err)
		}
	}
	// The same slug that day: -2.
	b, err := CreateSession(ctx, db, root, "", "fix-login-bug")
	if err != nil {
		t.Fatal(err)
	}
	if b.Val("path") != wantPath+"-2" || b.Val("name") != "fix-login-bug" {
		t.Fatalf("second row %s", b.String())
	}
	// No slug, no name: chat-<id prefix>, "Session".
	c, err := CreateSession(ctx, db, root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := c.Val("id").(string)
	if c.Val("path") != filepath.Join(root, day, "chat-"+id[:8]) || c.Val("name") != "Session" {
		t.Fatalf("third row %s", c.String())
	}
	if created, _ := c.Val("createdAt").(string); created == "" || created != c.Val("updatedAt") {
		t.Fatalf("timestamps %s", c.String())
	}
}

func TestCreateTemporary(t *testing.T) {
	db := sessionDB(t)
	data := t.TempDir()
	w, err := CreateTemporary(context.Background(), db, data)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := w.Val("id").(string)
	p := filepath.Join(data, "workspaces", "temp-"+id)
	if w.Val("path") != p || w.Val("name") != "Temp Workspace" || w.Val("isTemporary") != true ||
		w.Val("isSession") != false || w.Val("showInList") != false {
		t.Fatalf("row %s", w.String())
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		t.Fatal(err)
	}
}

func TestCreateSessionRoute(t *testing.T) {
	db := sessionDB(t)
	root := t.TempDir()
	svc := &Service{
		DB:          func() *sql.DB { return db },
		SessionRoot: func(context.Context, *sql.DB) (string, error) { return root, nil },
	}
	r := router.New("")
	svc.Register(r)

	o := routetest.Obj(t, r, http.MethodPost, "/api/workspaces/session", `{"name":"  Report Chat ","slug":"Report Chat!"}`, 201)
	day := time.Now().Format("2006-01-02")
	wantPath := filepath.Join(root, day, "report-chat")
	if o.Val("path") != wantPath || o.Val("name") != "Report Chat" || o.Val("isSession") != true || o.Val("showInList") != false {
		t.Fatalf("session route row = %s", o.String())
	}
	if st, err := os.Stat(filepath.Join(wantPath, "outputs")); err != nil || !st.IsDir() {
		t.Fatalf("outputs dir missing: %v", err)
	}
}
