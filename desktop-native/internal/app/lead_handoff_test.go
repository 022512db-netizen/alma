package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// TestLeadHandoffRemoteDialog: with another computer chosen the folder is
// in view (not under Advanced) with Choose…, which lists that computer's
// folders in the dialog; Choose takes one, Escape goes back to the form
// (Discord: jym).
func TestLeadHandoffRemoteDialog(t *testing.T) {
	theme.RegisterFonts()
	i18n.SetLanguage("zh")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	st := &herdr.Store{}
	leadHandoffStoreHook = func(string) *herdr.Store { return st }
	hdsListFoldersHook = func(dir string) (hdsFolderListing, error) {
		return hdsFolderListing{Path: `C:\Users\joe`, Home: `C:\Users\joe`, Parent: `C:\Users`, Dirs: []string{"code", "Documents", "Downloads"}}, nil
	}
	t.Cleanup(func() { leadHandoffStoreHook, hdsListFoldersHook = nil, nil })

	a, _ := liveApp()
	var mu sync.Mutex
	var queued []func()
	a.post = func(fn func()) { mu.Lock(); queued = append(queued, fn); mu.Unlock() }
	cwd := "/Users/me/code/app"
	h := &a.leadHub().handoff
	*h = leadHandoff{open: true, from: "herdr:p1", agent: "codex", cwd: cwd, sourceCwd: cwd, targets: &api.LeadTargets{
		Agents:    []api.LeadTargetAgent{{ID: "alma", Installed: true}, {ID: "codex", Installed: true}, {ID: "claude", Installed: true}},
		Computers: []api.LeadTargetComputer{{ID: "pc1", Label: "Windows PC"}},
		Cwd:       &cwd,
	}}
	h.computer = "pc1"
	h.cwd = "~/code/app"
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.Dark()
		ui.Box(c).Fill().Background(p.Background).Children(func() { a.leadHandoffDialog(c, p) })
	}, 640, 600)
	tt.SetScale(2)
	tt.SetDark(true)
	settle := func() {
		for range 40 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			time.Sleep(5 * time.Millisecond)
			mu.Lock()
			q := queued
			queued = nil
			mu.Unlock()
			for _, fn := range q {
				fn()
			}
		}
	}
	shot := func(name string) {
		if dir := os.Getenv("ALMA_SHOT_DIR"); dir != "" {
			var b bytes.Buffer
			_ = png.Encode(&b, tt.Image())
			_ = os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644)
		}
	}
	settle()
	shot("handoff-remote.png")
	if !tt.HasText(i18n.T("lead.handoff.folder", "Folder")) || tt.HasText(i18n.T("lead.handoff.advanced", "Advanced")) {
		t.Fatalf("the folder should be in view, no Advanced: %q", tt.Texts())
	}
	if err := tt.Click(i18n.T("herdr.newWorkspace.browse", "Choose…")); err != nil {
		t.Fatal(err)
	}
	settle()
	shot("handoff-remote-browse.png")
	if !h.browsing || !tt.HasText("Documents") {
		t.Fatalf("the browser should list that computer's folders: %q", tt.Texts())
	}
	if err := tt.Click("code"); err != nil {
		t.Fatal(err)
	}
	settle()
	if err := tt.Click(i18n.T("herdr.newWorkspace.choose", "Choose")); err != nil {
		t.Fatal(err)
	}
	settle()
	if h.browsing || h.cwd != `C:\Users\joe\code` {
		t.Fatalf("chosen: browsing %v cwd %q", h.browsing, h.cwd)
	}
}

// TestLeadHandoffSameRemoteComputerDialog: handing off a chat on a paired
// computer (hq) auto-selects hq and pre-fills its folder in view; switching
// to This computer keeps the folder visible with ~/… and Choose…, and
// switching back restores hq's folder.
func TestLeadHandoffSameRemoteComputerDialog(t *testing.T) {
	theme.RegisterFonts()
	i18n.SetLanguage("en")
	st := &herdr.Store{}
	leadHandoffStoreHook = func(string) *herdr.Store { return st }
	t.Cleanup(func() { leadHandoffStoreHook = nil })

	a, _ := liveApp()
	hq := "0123456789abcdef"
	hqDir := "/Users/me/workspace/projects/alma"
	h := &a.leadHub().handoff
	*h = leadHandoff{open: true, from: "herdr:" + hq + "/w1:p2"}
	h.applyTargets(&api.LeadTargets{
		Agents: []api.LeadTargetAgent{
			{ID: "alma", Installed: true},
			{ID: "claude", Installed: true},
			{ID: "codex", Installed: true},
			{ID: "pi", Installed: true},
			{ID: "agy", Installed: true},
		},
		Computers:    []api.LeadTargetComputer{{ID: hq, Label: "hq"}},
		Computer:     &hq,
		Cwd:          &hqDir,
		DefaultAgent: "pi",
	}, "", "/Users/laptop")

	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.Dark()
		ui.Box(c).Fill().Background(p.Background).Children(func() { a.leadHandoffDialog(c, p) })
	}, 640, 600)
	tt.SetScale(2)
	tt.SetDark(true)
	settle := func() {
		for range 30 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	shot := func(name string) {
		if dir := os.Getenv("ALMA_SHOT_DIR"); dir != "" {
			var b bytes.Buffer
			_ = png.Encode(&b, tt.Image())
			_ = os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644)
		}
	}
	settle()
	shot("handoff-same-remote.png")
	if h.computer != hq || h.cwd != hqDir {
		t.Fatalf("initial state: computer=%q cwd=%q", h.computer, h.cwd)
	}
	if !tt.HasText("Folder") || !tt.HasText("Choose…") || tt.HasText("Advanced") {
		t.Fatalf("folder with Choose… should be visible on hq: %q", tt.Texts())
	}
	// Switching to This computer maps the folder to ~/… and keeps Folder + Choose… up front.
	if err := tt.Click("This computer"); err != nil {
		t.Fatal(err)
	}
	settle()
	shot("handoff-remote-to-local.png")
	if h.computer != "" || h.cwd != "~/workspace/projects/alma" {
		t.Fatalf("after clicking This computer: computer=%q cwd=%q", h.computer, h.cwd)
	}
	if !tt.HasText("Folder") || !tt.HasText("Choose…") || tt.HasText("Advanced") {
		t.Fatalf("switching away from hq should keep Folder up front: %q", tt.Texts())
	}
	// Switching back to hq restores hq's exact path.
	if err := tt.Click("hq"); err != nil {
		t.Fatal(err)
	}
	settle()
	if h.computer != hq || h.cwd != hqDir {
		t.Fatalf("after clicking hq back: computer=%q cwd=%q", h.computer, h.cwd)
	}
}
