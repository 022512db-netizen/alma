//go:build e2e

package app

// w1's artifacts-dock gaps, in light and dark: the bounded PPTX fallback
// (title / subtitle order, styled runs, the slide's picture, the thumbnail
// label, the archive limit's message), the previews' "{failedLoad…}:
// {error}", the @ page's snippet rename / delete dialogs, and a terminal
// URL's hover underline and pointer.

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	w1E2ENsA = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"`
	w1E2ENsP = `xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	w1E2ENsR = `xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
)

// w1E2ESp is a p:sp with placeholder type ph ("" for none) and the given
// a:p elements.
func w1E2ESp(ph string, paras ...string) string {
	nv := `<p:nvSpPr><p:cNvPr id="1" name="s"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>`
	if ph != "" {
		nv = `<p:nvSpPr><p:cNvPr id="1" name="s"/><p:cNvSpPr/><p:nvPr><p:ph type="` + ph + `"/></p:nvPr></p:nvSpPr>`
	}
	return `<p:sp>` + nv + `<p:spPr/><p:txBody><a:bodyPr/>` + strings.Join(paras, "") + `</p:txBody></p:sp>`
}

// w1E2EDeck is a two-slide deck: slide 1 lists its body before its
// subtitle and title, mixes run styles, and carries a picture.
func w1E2EDeck(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			img.Set(x, y, color.RGBA{uint8(40 + x), uint8(90 + y), 200, 255})
		}
	}
	var pb bytes.Buffer
	if err := png.Encode(&pb, img); err != nil {
		t.Fatal(err)
	}
	body := w1E2ESp("",
		`<a:p><a:pPr><a:buChar char="•"/></a:pPr><a:r><a:rPr lang="en-US"/><a:t>Revenue grew </a:t></a:r><a:r><a:rPr b="1"/><a:t>32%</a:t></a:r><a:r><a:rPr i="1"/><a:t> year over year</a:t></a:r></a:p>`,
		`<a:p><a:pPr lvl="1"/><a:r><a:rPr sz="1200"/><a:t>Small print under the bullet</a:t></a:r></a:p>`)
	slide1 := `<?xml version="1.0" encoding="UTF-8"?><p:sld ` + w1E2ENsA + ` ` + w1E2ENsP + ` ` + w1E2ENsR + `><p:cSld><p:spTree>` +
		body +
		w1E2ESp("subTitle", `<a:p><a:r><a:t>Numbers and next steps</a:t></a:r></a:p>`) +
		w1E2ESp("title", `<a:p><a:r><a:t>Quarterly review</a:t></a:r></a:p>`) +
		`<p:pic><p:nvPicPr><p:cNvPr id="4" name="p"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="rId2"/></p:blipFill><p:spPr/></p:pic>` +
		`</p:spTree></p:cSld></p:sld>`
	rels := `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image1.png"/></Relationships>`
	slide2 := `<?xml version="1.0" encoding="UTF-8"?><p:sld ` + w1E2ENsA + ` ` + w1E2ENsP + `><p:cSld><p:spTree>` +
		w1E2ESp("ctrTitle", `<a:p><a:r><a:t>Next </a:t></a:r><a:r><a:rPr b="1"/><a:t>steps</a:t></a:r></a:p>`) +
		`</p:spTree></p:cSld></p:sld>`
	return w1E2EZip(t, map[string][]byte{
		"ppt/slides/slide1.xml":            []byte(slide1),
		"ppt/slides/_rels/slide1.xml.rels": []byte(rels),
		"ppt/slides/slide2.xml":            []byte(slide2),
		"ppt/media/image1.png":             pb.Bytes(),
	})
}

func w1E2EZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"ppt/slides/slide1.xml", "ppt/slides/_rels/slide1.xml.rels", "ppt/slides/slide2.xml", "ppt/media/image1.png", "ppt/media/big.bin"} {
		b, ok := files[n]
		if !ok {
			continue
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(b)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestE2EW1Artifacts(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "w1-" + artScheme(dark) + "-" + n }
			apSeedFiles(t, e.ws)
			apSeedThread(t, e.base)
			write := func(n string, b []byte) {
				if err := os.WriteFile(filepath.Join(e.ws, n), b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("w1deck.pptx", w1E2EDeck(t))
			write("w1big.pptx", w1E2EZip(t, map[string][]byte{
				"ppt/slides/slide1.xml": []byte(`<p:sld/>`),
				"ppt/media/big.bin":     make([]byte, 5<<20),
			}))
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			x, y := artRailButtonAt(0)
			tt.ClickAt(x, y)
			tt.Move(300, 500)
			e.idle(800 * time.Millisecond)
			e.wait(t, "tree", func() bool { return s.files.loaded && len(s.files.tree) > 0 })
			ps := a.apS()
			view := func(file string, ready func(pv *apPrev) bool) *apPrev {
				t.Helper()
				a.artLoadFile(s, file, false)
				e.wait(t, file, func() bool {
					pv := ps.pv
					return s.files.view.path == file && pv != nil && pv.path == file && ready(pv)
				})
				tt.Move(300, 500)
				e.idle(600 * time.Millisecond)
				return ps.pv
			}

			// The previews' error: "{failedLoad…}: {error}".
			pv := view("sheet.xlsx", func(pv *apPrev) bool { return pv.xl != nil || pv.err != "" })
			pv.xl, pv.err = nil, "zip: not a valid zip file"
			tt.Frame()
			e.idle(100 * time.Millisecond)
			if !tt.HasText("Failed to load spreadsheet: zip: not a valid zip file") {
				t.Fatalf("spreadsheet error: %q", tt.Texts())
			}
			shot(t, tt, name("e1-xlsx-error"))
			pv = view("archive.zip", func(pv *apPrev) bool { return pv.zip != nil || pv.err != "" })
			pv.zip, pv.err = nil, "unexpected EOF"
			tt.Frame()
			e.idle(100 * time.Millisecond)
			if !tt.HasText("Failed to load archive: unexpected EOF") {
				t.Fatalf("archive error: %q", tt.Texts())
			}

			// The lightweight PPTX fallback, as on a 422 (the headless
			// server has no renderer: it answers 500, so the test asks for
			// the fallback itself).
			ctx := context.Background()
			url := func(f string) string { return c1ArtBinaryURL(a.client, s.wsID, f) }
			if _, _, err := a.w1PptFallback(ctx, a.client, url("w1big.pptx")); err == nil ||
				err.Error() != "Presentation is too large for the lightweight preview (6 MB; limit 4 MB)" {
				t.Fatalf("big deck: %v", err)
			}
			slides, texts, err := a.w1PptFallback(ctx, a.client, url("w1deck.pptx"))
			if err != nil || len(slides) != 2 {
				t.Fatalf("deck: %v (%d slides)", err, len(slides))
			}
			if n := len(slides[0].images); n != 1 {
				t.Fatalf("slide 1 pictures: %d", n)
			}
			if r := slides[0].shapes[0].paras[0].runs; len(r) != 3 || !r[1].bold || !r[2].italic {
				t.Fatalf("slide 1 runs: %+v", r)
			}
			pv = view("w1deck.pptx", func(pv *apPrev) bool {
				return pv.err != "" || (pv.ppt != nil && !pv.loading && !pv.ppt.partial)
			})
			e.idle(600 * time.Millisecond)
			pv = ps.pv
			pv.err, pv.loading = "", false
			pv.ppt = &apPpt{zoom: 1, texts: texts, n: len(texts), w1: slides}
			tt.Frame()
			e.idle(400 * time.Millisecond)
			title, ok1 := tt.Find("Quarterly review")
			sub, ok2 := tt.Find("Numbers and next steps")
			if !ok1 || !ok2 || title.Y >= sub.Y {
				t.Fatalf("title %v %v, subtitle %v %v: %q", title, ok1, sub, ok2, tt.Texts())
			}
			if !tt.HasText("Next steps") { // slide 2's thumbnail: all its runs
				t.Fatalf("thumbnail label: %q", tt.Texts())
			}
			shot(t, tt, name("p1-pptx-fallback"))
			// the slide itself, readable: the explorer folded away
			a.artSetExplorerCollapsed(s, true)
			tt.Frame()
			e.idle(300 * time.Millisecond)
			tt.Frame()
			shot(t, tt, name("p1b-pptx-slide"))
			a.artSetExplorerCollapsed(s, false)
			tt.Frame()
			pv.ppt, pv.err = nil, "Presentation is too large for the lightweight preview (6 MB; limit 4 MB)"
			tt.Frame()
			e.idle(100 * time.Millisecond)
			shot(t, tt, name("p2-pptx-too-large"))

			// The @ page's snippet dialogs, on a real snippet.
			sn, err := a.client.MsgCreateSnippet(ctx, "ap-t", "ap-a", "Here are the artifacts you asked for.", "Launch notes")
			if err != nil {
				t.Fatal(err)
			}
			a.artMentionOpenEphemeral(&artMentionToken{URI: sn.URI, Label: sn.Title, Kind: "snippet"})
			st := &s.ment
			e.wait(t, "snippet resolved", func() bool { return st.resolved != nil && !st.loading })
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("m1-snippet"))
			// the header's pencil (an icon with only a tooltip)
			st.renaming, st.renameText, st.confirmDel = true, st.resolved.Title, false
			tt.Frame()
			tt.Move(300, 500)
			e.idle(500 * time.Millisecond)
			if !tt.HasText("Rename snippet") || !tt.HasText("This changes only the name, not the original text, source, or existing references.") {
				t.Fatalf("rename dialog: %q", tt.Texts())
			}
			shot(t, tt, name("m2-rename"))
			st.renameText = "Launch notes v2"
			tt.Frame()
			e.idle(50 * time.Millisecond)
			r, ok := tt.Find("Save")
			if !ok {
				t.Fatal("no Save")
			}
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.wait(t, "renamed", func() bool { return !st.renaming && st.resolved != nil && st.resolved.Title == "Launch notes v2" })
			e.idle(300 * time.Millisecond)
			if tt.HasText("Snippet name updated") { // the title says it (ux21)
				t.Fatalf("rename toast: %q", tt.Texts())
			}
			shot(t, tt, name("m3-renamed"))
			e.idle(5 * time.Second) // the toast goes
			// the header's trash icon
			st.confirmDel, st.renaming = true, false
			tt.Frame()
			tt.Move(300, 500)
			e.idle(500 * time.Millisecond)
			if !tt.HasText("Delete this snippet?") || !tt.HasText("“Launch notes v2” is removed for good; references to it in sent messages stop resolving.") {
				t.Fatalf("delete dialog: %q", tt.Texts())
			}
			shot(t, tt, name("m4-delete"))
			all := tt.FindAll("Delete")
			if len(all) == 0 {
				t.Fatal("no Delete action")
			}
			d := all[len(all)-1]
			tt.ClickAt(d.X+d.W/2, d.Y+d.H/2)
			e.wait(t, "deleted", func() bool { return !st.confirmDel && !st.busy })
			e.idle(300 * time.Millisecond)
			if !tt.HasText("Snippet deleted") {
				t.Fatalf("delete toast: %q", tt.Texts())
			}
			shot(t, tt, name("m5-deleted"))
			e.idle(5 * time.Second)

			// A terminal URL: underlined under the pointer, which turns into
			// a hand.
			a.artOpen(artTabTerminal)
			tt.Move(300, 500)
			artTermWait(t, e, "sessions loaded", func() bool { return !s.term.loading && s.term.threadID != "" })
			e.idle(1000 * time.Millisecond)
			tt.ClickAt(1070.5, 455.5) // Create Terminal
			tt.Move(300, 500)
			artTermWait(t, e, "session connected", func() bool {
				ss := s.term.activeSession()
				return ss != nil && ss.status == artTermConnected && strings.HasSuffix(strings.TrimRight(artTermScreen(ss), " \n"), "%")
			})
			ss := s.term.activeSession()
			tt.Frame()
			e.idle(1500 * time.Millisecond)
			tt.ClickAt(1000, 400)
			tt.Move(300, 500)
			tt.Type(artTermCmd1)
			tt.Key(0, ui.KeyEnter)
			artTermWait(t, e, "prompt set", func() bool { return strings.HasPrefix(artTermScreen(ss), "$ ") })
			tt.Type("echo 'docs: https://alma.now/w1-docs ok'")
			tt.Key(0, ui.KeyEnter)
			artTermWait(t, e, "url printed", func() bool { return strings.Contains(artTermScreen(ss), "\ndocs: https://alma.now/w1-docs ok") })
			e.idle(800 * time.Millisecond)
			row := -1
			for i, l := range strings.Split(artTermScreen(ss), "\n") {
				if strings.HasPrefix(l, "docs: ") {
					row = i
				}
			}
			cw, ch := s.term.metrics.cw, s.term.metrics.ch
			gx, gy := float32(864.3), float32(71.5)
			tt.Move(gx+cw*12.5, gy+float32(row)*ch+ch/2) // over the URL
			e.idle(300 * time.Millisecond)
			lk, ok := w1TermLinkOf(ss)
			if !ok || lk.url != "https://alma.now/w1-docs" || lk.c0 != 6 || lk.c1 != 30 {
				t.Fatalf("hovered link %+v %v (row %d)", lk, ok, row)
			}
			if tt.Cursor() != ui.CursorPointer {
				t.Fatalf("cursor over the link: %v", tt.Cursor())
			}
			shot(t, tt, name("t1-link-hover"))
			tt.Move(gx+cw*2.5, gy+float32(row)*ch+ch/2) // over "docs"
			e.idle(300 * time.Millisecond)
			if _, ok := w1TermLinkOf(ss); ok || tt.Cursor() == ui.CursorPointer {
				t.Fatal("the link outlived the pointer")
			}
		})
	}
}
