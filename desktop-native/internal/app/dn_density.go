package app

// dnLH is the density line-height in px for text of size fs that has no
// leading-* of its own and so inherits body's
// line-height: var(--ui-density-line-height) (index.css): plain
// font-medium / text-[11px] / text-[10px] labels, empty states and badges.
// Compact (1.4) is the measured default, so at compact it equals the
// fs*1.4 the kits were written with.
func dnLH(fs float32) float32 { return fs * czDenLH() }
