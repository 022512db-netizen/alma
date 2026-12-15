package metal

import (
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func TestSceneOpaqueHelper(t *testing.T) {
	opaque := &scene.Scene{Background: scene.Color{R: 255, G: 255, B: 255, A: 255}}
	if !sceneOpaque(opaque, false) {
		t.Fatal("opaque background without holes should be opaque")
	}
	if sceneOpaque(opaque, true) {
		t.Fatal("scene with web-view holes must not mark CAMetalLayer opaque")
	}
	clear := &scene.Scene{Background: scene.Color{}}
	if sceneOpaque(clear, false) {
		t.Fatal("transparent background must not mark CAMetalLayer opaque")
	}
	semi := &scene.Scene{Background: scene.Color{R: 20, G: 20, B: 20, A: 200}}
	if sceneOpaque(semi, false) {
		t.Fatal("translucent background must not mark CAMetalLayer opaque")
	}

	withHole := &scene.Scene{
		Background: scene.Color{R: 255, G: 255, B: 255, A: 255},
		Ops:        []scene.Op{{Kind: scene.OpFill}, {Kind: scene.OpHole}},
	}
	if !hasHoles(withHole) {
		t.Fatal("expected hasHoles to detect OpHole")
	}
	if sceneOpaque(withHole, hasHoles(withHole)) {
		t.Fatal("scene containing OpHole must not be opaque")
	}
}
