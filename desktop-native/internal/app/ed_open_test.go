package app

import (
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// edStubs makes edLookPath find the commands in cli and edIsFile the
// files in files.
func edStubs(t *testing.T, cli map[string]string, files ...string) {
	t.Helper()
	ol, of := edLookPath, edIsFile
	t.Cleanup(func() { edLookPath, edIsFile = ol, of })
	edLookPath = func(name string) (string, error) {
		if p, ok := cli[name]; ok {
			return p, nil
		}
		return "", errors.New("not found")
	}
	edIsFile = func(p string) bool { return slices.Contains(files, p) }
}

// A file link at a line opens without cmd.exe on Windows (X: @Xezn_w):
// the editor's own program with --goto, never `cmd /c start <url>`.
func TestEdAtCommand(t *testing.T) {
	const vsWin = `C:\Users\x\AppData\Local\Programs\Microsoft VS Code`
	const cursorWin = `C:\Users\x\AppData\Local\Programs\cursor`
	edStubs(t, map[string]string{
		"code":   vsWin + `\bin\code.cmd`,
		"cursor": cursorWin + `\resources\app\bin\cursor.cmd`,
		"zed":    `C:\Users\x\AppData\Local\Programs\Zed\bin\zed.exe`,
	}, vsWin+`\Code.exe`, cursorWin+`\Cursor.exe`)
	for _, c := range []struct {
		goos, id, path string
		line, col      int
		argv           []string
		url            string
	}{
		// macOS keeps the editor's URL, through open.
		{"darwin", "vscode", "/p/a.go", 42, 3, []string{"open", "vscode://file/p/a.go:42:3"}, ""},
		{"darwin", "zed", "/p/a.go", 42, 0, nil, ""},
		// Windows: Code.exe beside bin\code.cmd, Cursor.exe up from
		// resources\app\bin; Zed's program as it is.
		{"windows", "vscode", `C:\p\a.go`, 42, 3, []string{vsWin + `\Code.exe`, "--goto", `C:\p\a.go:42:3`}, ""},
		{"windows", "cursor", `C:\p\a.go`, 7, 0, []string{cursorWin + `\Cursor.exe`, "--goto", `C:\p\a.go:7`}, ""},
		{"windows", "zed", `C:\p\a.go`, 7, 0, []string{`C:\Users\x\AppData\Local\Programs\Zed\bin\zed.exe`, `C:\p\a.go:7`}, ""},
		// An editor whose program isn't found: its URL, by ShellExecute.
		{"windows", "windsurf", `C:\p\a.go`, 7, 0, nil, "windsurf://file/C:/p/a.go:7"},
		// Linux: the command, --goto.
		{"linux", "vscode", "/p/a.go", 9, 0, []string{vsWin + `\bin\code.cmd`, "--goto", "/p/a.go:9"}, ""},
		// No line, or the file manager: edOpen.
		{"windows", "vscode", `C:\p\a.go`, 0, 0, nil, ""},
		{"windows", edFiles, `C:\p\a.go`, 3, 0, nil, ""},
	} {
		argv, u := edAtCommand(c.goos, c.id, c.path, c.line, c.col)
		if !slices.Equal(argv, c.argv) || u != c.url {
			t.Errorf("%s %s %s:%d:%d = %q %q; want %q %q", c.goos, c.id, c.path, c.line, c.col, argv, u, c.argv, c.url)
		}
		for _, w := range argv {
			if strings.EqualFold(w, "cmd") || strings.EqualFold(w, "start") || strings.HasSuffix(strings.ToLower(w), "cmd.exe") {
				t.Errorf("%s %s runs through cmd: %q", c.goos, c.id, argv)
			}
		}
	}
}

// edProgram trades a Windows batch command for the editor's program, and
// keeps the command when no program is beside it.
func TestEdProgramWindows(t *testing.T) {
	const vs = `D:\Apps\VS Code`
	edStubs(t, map[string]string{"code": vs + `\bin\code.cmd`, "subl": `C:\Sublime\subl.exe`, "windsurf": `C:\W\bin\windsurf.cmd`}, vs+`\Code.exe`)
	for _, c := range []struct {
		goos string
		e    edApp
		want string
	}{
		{"windows", edApps[1], vs + `\Code.exe`},
		{"darwin", edApps[1], vs + `\bin\code.cmd`}, // only Windows has batch files
		{"windows", edApps[5], `C:\Sublime\subl.exe`},
		{"windows", edApps[3], `C:\W\bin\windsurf.cmd`}, // no Windsurf.exe found: the command, without a console (edNoConsole)
		{"windows", edApps[0], ""},                      // Cursor isn't here
		{"windows", edApps[6], ""},                      // Xcode has no command
	} {
		if got := edProgram(c.goos, c.e); got != c.want {
			t.Errorf("%s %s = %q; want %q", c.goos, c.e.id, got, c.want)
		}
	}
	for in, want := range map[string]string{`C:\a\b`: `C:\a`, `C:\a`: `C:\`, `C:\`: `C:\`, "/a/b": "/a", "/a": "/", "a": "a"} {
		if got := edWinDir(in); got != want {
			t.Errorf("edWinDir(%q) = %q; want %q", in, got, want)
		}
	}
}

// Which files a click leaves to their own app, and which it never runs.
func TestHdcOpensInApp(t *testing.T) {
	for p, want := range map[string]bool{
		"/p/report.docx": true, "/p/deck.pptx": true, "/p/sheet.xlsx": true, "/p/a.zip": true, "/p/v.mp4": true,
		"/p/data.csv": false, "/p/main.go": false, "/p/README": false, "/p/setup.exe": false,
	} {
		if got := hdcOpensInApp(p); got != want {
			t.Errorf("hdcOpensInApp(%s) = %v", p, got)
		}
	}
	for p, want := range map[string]bool{"/p/setup.exe": true, `C:\p\run.BAT`: true, "/p/a.dmg": true, "/p/a.go": false, "/p/a.docx": false} {
		if got := hdcRunsWhenOpened(p); got != want {
			t.Errorf("hdcRunsWhenOpened(%s) = %v", p, got)
		}
	}
}

// A right-click on a file link of an agent's chat is the file's menu, the
// path resolved in the pane, its actions on that path.
func TestHdcFileLinkMenu(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	dir := t.TempDir()
	src := filepath.Join(dir, "src", "main.go")
	doc := filepath.Join(dir, "report.docx")
	oi, od, oa, or, oc, om, oe := hdcIsFile, edDetect, edOpenAt, fileReveal, brLinkCopy, ui.LinkMenu, ui.EditMenu
	op, oapp := fileOpenPath, menusApp
	t.Cleanup(func() {
		hdcIsFile, edDetect, edOpenAt, fileReveal, brLinkCopy, ui.LinkMenu, ui.EditMenu = oi, od, oa, or, oc, om, oe
		fileOpenPath, menusApp, hdcTestSelect = op, oapp, nil
	})
	hdcIsFile = func(p string) bool { return p == src || p == doc }
	edDetect = func() []edApp { return []edApp{edApps[1]} } // VS Code
	var ran []string
	edOpenAt = func(id, path string, line, col int) error {
		ran = append(ran, id+" "+path+":"+itoa(line)+":"+itoa(col))
		return nil
	}
	fileReveal = func(p string) { ran = append(ran, "reveal "+p) }
	fileOpenPath = func(p string) error { ran = append(ran, "app "+p); return nil }
	brLinkCopy = func(p string) { ran = append(ran, "copy "+p) }
	sel := &hdcSel{HostID: "local", Pane: herdr.ChatPane{ID: "p1", Cwd: dir}}
	hdcTestSelect = func(*App) *hdcSel { return sel }
	ps := &hdcPaneSt{key: "local:p1", sel: sel}

	a, _ := liveApp()
	menusApp = a
	menusContextMenu()
	md := "See `src/main.go:12:4` and [the report](report.docx)." // hdcReplyLinked links the code
	tt := ui.NewTester(func(c *ui.Context) {
		p := a.palette(c)
		ui.Column(c).Padding(20).Children(func() { a.hdcAssistant(c, p, ps, "", md, false) })
	}, 700, 200)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	link := func(label string) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("no %q in %q", label, tt.Texts())
		}
		tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
	}
	link("src/main.go:12:4")
	want := []string{"Open in VS Code", "Open in default app", fileRevealLabel(), "-", "Copy path"}
	if got := tt.Menu(); len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("code file's menu: %q; want it to start %q", got, want)
	}
	if err := tt.ChooseMenuItem("Open in VS Code"); err != nil {
		t.Fatal(err)
	}
	link("src/main.go:12:4")
	_ = tt.ChooseMenuItem(fileRevealLabel())
	link("src/main.go:12:4")
	_ = tt.ChooseMenuItem("Copy path")
	// A document: its own app first, no editor.
	link("the report")
	want = []string{"Open in default app", fileRevealLabel(), "-", "Copy path"}
	if got := tt.Menu(); len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("document's menu: %q; want it to start %q", got, want)
	}
	_ = tt.ChooseMenuItem("Open in default app")
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	exp := []string{"vscode " + src + ":12:4", "reveal " + src, "copy " + src, "app " + doc}
	if !slices.Equal(ran, exp) {
		t.Fatalf("ran %q; want %q", ran, exp)
	}
	if runtime.GOOS == "windows" && !strings.Contains(src, `\`) {
		t.Fatalf("path not native: %q", src)
	}
}
