//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// bzTestPic is a w x h gradient for the PiP frame and the blurred menu.
func bzTestPic(t *testing.T, w, h int) ui.ImageSource {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 200, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	src, err := ui.DecodeImage(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// TestE2EBzBrowser shoots the browser panel states bz_*.go add: the
// pinned tab's unpin button, the content-sized tab menu and its submenu
// entering and leaving, the guest context menu, the selection strip, the
// translating pill, the blurred image menu and the PiP panel (its frame
// and its completion effect).
func TestE2EBzBrowser(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			t.Setenv("ALMA_DATA_DIR", t.TempDir()) // pip-stack-state.json
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(s string) string { return "bz-" + artScheme(dark) + "-" + s }
			e.wait(t, "dock ready", a.artReady)
			a.artSetTab(artTabPreview)
			a.artSetOpen(true)
			e.idle(1000 * time.Millisecond)

			s := a.artS()
			b := a.bpS()
			z := a.bzS()
			w := a.bpWorkspace(s.wsID)
			a.bpSaveEnvs([]bpEnv{{ID: "env-work", Name: "Work", Color: bpEnvColors[1]}})
			t1 := a.bpOpenURL(w, "https://example.com/", "user")
			t1.title = "Example Domain"
			t2 := a.bpOpenURL(w, "https://github.com/yetone/alma", "user")
			t2.title = "GitHub - alma"
			a.bpSetPinned(w, s.wsID, t1, true)
			w.active = t2.id
			e.idle(1000 * time.Millisecond)
			shot(t, tt, name("z1-tabs"))

			// The tab menu, then its submenu frame by frame in and out.
			b.menu = &bpMenu{tabID: t2.id, x: 900, y: 120}
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("z2-tabmenu"))
			b.menu.sub = true
			tt.Frame()
			tt.Advance(50 * time.Millisecond)
			shot(t, tt, name("z3-sub-in-50"))
			e.idle(400 * time.Millisecond)
			shot(t, tt, name("z3-submenu"))
			b.menu.sub = false
			tt.Frame()
			tt.Advance(50 * time.Millisecond)
			shot(t, tt, name("z3b-sub-out-50"))
			if !z.subPres.leaving {
				t.Fatal("the submenu did not play its exit")
			}
			e.idle(400 * time.Millisecond)
			if z.subPres.leaving {
				t.Fatal("the submenu's exit did not end")
			}
			b.menu = nil
			e.idle(500 * time.Millisecond)

			// The guest page's context menu (selection + image + link page).
			a.bzOpenGuestMenu(t2, 1000, 300, "some selected words", "https://example.com/a.png", "")
			e.idle(600 * time.Millisecond)
			if !z.menu.open {
				t.Fatal("the guest menu did not open")
			}
			shot(t, tt, name("z4-guest-menu"))
			z.menu.close()
			e.idle(500 * time.Millisecond)

			// The selection quick-ask strip.
			sel := &bzGuestSel{Text: "Hello world, this is a selection"}
			sel.Rect.X, sel.Rect.Y, sel.Rect.Width, sel.Rect.Height = 40, 120, 220, 18
			sel.Viewport.Width, sel.Viewport.Height = z.page.W, z.page.H
			z.sel, z.selTab = sel, t2.id
			e.idle(600 * time.Millisecond)
			if z.page.W <= 0 || !z.stripWas {
				t.Fatalf("the selection strip did not show (page %v)", z.page)
			}
			shot(t, tt, name("z5-strip"))
			z.sel = nil

			// The translating pill.
			z.translating, z.trTab, z.trX, z.trY = true, t2.id, 60, 160
			e.idle(600 * time.Millisecond)
			shot(t, tt, name("z6-translating"))
			z.translating = false
			e.idle(400 * time.Millisecond)

			// The blurred image menu (Prompt Apps result images) over a picture.
			p := paletteLight
			if dark {
				p = paletteDark
			}
			pic := bzTestPic(t, 480, 320)
			var m bzMenu
			m.show(bzMenuBlur, 120, 90, ui.Rect{}, []bzMenuItem{
				{icon: bzICopy, label: "Copy Image"},
				{icon: bzIExternalLink, label: "Open in Preview"},
				{icon: bzISave, label: "Save Image"},
			})
			mt := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Fill().Background(p.Background).Children(func() {
					ui.Image(c, pic).Absolute().Left(20).Top(20).Size(440, 300).Fit(ui.Cover).Radius(12)
				})
				m.draw(c, p, "bz-pa-menu")
			}, 480, 340)
			for i := 0; i < 20; i++ {
				mt.Advance(16 * time.Millisecond)
			}
			shot(t, mt, name("z7-pa-menu"))

			// PiP: the remembered size (clamped to the minimum), the frame
			// top-centre, and the completion effect.
			raw, _ := json.Marshal(bzPipSaved{Width: 300, Height: 100})
			if err := os.WriteFile(bzPipStatePath(), raw, 0o644); err != nil {
				t.Fatal(err)
			}
			if pw, ph, ok := bzPipLoadSize(); !ok || pw != 300 || ph != 100 {
				t.Fatalf("saved size not read: %v %v %v", pw, ph, ok)
			}
			if pw, ph := bzPipSize(); pw != 300 || ph != bzPipMinH {
				t.Fatalf("PiP size %v x %v, want 300 x %d", pw, ph, bzPipMinH)
			}
			ps := &b.pip
			id := "browser:" + t2.id
			ps.items = []bpPipItem{{id: id, kind: "browser", label: t2.title, ws: w, tab: t2}}
			ps.active = id
			ps.frame = bzTestPic(t, 640, 400)
			cur := [2]float64{0.5, 0.4}
			ps.cursor = &cur
			pt := ui.NewTester(a.bpPipView, 380, 300)
			for i := 0; i < 20; i++ {
				pt.Advance(16 * time.Millisecond)
			}
			shot(t, pt, name("z8-pip"))
			a.bzPipComplete(id)
			pt.Frame()
			pt.Advance(190 * time.Millisecond)
			shot(t, pt, name("z8b-pip-done-190"))
			e.wait(t, "the completed item to leave", func() bool { return len(ps.items) == 0 })
			if a.bzPipCompleting(id) {
				t.Fatal("the item is still completing")
			}
		})
	}
}
