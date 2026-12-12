package turns

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/bmp"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func g414Write(t *testing.T, dir, name string, enc func(*bytes.Buffer) error) string {
	t.Helper()
	var b bytes.Buffer
	if err := enc(&b); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func g414Image(w, h int, alpha bool) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := uint8(255)
			if alpha && x < w/2 {
				a = 0
			}
			m.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 80, a})
		}
	}
	return m
}

// (n / 1024).toFixed(1): an exact tie (256 bytes = 0.25KB) rounds up.
func TestG414KBFixed(t *testing.T) {
	for n, want := range map[int]string{0: "0.0", 100: "0.1", 256: "0.3", 1024: "1.0", 1536: "1.5", 327680: "320.0", 52: "0.1", 51: "0.0"} {
		if got := kbFixed1(n); got != want {
			t.Errorf("kbFixed1(%d) = %q, want %q", n, got, want)
		}
	}
}

// readImageForModel: the read.ts descriptor, the lossless PNG pass-through,
// the 1600px bound, the JPEG ladder under the 320KB cap and the refusals.
func TestG414ReadImageForModel(t *testing.T) {
	dir := t.TempDir()
	yes, no := true, false

	small := g414Write(t, dir, "small.png", func(b *bytes.Buffer) error { return png.Encode(b, g414Image(40, 30, true)) })
	raw, _ := os.ReadFile(small)
	v, err := readImageForModel(small, "image/png", &yes)
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*jsjson.Object)
	want := "Image " + small + ": 40×30, image/png, " + kbFixed1(len(raw)) + "KB."
	if o.GetString("content") != want || o.GetString("image_base64") != base64.StdEncoding.EncodeToString(raw) ||
		o.GetString("mime_type") != "image/png" || g414Val(o, "width") != float64(40) || g414Val(o, "height") != float64(30) || g414Val(o, "is_image") != true {
		t.Fatalf("small PNG: %s", jsjson.MarshalString(o))
	}
	if strings.Join(o.Keys(), ",") != "content,is_image,image_base64,mime_type,width,height" {
		t.Errorf("keys %v", o.Keys())
	}

	big := g414Write(t, dir, "big.png", func(b *bytes.Buffer) error { return png.Encode(b, g414Image(2000, 1000, true)) })
	v, _ = readImageForModel(big, "image/png", &yes)
	o = v.(*jsjson.Object)
	if c := o.GetString("content"); !strings.HasPrefix(c, "Image "+big+": 1600×800, image/jpeg, ") ||
		!strings.HasSuffix(c, "KB (optimized from 2000×1000 image/png for context budget).") {
		t.Fatalf("big PNG: %q", c)
	}
	jb, _ := base64.StdEncoding.DecodeString(o.GetString("image_base64"))
	ji, err := jpeg.Decode(bytes.NewReader(jb))
	if err != nil || ji.Bounds().Dx() != 1600 || ji.Bounds().Dy() != 800 {
		t.Fatalf("big PNG's JPEG: %v %v", err, ji.Bounds())
	}
	if r, g, b, _ := ji.At(100, 400).RGBA(); r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Errorf("transparent pixels not on white: %d %d %d", r>>8, g>>8, b>>8)
	}

	// Noise cannot fit 320KB at 1600px: quality falls, then the size.
	rng := rand.New(rand.NewSource(414))
	noise := image.NewRGBA(image.Rect(0, 0, 2000, 2000))
	rng.Read(noise.Pix)
	np := g414Write(t, dir, "noise.png", func(b *bytes.Buffer) error { return png.Encode(b, noise) })
	v, _ = readImageForModel(np, "image/png", &yes)
	o = v.(*jsjson.Object)
	nb, _ := base64.StdEncoding.DecodeString(o.GetString("image_base64"))
	if g414Val(o, "is_image") != true || len(nb) > maxModelImageBytes || g414Val(o, "width").(float64) >= 1600 {
		t.Fatalf("noise: %v bytes %d %v", o.GetString("content"), len(nb), g414Val(o, "width"))
	}

	// The same size and format: re-encoded, with no note.
	jp := g414Write(t, dir, "a.jpg", func(b *bytes.Buffer) error { return jpeg.Encode(b, g414Image(100, 50, false), nil) })
	v, _ = readImageForModel(jp, "image/jpeg", &yes)
	if c := v.(*jsjson.Object).GetString("content"); !strings.HasPrefix(c, "Image "+jp+": 100×50, image/jpeg, ") || strings.Contains(c, "optimized") {
		t.Errorf("JPEG: %q", c)
	}
	gp := g414Write(t, dir, "a.gif", func(b *bytes.Buffer) error { return gif.Encode(b, g414Image(20, 10, false), nil) })
	v, _ = readImageForModel(gp, "image/gif", &yes)
	if c := v.(*jsjson.Object).GetString("content"); !strings.HasSuffix(c, ": 20×10, image/jpeg, "+kbFixed1(len(mustB64(t, v)))+"KB (optimized from 20×10 image/gif for context budget).") {
		t.Errorf("GIF: %q", c)
	}
	bp := g414Write(t, dir, "a.bmp", func(b *bytes.Buffer) error { return bmp.Encode(b, g414Image(20, 10, false)) })
	if v, err := readImageForModel(bp, "image/bmp", &yes); err != nil || g414Val(v.(*jsjson.Object), "is_image") != true {
		t.Errorf("BMP: %v %v", v, err)
	}

	// A model that cannot see: the descriptor and the refusal.
	for _, vision := range []*bool{nil, &no} {
		v, _ = readImageForModel(small, "image/png", vision)
		o = v.(*jsjson.Object)
		if c := o.GetString("content"); !strings.HasPrefix(c, want+"\nNOT LOADED: the model running this turn has no vision capability") || o.Has("image_base64") {
			t.Errorf("no vision: %q", c)
		}
	}

	// What Go cannot draw as Skia does goes to Node.
	bad := filepath.Join(dir, "bad.png")
	os.WriteFile(bad, []byte("not a png"), 0o644)
	if _, err := readImageForModel(bad, "image/png", &yes); err != errNativeFallback {
		t.Errorf("undecodable: %v", err)
	}
	turned := g414Write(t, dir, "turned.jpg", func(b *bytes.Buffer) error { return jpeg.Encode(b, g414Image(30, 20, false), nil) })
	tb, _ := os.ReadFile(turned)
	os.WriteFile(turned, g414WithOrientation(tb, 6), 0o644)
	if _, err := readImageForModel(turned, "image/jpeg", &yes); err != errNativeFallback {
		t.Errorf("EXIF orientation 6: %v", err)
	}
	upright := filepath.Join(dir, "upright.jpg")
	os.WriteFile(upright, g414WithOrientation(tb, 1), 0o644)
	if v, err := readImageForModel(upright, "image/jpeg", &yes); err != nil || g414Val(v.(*jsjson.Object), "is_image") != true {
		t.Errorf("EXIF orientation 1: %v", err)
	}
}

func mustB64(t *testing.T, v any) []byte {
	b, err := base64.StdEncoding.DecodeString(v.(*jsjson.Object).GetString("image_base64"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// g414WithOrientation puts an APP1 Exif block with one Orientation entry
// after a JPEG's SOI.
func g414WithOrientation(j []byte, o uint16) []byte {
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01")
	e := make([]byte, 12)
	binary.BigEndian.PutUint16(e[0:], 0x0112)
	binary.BigEndian.PutUint16(e[2:], 3)
	binary.BigEndian.PutUint32(e[4:], 1)
	binary.BigEndian.PutUint16(e[8:], o)
	tiff = append(append(tiff, e...), 0, 0, 0, 0)
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(seg)+2))
	out := append([]byte{}, j[:2]...)
	out = append(append(out, app1...), seg...)
	return append(out, j[2:]...)
}

// A Go turn's Read of an image: the vision gate before the tool runs, the
// image and its file part for a vision model, HEIC and the kill switch to
// Node.
func TestG414ExecNativeReadImage(t *testing.T) {
	tr, _, root := newBashTestTurn(t)
	p := g414Write(t, root, "shot.png", func(b *bytes.Buffer) error { return png.Encode(b, g414Image(40, 30, false)) })
	def := nodebridge.TurnTool{Name: "Read", Native: &nodebridge.TurnNativeTool{Kind: "Read"}}
	yes, no := true, false

	for _, vision := range []*bool{nil, &no} {
		tr.p.TurnVisionInput = vision
		out, handled, err := tr.execNative(def, jsjson.Obj("file_path", p), ai.ToolExecutionOptions{ToolCallID: "r0"})
		s, _ := out.(string)
		if !handled || err != nil || !strings.HasPrefix(s, "Image inspection is unavailable because the active model ") ||
			!strings.HasSuffix(s, " image input. Do not read or retry this image; use a configured vision-capable model or continue with textual evidence.") {
			t.Fatalf("gate: %v %v %v", out, handled, err)
		}
		if mo := tr.modelOutputs["r0"]; mo == nil || mo.Type != "text" || mo.Value != s {
			t.Errorf("gate model output %+v", mo)
		}
	}
	if s := readImageVisionBlock(&no); !strings.Contains(s, "model does not support image") {
		t.Error(s)
	}

	tr.p.TurnVisionInput = &yes
	out, handled, err := tr.execNative(def, jsjson.Obj("file_path", p), ai.ToolExecutionOptions{ToolCallID: "r1"})
	o, _ := out.(*jsjson.Object)
	if !handled || err != nil || o == nil || g414Val(o, "is_image") != true {
		t.Fatalf("vision: %v %v %v", out, handled, err)
	}
	mo := tr.modelOutputs["r1"]
	if mo == nil || mo.Type != "content" || len(mo.Content) != 2 || mo.Content[0].Text != o.GetString("content") ||
		mo.Content[1].Type != "file" || mo.Content[1].MediaType != "image/png" || mo.Content[1].Data.Data != o.GetString("image_base64") {
		t.Fatalf("vision model output %+v", mo)
	}

	heic := filepath.Join(root, "x.heic")
	os.WriteFile(heic, []byte("heic"), 0o644)
	if _, handled, _ := tr.execNative(def, jsjson.Obj("file_path", heic), ai.ToolExecutionOptions{ToolCallID: "r2"}); handled {
		t.Error("HEIC: Go took it")
	}
	t.Setenv("ALMA_NODE_READ_IMAGE", "1")
	if !readNeedsNode(jsjson.Obj("file_path", p)) {
		t.Error("kill switch: Go takes it")
	}
}

func g414Val(v any, k string) any {
	x, _ := v.(*jsjson.Object).Get(k)
	return x
}
