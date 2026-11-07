//go:build e2e

package app

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// TestE2EX1Locale: the language is set in New(), before any settings
// load, as i18next's LanguageDetector does (localStorage 'i18nextLng',
// then navigator), and every change is cached for the next start.
func TestE2EX1Locale(t *testing.T) {
	prefs := dnPrefsReset(t)
	x1LocaleInTests = true
	oldTag := i18n.Tag()
	t.Cleanup(func() {
		time.Sleep(200 * time.Millisecond) // artPrefSet writes in the background
		artPrefsMu.Lock()
		artPrefsMu.Unlock()
		x1LocaleInTests = false
		i18n.OnSet = nil
		i18n.SetLanguage(oldTag)
	})
	fxWithSys(t, "fr-FR,ja-JP,en-US")
	i18n.SetLanguage("en")
	a := New()
	a.Close()
	// i18next takes the first navigator language, catalog or not (z5):
	// English text, French dates.
	if i18n.Language() != "en" || i18n.Tag() != "fr" {
		t.Fatalf("first start, system fr then ja: language %s (%s), want en (fr)", i18n.Language(), i18n.Tag())
	}
	if s := fxSentAtFull("2026-11-05T09:30:00Z"); !strings.Contains(s, "novembre") {
		t.Errorf("footer tooltip before settings load: %q, want French", s)
	}
	var cached string
	if !artPrefGet(x1LangKey, &cached) || cached != "fr" {
		t.Errorf("detected language not cached: %q (prefs %s)", cached, prefs)
	}
	// A settings change is cached too, and wins over navigator next start.
	i18n.SetLanguage("zh-TW")
	if !artPrefGet(x1LangKey, &cached) || cached != "zh-TW" {
		t.Errorf("changeLanguage not cached: %q", cached)
	}
	i18n.SetLanguage("en")
	artPrefSet(x1LangKey, "zh-TW")
	b := New()
	b.Close()
	if i18n.Tag() != "zh-TW" || czLang() != "zh-TW" {
		t.Errorf("restart with zh-TW cached: %s %s", i18n.Tag(), czLang())
	}
}

// TestE2EX1Artifacts: an artifact whose fence opens in one text part and
// closes in the next (a tool call between) is one artifact, parsed over
// the message's joined text; the first text part draws the cleaned text,
// the later one nothing.
func TestE2EX1Artifacts(t *testing.T) {
	a := New()
	defer a.Close()
	m := &api.Message{ID: "x1-art", Message: api.UIMessage{ID: "x1-art", Role: "assistant", Parts: []api.Part{
		{Type: "text", State: "done", Text: "Here it is:\n\n---\n\n" + msgFence3 + "artifact:html:Page\n<p>hi"},
		{Type: "tool-Bash", ToolName: "Bash", ToolCallID: "c1", State: "output-available"},
		{Type: "text", State: "done", Text: "</p>\n" + msgFence3 + "\n\n---\n\nDone."},
	}}}
	if arts, _ := msgParseArtifacts(m.Message.Parts[0].Text, m.ID); len(arts) != 0 {
		t.Fatalf("part 0 alone parsed %d artifacts", len(arts))
	}
	arts, text, draw, stream, ok := a.x1ArtWhole(m, 0, false)
	if !ok || !draw || stream || len(arts) != 1 {
		t.Fatalf("first part: ok %v draw %v stream %v arts %d", ok, draw, stream, len(arts))
	}
	if arts[0].id != "x1-art-0" || arts[0].typ != "html" || arts[0].title != "Page" || !strings.Contains(arts[0].content, "<p>hi\n</p>") {
		t.Errorf("artifact %+v", arts[0])
	}
	if want := "Here it is:\n<!--artifact:x1-art-0-->\nDone."; strings.ReplaceAll(text, "\n\n", "\n") != want || strings.Contains(text, "---") {
		t.Errorf("cleaned text %q", text)
	}
	if _, _, draw, _, ok := a.x1ArtWhole(m, 2, false); !ok || draw {
		t.Errorf("second text part: ok %v draw %v, want ok and nothing drawn", ok, draw)
	}
	// Streaming: the second part still open, the artifact streams.
	m.Message.Parts[2].State = "streaming"
	m.Message.Parts[2].Text = "</p>\n<h1>more"
	arts, _, draw, stream, ok = a.x1ArtWhole(m, 0, true)
	if !ok || !draw || !stream || len(arts) != 1 || !strings.Contains(arts[0].content, "<h1>more") {
		t.Errorf("streaming: ok %v draw %v stream %v arts %+v", ok, draw, stream, arts)
	}
	plain := &api.Message{ID: "x1-plain", Message: api.UIMessage{Role: "assistant", Parts: []api.Part{{Type: "text", State: "done", Text: "no artifacts"}}}}
	if _, _, _, _, ok := a.x1ArtWhole(plain, 0, false); ok {
		t.Errorf("message without artifacts taken over")
	}
}

// TestE2EX1Composer types 1..8 lines and reads the textarea's height:
// origin's field-sizing-content max-h-[6lh] (52, 52, 68.25, 84.5, then
// 97.5 and scrolling).
func TestE2EX1Composer(t *testing.T) {
	dnPrefsReset(t)
	a, tt, p, _ := pjE2ESetup(t)
	pjSettle(p, t, tt, 300*time.Millisecond)
	r := x1ComposerRect[a]
	if r.H <= 0 {
		t.Fatalf("no composer textarea")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	want := []float32{52, 52, 68.25, 84.5, 97.5, 97.5, 97.5, 97.5}
	for i, w := range want {
		if i > 0 {
			tt.Key(ui.Shift, ui.KeyEnter)
		}
		tt.Type(fmt.Sprintf("line %d", i+1))
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		if h := x1ComposerRect[a].H; math.Abs(float64(h-w)) > 1 {
			t.Errorf("%d lines: height %.2f, want %.2f", i+1, h, w)
		}
		if i == 3 || i == 7 {
			shot(t, tt, fmt.Sprintf("light-x1-composer-%d", i+1))
		}
	}
}

// TestE2EX1DiffWrap: a markdown Edit diff over w6DiffWrapMax lines still
// wraps (EditToolDiff wraps at any length), building only the rows near
// the viewport.
func TestE2EX1DiffWrap(t *testing.T) {
	a := New()
	defer a.Close()
	var lines []string
	for i := range 520 {
		s := fmt.Sprintf("row %d", i)
		if i%10 == 0 {
			s += " " + strings.Repeat("long words wrap here ", 12) + fmt.Sprintf("end%d", i)
		}
		lines = append(lines, s)
	}
	nw := strings.Join(lines, "\n")
	p := paletteLight
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(p.Background).Padding(16).Children(func() {
			a.w6Diff(c, p, "x1-diffwrap", "", nw, "notes.md", 1)
		})
	}, 700, 520)
	tt.SetScale(2)
	for range 4 {
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
	}
	st := w6Diffs["x1-diffwrap"]
	if st == nil || len(st.lines) != 520 {
		t.Fatalf("diff state %v", st)
	}
	ws := x1DiffWraps[st]
	if ws == nil || len(ws.off) != 521 {
		t.Fatalf("not drawn wrapped and virtualized: %+v", ws)
	}
	if ws.off[520] <= 520*w6DiffRow+52*w6DiffRow-1 {
		t.Errorf("long lines did not wrap: total %.0f for 520 rows", ws.off[520])
	}
	// It follows the end: the last rows are built, the first are not.
	if !tt.HasText("row 519") || tt.HasText("row 3") {
		t.Errorf("visible rows: %v", tt.Texts())
	}
	if !tt.HasText("end510") {
		t.Errorf("a wrapped line's tail is not shown")
	}
	shot(t, tt, "light-x1-diffwrap-end")
	st.scroll.Y = 0
	tt.Frame()
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("row 3") || tt.HasText("row 519") {
		t.Errorf("scrolled to the top: %v", tt.Texts())
	}
	shot(t, tt, "light-x1-diffwrap-top")
}

// TestE2EX1EmojiSpace: Space on the focused category button scrolls to
// it, on the focused emoji picks it, and never types into the search.
func TestE2EX1EmojiSpace(t *testing.T) {
	dnPrefsReset(t)
	a, tt, p, ws := pjE2ESetup(t)
	tt.SetDark(false)
	a.pjOpenProjectCard(ws)
	p.until(t, "card", 10*time.Second, tt, func() bool { return a.pj().card.data != nil })
	pjSettle(p, t, tt, 300*time.Millisecond)
	st := &a.pj().card
	st.ident.pop, st.ident.view, st.ident.emojiF = true, "", false
	pjSettle(p, t, tt, 400*time.Millisecond)
	em := &st.ident.emoji
	key := func(k ui.Key) { tt.Key(0, k); tt.Frame(); tt.Advance(50 * time.Millisecond) }
	key(ui.KeyDown)
	key(ui.KeyRight)
	key(ui.KeyRight)
	if em.fxNav.i != 3 {
		t.Fatalf("nav button %d, want 3", em.fxNav.i)
	}
	tt.Type(" ")
	tt.Frame()
	pjSettle(p, t, tt, 300*time.Millisecond)
	if em.Q != "" {
		t.Errorf("Space on a category typed %q", em.Q)
	}
	if em.scroll.Y <= 0 {
		t.Errorf("Space on %s did not scroll", szNavOrder[2].key)
	}
	em.scroll.Y = 0
	em.fxNav, em.dnKbd.on = fxEmojiNav{}, false
	pjSettle(p, t, tt, 200*time.Millisecond)
	key(ui.KeyDown)
	key(ui.KeyDown)
	key(ui.KeyRight)
	if !em.dnKbd.on {
		t.Fatalf("no emoji focused: %+v", em.dnKbd)
	}
	want := szEmojiAll[em.categories()[em.dnKbd.cat].items[em.dnKbd.k]].s
	tt.Type(" ")
	tt.Frame()
	pjSettle(p, t, tt, 400*time.Millisecond)
	if em.Q != "" {
		t.Errorf("Space on an emoji typed %q", em.Q)
	}
	szRecentMu.Lock()
	got := ""
	if len(szRecents) > 0 {
		got = szEmojiAll[szRecents[0].idx].s
	}
	szRecentMu.Unlock()
	if got != want {
		t.Errorf("Space picked %q, want %q", got, want)
	}
	// Typing a query with a space still works.
	st.ident.pop, st.ident.view, st.ident.emojiF = true, "", false
	pjSettle(p, t, tt, 300*time.Millisecond)
	tt.Type("red heart")
	tt.Frame()
	if em.Q != "red heart" {
		t.Errorf("query %q, want %q", em.Q, "red heart")
	}
}

// TestE2EX1Units covers the pieces with no view to drive: the SVG export,
// the voice processing, "Open in sidebar"'s path test.
func TestE2EX1Units(t *testing.T) {
	// Infographic SVG: vector text, not a PNG in an <image>.
	d, _ := igParse(firstIg)
	svg := string(x1IgSVG(d, false, 640, 360))
	if !strings.HasPrefix(strings.TrimSpace(svg), "<svg") && !strings.Contains(svg, "<svg") {
		t.Fatalf("not an SVG: %.200s", svg)
	}
	if !strings.Contains(svg, "<text") || !strings.Contains(svg, "Release steps") || strings.Contains(svg, "data:image/png") {
		t.Errorf("SVG lacks vector text: %.400s", svg)
	}

	// Voice: DC is filtered, steady noise is held down, quiet speech is
	// brought up towards -20 dBFS.
	const rate = 48000
	rms := func(s []float32) float64 {
		var sum float64
		for _, v := range s {
			sum += float64(v) * float64(v)
		}
		return math.Sqrt(sum / float64(len(s)))
	}
	pr := x1NewVoiceProc(rate)
	dc := make([]float32, rate)
	for i := range dc {
		dc[i] = 0.5
	}
	if r := rms(pr.process(dc)[rate-4800:]); r > 0.01 {
		t.Errorf("DC after the high-pass: rms %.4f", r)
	}
	pr = x1NewVoiceProc(rate)
	rnd := rand.New(rand.NewSource(1))
	noise := make([]float32, 2*rate)
	for i := range noise {
		noise[i] = float32(rnd.NormFloat64() * 0.001)
	}
	in := rms(noise[rate:])
	if out := rms(pr.process(noise)[rate:]); out > in*0.8 {
		t.Errorf("steady noise: in %.5f out %.5f, want suppressed", in, out)
	}
	tone := make([]float32, 5*rate)
	for i := range tone {
		tone[i] = float32(0.01*math.Sqrt2*math.Sin(2*math.Pi*300*float64(i)/rate)) + float32(rnd.NormFloat64()*0.0005)
	}
	out := pr.process(tone)
	if r := rms(out[len(out)-rate/5:]); r < 0.05 || r > 0.2 {
		t.Errorf("quiet speech after 5s: rms %.4f, want near 0.1 (-20 dBFS)", r)
	}

	// Open in sidebar: workspaceRelativePath and the tree, not the disk.
	for _, c := range []struct {
		abs, ws, rel string
		ok           bool
	}{
		{"/w/src/a.go", "/w", "src/a.go", true},
		{"/w/src/", "/w/", "src", true},
		{"/w", "/w", "", true},
		{"/wx/a", "/w", "", false},
		{`C:\Repo\Src\A.go`, `c:/repo`, "Src/A.go", true},
		{`\\srv\share\x\y`, `//SRV/share`, "x/y", true},
		{"/W/a", "/w", "", false},
	} {
		if rel, ok := x1WorkspaceRel(c.abs, c.ws); rel != c.rel || ok != c.ok {
			t.Errorf("x1WorkspaceRel(%q, %q) = %q %v, want %q %v", c.abs, c.ws, rel, ok, c.rel, c.ok)
		}
	}
	s := &artState{}
	s.files.tree = []*api.ArtFileNode{{Name: "src", Path: "src", Type: "directory", Children: []*api.ArtFileNode{
		{Name: "lib", Path: "src/lib", Type: "directory"}, {Name: "a.go", Path: "src/a.go", Type: "file"},
	}}}
	if !x1TreeDir(s, "src/lib") || x1TreeDir(s, "src/a.go") || x1TreeDir(s, "nope") || !x1TreeDir(s, "") {
		t.Errorf("x1TreeDir: tree directories only")
	}
}
