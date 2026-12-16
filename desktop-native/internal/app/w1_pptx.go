package app

// w1_pptx.go: PptxPreview's lightweight OOXML fallback (the server cannot
// render the deck, 422), bounded as pptxPreviewSafety.ts: a 4 MB archive,
// 200 slides, 2 MB per XML part, 32 MB of media, a 30 s download and a
// 15 s parse, each failing with its own message. Each slide keeps its
// shapes' paragraphs as styled runs (bold, italic, size), whether a shape is
// the title or the subtitle, and its pictures (p:pic → the media part). The
// slide draws titles, then subtitles, then the rest, and its pictures under
// the text; a thumbnail without a render is labelled with all its runs.
//
// Also the previews' "{failedLoad…}: {error}" message.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// pptxPreviewSafety.ts
const (
	w1PptMaxBytes      = 4 << 20
	w1PptMaxSlides     = 200
	w1PptMaxXML        = 2 << 20
	w1PptMaxMedia      = 32 << 20
	w1PptParseTimeout  = 15 * time.Second
	w1PptFetchTimeout  = 30 * time.Second
	w1PptNSDrawing     = "http://schemas.openxmlformats.org/drawingml/2006/main"
	w1PptNSPresent     = "http://schemas.openxmlformats.org/presentationml/2006/main"
	w1PptNSRelationshp = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
)

// w1ErrMsg is "{prefix}: {error}", the prefix alone without an error.
func w1ErrMsg(prefix, err string) string {
	if err == "" {
		return prefix
	}
	return prefix + ": " + err
}

type w1PptRun struct {
	text         string
	bold, italic bool
	size         float32 // pt; 0 inherits
}

type w1PptPara struct {
	runs   []w1PptRun
	align  string
	bullet bool
	level  int
}

type w1PptShape struct {
	paras           []w1PptPara
	title, subtitle bool
}

type w1PptSlide struct {
	shapes []w1PptShape
	images []ui.ImageSource
}

// w1PptFallback downloads the deck and parses it within the limits; texts
// is the same deck for the code that counts slides by it.
func (a *App) w1PptFallback(ctx context.Context, cl *api.Client, url string) ([]w1PptSlide, [][]apSlideText, error) {
	b, err := w1PptFetch(ctx, cl, url)
	if err != nil {
		return nil, nil, err
	}
	slides, err := w1ParsePpt(ctx, b, time.Now())
	if err != nil {
		return nil, nil, err
	}
	texts := make([][]apSlideText, len(slides))
	for i, s := range slides {
		for _, sh := range s.shapes {
			t := apSlideText{title: sh.title}
			for _, pr := range sh.paras {
				t.paras = append(t.paras, apSlidePara{text: w1PptParaText(pr), bullet: pr.bullet, level: pr.level, align: pr.align})
			}
			texts[i] = append(texts[i], t)
		}
	}
	return slides, texts, nil
}

// w1PptFetch is the fallback's fetch(src): 30 s, and no more than the
// archive limit kept (the rest only counted, for the message).
func w1PptFetch(ctx context.Context, cl *api.Client, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, w1PptFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := cl.HTTP.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errors.New("Presentation download timed out")
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, errors.New("Failed to fetch presentation")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, w1PptMaxBytes+1))
	if err == nil && len(b) > w1PptMaxBytes {
		rest, _ := io.Copy(io.Discard, resp.Body)
		return nil, w1PptTooLarge(int64(len(b)) + rest)
	}
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return nil, errors.New("Presentation download timed out")
	}
	return b, err
}

// w1PptTooLarge is assertSafePptxFallbackArchive's message.
func w1PptTooLarge(n int64) error {
	return fmt.Errorf("Presentation is too large for the lightweight preview (%d MB; limit %d MB)",
		int64(math.Ceil(float64(n)/1024/1024)), w1PptMaxBytes>>20)
}

// w1ParsePpt is parsePptx.
func w1ParsePpt(ctx context.Context, b []byte, started time.Time) ([]w1PptSlide, error) {
	if len(b) > w1PptMaxBytes {
		return nil, w1PptTooLarge(int64(len(b)))
	}
	active := func() error {
		if ctx.Err() != nil {
			return errors.New("Presentation preview was cancelled")
		}
		if time.Since(started) > w1PptParseTimeout {
			return fmt.Errorf("Presentation lightweight preview timed out after %ds", int(w1PptParseTimeout/time.Second))
		}
		return nil
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, errors.New("unsupported file format")
	}
	files := map[string]*zip.File{}
	type sl struct {
		n    int
		name string
	}
	var order []sl
	for _, f := range zr.File {
		files[f.Name] = f
		rest, ok := strings.CutPrefix(f.Name, "ppt/slides/slide")
		if !ok || !strings.HasSuffix(rest, ".xml") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(rest, ".xml"))
		if err != nil {
			continue
		}
		order = append(order, sl{n, f.Name})
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].n < order[j].n })
	if len(order) == 0 {
		return nil, errors.New("No slides found in presentation")
	}
	if len(order) > w1PptMaxSlides {
		return nil, fmt.Errorf("Presentation has too many slides (%d)", len(order))
	}
	readXML := func(name string) ([]byte, error) {
		rc, err := files[name].Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, w1PptMaxXML+1))
		if len(data) > w1PptMaxXML {
			return nil, fmt.Errorf("%s is too complex for the lightweight preview", name)
		}
		return data, err
	}
	media := map[string]ui.ImageSource{}
	var mediaBytes int64
	resolve := func(target string) (ui.ImageSource, error) {
		name := target
		if !strings.HasPrefix(name, "ppt/") {
			name = "ppt/" + name
		}
		if img, ok := media[name]; ok {
			return img, nil
		}
		f := files[name]
		if f == nil {
			return nil, nil
		}
		rc, err := f.Open()
		if err != nil {
			return nil, nil
		}
		data, _ := io.ReadAll(io.LimitReader(rc, w1PptMaxMedia+1))
		rc.Close()
		mediaBytes += int64(len(data))
		if mediaBytes > w1PptMaxMedia {
			return nil, errors.New("Presentation media is too large to preview safely")
		}
		if err := active(); err != nil {
			return nil, err
		}
		img, err := ui.DecodeImage(data)
		if err != nil {
			img = nil // EMF/WMF and the like: nothing to draw
		} else {
			releaseBitmapPixels(img)
		}
		media[name] = img
		return img, nil
	}
	slides := make([]w1PptSlide, 0, len(order))
	for _, s := range order {
		if err := active(); err != nil {
			return nil, err
		}
		data, err := readXML(s.name)
		if err != nil {
			return nil, err
		}
		rels := map[string]string{}
		relPath := "ppt/slides/_rels/slide" + strconv.Itoa(s.n) + ".xml.rels"
		if files[relPath] != nil {
			rx, err := readXML(relPath)
			if err != nil {
				return nil, err
			}
			rels = w1PptRels(rx)
		}
		shapes, embeds := w1ParseSlideXML(data)
		sl := w1PptSlide{shapes: shapes}
		for _, id := range embeds {
			target, ok := rels[id]
			if !ok {
				continue
			}
			img, err := resolve(target)
			if err != nil {
				return nil, err
			}
			if img != nil {
				sl.images = append(sl.images, img)
			}
		}
		slides = append(slides, sl)
	}
	return slides, nil
}

// w1PptRels maps a slide's relationship ids to their targets ("../" off).
func w1PptRels(b []byte) map[string]string {
	out := map[string]string{}
	d := xml.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := d.Token()
		if err != nil {
			return out
		}
		if t, ok := tok.(xml.StartElement); ok && t.Name.Local == "Relationship" {
			var id, target string
			for _, at := range t.Attr {
				switch at.Name.Local {
				case "Id":
					id = at.Value
				case "Target":
					target = strings.TrimPrefix(at.Value, "../")
				}
			}
			out[id] = target
		}
	}
}

// w1ParseSlideXML is the slide's p:sp shapes (extractParagraphs: each
// a:p's a:r runs, then its a:fld fields) and its p:pic pictures' embeds.
func w1ParseSlideXML(b []byte) ([]w1PptShape, []string) {
	var shapes []w1PptShape
	var embeds []string
	d := xml.NewDecoder(bytes.NewReader(b))
	var (
		sp                            []*w1PptShape // open p:sp, innermost last
		para                          *w1PptPara
		fields                        []w1PptRun
		run                           *w1PptRun
		inFld, inT, inPPr             bool
		hasPPr, buChar, buNone, inPic bool
		picDepth, depth               int
	)
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			ns, name := t.Name.Space, t.Name.Local
			switch {
			case ns == w1PptNSPresent && name == "sp":
				sp = append(sp, &w1PptShape{})
			case ns == w1PptNSPresent && name == "ph" && len(sp) > 0:
				top := sp[len(sp)-1]
				for _, at := range t.Attr {
					if at.Name.Local == "type" {
						top.title = top.title || at.Value == "title" || at.Value == "ctrTitle"
						top.subtitle = top.subtitle || at.Value == "subTitle"
					}
				}
			case ns == w1PptNSPresent && name == "pic":
				if !inPic {
					inPic, picDepth = true, depth
				}
			case ns == w1PptNSDrawing && name == "blip" && inPic:
				for _, at := range t.Attr {
					if at.Name.Local == "embed" && (at.Name.Space == w1PptNSRelationshp || at.Name.Space == "r") {
						embeds = append(embeds, at.Value)
						inPic = false // the first blip of the picture
						break
					}
				}
			case ns != w1PptNSDrawing:
			case name == "p" && len(sp) > 0:
				para = &w1PptPara{}
				fields = nil
				hasPPr, buChar, buNone = false, false, false
			case name == "pPr" && para != nil && !inPPr:
				inPPr, hasPPr = true, true
				for _, at := range t.Attr {
					switch at.Name.Local {
					case "algn":
						para.align = at.Value
					case "lvl":
						para.level, _ = strconv.Atoi(at.Value)
					}
				}
			case (name == "buChar" || name == "buAutoNum") && inPPr:
				buChar = true
			case name == "buNone" && inPPr:
				buNone = true
			case name == "r" && para != nil:
				run = &w1PptRun{}
			case name == "fld" && para != nil:
				inFld = true
				fields = append(fields, w1PptRun{})
			case name == "rPr" && run != nil:
				for _, at := range t.Attr {
					switch at.Name.Local {
					case "b":
						run.bold = at.Value == "1"
					case "i":
						run.italic = at.Value == "1"
					case "sz":
						if n, err := strconv.Atoi(at.Value); err == nil {
							run.size = float32(n) / 100
						}
					}
				}
			case name == "t" && (run != nil || inFld):
				inT = true
			}
		case xml.CharData:
			if !inT {
				break
			}
			if run != nil {
				run.text += string(t)
			} else if inFld && len(fields) > 0 {
				fields[len(fields)-1].text += string(t)
			}
		case xml.EndElement:
			ns, name := t.Name.Space, t.Name.Local
			if inPic && depth == picDepth && ns == w1PptNSPresent && name == "pic" {
				inPic = false
			}
			depth--
			switch {
			case ns == w1PptNSPresent && name == "sp" && len(sp) > 0:
				top := sp[len(sp)-1]
				sp = sp[:len(sp)-1]
				if len(top.paras) > 0 {
					shapes = append(shapes, *top)
				}
			case ns != w1PptNSDrawing:
			case name == "t":
				inT = false
			case name == "pPr":
				inPPr = false
			case name == "r" && run != nil && para != nil:
				para.runs = append(para.runs, *run)
				run = nil
			case name == "fld":
				inFld = false
			case name == "p" && para != nil:
				for _, f := range fields {
					if f.text != "" {
						para.runs = append(para.runs, f)
					}
				}
				if len(para.runs) > 0 && len(sp) > 0 {
					para.bullet = hasPPr && (buChar || (para.level > 0 && !buNone))
					top := sp[len(sp)-1]
					top.paras = append(top.paras, *para)
				}
				para = nil
			}
		}
	}
	return shapes, embeds
}

// w1PptParaText is a paragraph's runs joined.
func w1PptParaText(pr w1PptPara) string {
	var b strings.Builder
	for _, r := range pr.runs {
		b.WriteString(r.text)
	}
	return b.String()
}

// w1PptLabel is a thumbnail's fallbackLabel: every run of the slide joined
// by spaces, or "Slide n".
func w1PptLabel(pp *apPpt, i int) string {
	var parts []string
	if i < len(pp.w1) {
		for _, sh := range pp.w1[i].shapes {
			for _, pr := range sh.paras {
				for _, r := range pr.runs {
					parts = append(parts, r.text)
				}
			}
		}
	} else if i < len(pp.texts) {
		for _, sh := range pp.texts[i] {
			for _, pr := range sh.paras {
				parts = append(parts, pr.text)
			}
		}
	}
	// HTML collapses the joined runs' whitespace.
	if s := strings.Join(strings.Fields(strings.Join(parts, " ")), " "); s != "" {
		return s
	}
	return "Slide " + strconv.Itoa(i+1)
}

// w1PptTextSlide is the fallback slide: titles, subtitles, then the rest
// (each paragraph's runs in their own weight, slant and size), and the
// slide's pictures filling what is left under the text.
func (a *App) w1PptTextSlide(c *ui.Context, p *theme.Palette, pp *apPpt, scale float32) {
	if pp.cur >= len(pp.w1) {
		apPptTextSlide(c, p, pp.texts[pp.cur], scale)
		return
	}
	sl := pp.w1[pp.cur]
	shapes := append([]w1PptShape(nil), sl.shapes...)
	rank := func(s w1PptShape) int {
		switch {
		case s.title:
			return 0
		case s.subtitle:
			return 1
		}
		return 2
	}
	sort.SliceStable(shapes, func(i, j int) bool { return rank(shapes[i]) < rank(shapes[j]) })
	fg := ui.Hex("#18181b")
	if p.Dark {
		fg = ui.Hex("#e5e5e5")
	}
	ui.Column(c.Key("w1txt")).Grow(1).FillWidth().FillHeight().Padding(32.5 * scale).Clip().Children(func() {
		for si, s := range shapes {
			gap := float32(9.75) // mb-3
			if s.title {
				gap = 16.25 // mb-5
			}
			ui.Column(c.Key(si)).FillWidth().Shrink(0).Margin(0, 0, gap*scale, 0).Children(func() {
				for pi, pr := range s.paras {
					size, col := float32(13), fg // the body's 1rem
					if s.title {
						size = 24.375 // text-3xl
					} else if s.subtitle {
						size, col = 16.25, p.MutedForeground // text-xl text-muted-foreground
					}
					al := ui.Start
					switch pr.align {
					case "ctr":
						al = ui.Center
					case "r":
						al = ui.End
					}
					rt := ui.RichText(c.Key(pi)).FontSize(size * scale).LineHeight(1.625).TextColor(col).TextAlign(al).FillWidth().
						PaddingStart(float32(pr.level) * 24 * scale)
					if s.title {
						rt.FontWeight(700).Margin(0, 0, 3.25*scale, 0)
					}
					rt.Children(func() {
						if pr.bullet {
							ui.Text(c, "•  ")
						}
						for _, r := range pr.runs {
							t := ui.Text(c, r.text)
							if r.bold {
								t.FontWeight(700)
							}
							if r.italic {
								t.Italic()
							}
							if r.size > 0 {
								t.FontSize(min(r.size, 48) * 4 / 3 * scale) // pt
							}
						}
					})
				}
			})
		}
		if len(sl.images) == 0 {
			return
		}
		// flex-1 flex items-center justify-center gap-4 min-h-0 mt-2
		ui.Row(c.Key("w1imgs")).Grow(1).FillWidth().MinHeight(0).Margin(6.5*scale, 0, 0, 0).Gap(13 * scale).
			AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			for i, img := range sl.images {
				ui.Image(c.Key(i), img).Grow(1).Shrink(1).MinWidth(0).FillHeight().Fit(ui.Contain).Radius(3.25 * scale)
			}
		})
	})
}
