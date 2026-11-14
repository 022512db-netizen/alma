package iabstate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/store"
)

func rig(t *testing.T, settings string, goos string) (*router.Registry, string) {
	t.Helper()
	home := t.TempDir()
	var st *jsonx.Object
	if settings != "" {
		v, err := jsonx.Parse([]byte(settings))
		if err != nil {
			t.Fatal(err)
		}
		st, _ = jsonx.AsObject(v)
	}
	reg := router.New("")
	(&Service{Settings: func(context.Context) (*jsonx.Object, error) { return st, nil }, Home: home, GOOS: goos}).Register(reg)
	return reg, home
}

func mk(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func got(t *testing.T, reg *router.Registry, method, target, body string, status int) string {
	t.Helper()
	return jsonx.MarshalString(routetest.Want(t, reg, method, target, body, status))
}

func eq(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestEnvsAndPipFrame(t *testing.T) {
	reg, _ := rig(t, `{"browser":{"environments":[{"id":"work","name":"Work","color":"red"},{"id":"x","name":"work"}]}}`, "darwin")
	eq(t, got(t, reg, "GET", "/api/iab/envs", "", 200), `{"environments":[{"id":"default","name":"Default"},{"id":"work","name":"Work"}]}`)
	reg2, _ := rig(t, "", "darwin")
	eq(t, got(t, reg2, "GET", "/api/iab/envs", "", 200), `{"environments":[{"id":"default","name":"Default"}]}`)
	eq(t, got(t, reg, "GET", "/api/iab/pip/frame", "", 200), `{"success":false,"error":"No in-app browser is open. Open the artifact Preview panel first."}`)
	eq(t, got(t, reg, "GET", "/api/iab/pip/frame?workspace=w%201", "", 200), `{"success":false,"error":"No in-app browser bound for workspace w 1. Open the Preview panel first."}`)
	eq(t, got(t, reg, "GET", "/api/iab/pip/frame?workspace=a&workspace=b", "", 200), `{"success":false,"error":"No in-app browser bound for workspace a,b. Open the Preview panel first."}`)
	eq(t, got(t, reg, "GET", "/api/iab/pip/frame?workspace=", "", 200), `{"success":false,"error":"No in-app browser is open. Open the artifact Preview panel first."}`)
	if _, err := routetest.Do(t, reg, "GET", "/api/iab/pip/frame?workspace=%zz", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("bad escape: Node's", err)
	}
}

func TestProfiles(t *testing.T) {
	reg, home := rig(t, "", "darwin")
	eq(t, got(t, reg, "GET", "/api/iab/profiles", "", 200), `{"profiles":[]}`)
	chrome := filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	mk(t, filepath.Join(chrome, "Local State"), `{"profile":{"info_cache":{"Profile 3":{"name":"Work","gaia_name":"G","user_name":""},"Missing":{"name":"M"},"Default":{"name":""}}}}`)
	mk(t, filepath.Join(chrome, "Default", "Cookies"), "")
	mk(t, filepath.Join(chrome, "Profile 3", "Network", "Cookies"), "")
	mk(t, filepath.Join(chrome, "Profile 1", "Cookies"), "")
	mk(t, filepath.Join(chrome, "Profile x", "Cookies"), "")
	mk(t, filepath.Join(chrome, "Profile 2", "History"), "") // no cookies
	brave := filepath.Join(home, "Library", "Application Support", "BraveSoftware", "Brave-Browser")
	mk(t, filepath.Join(brave, "Local State"), "\uFEFF{}")
	mk(t, filepath.Join(brave, "Default", "Cookies"), "")
	row := func(src, app, root, dir, name, extra string) string {
		return `{"id":"` + src + `:` + dir + `","source":"` + src + `","appName":"` + app + `","profileName":"` + name + `","profileDirectoryName":"` + dir +
			`","profilePath":"` + esc(filepath.Join(root, dir)) + `","rootPath":"` + esc(root) + `","hasCookies":true` + extra + `}`
	}
	want := `{"profiles":[` + strings.Join([]string{
		row("chrome", "Google Chrome", chrome, "Profile 3", "Work", `,"gaiaName":"G"`),
		row("chrome", "Google Chrome", chrome, "Default", "Default", ""),
		row("chrome", "Google Chrome", chrome, "Profile 1", "Profile 1", ""),
		row("brave", "Brave", brave, "Default", "Default", ""),
	}, ",") + `]}`
	eq(t, got(t, reg, "GET", "/api/iab/profiles", "", 200), want)
	linux, _ := rig(t, "", "linux")
	eq(t, got(t, linux, "GET", "/api/iab/profiles", "", 200), `{"profiles":[]}`)
}

func TestHistory(t *testing.T) {
	reg, home := rig(t, "", "darwin")
	prof := filepath.Join(home, "p")
	h := func(body string) string { return got(t, reg, "POST", "/api/iab/history", body, 200) }
	eq(t, h(``), `{"success":false,"error":"Unknown browser source: undefined","entries":[]}`)
	eq(t, h(`{"source":["chrome","x"]}`), `{"success":false,"error":"Unknown browser source: chrome,x","entries":[]}`)
	eq(t, h(`{"source":"chrome","profilePath":""}`), `{"success":false,"error":"profilePath is required","entries":[]}`)
	eq(t, h(`{"source":"chrome","profilePath":"`+esc(prof)+`"}`), `{"success":false,"error":"This profile has no History database.","entries":[]}`)
	for _, b := range []string{`{"source":"chrome","profilePath":"rel"}`, `[1]`} {
		if _, err := routetest.Do(t, reg, "POST", "/api/iab/history", b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: Node's: %v", b, err)
		}
	}

	if err := os.MkdirAll(prof, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(prof, "History"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE urls (id INTEGER PRIMARY KEY, url TEXT, title TEXT, visit_count INTEGER, last_visit_time INTEGER);
		INSERT INTO urls (url, title, visit_count, last_visit_time) VALUES
		('https://a.example/', 'Alpha', 3, 13300000000000000),
		('https://b.example/', NULL, 1, 13200000000000000),
		('https://c.example/beta', '', 2, 0),
		('https://d.example/', 'Delta beta', 5, 11644473600000001)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	all := `{"success":true,"entries":[{"url":"https://a.example/","title":"Alpha","visitCount":3,"lastVisit":1655526400},` +
		`{"url":"https://b.example/","title":"","visitCount":1,"lastVisit":1555526400},` +
		`{"url":"https://d.example/","title":"Delta beta","visitCount":5},` +
		`{"url":"https://c.example/beta","title":"","visitCount":2}]}`
	eq(t, h(`{"source":"chrome","profilePath":"`+esc(prof)+`"}`), all)
	eq(t, h(`{"source":"chrome","profilePath":"`+esc(prof)+`","limit":null,"query":""}`), all)
	eq(t, h(`{"source":"chrome","profilePath":"`+esc(prof)+`","limit":-4}`), `{"success":true,"entries":[{"url":"https://a.example/","title":"Alpha","visitCount":3,"lastVisit":1655526400}]}`)
	eq(t, h(`{"source":"edge","profilePath":"`+esc(prof)+`","query":"BETA"}`), `{"success":true,"entries":[{"url":"https://d.example/","title":"Delta beta","visitCount":5},{"url":"https://c.example/beta","title":"","visitCount":2}]}`)
	for _, b := range []string{`{"source":"chrome","profilePath":"` + esc(prof) + `","limit":2.5}`, `{"source":"chrome","profilePath":"` + esc(prof) + `","limit":"3"}`} {
		if _, err := routetest.Do(t, reg, "POST", "/api/iab/history", b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: Node's: %v", b, err)
		}
	}

	// Not a database: SQLite's message.
	bad := filepath.Join(home, "bad")
	mk(t, filepath.Join(bad, "History"), "this is not sqlite at all, not even close......................................................")
	eq(t, h(`{"source":"chrome","profilePath":"`+esc(bad)+`"}`), `{"success":false,"error":"Failed to read history: file is not a database","entries":[]}`)
	noTable := filepath.Join(home, "empty")
	db2, err := store.Open(filepath.Join(noTable, "History"))
	if err == nil {
		_, err = db2.Exec(`CREATE TABLE other (x)`)
		db2.Close()
	}
	if err != nil {
		mk(t, filepath.Join(noTable, "History"), "")
	}
	eq(t, h(`{"source":"chrome","profilePath":"`+esc(noTable)+`"}`), `{"success":false,"error":"Failed to read history: no such table: urls","entries":[]}`)

	linux, _ := rig(t, "", "linux")
	eq(t, got(t, linux, "POST", "/api/iab/history", `{}`, 200), `{"success":false,"error":"Reading browser history is currently supported on macOS only.","entries":[]}`)
}

// esc is s as the inside of a JSON string, so a Windows path keeps its
// backslashes in a hand-written body.
func esc(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}
