package app

import "github.com/egoist/mygo/ui"

// n1FaviconDraw draws a link's favicon (2d7001ac): in dark mode on a white
// plate with 1px inset (dark:bg-white dark:p-px), so a dark mark such as
// GitHub's still reads. dark is the palette's (p.Dark).
func n1FaviconDraw(p *ui.Painter, ir ui.Rect, src ui.ImageSource, dark bool) {
	if !dark {
		p.Clip(ir, 3, func() { p.Image(src, ir, ui.Contain) })
		return
	}
	p.Fill(ir, ui.RGB(255, 255, 255), 3)
	in := ui.Rect{X: ir.X + 1, Y: ir.Y + 1, W: ir.W - 2, H: ir.H - 2}
	p.Clip(in, 2, func() { p.Image(src, in, ui.Contain) })
}
