package app

// What the Outputs panel adds to the files the tools wrote: the files a
// reply hands over by linking them (a path in code, a Markdown link),
// made by a command or anything else the tool calls don't show, and each
// file's own icon, as Finder shows it.

import (
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// outMdLinkRe is a Markdown link's or picture's target.
var outMdLinkRe = regexp.MustCompile(`\]\(\s*(?:<([^<>\n]+)>|([^()<>\s]+))(?:\s+"[^"]*")?\s*\)`)

// outReplyLinks is the files on this computer a reply links, in the order
// they come; code blocks are left out, as in the reply's own file links
// (hdcLinkFilePaths).
func outReplyLinks(text, cwd, home string) []string {
	if !strings.Contains(text, "`") && !strings.Contains(text, "](") {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	take := func(abs string) {
		if abs != "" && !seen[abs] && hdcIsFile(abs) {
			seen[abs] = true
			out = append(out, abs)
		}
	}
	fence := ""
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimLeft(line, " ")
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			continue
		}
		type hit struct {
			at  int
			abs string
		}
		var hits []hit
		if strings.Contains(line, "`") {
			for _, m := range hdcInlineCodeRe.FindAllStringSubmatchIndex(line, -1) {
				code := line[m[2]:m[3]]
				if !hdcCodePathRe.MatchString(code) {
					continue
				}
				p, _, _ := hdcSplitLoc(code)
				hits = append(hits, hit{m[0], hdcResolvePath(p, cwd, home)})
			}
		}
		if strings.Contains(line, "](") {
			for _, m := range outMdLinkRe.FindAllStringSubmatchIndex(line, -1) {
				target := ""
				if m[2] >= 0 {
					target = line[m[2]:m[3]] // <a path with spaces>
				} else {
					target = line[m[4]:m[5]]
				}
				if abs, _, _ := hdcFileLinkPath(target, cwd, home); abs != "" {
					hits = append(hits, hit{m[0], abs})
				}
			}
		}
		if len(hits) > 1 {
			for i := 1; i < len(hits); i++ {
				for j := i; j > 0 && hits[j].at < hits[j-1].at; j-- {
					hits[j], hits[j-1] = hits[j-1], hits[j]
				}
			}
		}
		for _, h := range hits {
			take(h.abs)
		}
	}
	return out
}

// outLinkMemo keeps each reply's links, so a streaming reply is read once
// per change and the others not at all.
type outLinkMemo struct {
	m    map[string]outLinkE
	seen map[string]bool
}

type outLinkE struct {
	n     int
	links []string
}

func (o *outLinkMemo) links(key, text, cwd, home string) []string {
	if o.m == nil {
		o.m, o.seen = map[string]outLinkE{}, map[string]bool{}
	}
	o.seen[key] = true
	if e, ok := o.m[key]; ok && e.n == len(text) {
		return e.links
	}
	l := outReplyLinks(text, cwd, home)
	o.m[key] = outLinkE{len(text), l}
	return l
}

func (o *outLinkMemo) sweep() {
	for k := range o.m {
		if !o.seen[k] {
			delete(o.m, k)
		}
	}
	clear(o.seen)
}

// ---- icons ----

// outIconPNG is nsIconPNG; tests stand in for it.
var outIconPNG = nsIconPNG

type outIco struct {
	img  ui.ImageSource
	done bool
}

var (
	outIcosMu sync.Mutex
	outIcos   = map[string]*outIco{}
)

// outOSIcon is the icon Finder shows for f: the file's own when it is on
// this computer, else that of its kind of file; nil where the system has
// none to give (off macOS), or until it is read in the background.
func (a *App) outOSIcon(f outFile) ui.ImageSource {
	key, byType := f.abs, false
	if key == "" {
		ext := strings.TrimPrefix(filepath.Ext(f.path), ".")
		if ext == "" {
			ext = "txt"
		}
		key, byType = ext, true
	}
	outIcosMu.Lock()
	e := outIcos[key]
	if e == nil {
		e = &outIco{}
		if len(outIcos) > 512 {
			outIcos = map[string]*outIco{}
		}
		outIcos[key] = e
		go func() {
			var img ui.ImageSource
			if b := outIconPNG(key, byType, 128); len(b) > 0 {
				img, _ = ui.DecodeImage(b)
			}
			outIcosMu.Lock()
			e.img, e.done = img, true
			outIcosMu.Unlock()
			if img != nil {
				a.update(func() {})
			}
		}()
	}
	img := e.img
	outIcosMu.Unlock()
	return img
}

// outIcon is f's icon at size: a picture's own thumbnail, the system's
// icon for the file, or its tinted extension where there is neither.
func (a *App) outIcon(c *ui.Context, p *theme.Palette, f outFile, size float32) {
	name := filepath.Base(f.path)
	var img ui.ImageSource
	if _, kind := outKind(name); kind == 1 && f.abs != "" && !strings.HasSuffix(strings.ToLower(name), ".svg") {
		if img = a.outImage(f.abs); img != nil {
			ui.Box(c.Key("thumb")).Size(size, size).Shrink(0).Radius(6).Clip().Background(p.Muted.Alpha(.5)).Children(func() {
				ui.Image(c.Key(f.abs), img).Size(size, size).Fit(ui.Cover)
			})
			return
		}
	}
	if img = a.outOSIcon(f); img != nil {
		ui.Image(c.Key("icon"), img).Size(size, size).Shrink(0).Fit(ui.Contain)
		return
	}
	outBadge(c, p, name, size)
}
