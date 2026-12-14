package text

import (
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// When a full MaskAtlas cannot repack all live glyphs and masks at its
// current size because of shelf fragmentation, MakeRoom must grow the atlas
// (while below MaxAtlasSize) before falling back to clearing cached masks.
func TestMakeRoomGrowsBeforeDroppingMasks(t *testing.T) {
	s := &System{
		masks:      map[uint64]*atlasEntry{},
		transient:  map[uint64]GlyphImage{},
		recent:     map[uint64]uint64{},
		MaskAtlas:  scene.NewAtlas(1, 64, 64),
		ColorAtlas: scene.NewAtlas(4, 1, 1),
	}
	buf := make([]byte, 32*32)
	drawRect := func(w, h int) func() (int, int, []byte) {
		return func() (int, int, []byte) {
			return w, h, buf[:w*h]
		}
	}
	// Promote lasting masks across two frames, then fill MaskAtlas past
	// capacity so MakeRoom must repack/grow.
	s.BeginFrame()
	for k := uint64(1); k <= 8; k++ {
		s.Mask(k, drawRect(16, 4+int(k)))
	}
	s.EndFrame()
	s.BeginFrame()
	for k := uint64(1); k <= 8; k++ {
		s.Mask(k, drawRect(16, 4+int(k)))
	}
	for k := uint64(9); !s.Full() && k < 64; k++ {
		s.Mask(k, drawRect(20, 10+int(k%7)))
	}
	if !s.Full() {
		t.Fatal("expected MaskAtlas to fill up")
	}
	keptBefore := len(s.masks)
	if keptBefore == 0 {
		t.Fatal("expected lasting masks before MakeRoom")
	}
	s.MakeRoom()
	if len(s.masks) != keptBefore {
		t.Fatalf("MakeRoom dropped lasting masks (%d -> %d) at atlas %dx%d instead of growing",
			keptBefore, len(s.masks), s.MaskAtlas.W, s.MaskAtlas.H)
	}
	if s.MaskAtlas.W <= 64 || s.MaskAtlas.H <= 64 {
		t.Fatalf("expected MakeRoom to grow atlas past 64x64, got %dx%d", s.MaskAtlas.W, s.MaskAtlas.H)
	}
}
