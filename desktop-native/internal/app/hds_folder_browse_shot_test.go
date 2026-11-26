package app

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestHdsFolderBrowseShot renders the dialog on a remote computer, before
// and while browsing, into $HDS_SHOTS (skipped without it).
func TestHdsFolderBrowseShot(t *testing.T) {
	dir := os.Getenv("HDS_SHOTS")
	if dir == "" {
		t.Skip("HDS_SHOTS unset")
	}
	hdsListFoldersHook = func(string) (hdsFolderListing, error) {
		return hdsFolderListing{Path: "/Users/me/workspace/projects", Parent: "/Users/me/workspace", Home: "/Users/me",
			Dirs: []string{"alma", "alma-releases", "avante.nvim", "Eragon_s", "magpie", "mygo", "notes", "relay", "website"}}, nil
	}
	defer func() { hdsListFoldersHook = nil }()
	a := &App{ctx: context.Background()}
	st := &herdr.Store{}
	sel := hdsSel{Store: st, Host: &herdr.Host{ID: "h1", Label: "mac1", Remote: true}}
	a.hdsOpenNewWorkspace(sel)
	for _, dark := range []bool{false, true} {
		p := theme.Light()
		name := "light"
		if dark {
			p, name = theme.Dark(), "dark"
		}
		a.hds.browse.open = false
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).FillWidth().FillHeight().Background(p.Background)
			a.hdsNewWorkspaceDialog(c, p, sel)
		}, 640, 600)
		for i := 0; i < 30; i++ {
			tt.Frame()
		}
		save := func(n string) {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			_ = os.WriteFile(dir+"/"+name+"-"+n+".png", buf.Bytes(), 0o644)
		}
		save("form")
		if err := tt.Click("Choose…"); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 30; i++ {
			tt.Frame()
		}
		tt.Key(0, ui.KeyDown)
		tt.Key(0, ui.KeyDown)
		for i := 0; i < 5; i++ {
			tt.Frame()
		}
		save("browse")
		a.hdsStartNewFolder()
		for i := 0; i < 5; i++ {
			tt.Frame()
		}
		save("newfolder")
		tt.Key(0, ui.KeyEscape)
		for i := 0; i < 5; i++ {
			tt.Frame()
		}
		if err := tt.Click("Choose"); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 30; i++ {
			tt.Frame()
		}
		save("picked")
		if a.hds.newWsFolder != "/Users/me/workspace/projects/alma-releases" {
			t.Errorf("folder %q", a.hds.newWsFolder)
		}
	}
}

// TestHdsFolderBrowseWindowsShot renders the browser on a Windows computer:
// home with This PC first in the path bar, then the drives (up from C:\).
func TestHdsFolderBrowseWindowsShot(t *testing.T) {
	dir := os.Getenv("HDS_SHOTS")
	if dir == "" {
		t.Skip("HDS_SHOTS unset")
	}
	hdsListFoldersHook = func(p string) (hdsFolderListing, error) {
		if p == `C:\` {
			return hdsFolderListing{Path: `C:\`, Home: `C:\Users\me`, Dirs: []string{"Program Files", "Users", "Windows"}, Drives: []string{`C:\`, `D:\`}}, nil
		}
		return hdsFolderListing{Path: `C:\Users\me\source`, Parent: `C:\Users\me`, Home: `C:\Users\me`,
			Dirs: []string{"alma", "herdr", "notes"}, Drives: []string{`C:\`, `D:\`}}, nil
	}
	defer func() { hdsListFoldersHook = nil }()
	a := &App{ctx: context.Background()}
	st := &herdr.Store{}
	sel := hdsSel{Store: st, Host: &herdr.Host{ID: "h1", Label: "windows-pc", Remote: true}}
	for _, dark := range []bool{false, true} {
		p, name := theme.Light(), "light"
		if dark {
			p, name = theme.Dark(), "dark"
		}
		a.hdsOpenNewWorkspace(sel)
		a.hds.browse.open, a.hds.newWsFolder = false, ""
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).FillWidth().FillHeight().Background(p.Background)
			a.hdsNewWorkspaceDialog(c, p, sel)
		}, 640, 600)
		frames := func() {
			for i := 0; i < 30; i++ {
				tt.Frame()
			}
		}
		save := func(n string) {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			_ = os.WriteFile(dir+"/"+name+"-"+n+".png", buf.Bytes(), 0o644)
		}
		frames()
		if err := tt.Click("Choose…"); err != nil {
			t.Fatal(err)
		}
		frames()
		save("win-home")
		a.hdsBrowseTo(st, `C:\`, "")
		frames()
		tt.Key(ui.Super, ui.KeyUp)
		frames()
		save("win-drives")
		if !a.hds.browse.atDrives {
			t.Fatalf("not at the drives: %q", a.hds.browse.path)
		}
	}
}
