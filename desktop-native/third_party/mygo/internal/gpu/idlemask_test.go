package gpu

import (
	"image"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

// TestDropIdleMasksCountsCapacity: a mask that shrank (scene.Image.Resize
// keeps its pixels' capacity) holds the memory of its largest size, and
// the idle budget counts that, so slots that once covered a window are
// not kept by the hundred under it.
func TestDropIdleMasksCountsCapacity(t *testing.T) {
	const big, small = 1000, 10 // a 1000×1000 mask shrunk to 10×10
	var b Builder
	b.frame = 100
	for i := range 40 {
		img := scene.NewImageRGBA(big, big, make([]byte, 4*big*big))
		img.Resize(small, small)
		b.maskSlots = append(b.maskSlots, clipMaskSlot{area: image.Rect(i, 0, i+small, small), image: img, frame: uint64(i)})
	}
	const budget = 32 << 20
	b.dropIdleMasks(budget)
	held := 0
	for _, m := range b.maskSlots {
		held += cap(m.image.Pix)
	}
	if held > budget {
		t.Fatalf("idle masks hold %d bytes in %d slots, over the %d budget", held, len(b.maskSlots), budget)
	}
	if len(b.maskSlots) == 0 {
		t.Fatal("dropped every idle mask: the budget holds some")
	}
}
