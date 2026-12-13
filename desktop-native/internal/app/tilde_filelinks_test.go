package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// A path an agent names by the home folder opens, wherever the chat's
// workspace is: ~/…, Windows' ~\…, ~ itself, with a :line, a folder too
// (Finder / File Explorer), outside the workspace or in it. A click on
// one said "工作区里没有找到 …" (X: @Xezn_w).

func tildeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	old := hdcHomeDir
	hdcHomeDir = func() string { return home }
	t.Cleanup(func() { hdcHomeDir = old })
	return home
}

func TestTildeResolvePath(t *testing.T) {
	for in, want := range map[string]string{
		"~":              "/h",
		"~/":             "/h",
		"~/a/b.md":       "/h/a/b.md",
		`~\a\b.md`:       "/h/a/b.md",
		`~\Desktop\`:     "/h/Desktop",
		"~/a/b.md:12":    "/h/a/b.md:12",
		"~user/x":        "/w/~user/x", // another user's home is no ~ of ours
		"src/~/x.md":     "/w/src/~/x.md",
		"/abs/x.md":      "/abs/x.md",
		"./notes/~x.txt": "/w/notes/~x.txt",
	} {
		if got := hdcResolvePath(in, "/w", "/h"); got != want {
			t.Errorf("hdcResolvePath(%q) = %q, want %q", in, got, want)
		}
	}
	if runtime.GOOS == "windows" {
		for in, want := range map[string]string{
			"~":            `C:\Users\me`,
			"~/a/b.md":     `C:\Users\me\a\b.md`,
			`~\a\b.md`:     `C:\Users\me\a\b.md`,
			`~\Downloads\`: `C:\Users\me\Downloads`,
		} {
			if got := hdcResolvePath(in, `C:\w`, `C:\Users\me`); got != want {
				t.Errorf("windows hdcResolvePath(%q) = %q, want %q", in, got, want)
			}
		}
	}
	for in, want := range map[string]string{
		"～/a.md":   "~/a.md",
		`～\a.md`:   `~\a.md`,
		"～":        "~",
		"～x.md":    "～x.md",
		"a/～/b.md": "a/～/b.md",
	} {
		if got := fileLinkClean(in); got != want {
			t.Errorf("fileLinkClean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTildeFindAndFolder(t *testing.T) {
	home := tildeHome(t)
	notes := leadLinksWrite(t, filepath.Join(home, "notes", "plan.md"))
	dot := filepath.Join(home, ".claude") // a folder whose name reads as an extension
	if err := os.MkdirAll(dot, 0o755); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	for _, p := range []string{"~/notes/plan.md", `~\notes\plan.md`, "～/notes/plan.md"} {
		if abs, _ := fileLinkFind(p, []string{ws}, home); abs != notes {
			t.Errorf("fileLinkFind(%q) = %q, want %q", p, abs, notes)
		}
	}
	for p, want := range map[string]string{
		"~":                 home,
		"~/":                home,
		"~/notes":           filepath.Join(home, "notes"),
		"~/notes/":          filepath.Join(home, "notes"),
		`~\notes\`:          filepath.Join(home, "notes"),
		"~/.claude":         dot,
		filepath.Dir(notes): filepath.Dir(notes),
		"~/notes/plan.md":   "", // a file
		"~/gone":            "",
		"notes":             "", // relative: as before, no folder link
		"/":                 "", // a root: far more often a command than the folder
		"":                  "",
	} {
		if got := fileLinkFolder(p, home); got != want {
			t.Errorf("fileLinkFolder(%q) = %q, want %q", p, got, want)
		}
	}
	if runtime.GOOS == "windows" {
		if got := fileLinkFolder(`C:\`, home); got != "" {
			t.Errorf("a drive's root is a folder link: %q", got)
		}
	}
	if got := mxDirLinkCandidate(`~\notes`); got != filepath.Join(home, "notes") {
		t.Errorf("mxDirLinkCandidate(~\\notes) = %q", got)
	}
}

// Alma's own chat: the click opens a file by the home folder in the dock
// (as an absolute path does), a folder in Finder / File Explorer; a file
// of the workspace named by ~ opens as the workspace's.
func TestTildeAlmaChatOpen(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	home := tildeHome(t)
	notes := leadLinksWrite(t, filepath.Join(home, "notes", "plan.md"))
	ws := filepath.Join(home, "proj")
	inWs := leadLinksWrite(t, filepath.Join(ws, "src", "app.ts"))
	_ = inWs
	var opened string
	mxOpenDirHook = func(p string) { opened = p }
	t.Cleanup(func() { mxOpenDirHook = nil })

	a := New()
	s := a.artS()
	s.wsPath, s.wsID, s.threadID = ws, "ws1", "t1"

	for _, raw := range []string{"~/notes/plan.md", `~\notes\plan.md`, "~/notes/plan.md:3", "～/notes/plan.md", " ~/notes/plan.md "} {
		s.files.selected, opened = "", ""
		a.tsOpenFileRef(raw)
		if want := filepath.ToSlash(notes); s.files.selected != want {
			t.Errorf("%q opened %q (folder %q), want %q", raw, s.files.selected, opened, want)
		}
	}
	s.files.selected = ""
	a.tsOpenFileRef("~/proj/src/app.ts:4")
	if s.files.selected != "src/app.ts" {
		t.Errorf("~/proj/src/app.ts opened %q, want src/app.ts", s.files.selected)
	}
	// Relative paths resolve as before: in the workspace.
	s.files.selected = ""
	a.tsOpenFileRef("src/app.ts")
	if s.files.selected != "src/app.ts" {
		t.Errorf("src/app.ts opened %q", s.files.selected)
	}

	for raw, want := range map[string]string{
		"~":                          home,
		"~/notes":                    filepath.Join(home, "notes"),
		`~\notes\`:                   filepath.Join(home, "notes"),
		filepath.Join(home, "notes"): filepath.Join(home, "notes"),
	} {
		s.files.selected, opened = "", ""
		a.tsOpenFileRef(raw)
		if opened != want || s.files.selected != "" {
			t.Errorf("%q: folder opened %q, dock %q; want folder %q", raw, opened, s.files.selected, want)
		}
	}

	// A missing one goes to the dock by its full path, as an absolute
	// path does (the preview says it is not there).
	s.files.selected = ""
	a.tsOpenFileRef("~/gone.md")
	if want := filepath.ToSlash(filepath.Join(home, "gone.md")); s.files.selected != want {
		t.Errorf("~/gone.md opened %q, want %q", s.files.selected, want)
	}

	// No workspace: the file opens as an agent's chat opens it; a missing
	// one says so rather than nothing.
	s.wsID, s.wsPath = "", ""
	a.toasts = nil
	a.tsOpenFileRef("~/gone.md")
	if len(a.toasts) == 0 || !strings.Contains(a.toasts[0].title, "~/gone.md") {
		t.Errorf("missing ~/gone.md with no workspace: toasts %v", a.toasts)
	}

	// Copy path / Show in Finder: in full.
	s.wsPath, s.wsID = ws, "ws1"
	if p := a.tsFileRefAbs("~/notes/plan.md:2"); filepath.Clean(p) != notes {
		t.Errorf("tsFileRefAbs = %q, want %q", p, notes)
	}
	if p := a.tsFileRefAbs(`~\gone.md`); filepath.Clean(p) != filepath.Join(home, "gone.md") {
		t.Errorf("tsFileRefAbs(~\\gone.md) = %q", p)
	}
	// A folder's menu opens it.
	items, ok := a.tsFileRefMenu(tsFileRefScheme + "~/notes")
	if !ok || len(items) != 2 || items[0].Label != mxOpenDirLabel() {
		t.Fatalf("folder menu = %v %v", items, ok)
	}
}

// Which code spans of a reply are links: a ~ or absolute path that is
// here, file or folder, whatever its shape; a missing one with no
// extension, or a root, is not.
func TestTildeAlmaChatCodeLink(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	home := tildeHome(t)
	leadLinksWrite(t, filepath.Join(home, "bin", "tool"))
	leadLinksWrite(t, filepath.Join(home, "notes", "plan.md"))
	a := New()
	s := a.artS()
	s.wsPath, s.wsID = t.TempDir(), "ws1"
	var st msgUIState
	a.tsMdOptions(paletteLight, &st)
	for code, want := range map[string]bool{
		"~":               true,
		"~/notes":         true,
		`~\notes\`:        true,
		"~/bin/tool":      true, // no extension, but there
		"~/notes/plan.md": true,
		`~\notes\plan.md`: true,
		"~/notes/gone.md": true, // shape alone, as before
		"~/nowhere":       false,
		"/":               false,
		"notes":           false,
		"npm run build":   false,
	} {
		dest, title := st.prose.CodeLink(code)
		if got := dest != ""; got != want {
			t.Errorf("CodeLink(%q) = %q, link %v, want %v", code, dest, got, want)
		}
		if code == "~/notes" && title != mxOpenDirLabel() {
			t.Errorf("a folder's title = %q", title)
		}
	}
}

// An agent's (herdr) chat: ~\… and ~ are links too, a folder opens in
// Finder / File Explorer.
func TestTildeHerdrLinks(t *testing.T) {
	home := tildeHome(t)
	notes := leadLinksWrite(t, filepath.Join(home, "notes", "plan.md"))
	cwd := t.TempDir()
	in := "see `~\\notes\\plan.md:3`, `~/notes`, `~` and `~/nowhere`\nsaved to ~\\notes\\plan.md\n"
	out, _ := hdcLinkFilePathsIn(in, []string{cwd}, home)
	for _, want := range []string{
		"(<" + hdcFileScheme + "~%5Cnotes%5Cplan.md:3>)",
		"(<" + hdcFileScheme + "~%2Fnotes>)",
		"(<" + hdcFileScheme + "~>)",
		"](<" + hdcFileScheme + "~%5Cnotes%5Cplan.md>)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("linked reply lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "nowhere>") {
		t.Errorf("a missing folder became a link:\n%s", out)
	}
	abs, line, _, _ := hdcFileLinkPathIn(hdcFileScheme+"~%5Cnotes%5Cplan.md:3", []string{cwd}, home)
	if abs != notes || line != 3 {
		t.Errorf("~\\notes\\plan.md:3 = %q:%d, want %q:3", abs, line, notes)
	}
	if d := hdcFolderLinkPath(hdcFileScheme+"~%2Fnotes", home); d != filepath.Join(home, "notes") {
		t.Errorf("folder link = %q", d)
	}
	if d := hdcFolderLinkPath(hdcFileScheme+"~", home); d != home {
		t.Errorf("~ link = %q, want %q", d, home)
	}
}
