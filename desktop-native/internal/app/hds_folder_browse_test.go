package app

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestHdsFolderBrowse: a remembered computer's folder is chosen as in a
// Mac's Open panel: click selects, double-click or cmd-down opens, cmd-up
// and the path bar go up, Enter chooses, New Folder makes one.
func TestHdsFolderBrowse(t *testing.T) {
	tree := map[string][]string{
		"/home/me":                 {"Documents", "projects", "zeta"},
		"/home/me/projects":        {"alma", "magpie"},
		"/home/me/projects/alma":   nil,
		"/home/me/projects/magpie": {"src"},
	}
	parent := func(p string) string {
		if i := strings.LastIndex(p, "/"); i > 0 {
			return p[:i]
		}
		return "/"
	}
	hdsListFoldersHook = func(dir string) (hdsFolderListing, error) {
		if dir == "" {
			dir = "/home/me"
		}
		return hdsFolderListing{Path: dir, Parent: parent(dir), Home: "/home/me", Dirs: tree[dir]}, nil
	}
	defer func() { hdsListFoldersHook = nil }()

	made := map[string]bool{}
	hdsMakeFolderHook = func(dir, name string) error {
		tree[dir] = append([]string{name}, tree[dir]...)
		made[dir+"/"+name] = true
		return nil
	}
	defer func() { hdsMakeFolderHook = nil }()

	var mu sync.Mutex
	var queued []func()
	a := &App{ctx: context.Background()}
	a.post = func(fn func()) { mu.Lock(); queued = append(queued, fn); mu.Unlock() }
	st := &herdr.Store{}
	chosen := ""
	choose := func() { chosen = a.hds.browse.chosen() }
	tt := ui.NewTester(func(c *ui.Context) { a.hdsBrowseBody(c, theme.Light(), st, choose) }, 480, 400)
	settle := func() {
		for i := 0; i < 50; i++ {
			tt.Frame()
			mu.Lock()
			q := queued
			queued = nil
			mu.Unlock()
			for _, fn := range q {
				fn()
			}
			if len(q) == 0 && !a.hds.browse.loading && !a.hds.browse.newBusy {
				tt.Frame()
				return
			}
		}
		t.Fatal("listing never came")
	}
	b := &a.hds.browse

	a.hdsOpenBrowse(st)
	settle()
	if b.path != "/home/me" || !tt.HasText("projects") {
		t.Fatalf("home not listed: %q %v", b.path, tt.Texts())
	}
	// One click selects, as in Finder; it doesn't open.
	if err := tt.Click("projects"); err != nil {
		t.Fatal(err)
	}
	settle()
	if b.path != "/home/me" || b.sel != "projects" {
		t.Fatalf("click: path %q sel %q", b.path, b.sel)
	}
	// Enter chooses the selected folder.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if chosen != "/home/me/projects" {
		t.Errorf("Enter chose %q", chosen)
	}
	// A double click opens it.
	_ = tt.Click("projects")
	_ = tt.Click("projects")
	settle()
	if b.path != "/home/me/projects" || !tt.HasText("magpie") || b.sel != "" {
		t.Fatalf("double click: %q sel %q %v", b.path, b.sel, tt.Texts())
	}
	// Search, down selects the match, cmd-down opens it.
	tt.Type("mag")
	tt.Frame()
	if tt.HasText("alma") {
		t.Errorf("search kept alma: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if b.sel != "magpie" {
		t.Fatalf("down selected %q", b.sel)
	}
	tt.Key(ui.Super, ui.KeyDown)
	settle()
	if b.path != "/home/me/projects/magpie" {
		t.Fatalf("cmd-down didn't open magpie: %q", b.path)
	}
	// cmd-up goes up with the folder left selected.
	tt.Key(ui.Super, ui.KeyUp)
	settle()
	if b.path != "/home/me/projects" || b.sel != "magpie" {
		t.Fatalf("cmd-up: %q sel %q", b.path, b.sel)
	}
	// The path bar's ~ goes home.
	if err := tt.Click("~"); err != nil {
		t.Fatal(err)
	}
	settle()
	if b.path != "/home/me" {
		t.Fatalf("~ crumb: %q", b.path)
	}
	// New Folder: a name row, Enter makes it and selects it.
	a.hdsStartNewFolder()
	tt.Frame()
	tt.Frame()
	if !b.naming || b.newName != "untitled folder" {
		t.Fatalf("new folder row: %v %q", b.naming, b.newName)
	}
	tt.Type("work")
	tt.Key(0, ui.KeyEnter)
	settle()
	if !made["/home/me/work"] || b.sel != "work" || b.naming {
		t.Fatalf("new folder: made %v sel %q naming %v", made, b.sel, b.naming)
	}

	// Typed folder: the browser starts there.
	a.hds.newWsFolder = "/home/me/projects/alma"
	a.hdsOpenBrowse(st)
	settle()
	if b.path != "/home/me/projects/alma" || !tt.HasText("No folders here") {
		t.Errorf("didn't start at the typed folder: %q %v", b.path, tt.Texts())
	}
}

func TestHdsJoin(t *testing.T) {
	for _, c := range [][3]string{{"/", "a", "/a"}, {"/home/me", "x", "/home/me/x"}, {`C:\Users\me`, "x", `C:\Users\me\x`}, {`C:\`, "x", `C:\x`}} {
		if got := hdsJoin(c[0], c[1]); got != c[2] {
			t.Errorf("hdsJoin(%q,%q)=%q want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestHdsCrumbs(t *testing.T) {
	got := func(cs []hdsCrumb) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.label+"="+c.path)
		}
		return strings.Join(out, " ")
	}
	for _, c := range [][3]string{
		{"/home/me/a/b", "/home/me", "~=/home/me a=/home/me/a b=/home/me/a/b"},
		{"/home/me", "/home/me", "~=/home/me"},
		{"/etc/x", "/home/me", "/=/ etc=/etc x=/etc/x"},
		{"/", "/home/me", "/=/"},
		{`C:\Users\me\src`, `C:\Users\me`, `~=C:\Users\me src=C:\Users\me\src`},
		{`D:\w`, `C:\Users\me`, `D:=D:\ w=D:\w`},
	} {
		if g := got(hdsCrumbs(c[0], c[1])); g != c[2] {
			t.Errorf("hdsCrumbs(%q) = %s, want %s", c[0], g, c[2])
		}
	}
}
