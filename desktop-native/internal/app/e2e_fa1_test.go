//go:build e2e

package app

import (
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// fa1Setup is w8Setup's seed with a proxy that answers diff-stats for
// "Fix login bug" (+12/-3) and lets everything else through.
func fa1Setup(t *testing.T) *sbE2E {
	w := w8Setup(t) // the seed (its own proxy stays unused after this)
	x := w.sbE2E
	x.a.Close() // the seed's own App goes; this one talks through the stub
	fix := x.ids["Fix login bug"]
	// No tool-model notice over the composer's corner.
	x.req("PUT", "/api/settings", map[string]any{"toolModel": map[string]any{"model": "fake:fake-1"}})
	u, _ := url.Parse(x.base)
	rp := httputil.NewSingleHostReverseProxy(u)
	rp.FlushInterval = -1
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/diff-stats") {
			rw.Header().Set("Content-Type", "application/json")
			if strings.Contains(r.URL.Path, "/"+fix+"/") {
				_ = json.NewEncoder(rw).Encode(map[string]any{"additions": 12, "deletions": 3, "filesChanged": 2})
			} else {
				_ = json.NewEncoder(rw).Encode(map[string]any{"additions": 0, "deletions": 0, "filesChanged": 0})
			}
			return
		}
		rp.ServeHTTP(rw, r)
	}))
	t.Cleanup(srv.Close)
	x.p = &pump{ch: make(chan func(), 4096)}
	x.a = New()
	x.a.post = x.p.post
	x.tt = ui.NewTester(x.a.View, 1280, 820)
	x.tt.SetScale(2)
	x.a.Connect(srv.URL)
	t.Cleanup(x.a.Close)
	x.p.until(t, "connect + threads", 20*time.Second, x.tt, func() bool {
		return x.a.connected && x.a.threadsReady && x.a.settingsTree != nil
	})
	x.tt.SetFocused(true)
	x.wait(1500 * time.Millisecond)
	return x
}

func fa1Px(img *image.RGBA, x, y float32) (r, g, b int) {
	c := img.RGBAAt(int(x*2), int(y*2))
	return int(c.R), int(c.G), int(c.B)
}

func fa1PxDiff(a, b *image.RGBA) int {
	n := 0
	for i := 0; i+3 < len(a.Pix) && i+3 < len(b.Pix); i += 4 {
		if a.Pix[i] != b.Pix[i] || a.Pix[i+1] != b.Pix[i+1] || a.Pix[i+2] != b.Pix[i+2] {
			n++
		}
	}
	return n
}

func fa1Clone(img *image.RGBA) *image.RGBA {
	c := *img
	c.Pix = append([]uint8(nil), img.Pix...)
	return &c
}

// TestE2EFa1Chat: the dragged chip's copy is the inline chip it was, the
// new-chat drop cue is up on the first frame over the page, a folder
// dragged over the project list shows its dashed cue (and drops it on
// leave), the project row's +N/-N badge, and the composer's error submit.
func TestE2EFa1Chat(t *testing.T) {
	x := fa1Setup(t)
	a := x.a
	cur, groc := x.ids["Parser cleanup"], x.ids["Grocery list"]
	for _, scheme := range []string{"light", "dark"} {
		x.tt.SetDark(scheme == "dark")
		x.setMode("simple", nil)
		a.cvSplitSet(nil)
		x.w8Open(cur)

		// 1. The chip copy.
		if scheme == "light" {
			a.send("Compare with @[Grocery list](alma://thread/" + groc + ") please")
			x.sbmoUntil("the reply", func() bool {
				ts := a.states[cur]
				return !a.generating[cur] && ts != nil && ts.data != nil && len(ts.data.Messages) >= 2
			})
			x.wait(800 * time.Millisecond)
		}
		var chip ui.Rect
		for k, r := range a.srcS().rects {
			if strings.HasPrefix(k, "u:") && r.W > 0 && r.X > 300 {
				chip = r
			}
		}
		if chip.W == 0 {
			t.Errorf("%s: no chip in the user bubble", scheme)
		} else {
			fx, fy := chip.X+chip.W/2, chip.Y+chip.H/2
			tx, ty := x.w8FormCenter() // onto the composer: an @ mention, no split
			x.tt.Move(fx, fy)
			x.tt.Frame()
			x.tt.Press(fx, fy)
			x.step(16 * time.Millisecond)
			for i := 1; i <= 10; i++ {
				k := float32(i) / 10
				x.tt.Move(fx+(tx-fx)*k, fy+(ty-fy)*k)
				x.step(16 * time.Millisecond)
			}
			x.wait(250 * time.Millisecond)
			lk := fa1ChipDragLook()
			pal := a.srcS().pal
			if !lk.painted || pal == nil || lk.cur != pal.ChatUserFg {
				t.Errorf("%s: drag look = %+v, want the inline chip (ChatUserFg)", scheme, lk)
			}
			t.Logf("%s chip look: size=%.2f hov=%.2f", scheme, lk.size, lk.hov)
			x.shot(scheme + "-fa1-chip-ghost")
			x.tt.Release(tx, ty)
			x.tt.Frame()
			x.wait(400 * time.Millisecond)
			a.draft[cur] = ""
		}

		// 2. The composer's submit after a failed reply.
		ts := a.states[cur]
		ts.lastError = "Upstream returned 500"
		a.draft[cur] = "Try again" // a disabled button has no label to find
		x.wait(300 * time.Millisecond)
		// The submit disc sits in the form's bottom-right corner.
		redness := func() int {
			fr, img := a.w8().formR, x.tt.Image()
			best := -255
			for yy := fr.Y + fr.H - 44; yy < fr.Y+fr.H; yy++ {
				for xx := fr.X + fr.W - 44; xx < fr.X+fr.W; xx++ {
					r, g, _ := fa1Px(img, xx, yy)
					if r-g > best {
						best = r - g
					}
				}
			}
			return best
		}
		withErr := redness()
		x.shot(scheme + "-fa1-submit-error")
		ts.lastError = ""
		x.wait(300 * time.Millisecond)
		without := redness()
		t.Logf("%s submit corner redness: error %d, ready %d", scheme, withErr, without)
		// Send still sends after a failed reply, so it keeps its own look;
		// the error card above carries Retry.
		if withErr > without+20 {
			t.Errorf("%s: a failed reply turned Send red (%d vs %d)", scheme, withErr, without)
		}
		ts.lastError, a.draft[cur] = "", ""
		x.wait(200 * time.Millisecond)

		// 3. The new-chat page cue: on the first frame the pointer is over it.
		a.navigate("")
		x.tt.Move(700, 300)
		x.wait(600 * time.Millisecond)
		rx, ry := x.at("Reading notes")
		x.tt.Move(rx, ry)
		x.tt.Frame()
		x.tt.Press(rx, ry)
		x.step(16 * time.Millisecond)
		for i := 1; i <= 4; i++ { // still inside the sidebar: a drag, not over the page
			x.tt.Move(rx+float32(i)*8, ry)
			x.step(16 * time.Millisecond)
		}
		if a.w8().homeOver {
			t.Errorf("%s: home cue before the page", scheme)
		}
		cx, cy := x.w8FormCenter()
		x.tt.Move(cx, cy)
		x.tt.Frame()
		if !a.w8().homeOver {
			t.Errorf("%s: home cue not up on the first frame over the page", scheme)
		}
		x.wait(250 * time.Millisecond)
		fr := a.w8().formR
		img := x.tt.Image()
		br, bg, bb := fa1Px(img, fr.X+0.25, fr.Y+fr.H/2)
		pp := a.w8().pal.Primary
		t.Logf("%s home cue border px = %d,%d,%d (primary %v)", scheme, br, bg, bb, pp)
		x.shot(scheme + "-fa1-home-cue")
		x.tt.Release(40, 780) // back over the sidebar foot: no drop
		x.tt.Frame()
		x.wait(400 * time.Millisecond)
		a.draft[""] = ""

		// 4. Project mode: the diff badge and the folder cue.
		x.setMode("project", nil)
		x.w8Open(cur)
		x.wait(1200 * time.Millisecond)
		if _, ok := x.tt.Find("+12"); !ok {
			t.Errorf("%s: no +12 badge on Fix login bug", scheme)
		}
		if _, ok := x.tt.Find("-3"); !ok {
			t.Errorf("%s: no -3 badge", scheme)
		}
		x.shot(scheme + "-fa1-diff-badge")

		var lx, ly float32
		for _, r := range x.tt.FindAll("alma-app") {
			if r.X < 270 && r.H < 40 {
				lx, ly = r.X+r.W/2, r.Y+r.H/2
			}
		}
		x.tt.Move(700, 400)
		x.wait(300 * time.Millisecond)
		before := fa1Clone(x.tt.Image())
		x.tt.DragFiles(lx, ly+60)
		x.wait(300 * time.Millisecond)
		during := fa1Clone(x.tt.Image())
		x.shot(scheme + "-fa1-folder-cue")
		x.tt.LeaveFiles()
		x.tt.Move(700, 400)
		x.wait(400 * time.Millisecond)
		after := x.tt.Image()
		on, off := fa1PxDiff(before, during), fa1PxDiff(before, after)
		t.Logf("%s folder cue: %d px changed over, %d after leaving", scheme, on, off)
		if on < 800 {
			t.Errorf("%s: folder cue barely shows (%d px)", scheme, on)
		}
		if off > on/4 {
			t.Errorf("%s: folder cue stays after leaving (%d px)", scheme, off)
		}
		x.setMode("simple", nil)
	}
}
