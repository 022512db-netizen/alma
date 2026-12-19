package app

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A video in a message plays in the chat (Discord: NIZIX): what counts
// as one, where its page loads it from, the player's shape, and a player
// off screen pausing, then letting go.
func TestCvInlineVideo(t *testing.T) {
	for _, tc := range []struct {
		mt, name string
		want     bool
	}{
		{"video/mp4", "", true},
		{"VIDEO/QuickTime", "", true},
		{"image/png", "clip.mp4", false},
		{"", "clip.MP4", true},
		{"", "/tmp/out.webm?x=1", true},
		{"", "data:video/mp4;base64,AAAA", true},
		{"", "data:image/png;base64,AAAA", false},
		{"", "notes.txt", false},
		{"", "", false},
	} {
		if got := cvIsVideo(tc.mt, tc.name); got != tc.want {
			t.Errorf("cvIsVideo(%q, %q) = %v", tc.mt, tc.name, got)
		}
	}

	a := &App{client: &api.Client{Base: "http://127.0.0.1:23001"}}
	srv := &apServer{base: "http://127.0.0.1:9/tok"}
	via := func(u string) string { return srv.base + "/f?u=" + url.QueryEscape(u) }
	for in, want := range map[string]string{
		"data:video/mp4;base64,AAAA":                     "data:video/mp4;base64,AAAA",
		"https://example.com/a.mp4":                      "https://example.com/a.mp4",
		"/api/gallery/cache/x.mp4":                       via("http://127.0.0.1:23001/api/gallery/cache/x.mp4"),
		"http://127.0.0.1:23001/api/gallery/cache/y.mp4": via("http://127.0.0.1:23001/api/gallery/cache/y.mp4"),
		"/Users/me/out.mp4":                              via("http://127.0.0.1:23001/api/files-abs-binary?path=" + url.QueryEscape("/Users/me/out.mp4")),
		"file:///Users/me/out.mov":                       via("http://127.0.0.1:23001/api/files-abs-binary?path=" + url.QueryEscape("/Users/me/out.mov")),
	} {
		if got := a.cvVidSource(srv, in); got != want {
			t.Errorf("cvVidSource(%q) = %q, want %q", in, got, want)
		}
	}
	if got := a.cvVidSource(srv, "rel/clip.mp4"); got != "" { // no workspace to find it in
		t.Errorf("a relative path with no workspace = %q", got)
	}

	if w, h := cvVidSize(0, 480, 0); w != 480 || h != 270 {
		t.Errorf("unknown shape: %vx%v, want 16:9", w, h)
	}
	if w, h := cvVidSize(9.0/16, 480, 400); h != 400 || w != 225 {
		t.Errorf("portrait under 400: %vx%v", w, h)
	}

	v := &cvVid{}
	v.msg("vid:1080:1920")
	if v.ratio != 1080.0/1920 {
		t.Errorf("ratio %v", v.ratio)
	}
	v.msg("err:Could not load video")
	if v.err == "" {
		t.Error("the page's error was dropped")
	}
	if !strings.Contains(cvVidDoc("x.mp4"), "controls") {
		t.Error("the player has no controls")
	}
	// The first frame shows before play, with a play button over it (Discord: NIZIX).
	if d := cvVidDoc("http://h/x.mp4"); !strings.Contains(d, `x.mp4#t=0.001`) || !strings.Contains(d, `id="p"`) {
		t.Error("the player shows no first frame or play button before it plays")
	}
	// The side panel's video too: it was black until played (Discord: NIZIX).
	if d := apVideoDoc("http://h/x.mp4"); !strings.Contains(d, `x.mp4#t=0.001`) || !strings.Contains(d, `id="p"`) || !strings.Contains(d, "window.apCmd") {
		t.Error("the side panel's video shows no first frame or play button, or lost its commands")
	}
	if cvVidFrameSrc("http://h/x.mp4#t=5") != "http://h/x.mp4#t=5" || cvVidFrameSrc("data:video/mp4;base64,AA") != "data:video/mp4;base64,AA" {
		t.Error("a source with its own fragment, or a data URL, was changed")
	}

	ps := a.apS()
	w := &apWeb{a: a, done: make(chan struct{})}
	ps.webs["vid|m1"] = w
	ps.vids = map[string]*cvVid{"m1": {web: w, drawn: true, seen: time.Now()}}
	a.cvVidSweep() // drawn: kept, playing
	if p := ps.vids["m1"]; p == nil || p.paused || w.gone {
		t.Fatal("a player on screen was paused or dropped")
	}
	a.cvVidSweep() // left out: paused, kept
	if p := ps.vids["m1"]; p == nil || !p.paused || w.gone || len(w.pending) != 1 {
		t.Fatalf("a player off screen: %+v pending=%d", p, len(w.pending))
	}
	ps.vids["m1"].seen = time.Now().Add(-2 * cvVidKeep)
	a.cvVidSweep() // off screen long enough: gone
	if ps.vids["m1"] != nil || !w.gone || ps.webs["vid|m1"] != nil {
		t.Fatal("a player long off screen kept its page")
	}
}
