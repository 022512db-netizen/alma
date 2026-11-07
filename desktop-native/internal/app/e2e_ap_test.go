//go:build e2e

package app

// The artifact panel (opened from a message's indicators), the Files tab's
// binary previews and "Add as reference", in the reference's order
// (ap-ref.mjs).

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// apSeedText is the assistant message whose fences become artifacts.
const apSeedText = "Here are the artifacts you asked for.\n\n" +
	"```artifact:html:Demo page\n<h1>Hello</h1>\n<p>A small <b>HTML</b> page.</p>\n```\n\n" +
	"```artifact:code:Utils\nexport const add = (a: number, b: number) => a + b;\n\nexport function sum(xs: number[]): number {\n    return xs.reduce(add, 0);\n}\n```\n\n" +
	"```artifact:svg:Logo\n<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 120 120\" width=\"120\" height=\"120\"><circle cx=\"60\" cy=\"60\" r=\"50\" fill=\"#3b82f6\"/><rect x=\"35\" y=\"35\" width=\"50\" height=\"50\" rx=\"8\" fill=\"#fff\"/></svg>\n```\n\n" +
	"```artifact:mermaid:Flow\ngraph TD\n    A[Start] --> B{Ready?}\n    B -->|Yes| C[Ship]\n    B -->|No| D[Fix]\n    D --> B\n```\n\n" +
	"```artifact:script:Hello script\nconsole.log('hello from bun');\n```\n"

// apSeedThread imports the thread ap-t with one exchange.
func apSeedThread(t *testing.T, base string) {
	t.Helper()
	at := "2026-10-30T10:00:00.000Z"
	data := map[string]any{"threads": []any{map[string]any{
		"id": "ap-t", "title": "Artifacts demo", "model": "fake:fake-1",
		"metadata":  map[string]any{"activePath": []string{"ap-u", "ap-a"}},
		"createdAt": at, "updatedAt": at,
		"messages": []any{
			map[string]any{"id": "ap-u", "role": "user", "parts": []any{map[string]any{"type": "text", "text": "Make me some artifacts"}},
				"_parentId": nil, "_depth": 0, "_metadata": map[string]any{}, "_createdAt": at},
			map[string]any{"id": "ap-a", "role": "assistant", "parts": []any{map[string]any{"type": "text", "text": apSeedText}},
				"_parentId": "ap-u", "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": "2026-10-30T10:00:05.000Z"},
		},
	}}}
	raw, _ := json.Marshal(data)
	if _, err := api.NewClient(base).ImportData(context.Background(), map[string]any{"version": 1, "data": json.RawMessage(raw)}); err != nil {
		t.Fatal(err)
	}
}

// apSeedFiles writes the previewable files (testdata/ap_files.json) into ws.
func apSeedFiles(t *testing.T, ws string) {
	t.Helper()
	b, err := os.ReadFile("testdata/ap_files.json")
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]map[string]string
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	pack := func(files map[string]string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		names := make([]string, 0, len(files))
		for n := range files {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			w, err := zw.Create(n)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(files[n]))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(ws, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("sheet.xlsx", pack(d["xlsx"]))
	write("slides.pptx", pack(d["pptx"]))
	write("brief.docx", pack(d["docx"]))
	write("archive.zip", pack(d["zip"]))
	for n, v := range d["raw"] {
		b, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			t.Fatal(err)
		}
		write(n, b)
	}
}

func TestE2EApPanel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "ap-" + artScheme(dark) + "-" + n }
			apSeedThread(t, e.base)
			a.openThread("ap-t")
			e.settle(t, "ap thread", func() bool {
				ts := a.states["ap-t"]
				return a.current == "ap-t" && ts != nil && ts.data != nil && len(ts.data.Messages) >= 2
			})
			tt.Move(640, 20)
			e.idle(800 * time.Millisecond)
			shot(t, tt, name("p0-thread"))

			s := a.apS()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("%s: %v", label, err)
				}
				tt.Move(640, 20)
			}
			open := func(title, state string) {
				t.Helper()
				if err := tt.Click(title); err != nil {
					t.Fatalf("indicator %q: %v", title, err)
				}
				tt.Move(640, 20)
				e.idle(900 * time.Millisecond)
				if !s.open {
					t.Fatalf("%s: the panel did not open", title)
				}
				shot(t, tt, name(state))
			}
			// The panel slides in: frames at the reference's times.
			if err := tt.Click("Utils"); err != nil {
				t.Fatal(err)
			}
			tt.Move(640, 20)
			for _, ms := range []int{50, 100, 150, 200} {
				e.idle(50 * time.Millisecond)
				shot(t, tt, name("p1-open-"+itoa(ms)))
			}
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("p1-code"))
			open("Logo", "p2-svg-code")
			click("Preview")
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("p2b-svg"))
			open("Flow", "p3-mermaid-code")
			click("Preview")
			e.wait(t, "mermaid layout", func() bool { return apMermaidCaches[s.active] != nil })
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("p3b-mermaid"))
			open("Hello script", "p4-script")
			open("Demo page", "p5-html-code")
			click("Preview")
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("p5b-html"))
			click("Fullscreen")
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("p6-fullscreen"))
			click("Exit fullscreen")
			e.idle(600 * time.Millisecond)
			if w := a.artPanelW(); w <= 0 {
				t.Fatalf("artPanelW = %v with the panel open", w)
			}
		})
	}
}

func TestE2EApFiles(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "ap-" + artScheme(dark) + "-" + n }
			apSeedFiles(t, e.ws)
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			x, y := artRailButtonAt(0)
			tt.ClickAt(x, y)
			tt.Move(300, 500)
			e.idle(800 * time.Millisecond)
			e.wait(t, "tree", func() bool { return s.files.loaded && len(s.files.tree) > 0 })
			a.artLoadTree(s) // the seeded files came after the first listing
			e.wait(t, "seeded tree", func() bool {
				for _, n := range s.files.tree {
					if n.Name == "sheet.xlsx" {
						return true
					}
				}
				return false
			})
			ps := a.apS()
			view := func(file, state string, ready func(pv *apPrev) bool) {
				t.Helper()
				a.artLoadFile(s, file, false)
				e.wait(t, file, func() bool {
					pv := ps.pv
					return s.files.view.path == file && pv != nil && pv.path == file && ready(pv)
				})
				tt.Move(300, 500)
				e.idle(900 * time.Millisecond)
				shot(t, tt, name(state))
			}
			view("sheet.xlsx", "f1-xlsx", func(pv *apPrev) bool { return pv.xl != nil || pv.err != "" })
			if ps.pv.err != "" {
				t.Fatalf("xlsx: %s", ps.pv.err)
			}
			if got := len(ps.pv.xl.sheets); got != 2 {
				t.Fatalf("xlsx: %d sheets", got)
			}
			if err := tt.Click("Notes"); err == nil {
				e.idle(400 * time.Millisecond)
				shot(t, tt, name("f1b-xlsx-sheet2"))
			}
			view("archive.zip", "f2-zip", func(pv *apPrev) bool { return pv.zip != nil || pv.err != "" })
			if err := tt.Click("data"); err != nil {
				t.Fatal(err)
			}
			e.idle(300 * time.Millisecond)
			shot(t, tt, name("f2a-zip-folder")) // folders start open: this folds data
			if err := tt.Click("data"); err != nil {
				t.Fatal(err)
			}
			e.idle(300 * time.Millisecond)
			if err := tt.Click("notes.txt"); err != nil {
				t.Fatal(err)
			} else {
				e.idle(600 * time.Millisecond)
				shot(t, tt, name("f2b-zip-file"))
			}
			view("slides.pptx", "f3-pptx", func(pv *apPrev) bool {
				return pv.err != "" || (pv.ppt != nil && !pv.loading && !pv.ppt.partial)
			})
			view("doc.pdf", "f4-pdf", func(pv *apPrev) bool { return true })
			view("brief.docx", "f5-docx", func(pv *apPrev) bool { return true })
			view("tone.wav", "f6-audio", func(pv *apPrev) bool { return true })

			// "Add as reference" from the tree's context menu.
			r, ok := tt.Find("README.md")
			if !ok {
				t.Fatal("no README.md row")
			}
			tt.RightClickAt(r.X+4, r.Y+r.H/2)
			e.idle(200 * time.Millisecond)
			menu := tt.Menu()
			if !apHas(menu, "Add as reference") {
				t.Fatalf("menu %q", menu)
			}
			if err := tt.ChooseMenuItem("Add as reference"); err != nil {
				t.Fatal(err)
			}
			e.wait(t, "scratch toast", func() bool {
				return len(a.toasts) > 0 && strings.Contains(a.toasts[0].action, "message")
			})
			tt.Move(300, 500)
			e.idle(500 * time.Millisecond)
			shot(t, tt, name("f7-scratch-toast"))
		})
	}
}

func apHas(xs []string, s string) bool {
	for _, x := range xs {
		if strings.Contains(x, s) {
			return true
		}
	}
	return false
}
