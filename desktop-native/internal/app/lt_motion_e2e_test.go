//go:build e2e

package app

import (
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// ltMotionReply: three English paragraphs, translated by ltMotionZh, and
// one already in Chinese (ltMotionAlready), the target: never asked for.
const ltMotionReply = "I traced the flicker to the reset broadcast: the sidebar re-sorts the whole list on every finished turn, even a reset.\n\n" +
	"The reset broadcast now carries a reason, and the sidebar only re-sorts on a real turn transition, so the row stays where it was.\n\n" +
	"All 48 tests pass now, and the row no longer jumps when a thread finishes streaming.\n\n" +
	ltMotionAlready + "\n"

const ltMotionAlready = "这一段本来就是中文，不需要翻译，也不该闪。"

var ltMotionZh = map[string]string{
	"I traced the flicker to the reset broadcast: the sidebar re-sorts the whole list on every finished turn, even a reset.":            "我把闪烁追到了重置广播：每次回合结束，哪怕只是重置，侧边栏都会把整个列表重新排序。",
	"The reset broadcast now carries a reason, and the sidebar only re-sorts on a real turn transition, so the row stays where it was.": "重置广播现在带上了原因，侧边栏只在真正的回合切换时才重新排序，所以这一行会停在原处。",
	"All 48 tests pass now, and the row no longer jumps when a thread finishes streaming.":                                              "48 个测试现在全部通过，线程结束流式输出时这一行也不再跳动。",
}

// TestLiveTranslateShimmerE2E: a fake /api/translate/live holds its answer.
// While it does, the paragraphs being translated rest dimmed under a moving
// band (shots lt-shimmer-<mode>-a/-b, 400ms apart: the band moved); the
// answer fades the translation in over 220ms (lt-arriving-<mode>: half
// faded) and leaves it at full (lt-arrived-<mode>). The paragraph already in
// Chinese is never asked for and stays still at full all along.
func TestLiveTranslateShimmerE2E(t *testing.T) {
	for _, mode := range []string{ltBilingual, ltTranslation} {
		t.Run(mode, func(t *testing.T) { ltMotionE2E(t, mode) })
	}
}

func ltMotionE2E(t *testing.T, mode string) {
	gate := make(chan struct{})
	asked := make(chan int, 8)
	tr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/translate/live" {
			http.NotFound(w, r)
			return
		}
		var body struct{ Segments []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, s := range body.Segments {
			if s == ltMotionAlready {
				t.Errorf("asked to translate %q, already in the target", s)
			}
		}
		asked <- len(body.Segments)
		<-gate
		out := api.LiveTranslation{Model: "fake"}
		for _, s := range body.Segments {
			z, ok := ltMotionZh[s]
			if !ok {
				out.Translations = append(out.Translations, nil)
				continue
			}
			out.Translations = append(out.Translations, &z)
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(tr.Close)
	t.Cleanup(func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
	})

	user := map[string]any{"id": "lm-u1", "kind": "user", "text": "Why does the sidebar flicker when a thread finishes?", "time": "2026-11-30T10:00:00Z"}
	reply := map[string]any{"id": "lm-a1", "kind": "assistant", "text": ltMotionReply, "time": "2026-11-30T10:00:09Z"}
	hdcE2EFixture = func(fx *hdcFixture) {
		b, _ := json.Marshal(map[string]any{"page": map[string]any{"start": 0, "end": 2, "items": []any{user, reply}}})
		fx.Chats["p1"] = b
	}
	t.Cleanup(func() { hdcE2EFixture = nil })

	e := hdcE2ESetup(t, false)
	tt := e.tt
	a := e.a
	hdcTestSelect(a).Pane.AgentStatus = "done"
	e.until(t, "the reply", func() bool { return tt.HasText("All 48 tests pass now") })
	a.client = api.NewClient(tr.URL)
	a.ltSetMode(mode)
	tt.Move(640, 5)

	// Asked, and held: the originals dim in and the band sweeps them.
	e.until(t, "the request", func() bool {
		select {
		case n := <-asked:
			if n != 3 {
				t.Fatalf("asked for %d blocks, want 3", n)
			}
			return true
		default:
			return false
		}
	})
	if len(a.lt().pending) != 3 {
		t.Fatalf("pending %d, want 3", len(a.lt().pending))
	}
	if !a.lt().skip[ltMotionAlready] {
		t.Fatal("the Chinese paragraph is not marked skip")
	}
	para, ok := ltFindPart(tt, "All 48 tests pass now")
	if !ok {
		t.Fatal("the original is not shown while it is translated")
	}
	zhPara, ok := tt.Find(ltMotionAlready)
	if !ok {
		t.Fatal("the Chinese paragraph is not shown")
	}
	zhLeast, zhMost := ltInk(tt.Image(), zhPara), 0.0
	shot(t, tt, "lt-shimmer-"+mode+"-a")
	// The least ink on the line over a sweep (2s): the band off it, the
	// dim alone. The ink moves as the band does.
	full, most := ltInk(tt.Image(), para), 0.0
	for range 14 { // 2.1s; the band is off the line for about 290ms of each 2s
		e.idle(150 * time.Millisecond)
		k := ltInk(tt.Image(), para)
		if k > most {
			shot(t, tt, "lt-shimmer-"+mode+"-band") // the band on the line
		}
		full, most = min(full, k), max(most, k)
		z := ltInk(tt.Image(), zhPara)
		zhLeast, zhMost = min(zhLeast, z), max(zhMost, z)
	}
	if !(zhLeast > zhMost*.98) {
		t.Fatalf("the paragraph already in Chinese moved %.0f..%.0f: it shimmers", zhLeast, zhMost)
	}
	if !(full < most*.9) {
		t.Fatalf("the line's ink stayed %.0f..%.0f over a sweep: no band", full, most)
	}
	shot(t, tt, "lt-shimmer-"+mode+"-b")

	close(gate)
	deadline := time.Now().Add(10 * time.Second)
	for len(a.lt().got) < 3 {
		if time.Now().After(deadline) {
			t.Fatal("the translations never came")
		}
		time.Sleep(5 * time.Millisecond)
		e.idle(0)
	}
	e.idle(80 * time.Millisecond) // a third of the way into the fade
	shot(t, tt, "lt-arriving-"+mode)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "lt-arrived-"+mode)
	if mode == ltTranslation {
		if tt.HasText("All 48 tests pass now") {
			t.Fatal("translation mode still shows the English paragraph")
		}
	} else {
		now, ok := ltFindPart(tt, "All 48 tests pass now")
		if !ok {
			t.Fatal("bilingual mode lost the original")
		}
		after := ltInk(tt.Image(), now)
		if !(full < after*.8) {
			t.Fatalf("the original while translated has ink %.0f, at rest %.0f: not dimmed", full, after)
		}
		t.Logf("original's ink while translated %.0f, after %.0f (%.0f%%)", full, after, 100*full/after)
	}
	if r, ok := tt.Find(ltMotionAlready); !ok {
		t.Fatal("the Chinese paragraph is gone")
	} else if z := ltInk(tt.Image(), r); !(z > zhMost*.98 && z < zhMost*1.02) {
		t.Fatalf("the Chinese paragraph's ink %.0f after, %.0f while the others were translated", z, zhMost)
	} else {
		t.Logf("the paragraph already in Chinese: ink %.0f..%.0f while the others shimmered, %.0f after", zhLeast, zhMost, z)
	}
	if !tt.HasText("48 个测试现在全部通过") {
		t.Fatalf("no translation; texts: %s", strings.Join(tt.Texts(), " | "))
	}
}

// ltInk sums how dark the pixels of r (DIPs, the tester at scale 2) are
// against white: how much text shows there.
func ltInk(img image.Image, r ui.Rect) float64 {
	x0, y0, w, h := r.X, r.Y, r.W, r.H
	var sum float64
	for y := int(y0 * 2); y < int((y0+h)*2); y++ {
		for x := int(x0 * 2); x < int((x0+w)*2); x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			sum += 3 - float64(cr+cg+cb)/0xffff
		}
	}
	return sum
}

// ltFindPart is Find for the text containing s.
func ltFindPart(tt *ui.Tester, s string) (ui.Rect, bool) {
	for _, x := range tt.Texts() {
		if strings.Contains(x, s) {
			return tt.Find(x)
		}
	}
	return ui.Rect{}, false
}
