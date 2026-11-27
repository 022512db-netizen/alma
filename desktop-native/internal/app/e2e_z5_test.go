//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EZ5EditCap: editing a long message grows the composer to
// ChatComposer's textareaMaxHeight (280), whatever the window's height.
func TestE2EZ5EditCap(t *testing.T) {
	long := strings.Repeat("a line of the long question\\n", 40) + "the end"
	seed := `{"threads": [` + msgSeedThreads(strings.ReplaceAll(strings.ReplaceAll(msgEditSeed, "{S}", "light"), `"Second question"`, `"`+long+`"`)) + `]}`
	a, p, tt, _ := msgE2EStart(t, seed)
	defer a.Close()
	tt.SetSize(1280, 1200)
	eid := "msg-e-light"
	a.openThread(eid)
	p.until(t, eid, 10*time.Second, tt, func() bool {
		ts := a.states[eid]
		return ts != nil && ts.data != nil && len(ts.data.Messages) == 4
	})
	tt.Advance(500 * time.Millisecond)
	ts := a.states[eid]
	a.msgStartEdit(eid, &ts.data.Messages[2])
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	h := a.cmp.sxEdit.h
	t.Logf("edit height %.1f (window 1200; 0.35×1200 = 420 before)", h)
	if h < 200 || h > float32(w4GripMaxH)+1 {
		t.Errorf("edit height %.1f, want ≈%d", h, w4GripMaxH)
	}
	shot(t, tt, "light-z5-edit-cap")
}

// TestE2EZ5PromptAppNoModel: an app with no model in a setup with no
// default model shows handleGenerate's no-model error.
func TestE2EZ5PromptAppNoModel(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	cl := api.NewClient(base)
	// No default model, whatever an earlier test left behind.
	if err := cl.UpdateSettings(context.Background(), map[string]any{"chat": map[string]any{"defaultModel": ""}}); err != nil {
		t.Fatal(err)
	}
	app, err := cl.QwPaCreate(context.Background(), map[string]any{
		"name": "Echo", "icon": "🔁", "promptTemplate": "Say {{word}}.", "enabled": true,
		"placeholders": []map[string]any{
			{"id": "w", "name": "word", "type": "text", "label": "Word", "required": false},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	child := New()
	child.post = p.post
	r := &qwPaRunner{main: main, child: child, id: app.ID, app: app, pics: map[string]*qwPaPic{}}
	tt := ui.NewTester(r.view, qwPaRunW, qwPaRunH)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	// The settings are in before the check: generate falls back to their default model.
	p.until(t, "connect", 20*time.Second, tt, func() bool { return child.connected && child.settingsTree != nil })
	tt.Advance(400 * time.Millisecond)
	if child.defaultModel != "" {
		t.Fatalf("a default model is set: %q", child.defaultModel)
	}
	r.generate()
	p.until(t, "generate settles", 15*time.Second, tt, func() bool { return !r.busy })
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	const want = "No model available for AI generation"
	if r.err != want || !tt.HasText(want) {
		t.Errorf("error %q, shown %v: %v", r.err, tt.HasText(want), tt.Texts())
	}
	shot(t, tt, "light-z5-pa-nomodel")
}

// TestE2EZ5PasteImages: handlePaste attaches the clipboard's first image/*
// item whatever its type (JPEG, GIF, WebP, PNG), through the window's
// clipboard, which the test sets as another app's copy would.
func TestE2EZ5PasteImages(t *testing.T) {
	seed := `{"threads": [` + msgSeedThreads(strings.ReplaceAll(msgEditSeed, "{S}", "light")) + `]}`
	a, p, tt, _ := msgE2EStart(t, seed)
	defer a.Close()
	eid := "msg-e-light"
	a.openThread(eid)
	p.until(t, eid, 10*time.Second, tt, func() bool {
		ts := a.states[eid]
		return ts != nil && ts.data != nil && len(ts.data.Messages) == 4
	})
	tt.Advance(500 * time.Millisecond)
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7)
	}
	enc := func(f func(*bytes.Buffer) error) []byte {
		var b bytes.Buffer
		if err := f(&b); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	jpg := enc(func(b *bytes.Buffer) error { return jpeg.Encode(b, img, nil) })
	gf := enc(func(b *bytes.Buffer) error {
		pal := image.NewPaletted(img.Bounds(), []color.Color{color.Black, color.White})
		return gif.Encode(b, pal, nil)
	})
	pn := enc(func(b *bytes.Buffer) error { return png.Encode(b, img) })
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	cases := []struct {
		name string
		reps []transfer.Representation
		want string // name, media type
	}{
		{"jpeg", []transfer.Representation{transfer.Bytes("image/jpeg", jpg)}, "image.jpeg image/jpeg"},
		{"gif", []transfer.Representation{transfer.Bytes("image/gif", gf)}, "image.gif image/gif"},
		{"webp", []transfer.Representation{transfer.Bytes("image/webp", webp)}, "image.webp image/webp"},
		// TIFF arrives as PNG: mygo converts the pasteboard's public.tiff.
		{"png", []transfer.Representation{transfer.Bytes(transfer.PNG, pn)}, "image.png image/png"},
		// The first image item wins.
		{"jpeg-then-png", []transfer.Representation{transfer.Bytes("image/jpeg", jpg), transfer.Bytes(transfer.PNG, pn)}, "image.jpeg image/jpeg"},
		// A GTK copy lists image/xpm before image/png: the unreadable XPM is
		// passed over, not attached as a failure.
		{"xpm-then-png", []transfer.Representation{transfer.Bytes("image/xpm", []byte("/* XPM */\nstatic char *x[] = {\"1 1 1 1\", \"a c #000000\", \"a\"};\n")), transfer.Bytes(transfer.PNG, pn)}, "image.png image/png"},
	}
	for _, c := range cases {
		from := len(a.cmp.atts[eid])
		tt.SetClipboardData(transfer.New(transfer.NewItem(c.reps...)))
		tt.Command("paste")
		p.until(t, c.name+" attached", 10*time.Second, tt, func() bool {
			l := a.cmp.atts[eid]
			return len(l) > from && !l[len(l)-1].uploading && l[len(l)-1].dataURL != ""
		})
		at := a.cmp.atts[eid][len(a.cmp.atts[eid])-1]
		if got := at.name + " " + at.mediaType; got != c.want {
			t.Errorf("%s: attached %q, want %q", c.name, got, c.want)
		}
		if a.draft[eid] != "" {
			t.Errorf("%s: the paste typed %q", c.name, a.draft[eid])
		}
	}
	tt.Advance(300 * time.Millisecond)
	shot(t, tt, "light-z5-paste-images")
	// Text alone pastes as text.
	tt.SetClipboard("plain words")
	tt.Command("paste")
	tt.Advance(100 * time.Millisecond)
	if n := len(a.cmp.atts[eid]); n != len(cases) {
		t.Errorf("text paste attached: %d chips", n)
	}
	// A Finder copy: the file's URL with its name as text. The file is
	// attached; its name is not typed.
	dir := t.TempDir()
	path := dir + "/report.txt"
	if err := os.WriteFile(path, []byte("quarterly numbers\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.FileList, []byte("file://"+path)),
		transfer.Bytes(transfer.Text, []byte("report.txt")),
	)))
	tt.Command("paste")
	p.until(t, "finder file attached", 10*time.Second, tt, func() bool {
		l := a.cmp.atts[eid]
		return len(l) > len(cases) && l[len(l)-1].name == "report.txt" && !l[len(l)-1].uploading
	})
	tt.Advance(100 * time.Millisecond)
	if strings.Contains(a.draft[eid], "report.txt") {
		t.Errorf("the Finder paste typed its name: %q", a.draft[eid])
	}
}
