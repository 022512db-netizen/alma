package markdown

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/internal/l10n"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// maxMarkdownImages bounds how many decoded markdown images and inline SVGs
// an Options instance keeps cached across documents/threads (alma patch).
const maxMarkdownImages = 96

// imageEntry is an image loading or loaded.
type imageEntry struct {
	mu   sync.Mutex
	src  ui.ImageSource
	err  error
	done bool
	used uint64
}

// imageCache is a bounded LRU cache of markdown images and inline SVGs.
// Its zero value is ready to use.
type imageCache struct {
	mu  sync.Mutex
	m   map[string]*imageEntry
	seq uint64
}

func (ic *imageCache) loadOrStore(key string, limit int) (e *imageEntry, loaded bool) {
	if limit <= 0 {
		limit = maxMarkdownImages
	}
	ic.mu.Lock()
	defer ic.mu.Unlock()
	ic.seq++
	if ic.m == nil {
		ic.m = map[string]*imageEntry{}
	}
	if existing, ok := ic.m[key]; ok {
		existing.used = ic.seq
		return existing, true
	}
	for len(ic.m) >= limit {
		var oldestKey string
		var oldestUsed uint64
		first := true
		for k, v := range ic.m {
			if first || v.used < oldestUsed {
				oldestKey, oldestUsed, first = k, v.used, false
			}
		}
		if first {
			break
		}
		delete(ic.m, oldestKey)
	}
	e = &imageEntry{used: ic.seq}
	ic.m[key] = e
	return e, false
}

// FileImages returns a LoadImage for the files of directory dir, which
// paths without a scheme are relative to: PNG, JPEG, GIF, WebP, BMP and
// SVG. Other addresses do not load.
func FileImages(dir string) func(url string) (ui.ImageSource, error) {
	return func(url string) (ui.ImageSource, error) {
		if strings.Contains(url, "://") || strings.HasPrefix(url, "data:") {
			return nil, os.ErrNotExist
		}
		path := strings.TrimPrefix(url, "file:")
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, filepath.FromSlash(path))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(filepath.Ext(path), ".svg") {
			return ui.ParseSVG(data)
		}
		bm, err := ui.DecodeBitmap(data)
		if err == nil {
			bm.ReleasePixelsOnUpload()
		}
		return bm, err
	}
}

// image returns the image at url once loaded, starting to load it the
// first time.
func (st *viewState) image(c *ui.Context, url string) ui.ImageSource {
	o := st.o
	if o.LoadImage == nil || url == "" {
		return nil
	}
	e, loaded := o.images.loadOrStore(url, maxMarkdownImages)
	if !loaded {
		load, services := o.LoadImage, c.Services()
		go func() {
			src, err := loadSafe(load, url)
			if err == nil {
				if bm, ok := src.(*ui.Bitmap); ok {
					bm.ReleasePixelsOnUpload()
				}
			}
			e.mu.Lock()
			e.src, e.err, e.done = src, err, true
			e.mu.Unlock()
			services.Invalidate()
		}()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.src
}

// images builds a paragraph of images alone: each as large as it is, at
// most as wide as the view, its description showing until it loads.
func (st *viewState) images(c *ui.Context, i int) ui.Element {
	th := &st.th
	in := st.doc.Inlines(i)
	row := ui.Row(c).Wrap().Gap(th.em(0.5)).AlignSelf(ui.Stretch)
	if st.align != ui.Start {
		// Inside an HTML container's align (htmlblock.go).
		row.Justify(st.align)
	}
	return row.Children(func() {
		for k := 0; k < len(in); k = in[k].Next {
			n := &in[k]
			if n.Kind != parser.Image {
				continue
			}
			alt := parser.PlainText(in[k+1 : n.Next])
			src := st.image(c, n.Dest)
			if src == nil || n.Pending {
				label := alt
				if label == "" {
					label = l10n.In(c.Locale()).Image()
				}
				ph := ui.Row(c).Padding(th.em(0.5), th.em(0.75)).Radius(th.em(0.3)).Background(th.CodeBackground)
				ph.Role(ui.RoleImage).Label(alt)
				ph.Children(func() { ui.Text(c, label).TextColor(th.Muted).FontSize(th.em(0.875)) })
				continue
			}
			img := ui.Image(c, src).Radius(th.em(0.3)).MaxWidthPercent(100).Label(alt)
			var w, h float32
			switch s := src.(type) {
			case *ui.Bitmap:
				iw, ih := s.Size()
				w, h = float32(iw), float32(ih)
			case *ui.SVG:
				w, h = s.Size()
			}
			if w > 0 && h > 0 {
				img.AspectRatio(w / h)
			}
			if st.nest != nil {
				// An <img width>, at most as wide as the view.
				if iw := st.nest.widths[n.Dest]; iw > 0 {
					img.Width(iw)
				}
			}
			if n.Title != "" {
				img.Tooltip(n.Title)
			}
		}
	})
}

// inlineSVG shows an HTML block that is an svg element, as browsers do,
// once parsed, or reports false for other blocks and for one that is not
// yet whole or is in error.
func (st *viewState) inlineSVG(c *ui.Context, html string) (ui.Element, bool) {
	src := strings.TrimSpace(html)
	if len(src) < 11 || !strings.EqualFold(src[:4], "<svg") || !strings.HasSuffix(src, "</svg>") {
		return ui.Element{}, false
	}
	if r := src[4]; r != ' ' && r != '>' && r != '\n' && r != '\t' && r != '\r' {
		return ui.Element{}, false
	}
	// Parsing lays out its text, which may first look for the system's
	// fonts: off the UI thread, as an image loads. The key is no URL.
	e, loaded := st.o.images.loadOrStore("\x00svg\x00"+src, maxMarkdownImages)
	if !loaded {
		services := c.Services()
		go func() {
			var svg ui.ImageSource
			err := safely(func() (err error) { svg, err = ui.ParseSVG([]byte(src)); return })
			e.mu.Lock()
			if err == nil {
				e.src = svg
			}
			e.err, e.done = err, true
			e.mu.Unlock()
			services.Invalidate()
		}()
	}
	e.mu.Lock()
	svg, _ := e.src.(*ui.SVG)
	done := e.done
	e.mu.Unlock()
	th := &st.th
	if svg == nil {
		if !done {
			// A placeholder as tall as a line, so that the block does not
			// flash as code.
			return ui.Box(c).Height(th.em(1.5)), true
		}
		return ui.Element{}, false
	}
	img := ui.Image(c, svg).MaxWidthPercent(100).AlignSelf(ui.Start)
	if w, h := svg.Size(); w > 0 && h > 0 {
		img.AspectRatio(w / h)
	}
	return img, true
}

// safely runs fn, a load off the UI thread, with a panic turned into its
// error: on its own goroutine a panic would quit the app.
func safely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("markdown: image: %v", r)
		}
	}()
	return fn()
}

func loadSafe(load func(string) (ui.ImageSource, error), url string) (src ui.ImageSource, err error) {
	err = safely(func() (err error) { src, err = load(url); return })
	return
}
