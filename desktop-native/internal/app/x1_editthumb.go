package app

// Edit restores an image attachment's thumbnail even when the message's
// bubble has not loaded the image (scrolled out, never drawn, a failed
// first load): filePartsToAttachments carries every file part's url and
// the chip's <img> loads it. w4EditAtts takes the bubble's image when it
// has one; otherwise the image is fetched here and the chip's thumbnail
// filled in when it arrives (the bubble's cache too).

import "github.com/egoist/mygo/ui"

// x1EditThumb fills at.thumb with image u once it loads.
func (a *App) x1EditThumb(at *cmpAtt, u string) {
	if at.thumb != nil || u == "" {
		return
	}
	pic := a.msgPic(u)
	if pic.src != nil {
		at.thumb = pic.src
		return
	}
	if !pic.failed { // loading: one request (z5_picwait.go)
		a.z5PicWait(u, pic, at)
		return
	}
	ws := ""
	if w := a.cvThreadWorkspace(); w != nil {
		ws = w.Path
	}
	client, ctx := a.client, a.ctx
	go func() {
		b, err := msgFetchImage(ctx, client, u, ws)
		var src ui.ImageSource
		if err == nil {
			src, err = ui.DecodeImage(b)
			if err == nil {
				releaseBitmapPixels(src)
			}
		}
		if err != nil {
			return
		}
		a.update(func() {
			if at.thumb == nil {
				at.thumb = src
			}
			if pic.src == nil {
				pic.src, pic.data, pic.failed = src, b, false
			}
		})
	}()
}
