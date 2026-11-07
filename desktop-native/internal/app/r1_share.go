package app

import "strings"

// r1SharePinY is how far below the centred position ShareWindow.tsx's
// preview image sits. TransformComponent's content box is the wrapper's
// size (`!w-full !h-full flex items-center justify-center`) and
// react-zoom-pan-pinch gives it `flex-wrap: wrap`, so an image taller than
// the wrapper is not centred on the cross axis: its wrap line starts at the
// content box's top. centerOnInit centres the content box, so at the
// initial 0.5 zoom the image top sits a quarter of the wrapper down and the
// image runs out of the bottom. The offset is in content coordinates
// (scaled by z), so zooming about the pointer (szZoomAt) stays exact.
func r1SharePinY(s *qwShare, z float32) float32 {
	hi := s.sz.bh - 2 // the wrapper's border
	if hi <= 0 || s.bmpH <= hi {
		return 0
	}
	return z * (s.bmpH - hi) / 2
}

// r1ShareTailPad is the space under an exported assistant bubble's
// markdown. MessageContent is py-0 for assistants, and a paragraph ends
// flush, but a trailing code block keeps its bottom margin inside the
// overflow-clip box (0.75rem in the reference, 10 export px).
func r1ShareTailPad(text string) float32 {
	if strings.HasSuffix(strings.TrimSpace(text), "```") {
		return 9.75
	}
	return 0
}
