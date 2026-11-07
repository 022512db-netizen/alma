package app

// Download as SVG saves the infographic as vector SVG, as
// infographic-block.tsx's handleDownloadSvg serializes the rendered
// <svg>: the diagram is drawn again into mygo's SVG renderer
// (ui.RenderSVG), its cards, bars, slices and lines as SVG shapes and its
// words as SVG text; only item icons stay pictures.

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// x1IgSVG is the diagram of doc, w×h DIPs, as an SVG document.
func x1IgSVG(doc *igDoc, dark bool, w, h float32) []byte {
	if doc == nil || w <= 0 || h <= 0 {
		return nil
	}
	p := paletteLight
	bg := p.Popover
	if dark {
		p = paletteDark
		bg = p.Background
	}
	return ui.RenderSVG(func(c *ui.Context) {
		ui.Column(c).Fill().Background(bg).AlignItems(ui.Center).Children(func() { igDraw(c, p, doc) })
	}, int(w+0.99), int(h+0.99), 2)
}

// x1IgDownloadSVG saves infographic.svg (link.download) through the save
// dialog, under ~/Downloads.
func (a *App) x1IgDownloadSVG(svg []byte) {
	if svg == nil || a.win == nil {
		return
	}
	win := a.win
	go func() {
		dir, _ := os.UserHomeDir()
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, DefaultPath: filepath.Join(dir, "Downloads", "infographic.svg")})
		if err != nil || path == "" {
			return
		}
		if err := os.WriteFile(path, svg, 0o644); err != nil {
			a.update(func() { a.showError(err.Error()) })
		}
	}()
}
