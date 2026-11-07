package app

// The WebRTC video of a remote screen or a simulator, where the build has
// a decoder (herdr.RTCVideoSupported): one bitmap per screen, updated in
// place with each new frame, as origin's <video> element plays the
// stream. Without video, the stills show (hdtStill).

import (
	"image"

	"github.com/egoist/mygo/ui"
)

type hdtVideo struct {
	bmp *ui.Bitmap
	seq uint64
}

// hdtVideoFrame shows the newest frame, when there is a new one, in
// place of the picture. The frame must reach Update once taken: the
// decoder writes the buffer the bitmap held before it.
func hdtVideoFrame(v *hdtVideo, img *ui.ImageSource, w, h *float32, frame *image.RGBA, seq uint64) {
	if frame == nil || seq == v.seq {
		return
	}
	v.seq = seq
	if v.bmp == nil {
		v.bmp = ui.NewBitmap(frame)
	} else {
		v.bmp.Update(frame)
	}
	*img = v.bmp
	*w, *h = ui.ImageSize(v.bmp)
}
