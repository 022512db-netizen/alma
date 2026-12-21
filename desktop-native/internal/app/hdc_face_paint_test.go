package app

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// hdcFaceBuilt is hdcFace as it was built for every frame of its bob
// (Keyframes and the cut read at the build), for TestHdcFacePaintsAsBuilt.
// It builds at every frame the window paints, not only on the endless
// animations' grid, so that it shows the pose and face of the moment a
// frame paints, as hdcFace does: the frames painting between the grid's
// (another face cutting in, anything else moving) showed it as it was at
// the last.
func hdcFaceBuilt(c *ui.Context, key string, size, phase float32) {
	c.AnimationFrame()
	box := ui.Box(c.Key(key)).Size(size, size).Shrink(0).TransformOrigin(.5, 1).Perspective(size * 4)
	rest := .9 + phase*.35
	total := .32 + .34 + .7 + rest
	at := func(s float32) time.Duration { return time.Duration(s * float32(time.Second)) }
	kf := func(vals ...float32) []ui.Keyframe {
		times := []float32{0, .32, .66, 1.0, 1.36, total}
		out := make([]ui.Keyframe, len(vals))
		for i, v := range vals {
			out[i] = ui.Keyframe{At: at(times[i]), Value: v, Ease: ui.EaseInOut}
		}
		return out
	}
	rep := ui.KeyframeOptions{Repeat: ui.RepeatForever}
	y := box.Keyframes(hdcBobKey{}, kf(0, .025*size, -.08*size, .01*size, 0, 0), rep)
	sy := box.Keyframes("sy", kf(1, .965, 1.025, .995, 1, 1), rep)
	sx := box.Keyframes("sx", kf(1, 1.035, .975, 1.005, 1, 1), rep)
	rot := box.Keyframes("rot", kf(0, -1.5, -3.5, 2, 0, 0), rep)
	ry := box.Keyframes("ry", kf(0, 4, 8, -3.5, 0, 0), rep)
	box.Translate(0, y).Scale(sx, sy).Rotate(rot).RotateY(ry)
	face := hdcBeatAt(float64(c.Now().UnixNano())/1e9 + float64(phase)*4.3)
	box.Children(func() {
		name := "subagent-face-" + string(rune('0'+face)) + ".png"
		if src := hdcAsset(name); src != nil {
			if !ui.FlatShadows {
				if sh := hdcShadowOf(name, size); sh.src != nil {
					ui.Image(c, sh.src).Absolute().Left(-sh.pad).Top(-sh.pad+hdcShadowDy).Size(size+2*sh.pad, size+2*sh.pad).Fit(ui.FillBox).PassThrough()
				}
			}
			ui.Image(c, src).Absolute().Left(0).Top(0).Size(size, size).Fit(ui.FillBox)
		}
	})
}

// TestHdcFacePaintsAsBuilt: the subagent faces, bobbing and cut as they
// paint, show at every frame the pixels they did built every frame (but
// for rounding at an edge pixel or two), with and without their shadows, alone and in
// a group's layer; alone they build nothing while they bob, and under
// reduced motion they stand still and ask for no frames.
func TestHdcFacePaintsAsBuilt(t *testing.T) {
	saved := ui.FlatShadows
	defer func() { ui.FlatShadows = saved }()
	type face struct {
		size, phase float32
	}
	faces := []face{{20, 0}, {32, .9}, {28, 1.8}}
	for _, flat := range []bool{false, true} {
		ui.FlatShadows = flat
		for _, group := range []bool{false, true} {
			const cell = 60
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(ui.Hex("#202024")).Children(func() {
					for i, f := range faces {
						for j, built := range []bool{true, false} {
							host := ui.Box(c.Key(i*2+j)).Absolute().Left(float32(i*cell)+14).Top(float32(j*cell)+14).Size(f.size, f.size)
							if group {
								host.Opacity(.8)
							}
							host.Children(func() {
								if built {
									hdcFaceBuilt(c, "f", f.size, f.phase)
								} else {
									hdcFace(c, "f", f.size, f.phase)
								}
							})
						}
					}
				})
			}, len(faces)*cell, 2*cell)
			tt.SetScale(2)
			tt.SetRefreshRate(120)
			tt.Frame()
			changed := false
			var first []byte
			snapped := 0
			for step := range 400 {
				img := tt.Image()
				for i := range faces {
					a := hdcFaceCrop(img, i*cell, 0, cell, 2)
					b := hdcFaceCrop(img, i*cell, cell, cell, 2)
					// The two rows sit 60 DIPs apart, where the same transform
					// rounds a coverage step otherwise at a few edge pixels (as
					// two built rows do): a wrong face or pose differs far more.
					px, most := hdcFacePxDiff(a, b)
					if group && most <= 48 && most > 2 {
						// In a layer a pose within rounding of the rest one
						// (1e-4) paints untransformed, snapped to whole pixels:
						// summed in another order, built and painted fall on
						// either side of it now and then, a frame apart.
						snapped++
						most = 0
					}
					if most > 2 || snapped > 6 {
						t.Fatalf("flat %v, group %v: face %d at step %d painted otherwise than built: %d px by up to %d", flat, group, i, step, px, most)
					}
					if i == 1 {
						if first == nil {
							first = a
						} else if !bytes.Equal(first, a) {
							changed = true
						}
					}
				}
				tt.Advance(17 * time.Millisecond)
			}
			if !changed {
				t.Errorf("flat %v, group %v: the face never moved", flat, group)
			}
		}
	}
	// Alone, they bob and change face without building the view.
	builds := 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		for i, f := range faces {
			ui.Box(c.Key(i)).Absolute().Left(float32(i*60)+14).Top(14).Size(f.size, f.size).Children(func() {
				hdcFace(c, "f", f.size, f.phase)
			})
		}
	}, 200, 80)
	tt.SetRefreshRate(120)
	tt.Frame()
	b0, i0 := builds, bytes.Clone(tt.Image().Pix)
	tt.Advance(2 * time.Second)
	if builds != b0 {
		t.Errorf("the faces built the view %d times in 2s of bobbing, want 0", builds-b0)
	}
	if bytes.Equal(i0, tt.Image().Pix) {
		t.Error("the faces did not move")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	i1 := bytes.Clone(tt.Image().Pix)
	tt.Advance(5 * time.Second)
	if tt.FramePending() || !bytes.Equal(i1, tt.Image().Pix) {
		t.Error("under reduced motion the faces still move")
	}
}

// hdcFacePxDiff returns how many pixels of a and b differ, and by how much at
// most in a channel.
func hdcFacePxDiff(a, b []byte) (px, most int) {
	for k := 0; k+3 < len(a) && k+3 < len(b); k += 4 {
		d := 0
		for q := range 4 {
			v := int(a[k+q]) - int(b[k+q])
			d = max(d, v, -v)
		}
		if d > 0 {
			px++
			most = max(most, d)
		}
	}
	return px, most
}

// hdcFaceCrop returns the pixels of the cell w DIPs square at x, y, at scale s.
func hdcFaceCrop(img *image.RGBA, x, y, w int, s int) []byte {
	r := image.Rect(x*s, y*s, (x+w)*s, (y+w)*s).Intersect(img.Bounds())
	var out []byte
	for row := r.Min.Y; row < r.Max.Y; row++ {
		i := img.PixOffset(r.Min.X, row)
		out = append(out, img.Pix[i:i+4*r.Dx()]...)
	}
	return out
}
