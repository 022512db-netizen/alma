package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The runner's result attachments (PromptAppRunnerContent.tsx): the
// unique file parts in a flex-wrap gap-2 mt-2 row; an image is an
// OptimizedImage (max-h-48 w-auto, rounded-lg, border-black/10
// dark:border-white/10, hover:opacity-90 transition-opacity, invisible
// until it loads) that opens the Lightbox window on click and the image
// menu (Copy Image / Open in Preview / Save Image) on right click; any
// other file is a dashed chip "{filename} ({mediaType})".
//
// promptApp.fontSize: Electron sets it as the content wrapper's CSS
// font-size, and every text below that wrapper (Label, Input, Textarea,
// SelectTrigger, Button, Response, the uploaders) sets its own rem-based
// text-* size, so the override changes no drawn text there. The native
// runner draws the same sizes.

// szPaUniqueFiles is extractUniqueFileParts: the file parts deduplicated
// by URL, without the first image after reasoning when more than one
// image follows it (the model's draft).
func szPaUniqueFiles(parts []api.Part) []api.Part {
	reasoning := -1
	for i, pt := range parts {
		if pt.Type == "reasoning" {
			reasoning = i
			break
		}
	}
	after := 0
	if reasoning >= 0 {
		for _, pt := range parts[reasoning+1:] {
			if pt.Type == "file" && strings.HasPrefix(pt.MediaType, "image/") {
				after++
			}
		}
	}
	skip := after > 1
	var out []api.Part
	seen := map[string]bool{}
	for i, pt := range parts {
		if pt.Type != "file" {
			continue
		}
		if skip && i > reasoning && strings.HasPrefix(pt.MediaType, "image/") {
			skip = false
			continue
		}
		if !seen[pt.URL] {
			seen[pt.URL] = true
			out = append(out, pt)
		}
	}
	return out
}

// szPaFileParts draws the result's attachments.
func (r *qwPaRunner) szPaFileParts(c *ui.Context, p *theme.Palette, m *api.Message, afterText bool) {
	files := szPaUniqueFiles(m.Message.Parts)
	if len(files) == 0 {
		return
	}
	row := ui.Row(c.Key("files")).Wrap().Gap(6.5)
	if afterText {
		row.Margin(-3.25, 0, 0, 0) // mt-2 below the text (the box's gap is 9.75)
	}
	row.Children(func() {
		for i, pt := range files {
			if strings.HasPrefix(pt.MediaType, "image/") {
				r.szPaResultImage(c.Key(i), p, pt.URL, pt.Filename)
				continue
			}
			name := pt.Filename
			if name == "" {
				name = "attachment"
			}
			mt := pt.MediaType
			if mt == "" {
				mt = "file"
			}
			edge, bg := ui.RGBA(0, 0, 0, 0.2), ui.RGBA(0, 0, 0, 0.05)
			if p.Dark {
				edge, bg = ui.RGBA(255, 255, 255, 0.2), ui.RGBA(255, 255, 255, 0.05)
			}
			ui.Box(c.Key(i)).Padding(6.5, 9.75).Radius(radiusMd).Border(1, edge).BorderStyle(ui.BorderDashed).Background(bg).Children(func() {
				ui.Text(c, name+" ("+mt+")").FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground)
			})
		}
	})
}

// szPaResultImage is one OptimizedImage.
func (r *qwPaRunner) szPaResultImage(c *ui.Context, p *theme.Palette, u, filename string) {
	pic := r.pic(u)
	if pic.src == nil {
		return // invisible until it loads
	}
	w, h := ui.ImageSize(pic.src)
	if w <= 0 || h <= 0 {
		return
	}
	if h > 156 {
		w, h = w*156/h, 156
	}
	edge := ui.RGBA(0, 0, 0, 0.1)
	if p.Dark {
		edge = ui.RGBA(255, 255, 255, 0.1)
	}
	img := ui.Image(c, pic.src).Fit(ui.Contain).Width(w).AspectRatio(w/h).MaxWidthPercent(100).
		Radius(qwPaRadiusLg).Border(1, edge).Cursor(ui.CursorPointer).Label(filename)
	op := float32(1)
	if img.Hovered() {
		op = .9
	}
	img.Opacity(img.AnimateWith("op", op, 150*time.Millisecond, ui.CubicBezier(.4, 0, .2, 1)))
	open := func() {
		r.main.gwOpenLightbox([]api.GwImage{{ID: u, MediaType: "image/png", Filename: filename, URL: u}}, 0)
	}
	if img.Clicked() {
		open()
	}
	// The blurred custom image menu (bz_pa_menu.go), as Electron draws it.
	r.bzPaImageMenu(c, p, img, pic, u, filename)
}
