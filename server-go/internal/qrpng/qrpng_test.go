package qrpng

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"strings"
	"testing"
)

func TestDataURL(t *testing.T) {
	for _, c := range []struct {
		text string
		size int
	}{{"hello", 21}, {strings.Repeat("a", 14), 21}, {strings.Repeat("a", 15), 25}, {"https://open.feishu.cn/page/cli?code=abcdef", 33}} {
		if got := Size(c.text); got != c.size {
			t.Fatalf("Size(%q) = %d, want %d", c.text, got, c.size)
		}
	}
	d, ok := DataURL("https://liteapp.weixin.qq.com/q/abc", 256, 2)
	if !ok || !strings.HasPrefix(d, "data:image/png;base64,") {
		t.Fatalf("DataURL %.40s %v", d, ok)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(d, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 256 || b.Dy() != 256 {
		t.Fatalf("bounds %v", b)
	}
	dark := func(x, y int) bool { r, _, _, _ := img.At(x, y).RGBA(); return r < 0x8000 }
	if dark(1, 1) {
		t.Fatal("margin is dark")
	}
	// The finder pattern's corner, just inside the 2-module margin.
	scale := 256.0 / float64(Size("https://liteapp.weixin.qq.com/q/abc")+4)
	if c := int(2*scale + scale/2); !dark(c, c) {
		t.Fatal("finder corner is light")
	}
	if _, ok := DataURL(strings.Repeat("x", 2400), 320, 2); ok {
		t.Fatal("too long for version 40-M")
	}
}
