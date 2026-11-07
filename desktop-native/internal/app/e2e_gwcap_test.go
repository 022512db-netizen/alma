//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EGwCapture shoots the Capture Window dialog (WindowCaptureDialog):
// opened, redact mode with suggestions picked and an area drawn, the
// solid style with its colour popover, a preset and the transparent
// background, padding and shadow, privacy (the redacted grab), and zoom /
// pan, light and dark. The grab is the tester's own frame.
func TestE2EGwCapture(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ALMA_DATA_DIR", home+"/data")
	for _, title := range []string{"Quarterly revenue forecast", "Trip to Lisbon", "Refactor the auth middleware"} {
		b, _ := json.Marshal(map[string]any{"title": title})
		if resp, err := http.Post(base+"/api/threads", "application/json", bytes.NewReader(b)); err == nil {
			resp.Body.Close()
		}
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	// The grab: the tester's frame, taken on the test goroutine.
	gwcGrab = func(a *App, preferNative bool) ([]byte, bool, error) {
		ch := make(chan []byte, 1)
		p.post(func() {
			var buf bytes.Buffer
			_ = png.Encode(&buf, tt.Image())
			ch <- buf.Bytes()
		})
		select {
		case b := <-ch:
			return b, false, nil
		case <-time.After(8 * time.Second):
			return nil, false, errors.New("test grab timed out")
		}
	}
	gwcWindowState = func(*App) error { return nil }
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	tt.Advance(time.Second)

	st := a.gwc()
	// settle waits for the preview of the current state: preview results
	// arrive through the pump, which tt.Advance does not drain.
	settle := func() {
		p.until(t, "preview", 15*time.Second, tt, func() bool {
			if st.raw == nil {
				return false
			}
			key := gwcPrevKey{raw: st.raw.seq, snap: st.snap().id, wall: st.wallSeq, opts: st.opts}
			return !st.busy && st.prev != nil && st.prevKey == key
		})
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
	}
	open := func() {
		a.gwcOpen()
		p.until(t, "capture", 15*time.Second, tt, func() bool { return st.open && st.raw != nil && !st.capturing })
		settle()
		tt.Advance(200 * time.Millisecond)
	}
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Advance(500 * time.Millisecond)
		sh := func(name string) { shot(t, tt, "gwcap-"+scheme+"-"+name) }
		st.opts = gwcDefaults()
		gwcSavePrefs(st.opts)
		st.style, st.source, st.redactColor = "mosaic", "auto", gwcDefaultRedact
		time.Sleep(200 * time.Millisecond) // the async prefs write
		open()
		sh("1-open")
		if scheme == "light" { // a toast over the dialog (lz_gwcap.go)
			a.showSuccess("Copied to clipboard", "")
			tt.Frame()
			tt.Advance(600 * time.Millisecond)
			sh("1b-toast")
		}
		if len(st.raw.cands) == 0 {
			t.Errorf("%s: no detected areas", scheme)
		}
		// Redact: hover a suggestion, pick two, draw one.
		st.mode = "redact"
		tt.Frame()
		g := st.geo()
		if len(st.raw.cands) > 2 {
			f := st.toFrame(g, st.raw.cands[1].gwcRegion)
			tt.Move(st.frameX+f.X+f.W/2, st.frameY+f.Y+f.H/2)
			tt.Advance(300 * time.Millisecond)
			sh("2-redact-hover")
			tt.Advance(500 * time.Millisecond) // the region's title (lz_gwcap.go)
			sh("2b-redact-tip")
			tt.ClickAt(st.frameX+f.X+f.W/2, st.frameY+f.Y+f.H/2)
			f2 := st.toFrame(g, st.raw.cands[2].gwcRegion)
			tt.ClickAt(st.frameX+f2.X+f2.W/2, st.frameY+f2.Y+f2.H/2)
		}
		st.source = "draw"
		x0, y0 := st.frameX+st.frameW*0.55, st.frameY+st.frameH*0.35
		tt.Press(x0, y0)
		tt.Move(x0+60, y0+20)
		tt.Move(x0+120, y0+40)
		tt.Frame()
		sh("3-draft")
		tt.Release(x0+120, y0+40)
		st.source = "auto"
		settle()
		tt.Move(st.frameX+2, st.frameY+2)
		tt.Advance(300 * time.Millisecond)
		sh("4-redacted")
		if n := len(st.snap().custom) + len(st.snap().picked); n < 2 {
			t.Errorf("%s: %d redactions, want ≥ 2", scheme, n)
		}
		// Undo / redo by keyboard.
		before := st.idx
		tt.Key(ui.Cmd, ui.KeyZ)
		tt.Frame()
		if st.idx != before-1 {
			t.Errorf("%s: undo idx %d → %d", scheme, before, st.idx)
		}
		tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
		tt.Frame()
		if st.idx != before {
			t.Errorf("%s: redo idx %d", scheme, st.idx)
		}
		// The solid style and its colour popover.
		st.style = "solid"
		tt.Frame()
		if err := tt.Click("Bar color"); err != nil {
			st.redactPop.open = true
		}
		tt.Advance(400 * time.Millisecond)
		sh("5-solid-popover")
		tt.Key(0, ui.KeyEscape)
		tt.Move(st.frameX+st.frameW-4, st.frameY+st.frameH-4)
		tt.Advance(400 * time.Millisecond)
		if !st.open {
			t.Errorf("%s: Escape with a popover open closed the dialog", scheme)
			open()
		}
		// Backgrounds, padding, shadow.
		st.mode = "pan"
		st.setBg(gwcBackground{Kind: "preset", ID: "field-ember"})
		st.opts.Padding = 96
		gwcSavePrefs(st.opts)
		settle()
		sh("6-preset-pad96")
		st.setBg(gwcBackground{Kind: "transparent"})
		st.opts.Shadow = false
		gwcSavePrefs(st.opts)
		settle()
		sh("7-transparent-noshadow")
		st.lastSolid = "#7c3aed"
		st.setBg(gwcBackground{Kind: "solid", Color: "#7c3aed"})
		st.opts.Shadow = true
		st.opts.Padding = 48
		gwcSavePrefs(st.opts)
		st.solidPop.open = true
		settle()
		sh("8-solid-bg-popover")
		st.solidPop.open = false
		tt.Advance(400 * time.Millisecond)
		// Zoom and pan.
		a.gwcZoomBy(gwcZoomStep * gwcZoomStep)
		cx, cy := st.frameX+st.frameW/2, st.frameY+st.frameH/2
		tt.Press(cx, cy)
		tt.Move(cx-40, cy-30)
		tt.Move(cx-80, cy-60)
		tt.Release(cx-80, cy-60)
		tt.Move(st.frameX+st.frameW-4, st.frameY+st.frameH-4)
		tt.Advance(300 * time.Millisecond)
		sh("9-zoomed")
		// Privacy: the retake redacts the sidebar titles in the grab.
		r := true
		st.opts.Redact = true
		a.gwcRetake(&r)
		p.until(t, "retake", 15*time.Second, tt, func() bool { return !st.capturing && st.raw != nil })
		settle()
		a.gwcResetView()
		tt.Advance(300 * time.Millisecond)
		sh("10-privacy")
		a.gwcClose()
		tt.Advance(600 * time.Millisecond)
		sh("11-closed")
		if st.open {
			t.Errorf("%s: still open after close", scheme)
		}
	}
}
