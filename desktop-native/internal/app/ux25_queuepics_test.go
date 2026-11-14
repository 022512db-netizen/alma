package app

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A queued message's image shows as a thumbnail that opens the lightbox,
// and so does the composer's own image chip.
func TestUx25QueuePics(t *testing.T) {
	a, _ := liveApp()
	a.defaultModel = "p:m"
	id := a.current
	a.handleEvent(ev("message_added", mustMsg("m1", "user", "hello", 0)))
	tt := ui.NewTester(a.View, 1100, 760)
	thumb := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	pic := &cmpAtt{id: "i1", name: "shot.png", mediaType: "image/png", dataURL: "http://127.0.0.1:1/u/shot.png", thumb: thumb}
	a.cmp.queue[id] = []*cmpQueued{{id: "q1", content: "look", atts: []*cmpAtt{pic}}}
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	lb := &a.msgState().media.lb
	if err := tt.Click("shot.png"); err != nil {
		t.Fatalf("no thumbnail: %v %q", err, tt.Texts())
	}
	tt.Frame()
	if !lb.img.lb.open || len(lb.img.lb.imgs) != 1 || lb.img.lb.imgs[0].url != pic.dataURL {
		t.Fatalf("the thumbnail did not open the lightbox: %+v", lb.img.lb.imgs)
	}
	// With no text, the thumbnail is the message: no "[1 file(s)]" beside it.
	if l := ux25QueueLabel(&cmpQueued{atts: []*cmpAtt{pic}}); l != "" {
		t.Fatalf("an image-only queued message reads %q", l)
	}
	doc := &cmpAtt{id: "d1", name: "a.pdf", mediaType: "application/pdf"}
	if l := ux25QueueLabel(&cmpQueued{atts: []*cmpAtt{pic, doc}}); !strings.Contains(l, "1 ") {
		t.Fatalf("a queued message with a picture and a PDF reads %q", l)
	}

	// The composer's chip.
	lb.img.lb.open = false
	a.cmp.queue[id] = nil
	chip := &cmpAtt{id: "i2", name: "draft.png", mediaType: "image/png", dataURL: "http://127.0.0.1:1/u/draft.png", thumb: thumb}
	a.cmp.atts[id] = []*cmpAtt{chip}
	tt.Frame()
	tt.Frame()
	if err := tt.Click("draft.png"); err != nil {
		t.Fatalf("no chip: %v", err)
	}
	tt.Frame()
	if !lb.img.lb.open || lb.img.lb.imgs[0].url != chip.dataURL {
		t.Fatal("the chip did not open the lightbox")
	}
	// An upload still running has nothing to show yet.
	if ux25AttViewable(&cmpAtt{mediaType: "image/png", uploading: true}) {
		t.Fatal("an uploading image counts as viewable")
	}
}
