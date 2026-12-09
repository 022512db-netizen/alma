//go:build e2e

package app

// Inline code naming a file (ts_fileref.go, CodeLink in mygo's markdown).
// $S/tsref/ts-ref.mjs shoots the Electron side (ts-fileref-*).

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

const tsFileRefText = "I updated `src/main.ts` and the notes in `notes.txt`.\n\n" +
	"Run `npm install` first, then read `missing.md` and `README.md:3`."

func TestE2ETsFileRef(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			id := "ts-fileref-" + artScheme(dark)
			th := msgToolsThread(id, "What changed?", []map[string]any{{"type": "text", "state": "done", "text": tsFileRefText}})
			th["workspaceId"] = s.wsID
			raw, _ := json.Marshal(map[string]any{"threads": []any{th}})
			if _, err := api.NewClient(e.base).ImportData(context.Background(), map[string]any{"version": 1, "data": json.RawMessage(raw)}); err != nil {
				t.Fatal(err)
			}
			a.fetchThreads()
			a.openThread(id)
			e.settle(t, "thread", func() bool {
				ts := a.states[id]
				return a.current == id && ts != nil && ts.data != nil && len(ts.data.Messages) == 2 && tt.HasText("notes.txt") && a.artReady()
			})
			tt.Move(640, 20)
			e.idle(600 * time.Millisecond)
			shot(t, tt, "ts-fileref-"+artScheme(dark)+"-rest")

			// Links: the paths; plain code: npm install.
			for _, name := range []string{"src/main.ts", "notes.txt", "missing.md", "README.md:3"} {
				if !tsIsLink(tt, name) {
					t.Errorf("%s: not a link", name)
				}
			}
			if tsIsLink(tt, "npm install") {
				t.Errorf("npm install: a link")
			}

			r, ok := tt.Find("notes.txt")
			if !ok {
				t.Fatal("notes.txt not found")
			}
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			e.idle(300 * time.Millisecond)
			shot(t, tt, "ts-fileref-"+artScheme(dark)+"-hover")

			// A bare name opens the one file it ends: docs/notes.txt.
			if err := tt.Click("notes.txt"); err != nil {
				t.Fatal(err)
			}
			e.idle(300 * time.Millisecond)
			e.wait(t, "notes.txt open", func() bool {
				return s.open && s.files.view.path == "docs/notes.txt" && s.files.view.content != nil
			})
			tt.Move(640, 20)
			e.idle(800 * time.Millisecond)
			shot(t, tt, "ts-fileref-"+artScheme(dark)+"-opened")

			// path:line opens the path.
			if err := tt.Click("README.md:3"); err != nil {
				t.Fatal(err)
			}
			e.wait(t, "README.md open", func() bool { return s.files.view.path == "README.md" })

			// One not in the workspace says so.
			if err := tt.Click("missing.md"); err != nil {
				t.Fatal(err)
			}
			e.wait(t, "not-found toast", func() bool { return tt.HasText("missing.md is not in this workspace") })

			// A right-click on one is the file's menu, not the message's
			// Reply/Copy (Discord: Sloan): Show in Finder reveals the
			// workspace's file the name resolves to.
			var revealed []string
			pm, pe, pa := ui.LinkMenu, ui.EditMenu, menusApp
			t.Cleanup(func() { ui.LinkMenu, ui.EditMenu, menusApp, tsFileRefRevealHook = pm, pe, pa, nil })
			menusApp = a
			menusContextMenu() // SetupSystem's, which needs a running app
			tsFileRefRevealHook = func(p string) { revealed = append(revealed, p) }
			if err := tt.RightClick("notes.txt"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			menu := tt.Menu()
			if len(menu) < 4 || menu[0] != "Preview in sidebar" || menu[1] != "Open in default app" || menu[3] != "Copy path" {
				t.Fatalf("file reference menu: %q", menu)
			}
			for _, it := range menu {
				if it == "Reply" {
					t.Fatalf("the message's Reply in the file reference's menu: %q", menu)
				}
			}
			t.Logf("file reference menu: %q", menu)
			if err := tt.ChooseMenuItem(menu[2]); err != nil {
				t.Fatal(err)
			}
			e.wait(t, "revealed", func() bool { return len(revealed) == 1 })
			if want := rcJoin(s.wsPath, "docs/notes.txt"); revealed[0] != want {
				t.Fatalf("revealed %q, want %q", revealed[0], want)
			}
			// Open in default app hands the same file to its own app.
			var opened []string
			tsFileRefOpenHook = func(p string) { opened = append(opened, p) }
			t.Cleanup(func() { tsFileRefOpenHook = nil })
			_ = tt.RightClick("notes.txt")
			tt.Frame()
			if err := tt.ChooseMenuItem("Open in default app"); err != nil {
				t.Fatal(err)
			}
			e.wait(t, "opened", func() bool { return len(opened) == 1 })
			if opened[0] != revealed[0] {
				t.Fatalf("opened %q, want %q", opened[0], revealed[0])
			}
		})
	}
}

// tsIsLink reports whether the text label is a link: the pointer over
// it is a hand.
func tsIsLink(tt *ui.Tester, label string) bool {
	r, ok := tt.Find(label)
	if !ok {
		return false
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	return tt.Cursor() == ui.CursorPointer
}
