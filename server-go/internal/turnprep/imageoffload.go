package turnprep

import "math"

// ImageOffloadAt is imageOffload.ts's imageOffloadAt(setting): Settings →
// Chat → Advanced chat.imageOffloadAt, the image count that starts the
// old-image offload, half of it going each time; 0 keeps every image.
// Unset or not a number: 16. Below 2: 2.
func ImageOffloadAt(setting any) int {
	f, ok := setting.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 16
	}
	if f <= 0 {
		return 0
	}
	if f >= math.MaxInt32 {
		return math.MaxInt32
	}
	return max(2, int(math.Floor(f)))
}
