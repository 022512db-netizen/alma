//go:build e2e

package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// fa3BigSheet is sheet1 of big.xlsx: a header and 2100 rows, row 2050
// (index 2049) with a cell long enough to wrap at any column width.
func fa3BigSheet() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><dimension ref="A1:C2101"/><sheetData>`)
	cell := func(r int, col, v string) string {
		return fmt.Sprintf(`<c r="%s%d" t="inlineStr"><is><t>%s</t></is></c>`, col, r, v)
	}
	b.WriteString(`<row r="1">` + cell(1, "A", "Item") + cell(1, "B", "Note") + cell(1, "C", "Owner") + `</row>`)
	for r := 2; r <= 2101; r++ {
		note := fmt.Sprintf("Row %d", r)
		if r == 2050 {
			note = strings.Repeat("A long note that wraps past the column width, ", 6) + "end."
		}
		b.WriteString(fmt.Sprintf(`<row r="%d">`, r) + cell(r, "A", fmt.Sprintf("Item %d", r)) + cell(r, "B", note) + cell(r, "C", "Ana") + `</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}

// fa3SeedBig writes big.xlsx into ws: ap_files.json's workbook with
// fa3BigSheet as its first sheet.
func fa3SeedBig(t *testing.T, ws string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/ap_files.json")
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]map[string]string
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	files := d["xlsx"]
	files["xl/worksheets/sheet1.xml"] = fa3BigSheet()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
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
	if err := os.WriteFile(filepath.Join(ws, "big.xlsx"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestE2EFa3Files: a zip's text file shows Shiki's <pre> block inset in
// the tint (light and dark), and an xlsx row past the first 2000 wraps.
func TestE2EFa3Files(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "fa3-" + artScheme(dark) + "-" + n }
			apSeedFiles(t, e.ws)
			fa3SeedBig(t, e.ws)
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			x, y := artRailButtonAt(0)
			tt.ClickAt(x, y)
			tt.Move(300, 500)
			e.idle(800 * time.Millisecond)
			e.wait(t, "tree", func() bool { return s.files.loaded && len(s.files.tree) > 0 })
			a.artLoadTree(s)
			e.wait(t, "seeded tree", func() bool {
				for _, n := range s.files.tree {
					if n.Name == "big.xlsx" {
						return true
					}
				}
				return false
			})
			ps := a.apS()
			view := func(file string, ready func(pv *apPrev) bool) {
				t.Helper()
				a.artLoadFile(s, file, false)
				e.wait(t, file, func() bool {
					pv := ps.pv
					return s.files.view.path == file && pv != nil && pv.path == file && ready(pv)
				})
				tt.Move(300, 500)
				e.idle(900 * time.Millisecond)
			}

			// The zip's text file: the tint, and Shiki's <pre> p-2 inside.
			view("archive.zip", func(pv *apPrev) bool { return pv.zip != nil || pv.err != "" })
			if err := tt.Click("notes.txt"); err != nil {
				t.Fatal(err)
			}
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("zip-file"))
			// A tint pixel with the <pre>'s 7 DIPs down-right of it.
			img := tt.Image()
			pal := theme.Light()
			if dark {
				pal = theme.Dark()
			}
			pre, tint := fa3ShikiBg(dark), fa3CodeBg(pal)
			sc := img.Bounds().Dx() / 1280
			found := false
			for yy := 100; yy < 700 && !found; yy++ {
				for xx := 700; xx < 1260 && !found; xx++ {
					if fa3Near(img.RGBAAt(xx*sc, yy*sc), tint) && fa3Near(img.RGBAAt((xx+7)*sc, (yy+7)*sc), pre) {
						found = true
						t.Logf("tint at %d,%d, the <pre> 6.5 in", xx, yy)
					}
				}
			}
			if !found && !fa3Near(color.RGBA{pre.R, pre.G, pre.B, 255}, tint) {
				t.Errorf("no <pre> block inset in the tint (pre %v, tint %v)", pre, tint)
			}

			// big.xlsx: row 2050 wraps.
			view("big.xlsx", func(pv *apPrev) bool { return pv.xl != nil || pv.err != "" })
			if ps.pv.err != "" {
				t.Fatalf("xlsx: %s", ps.pv.err)
			}
			sh := ps.pv.xl.sheets[0]
			g := sh.az
			if g == nil {
				t.Fatal("no sheet geometry")
			}
			for i := 0; i < 10; i++ { // rows measure as they show: aim again
				sh.scroll.Y = g.top(2047)
				e.idle(100 * time.Millisecond)
				tt.Frame()
			}
			e.idle(400 * time.Millisecond)
			shot(t, tt, name("xlsx-row2050"))
			if g.mrows <= 2050 {
				t.Fatalf("rows measured to %d, want past 2050", g.mrows)
			}
			// The narrow panel wraps "Item 2061" too: row 2050's long
			// note wraps further.
			if h, n := g.height(2049), g.height(2060); h <= n+apXlRowH {
				t.Errorf("row 2050 is %v tall, row 2061 %v: want 2050 wrapped further", h, n)
			}
		})
	}
}

func fa3Near(a color.RGBA, b ui.Color) bool {
	d := func(x, y uint8) bool { return int(x)-int(y) <= 2 && int(y)-int(x) <= 2 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B)
}

// TestE2EFa3Visual: the infographic's SVG export (now with its shadows)
// next to the native drawing for a Chromium raster compare, light and
// dark; Live Coding's strip blank when opened and the idle bars after a
// stop; the Files code view's language (no SVG highlighting).
func TestE2EFa3Visual(t *testing.T) {
	dir := os.Getenv("ALMA_E2E_SHOTS")
	d, _ := igParse(firstIg)
	for _, dark := range []bool{false, true} {
		scheme := artScheme(dark)
		svg := x1IgSVG(d, dark, 640, 360)
		if !strings.Contains(string(svg), "<text") {
			t.Fatalf("%s: no vector text", scheme)
		}
		if dir != "" {
			_ = os.WriteFile(filepath.Join(dir, "fa3-"+scheme+"-ig.svg"), svg, 0o644)
		}
		p := theme.Light()
		if dark {
			p = theme.Dark()
		}
		bg := p.Background
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Background(bg).AlignItems(ui.Center).Children(func() { igDraw(c, p, d) })
		}, 640, 360)
		tt.SetScale(2)
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(time.Second)
		shot(t, tt, "fa3-"+scheme+"-ig-native")
	}

	a := New()
	defer a.Close()
	tt := ui.NewTester(a.GwlView, 900, 700)
	tt.SetScale(2)
	s := a.gwlS()
	s.ensureEditor()
	for _, dark := range []bool{false, true} {
		scheme := artScheme(dark)
		tt.SetDark(dark)
		fa3LiveIdles.Delete(s)
		s.playing, s.ready, s.err = false, true, ""
		tt.Move(450, 300)
		tt.Frame()
		tt.Advance(600 * time.Millisecond)
		shot(t, tt, "fa3-"+scheme+"-live-open")
		if v, ok := fa3LiveIdles.Load(s); !ok || v.(*fa3LiveIdle).shown {
			t.Errorf("%s: idle bars on open", scheme)
		}
		s.playing = true
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		s.playing = false
		tt.Frame()
		tt.Advance(600 * time.Millisecond)
		shot(t, tt, "fa3-"+scheme+"-live-stopped")
		if v, ok := fa3LiveIdles.Load(s); !ok || !v.(*fa3LiveIdle).shown {
			t.Errorf("%s: no idle bars after a stop", scheme)
		}
	}

	for f, want := range map[string]bool{"icon.svg": false, "a.ts": true, "a.go": true, "notes.txt": false, "x.unknownext": false} {
		if got := fa3FileLang(f) != nil; got != want {
			t.Errorf("%s: highlighted %v, want %v", f, got, want)
		}
	}
}
