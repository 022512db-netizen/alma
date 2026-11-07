package app

import (
	"testing"

	"github.com/egoist/mygo/transfer"
)

func TestC3HdcClipImage(t *testing.T) {
	sf, sr := c3ClipFormats, c3ClipRead
	t.Cleanup(func() { c3ClipFormats, c3ClipRead = sf, sr })
	clip := map[transfer.Format][]byte{}
	c3ClipFormats = func() []transfer.Format {
		var out []transfer.Format
		for _, f := range []transfer.Format{transfer.Text, "image/jpeg", "image/gif", transfer.PNG} {
			if clip[f] != nil {
				out = append(out, f)
			}
		}
		return out
	}
	c3ClipRead = func(f transfer.Format) ([]byte, error) {
		if b := clip[f]; b != nil {
			return b, nil
		}
		return nil, transfer.ErrFormat
	}

	clip[transfer.Text] = []byte("hello")
	if _, ok := c3HdcClipImage(); ok {
		t.Fatal("text taken as an image")
	}
	clip["image/jpeg"] = []byte{0xff, 0xd8, 0xff}
	clip["image/gif"] = []byte("GIF89a")
	f, ok := c3HdcClipImage()
	if !ok || f.mime != "image/jpeg" || f.name != "" || f.size != 3 {
		t.Fatalf("jpeg: %+v %v", f, ok)
	}
	clip[transfer.PNG] = []byte("\x89PNG")
	if f, ok := c3HdcClipImage(); !ok || f.mime != "image/png" || f.name != "image.png" {
		t.Fatalf("png first: %+v %v", f, ok)
	}
}

func TestC3HdtSimBackground(t *testing.T) {
	if c3HdtSimBg("darwin") != "" || c3HdtSimBg("windows") != "#171717" || c3HdtSimBg("linux") != "#171717" {
		t.Fatal("simulator window background")
	}
}
