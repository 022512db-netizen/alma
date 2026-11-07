//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// z5SlowLLM streams z5SlowWords one word every 120ms, so a turn runs for
// seconds of wall time.
const z5SlowWords = 30

func z5SlowLLM(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"fake-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Deck edit"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		chunk := func(delta, finish string) {
			d, _ := json.Marshal(delta)
			fin := "null"
			if finish != "" {
				fin = `"` + finish + `"`
			}
			fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":%s}]}\n\n", d, fin)
			fl.Flush()
		}
		for i := 0; i < z5SlowWords; i++ {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(120 * time.Millisecond):
			}
			chunk(fmt.Sprintf("w%d ", i), "")
		}
		chunk("the-end", "")
		chunk("", "stop")
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String() + "/v1"
}

// z5SlidePNG is a rendered 13.333x7.5in slide at 100px/in: a white page
// with the title's box filled in.
func z5SlidePNG(t *testing.T, fill color.RGBA) ui.ImageSource {
	img := image.NewRGBA(image.Rect(0, 0, 1333, 750))
	for y := 0; y < 750; y++ {
		for x := 0; x < 1333; x++ {
			c := color.RGBA{0xfa, 0xfa, 0xf7, 0xff}
			if x >= 80 && x < 1230 && y >= 80 && y < 240 {
				c = fill
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	src, err := ui.DecodeImage(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// TestE2EZ5PptRendered: design mode over RENDERED slide pages (the
// server's LibreOffice pages; the headless server has no renderer, so the
// test hands the preview the pages a render would). A pick is sent to the
// thread and answered by a real, slow stream; while it streams, Escape
// leaves design mode and never stops the run (origin has no Escape-stop),
// and a second Escape, with design mode off, leaves the run alone too.
func TestE2EZ5PptRendered(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	slow, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": z5SlowLLM(t),
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	req, _ := http.NewRequest(http.MethodPut, e.base+"/api/providers/fake", bytes.NewReader(slow))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
	apSeedFiles(t, e.ws)
	c1E2ESeedPresentation(t, e.ws)
	s := a.artS()
	e.wait(t, "workspace bound", func() bool { return a.artReady() })

	out, _ := json.Marshal(map[string]any{"presentation_id": "c1-deck", "output_path": "slides.pptx", "revision": 3, "slide_id": "s-1", "slide_count": 2})
	c1E2EAssistant(e, "z5-p", api.Part{Type: "tool-PresentationUpsertSlide", ToolCallID: "p1", State: "output-available",
		Input: json.RawMessage(`{}`), Output: out})
	e.idle(100 * time.Millisecond)
	if !s.open || s.files.view.path != "slides.pptx" {
		t.Fatalf("dock: open %v path %q", s.open, s.files.view.path)
	}
	ps := a.apS()
	pages := []ui.ImageSource{z5SlidePNG(t, color.RGBA{0x33, 0x66, 0xff, 0xff}), z5SlidePNG(t, color.RGBA{0x22, 0xaa, 0x66, 0xff})}
	settled := func() bool {
		pv := ps.pv
		return pv != nil && pv.path == "slides.pptx" && !pv.loading && (pv.err != "" || pv.ppt != nil)
	}
	for try := 0; ; try++ {
		e.wait(t, "deck", settled)
		pv := ps.pv
		if pv.ppt != nil && len(pv.ppt.slides) == 2 && pv.ppt.slides[0] == pages[0] {
			break
		}
		if try > 10 {
			t.Fatalf("deck never settled: %+v", pv)
		}
		pv.err, pv.loading = "", false
		pv.ppt = &apPpt{zoom: 1, slides: append([]ui.ImageSource{}, pages...), n: 2}
		tt.Frame()
		e.idle(300 * time.Millisecond)
	}
	st := a.c1ArtPpt()
	e.wait(t, "model", func() bool { return st.model != nil && !st.refreshing })
	e.idle(600 * time.Millisecond)
	if st.model.ID != "c1-deck" || len(st.model.Slides) != 2 {
		t.Fatalf("model %+v", st.model)
	}
	shot(t, tt, "light-z5-ppt-rendered")

	if err := tt.Click("Freeform select"); err != nil {
		t.Fatal(err)
	}
	e.idle(300 * time.Millisecond)
	if !st.design {
		t.Fatal("design mode did not turn on")
	}
	ov, ok := tt.Find("Editable elements and regions on slide 1")
	if !ok {
		t.Fatal("no design overlay over the rendered page")
	}
	// The title sits at (0.8..12.3, 0.8..2.4)in of 13.333x7.5.
	tx, ty := ov.X+ov.W*float32(6.55/13.333), ov.Y+ov.H*float32(1.6/7.5)
	tt.Move(tx, ty)
	e.idle(200 * time.Millisecond)
	shot(t, tt, "light-z5-ppt-rendered-hover")
	tt.ClickAt(tx, ty)
	e.idle(300 * time.Millisecond)
	if st.sel != "title" {
		t.Fatalf("picked %q", st.sel)
	}
	if pp := ps.pv.ppt; pp == nil || pp.slides[0] != pages[0] {
		t.Fatal("the pick dropped the rendered pages")
	}
	shot(t, tt, "light-z5-ppt-rendered-picked")

	tt.Type("Make the title shorter")
	e.idle(100 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyEnter)
	sent := func(ts *threadState) bool {
		for _, m := range ts.data.Messages {
			for _, p := range m.Message.Parts {
				if m.Message.Role == "user" && strings.Contains(p.Text, "<picked-element>") &&
					strings.Contains(p.Text, `requested change: "Make the title shorter"`) &&
					strings.Contains(p.Text, "- presentation id: c1-deck") {
					return true
				}
			}
		}
		return false
	}
	e.wait(t, "picked message and a running turn", func() bool {
		ts := a.states[e.id]
		return ts != nil && ts.data != nil && sent(ts) && a.generating[e.id]
	})
	if st.sel != "" {
		t.Fatal("the pick stayed after sending")
	}
	// Design mode is still on (sending keeps it): Escape leaves it and the
	// run goes on.
	if !st.design {
		t.Fatal("sending left design mode")
	}
	tt.Key(0, ui.KeyEscape)
	e.idle(50 * time.Millisecond)
	if st.design {
		t.Fatal("Escape did not leave design mode")
	}
	streamed := func() string {
		ts := a.states[e.id]
		if ts == nil || ts.data == nil || len(ts.data.Messages) == 0 {
			return ""
		}
		m := ts.data.Messages[len(ts.data.Messages)-1]
		if m.Message.Role != "assistant" {
			return ""
		}
		var b strings.Builder
		for _, p := range m.Message.Parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	// Some of the stream must arrive after the Escapes for them to count.
	e.p.until(t, "first words", 10*time.Second, tt, func() bool { return strings.Contains(streamed(), "w2 ") })
	if strings.Contains(streamed(), "the-end") {
		t.Fatal("the stream finished before the Escapes could compete with it")
	}
	tt.Key(0, ui.KeyEscape) // design off: nothing else claims Escape
	e.p.until(t, "the whole answer", 20*time.Second, tt, func() bool {
		return strings.Contains(streamed(), "the-end") && !a.generating[e.id]
	})
	if got := streamed(); !strings.Contains(got, fmt.Sprintf("w%d ", z5SlowWords-1)) {
		t.Fatalf("the run was cut: %q", got)
	}
	shot(t, tt, "light-z5-ppt-rendered-done")
}
