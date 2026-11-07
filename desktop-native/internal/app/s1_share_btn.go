package app

// s1ShareBtn is the geometry of ShareWindow's Buttons under index.css's
// density rules, as measured in the Electron reference (r1-out/share):
// padding-inline is --ui-density-control-padding-x (0.9rem = 11.7), 0.25rem
// less with an icon (8.45); sm is 0.15rem less (9.75). Every size is
// rounded-xl (12.125). The icon carries mr-2 on top of the gap-2.
type s1ShareBtn struct {
	h, px, radius, iconMargin float32
}

func s1ShareBtnGeom(sm, icon bool) s1ShareBtn {
	g := s1ShareBtn{h: swControlH, px: 11.7, radius: 12.125, iconMargin: 6.5}
	if icon {
		g.px = 8.45
	}
	if sm {
		g.h, g.px = 26, 9.75
	}
	return g
}
