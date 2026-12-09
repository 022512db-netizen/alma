//go:build e2e

package app

// A file the agent names in code opens in the editor, at its line.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestE2EHdcFileLinks(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		t.Run(scheme, func(t *testing.T) {
			old, oldOpen := hdcIsFile, edOpenAt
			hdcIsFile = func(p string) bool { return strings.HasSuffix(p, "/Chat.test.tsx") }
			var opened []string
			edOpenAt = func(id, path string, line, col int) error {
				opened = append(opened, path)
				return nil
			}
			t.Cleanup(func() { hdcIsFile, edOpenAt = old, oldOpen })
			hdcLinkedMu.Lock()
			hdcLinked = map[string]hdcLinkedText{} // earlier tests saw this reply with no file there
			hdcLinkedMu.Unlock()
			e := hdcE2ESetup(t, dark)
			tt := e.tt
			e.cur = "p2"
			tt.Frame()
			e.until(t, "p2 transcript", func() bool { return tt.HasText("Chat.test.tsx") })
			shot(t, tt, "hdc-filelink-"+scheme)
			r := e.find(t, "Chat.test.tsx")
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.idle(300 * time.Millisecond)
			if len(opened) != 1 || opened[0] != "/Users/me/alma/Chat.test.tsx" {
				t.Fatalf("opened %q; want the file in the pane's folder", opened)
			}
			// Code that names no file here stays code.
			// Inline code is an object in the paragraph's text (U+FFFC).
			r = e.find(t, "Added \uFFFCisTurnTransition\uFFFC coverage in Chat.test.tsx. All 14 tests pass.")
			tt.ClickAt(r.X+90, r.Y+r.H/2) // on isTurnTransition
			e.idle(300 * time.Millisecond)
			if len(opened) != 1 {
				t.Fatalf("plain code opened %q", opened)
			}

			// Right-click: the editor, the file's own app, its folder, its
			// path (X: @Xezn_w), before the text's own items.
			od := edDetect
			edDetect = func() []edApp { return []edApp{edApps[1]} } // VS Code
			var revealed, appOpened, copied []string
			pm, pe, pa, pr, po, pc := ui.LinkMenu, ui.EditMenu, menusApp, fileReveal, fileOpenPath, brLinkCopy
			t.Cleanup(func() {
				edDetect = od
				ui.LinkMenu, ui.EditMenu, menusApp, fileReveal, fileOpenPath, brLinkCopy = pm, pe, pa, pr, po, pc
			})
			menusApp = e.a
			menusContextMenu() // SetupSystem's, which needs a running app
			fileReveal = func(p string) { revealed = append(revealed, p) }
			fileOpenPath = func(p string) error { appOpened = append(appOpened, p); return nil }
			brLinkCopy = func(p string) { copied = append(copied, p) }
			const want = "/Users/me/alma/Chat.test.tsx"
			rightClick := func() []string {
				r := e.find(t, "Chat.test.tsx")
				tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
				tt.Frame()
				return tt.Menu()
			}
			menu := rightClick()
			t.Logf("file link menu: %q", menu)
			head := []string{"Open in VS Code", "Open in default app", fileRevealLabel(), "-", "Copy path"}
			if len(menu) < len(head) || !slices.Equal(menu[:len(head)], head) {
				t.Fatalf("file link menu: %q; want it to start %q", menu, head)
			}
			shot(t, tt, "hdc-filelink-menu-"+scheme)
			for i, it := range []string{fileRevealLabel(), "Open in default app", "Copy path", "Open in VS Code"} {
				if i > 0 {
					rightClick()
				}
				if err := tt.ChooseMenuItem(it); err != nil {
					t.Fatal(err)
				}
				e.idle(200 * time.Millisecond)
			}
			if !slices.Equal(revealed, []string{want}) || !slices.Equal(appOpened, []string{want}) || !slices.Equal(copied, []string{want}) {
				t.Fatalf("revealed %q, opened in its app %q, copied %q; want %q each", revealed, appOpened, copied, want)
			}
			if len(opened) != 2 || opened[1] != want {
				t.Fatalf("Open in VS Code opened %q", opened)
			}
		})
	}
}
