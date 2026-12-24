package raster

import (
	"image"

	"github.com/egoist/mygo/internal/scene"
)

// MaxPatch is the most pixels a Patch draws at once: what one core draws
// without waking others (workArea).
const MaxPatch = workArea

// maxRestore is the most pixels a patch has decoded again for an image it
// draws, once: a few milliseconds.
const maxRestore = 512 << 10

// Patch draws a small part of scenes, one after the other, into memory of
// about its size, for a renderer that shows it over the frame a GPU drew
// before (package metal's patches).
type Patch struct {
	d    drawer
	mem  *pixels
	img  Image
	area image.Rectangle
	// s holds the operations of the scene that draw in the part being
	// drawn, with bounds where they do, and glyphs theirs.
	s      scene.Scene
	bounds []image.Rectangle
	glyphs []scene.Glyph
}

// CanPatch reports whether the pixels of s within area can be drawn on
// their own at about the cost of their size, bounds being where each
// operation of s draws (scene.Differ.Bounds). They cannot where an
// operation reads far more than it draws there: an effect its backdrop, an
// image blurred the whole of it, one whose owner dropped the pixels once a
// GPU had them its file, unless that is small (maxRestore), and a canvas (scene.NewCanvas) larger than a patch
// all it shows.
func CanPatch(s *scene.Scene, area image.Rectangle, bounds []image.Rectangle) bool {
	if area.Dx()*area.Dy() > MaxPatch || len(bounds) < len(s.Ops) {
		return false
	}
	for i := range s.Ops {
		if bounds[i].Overlaps(area) && !cheap(s, &s.Ops[i]) {
			return false
		}
	}
	return true
}

func cheap(s *scene.Scene, op *scene.Op) bool {
	switch op.Kind {
	case scene.OpHole:
		return false
	case scene.OpImage:
		return op.Blur == 0 && cheapImage(op.Image)
	case scene.OpEffect:
		if int(op.Start) >= len(s.Effects) {
			return true
		}
		fx := &s.Effects[op.Start]
		if fx.Effect == nil || fx.Effect.Pixels == nil || fx.Effect.Backdrop {
			return false
		}
		for _, img := range fx.Images {
			if !cheapImage(img) {
				return false
			}
		}
	}
	return true
}

func cheapImage(img *scene.Image) bool {
	switch {
	case img == nil:
		return true
	case img.Scene == nil && img.Pix == nil && img.Restore != nil:
		// Drawing it has its pixels again, and they stay.
		return img.Decodes > 0 && img.Decodes <= maxRestore
	case img.Scene == nil:
		return len(img.Pix) >= 4*img.W*img.H
	case img.PixVersion == img.Version() && len(img.Pix) == 4*img.W*img.H:
		return true
	case img.W*img.H > MaxPatch:
		return false
	}
	for i := range img.Scene.Ops {
		if !cheap(img.Scene, &img.Scene.Ops[i]) {
			return false
		}
	}
	return true
}

// Draw draws the pixels of s within area, for which CanPatch holds, and
// returns them, as premultiplied BGRA, area.Dy() rows of stride bytes,
// valid until the next Draw. Of the area drawn last it draws only what lies
// in changed anew.
func (p *Patch) Draw(s *scene.Scene, area image.Rectangle, changed, bounds []image.Rectangle) (pix []byte, stride int) {
	area = area.Intersect(image.Rect(0, 0, s.Width, s.Height))
	if area.Empty() {
		return nil, 0
	}
	// The renderers address the pixels of a whole frame. This one's rows
	// are only as long as area's, one after the other, so that area's
	// pixels lie together at the end of memory whose rest is never touched,
	// and takes none.
	stride = 4 * area.Dx()
	at := area.Min.Y*stride + 4*area.Min.X
	n := at + area.Dy()*stride + 4*s.Width
	if area != p.area || s.Width != p.img.W || s.Height != p.img.H {
		p.mem.free()
		p.mem, p.area = allocPixels(n), area
		p.img = Image{W: s.Width, H: s.Height, Stride: stride, Pix: p.mem.b[:n]}
		p.draw(s, area, bounds)
	} else {
		for _, c := range changed {
			if c = c.Intersect(area); !c.Empty() {
				p.draw(s, c, bounds)
			}
		}
	}
	return p.img.Pix[at : at+area.Dy()*stride], stride
}

func (p *Patch) draw(s *scene.Scene, area image.Rectangle, bounds []image.Rectangle) {
	p.collect(s, area, bounds)
	for i := range p.s.Ops {
		drawCanvasesOf(s, &p.s.Ops[i])
	}
	p.d.draw(&p.img, &p.s, area, p.bounds)
}

// collect has p.s draw what s does within area, without the operations that
// miss it: a window's scene has thousands, which drawing would go through,
// and copy when one moves (scene.TranslationFolder), for the few that a
// small area shows.
func (p *Patch) collect(s *scene.Scene, area image.Rectangle, bounds []image.Rectangle) {
	ops := p.s.Ops[:0]
	p.bounds, p.glyphs = p.bounds[:0], p.glyphs[:0]
	effects := false
	for i := range s.Ops {
		op := &s.Ops[i]
		switch op.Kind {
		case scene.OpPushClip:
		case scene.OpPopClip:
			if n := len(ops) - 1; n >= 0 && ops[n].Kind == scene.OpPushClip {
				// Nothing within the clip draws here.
				ops, p.bounds = ops[:n], p.bounds[:n]
				continue
			}
		default:
			if !bounds[i].Overlaps(area) {
				continue
			}
			effects = effects || op.Kind == scene.OpEffect
		}
		ops, p.bounds = append(ops, *op), append(p.bounds, bounds[i])
	}
	p.s = *s
	p.s.Ops, p.s.Canvases = ops, nil
	if effects {
		return // whose masks are glyphs too
	}
	for i := range ops {
		if op := &ops[i]; op.Kind == scene.OpGlyphs {
			from := len(p.glyphs)
			p.glyphs = append(p.glyphs, s.Glyphs[op.Start:op.End]...)
			op.Start, op.End = int32(from), int32(len(p.glyphs))
		}
	}
	p.s.Glyphs = p.glyphs
}

// Release frees what Draw keeps.
func (p *Patch) Release() {
	p.mem.free()
	*p = Patch{}
}

// drawCanvasesOf draws the canvases op shows, as drawCanvases does those of
// a scene.
func drawCanvasesOf(s *scene.Scene, op *scene.Op) {
	one := func(img *scene.Image) {
		if img != nil && img.Scene != nil {
			drawCanvases(&scene.Scene{Canvases: []*scene.Image{img}})
		}
	}
	switch op.Kind {
	case scene.OpImage:
		one(op.Image)
	case scene.OpEffect:
		if int(op.Start) < len(s.Effects) {
			for _, img := range s.Effects[op.Start].Images {
				one(img)
			}
		}
	}
}
