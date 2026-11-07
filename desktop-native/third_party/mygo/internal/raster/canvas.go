package raster

import (
	"encoding/binary"
	"image"
	"sync"

	"github.com/egoist/mygo/internal/scene"
)

// canvasScratch is the image canvases are drawn into before their pixels
// are copied out, kept from one to the next rather than made for each: a
// layer drawn every frame of a fade (package ui's group opacity) would
// otherwise allocate its size in every frame. Windows render on their
// own goroutines, so it is locked.
var canvasScratch struct {
	sync.Mutex
	img Image
}

// drawCanvases draws into their pixels the canvases s draws anew or shows,
// those changed since, each before the canvases and the scene that show
// it.
func drawCanvases(s *scene.Scene) {
	s.EachCanvas(func(c *scene.Image) {
		if c.PixVersion == c.Version() && len(c.Pix) == 4*c.W*c.H {
			return
		}
		cs := c.Scene
		cs.Width, cs.Height = c.W, c.H
		canvasScratch.Lock()
		defer canvasScratch.Unlock()
		img := &canvasScratch.img
		img.Resize(c.W, c.H)
		clear(img.Pix) // the canvas starts transparent
		var r Renderer
		r.d.draw(img, cs, image.Rect(0, 0, c.W, c.H), r.opBounds(cs))
		if len(c.Pix) != 4*c.W*c.H {
			c.Pix = make([]byte, 4*c.W*c.H)
		}
		// From BGRA to the RGBA of images: B and R swap, a pixel at a time.
		for i := 0; i+3 < len(img.Pix); i += 4 {
			v := binary.LittleEndian.Uint32(img.Pix[i:])
			binary.LittleEndian.PutUint32(c.Pix[i:], v&0xff00ff00|v>>16&0xff|v&0xff<<16)
		}
		c.PixVersion = c.Version()
	})
}
