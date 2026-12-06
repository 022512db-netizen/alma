//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The context's images in the gauge popover (Discord: flydreamu2): the
// sandbox server lists a thread's attachments and tools' pictures, a click
// takes one out of the context, "Keep latest 1" all but the newest. Only the
// pictures' bytes are faked; the listing and the exclusions are the server's.
func TestE2ECVContextImages(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	llm := fakeLLM(t)
	call := func(method, path string, body any) []byte {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		r, err := http.NewRequest(method, base+path, rd)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		if resp.StatusCode/100 != 2 {
			t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, out)
		}
		return out
	}
	call("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	call("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	at := func(sec int) string {
		return time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC).Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z")
	}
	const id = "cvimg-a"
	file := func(name string) map[string]any {
		return map[string]any{"type": "file", "mediaType": "image/png", "url": base + "/api/gallery/cache/" + name}
	}
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s, "state": "done"} }
	msg := func(n int, role string, parts ...any) map[string]any {
		var parent any
		if n > 1 {
			parent = id + "-" + itoa(n-1)
		}
		return map[string]any{"id": id + "-" + itoa(n), "role": role, "parts": parts, "_parentId": parent, "_depth": n - 1,
			"_metadata": map[string]any{}, "_createdAt": at(n * 10)}
	}
	call("POST", "/api/data/import", map[string]any{"data": map[string]any{"threads": []any{map[string]any{
		"id": id, "title": "Landing page review", "model": "fake:fake-1",
		"metadata":  map[string]any{"activePath": []any{id + "-1", id + "-2", id + "-3", id + "-4"}},
		"createdAt": at(0), "updatedAt": at(40), "messages": []any{
			msg(1, "user", text("Which of these two headers reads better?"), file("inline-cvimg1.png"), file("inline-cvimg2.png")),
			msg(2, "assistant", map[string]any{"type": "tool-Screenshot", "toolCallId": "call-shot", "state": "output-available", "input": map[string]any{},
				"output": map[string]any{"success": true, "image_cache_file": "inline-cvimg3.png", "width": 1280, "height": 800}},
				text("The second one: the type has more room.")),
			msg(3, "user", text("And with the new footer?"), file("inline-cvimg4.png")),
			msg(4, "assistant", map[string]any{"type": "tool-Read", "toolCallId": "call-read", "state": "output-available", "input": map[string]any{"file_path": "/tmp/footer.png"},
				"output": map[string]any{"is_image": true, "content": "Image: footer.png", "image_cache_file": "inline-cvimg5.png", "mime_type": "image/png"}},
				text("The footer fits.")),
		}}}}})

	type listing struct {
		Images []struct {
			Key, Source, ToolName, URL string
			Excluded                   bool
		}
	}
	list := func() listing {
		var l listing
		if err := json.Unmarshal(call("GET", "/api/threads/"+id+"/context-images", nil), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	l := list()
	if len(l.Images) != 5 || l.Images[2].ToolName != "Screenshot" || l.Images[4].ToolName != "Read" || l.Images[0].URL != "/api/gallery/cache/inline-cvimg1.png" {
		t.Fatalf("server listing %+v", l.Images)
	}

	// Calm, distinct pictures for the five cache files.
	tones := [][2]color.RGBA{
		{{0xe8, 0xe4, 0xdc, 255}, {0x8a, 0x82, 0x74, 255}},
		{{0xdd, 0xe3, 0xe6, 255}, {0x5d, 0x6b, 0x74, 255}},
		{{0xf3, 0xf3, 0xf1, 255}, {0x2f, 0x2f, 0x2d, 255}},
		{{0xe4, 0xe6, 0xdf, 255}, {0x6f, 0x77, 0x63, 255}},
		{{0xe9, 0xe2, 0xe2, 255}, {0x7d, 0x66, 0x66, 255}},
	}
	pic := func(n int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 320, 200))
		bg, fg := tones[n][0], tones[n][1]
		for y := range 200 {
			for x := range 320 {
				c := bg
				if y < 28 || (y > 60 && y < 70 && x > 24 && x < 200+n*20) || (y > 90 && y < 96 && x > 24 && x < 260) {
					c = fg
				}
				img.SetRGBA(x, y, c)
			}
		}
		var b bytes.Buffer
		_ = png.Encode(&b, img)
		return b.Bytes()
	}
	target, _ := url.Parse(base)
	rp := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutPrefix(r.URL.Path, "/api/gallery/cache/inline-cvimg"); ok && len(name) > 0 {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pic(int(name[0]-'1') % len(tones)))
			return
		}
		rp.ServeHTTP(w, r)
	}))
	defer srv.Close()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(srv.URL)
	defer a.Close()
	p.until(t, "connect + models", 20*time.Second, tt, func() bool {
		return a.connected && a.threadsReady && len(a.models) > 0 && a.defaultModel != ""
	})
	settle := func(d time.Duration) {
		for ; d > 0; d -= 8 * time.Millisecond {
			for drained := false; !drained; {
				select {
				case fn := <-p.ch:
					fn()
				default:
					drained = true
				}
			}
			tt.Advance(8 * time.Millisecond)
			time.Sleep(2 * time.Millisecond)
		}
		tt.Frame()
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	a.navigate(id)
	settle(500 * time.Millisecond)
	if ts := a.states[id]; ts != nil && ts.data == nil {
		a.fetchThread(id)
	}
	p.until(t, "enter + usage", 15*time.Second, tt, func() bool {
		ts := a.states[id]
		return a.current == id && ts != nil && ts.data != nil && a.ctxUsage[id] != nil
	})
	settle(800 * time.Millisecond)

	click("Context Usage")
	p.until(t, "images", 10*time.Second, tt, func() bool { return a.cv.imgs != nil && len(a.cv.imgs.Images) == 5 })
	settle(1200 * time.Millisecond)
	tt.Move(10, 400)
	settle(300 * time.Millisecond)
	shot(t, tt, "cvimg-1-open")
	if _, ok := tt.Find("5 / 5"); !ok {
		t.Error("no \"5 / 5\" in the popover")
	}

	click("Screenshot · Click to take it out of the context")
	p.until(t, "screenshot out", 10*time.Second, tt, func() bool {
		for _, g := range list().Images {
			if g.ToolName == "Screenshot" {
				return g.Excluded
			}
		}
		return false
	})
	settle(600 * time.Millisecond)
	tt.Move(10, 400)
	settle(300 * time.Millisecond)
	shot(t, tt, "cvimg-2-one-out")
	if _, ok := tt.Find("4 / 5"); !ok {
		t.Error("no \"4 / 5\" after taking the screenshot out")
	}

	click("Keep latest 1")
	p.until(t, "keep latest 1", 10*time.Second, tt, func() bool {
		l := list()
		for i, g := range l.Images {
			if g.Excluded != (i < len(l.Images)-1) {
				return false
			}
		}
		return true
	})
	settle(600 * time.Millisecond)
	tt.Move(10, 400)
	settle(300 * time.Millisecond)
	shot(t, tt, "cvimg-3-keep-1")

	click("Put all back")
	p.until(t, "all back", 10*time.Second, tt, func() bool {
		for _, g := range list().Images {
			if g.Excluded {
				return false
			}
		}
		return true
	})
	settle(600 * time.Millisecond)
	shot(t, tt, "cvimg-4-all-back")
}
