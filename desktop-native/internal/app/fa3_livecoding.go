package app

// fa3_livecoding.go: LiveCodingVisualization's idle bars. Electron draws
// them from the isPlaying/theme effect, and the canvas' ResizeObserver,
// whose first callback comes after that effect, resets the canvas: a
// freshly opened window's strip is blank, and the bars show once a
// pattern stops or the theme changes, until the strip next resizes.

import "sync"

type fa3LiveIdle struct {
	played bool    // s.playing has been seen
	dark   int8    // the theme last seen: 1 light, 2 dark
	w      float32 // the strip's width when the bars were drawn
	shown  bool
}

var fa3LiveIdles sync.Map // *gwlState → *fa3LiveIdle

// fa3LiveIdleBars tells whether the headless strip shows the idle bars
// at width w.
func fa3LiveIdleBars(s *gwlState, dark bool, w float32) bool {
	v, _ := fa3LiveIdles.LoadOrStore(s, &fa3LiveIdle{})
	st := v.(*fa3LiveIdle)
	d := int8(1)
	if dark {
		d = 2
	}
	switch {
	case s.playing:
		st.played, st.shown = true, false
	case st.played:
		// Stopped: the effect draws the bars.
		st.played, st.shown, st.w = false, true, w
	case st.dark != 0 && st.dark != d:
		st.shown, st.w = true, w
	case st.shown && st.w != w:
		st.shown = false // resized: the canvas is reset
	}
	st.dark = d
	return st.shown && !s.playing
}
