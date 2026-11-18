package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// Ctrl+Tab and Ctrl+Shift+Tab leave the terminal for the thread switcher;
// plain Tab and Shift+Tab still reach the shell.
func TestTermCtrlTabSwitchesThreads(t *testing.T) {
	vt := newVT(80, 24)
	for _, tc := range []struct {
		mods ui.Modifiers
		want string
	}{
		{0, "\t"},
		{ui.Shift, "\x1b[Z"},
		{ui.Ctrl, ""},
		{ui.Ctrl | ui.Shift, ""},
	} {
		seq, _ := artTermKey(vt, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyTab, Mods: tc.mods})
		if seq != tc.want {
			t.Errorf("Tab mods %v = %q, want %q", tc.mods, seq, tc.want)
		}
	}
}

func TestOpenExternalWebOnlyWeb(t *testing.T) {
	for u, want := range map[string]bool{
		"https://example.com/login": true,
		"http://localhost:8080/cb":  true,
		"file:///etc/passwd":        false,
		"vscode://open?x=1":         false,
		"javascript:alert(1)":       false,
		"https:/nohost":             false,
		"":                          false,
	} {
		if got := webURL(u); got != want {
			t.Errorf("webURL(%q) = %v, want %v", u, got, want)
		}
	}
}

// Several images of one message open in the lightbox together, on the
// one clicked.
func TestImageSetOfMessage(t *testing.T) {
	m := &api.Message{ID: "m1"}
	m.Message.Parts = []api.Part{
		{Type: "text", Text: "hi"},
		{Type: "file", MediaType: "image/png", URL: "https://x/a.png"},
		{Type: "file", MediaType: "image/png", URL: "https://x/b.png"},
	}
	set := msgFileImgSet(nil, m, 2)
	if len(set.imgs) != 2 || set.idx != 1 || set.imgs[1].URL != "https://x/b.png" {
		t.Fatalf("set = %+v", set)
	}
	m.Message.Parts = m.Message.Parts[:2]
	if set := msgFileImgSet(nil, m, 1); set.imgs != nil {
		t.Fatalf("a lone image has a set: %+v", set)
	}
	if set := msgImgSetOf([]string{"a", "b", "c"}, 2, "t"); len(set.imgs) != 3 || set.idx != 2 {
		t.Fatalf("msgImgSetOf = %+v", set)
	}
}

func TestArtAbsPathSeparator(t *testing.T) {
	for _, tc := range [][3]string{
		{`C:\work\app`, "src/main.go", `C:\work\app\src\main.go`},
		{`C:\work\app\`, "a.txt", `C:\work\app\a.txt`},
		{"/Users/me/app/", "src/main.go", "/Users/me/app/src/main.go"},
		{"/home/me/app", "x", "/home/me/app/x"},
	} {
		if got := artAbsPath(tc[0], tc[1]); got != tc[2] {
			t.Errorf("artAbsPath(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

// A title that arrives while the rename input is open survives an
// untouched Enter; an edit still wins.
func TestRenameKeepsArrivedTitle(t *testing.T) {
	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1200, 800)
	a.renaming, a.renameText = "t1", "Hello"
	tt.Frame()
	if a.sb.renameFor != "t1" {
		t.Fatalf("rename input not shown: renameFor=%q", a.sb.renameFor)
	}
	a.threads[0].Title = "Generated title"
	a.sbCommitRename("t1", "Generated title")
	if got := a.threads[0].Title; got != "Generated title" {
		t.Fatalf("untouched rename wrote %q over the new title", got)
	}
	a.renaming, a.renameText = "t1", "Generated title"
	tt.Frame()
	a.renameText = "Mine"
	a.sbCommitRename("t1", "Generated title")
	if got := a.threads[0].Title; got != "Mine" {
		t.Fatalf("edited rename = %q, want Mine", got)
	}
}
