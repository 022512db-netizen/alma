package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
)

// Element inspect's enrichment (IabManager.handleInspectPick,
// electron/tools/iabManager.ts:1098-1222): each picked element gets its
// matched CSS rules and inline style, each pick a thumbnail for its card
// (cardShot, uploaded to the attachment cache so only a URL rides in the
// message), and a drawn region a screenshot of exactly the box, attached
// to the message as an image (Chat.tsx regionShots). The message then
// carries them as buildElementPickMessage does (src/atoms/elementPick.ts).
//
// Electron reads the rules through CDP's CSS domain, which mygo's engines
// don't expose; the page's CSSOM gives the same rules (author origin,
// cascade order, the last 24, cssText collapsed and cut at 500) with each
// rule's source as its stylesheet's URL and, when the sheet's text can be
// fetched, the rule's line.

// x3PickExtra is a PickedElementItem's cssRules, inlineStyle, regionShot
// and cardShot (bpPickEl.x3).
type x3PickExtra struct {
	cssRules    []x3CSSRule
	inlineStyle string
	regionShot  bool   // a region screenshot is attached to the message
	cardShot    string // the thumbnail's attachment-cache URL
}

// x3CSSRule is PickedElementCssRule.
type x3CSSRule struct {
	Selector string `json:"selector"`
	Source   string `json:"source"`
	CSSText  string `json:"cssText"`
}

// x3PickCSSLines is buildElementPickMessage's CSS lines of a DOM pick
// (bp_inspect.go bpPickLines, after the React line).
func x3PickCSSLines(el *bpPickEl, ind string) []string {
	var l []string
	if len(el.x3.cssRules) > 0 {
		l = append(l, ind+"- matched CSS rules (cascade order, later rules win):")
		for i, r := range el.x3.cssRules {
			src := ""
			if r.Source != "" {
				src = " — " + r.Source
			}
			l = append(l, fmt.Sprintf("%s  %d. %s%s { %s }", ind, i+1, r.Selector, src, r.CSSText))
		}
	}
	if el.x3.inlineStyle != "" {
		l = append(l, ind+"- inline style: "+el.x3.inlineStyle)
	}
	return l
}

// x3PickRegionLines is the region's screenshot line.
func x3PickRegionLines(el *bpPickEl, ind string) []string {
	if el.x3.regionShot {
		return []string{ind + "- a screenshot of exactly this region is attached as an image on this message"}
	}
	return nil
}

// x3PickCard is the card's src (shortSource) and sh.
func x3PickCard(el *bpPickEl) (src, sh string) {
	raw := ""
	if el.React != nil {
		raw = el.React.Source
	}
	if raw == "" {
		for _, r := range el.x3.cssRules {
			if r.Source != "" && !strings.HasPrefix(r.Source, "inline") {
				raw = r.Source
				break
			}
		}
	}
	if raw != "" {
		if i := strings.LastIndexAny(raw, `/\`); i >= 0 && i < len(raw)-1 {
			raw = raw[i+1:]
		}
		src = hoTruncate(raw, 42)
	}
	if !strings.HasPrefix(el.x3.cardShot, "data:") {
		sh = el.x3.cardShot
	}
	return src, sh
}

// x3InspectSubmit enriches a batch the picker is done with and stages it
// in the composer (pk_stage.go; bp_inspect.go bpInspectPicked). The page
// work and uploads run off the UI thread.
func (a *App) x3InspectSubmit(t *bpTab, items []bpPickEl) {
	key, url, title, v, cl := a.current, t.url, t.title, t.view, a.client
	if x := a.artConv(); x.herdr() {
		a.x3InspectHerdr(x, v, items, url, title) // art_conv.go: the herdr chat's composer
		return
	}
	if v == nil {
		a.pkStage(key, items, url, title, nil)
		return
	}
	token := time.Now().UnixMilli()
	go func() {
		pg := v.Page()
		x3Provenance(pg, items, url)
		// The overlay tore itself down before reporting; let that paint.
		_, _ = pg.Eval(brIabPaintJS)
		inner, _ := pg.Eval(`window.innerWidth`)
		var shot image.Image
		if raw, err := v.CapturePage(); err == nil {
			shot, _ = png.Decode(bytes.NewReader(raw))
		}
		cssW, _ := inner.(float64)
		atts := map[int]*cmpAtt{}
		for i := range items {
			it := &items[i]
			if cl == nil || shot == nil {
				break
			}
			if b := x3CropShot(shot, cssW, it.Rect, 360); b != nil {
				if up, err := cl.CmpUploadImage(a.ctx, b, "image/png"); err == nil {
					it.x3.cardShot = up.URL
				}
			}
			if it.Kind != "region" {
				continue
			}
			b := x3CropShot(shot, cssW, it.Rect, 1600)
			if b == nil {
				continue
			}
			up, err := cl.CmpUploadImage(a.ctx, b, "image/png")
			if err != nil {
				continue // best effort: the structured block still sends
			}
			at := &cmpAtt{name: fmt.Sprintf("region-pick-%d-%d.png", token, i+1), mediaType: "image/png", size: int64(len(b)), dataURL: up.URL}
			if img, err := png.Decode(bytes.NewReader(b)); err == nil {
				at.thumb = ui.NewBitmap(img)
			}
			atts[i] = at
			it.x3.regionShot = true
		}
		a.update(func() {
			ids := map[int]string{}
			for i := range items {
				if at := atts[i]; at != nil {
					a.cmpAppend(key, at)
					ids[i] = at.id
				}
			}
			a.pkStage(key, items, url, title, ids)
		})
	}()
}

// x3Provenance gives each element pick its matched CSS rules and inline
// style (off the UI thread).
func x3Provenance(pg z4Evaler, items []bpPickEl, url string) {
	for i := range items {
		if items[i].Kind == "region" {
			continue
		}
		r, err := z4Provenance(pg, i, url) // z4_inspect.go: cross-origin sheets
		if s, ok := r.(string); ok && err == nil {
			var prov struct {
				CSSRules    []x3CSSRule `json:"cssRules"`
				InlineStyle string      `json:"inlineStyle"`
			}
			if json.Unmarshal([]byte(s), &prov) == nil {
				items[i].x3.cssRules, items[i].x3.inlineStyle = prov.CSSRules, prov.InlineStyle
			}
		}
	}
}

// x3InspectHerdr is a pick in a herdr chat's dock: the block and its
// region shots staged in the pane's composer, the shots going up to the
// pane's computer as its own attachments do. The agent reads files, not
// Alma's upload URLs, so the element cards carry no shot.
func (a *App) x3InspectHerdr(x artConv, v *mygo.WebView, items []bpPickEl, url, title string) {
	if v == nil {
		x.stage(bpPickMessage(items, url, title), nil)
		return
	}
	token := time.Now().UnixMilli()
	go func() {
		pg := v.Page()
		x3Provenance(pg, items, url)
		_, _ = pg.Eval(brIabPaintJS)
		inner, _ := pg.Eval(`window.innerWidth`)
		var shot image.Image
		if raw, err := v.CapturePage(); err == nil {
			shot, _ = png.Decode(bytes.NewReader(raw))
		}
		cssW, _ := inner.(float64)
		pngs := map[string][]byte{}
		for i := range items {
			if items[i].Kind != "region" || shot == nil {
				continue
			}
			if b := x3CropShot(shot, cssW, items[i].Rect, 1600); b != nil {
				pngs[fmt.Sprintf("region-pick-%d-%d.png", token, i+1)] = b
				items[i].x3.regionShot = true
			}
		}
		a.update(func() { x.stage(bpPickMessage(items, url, title), pngs) })
	}()
}

// x3CropShot is captureRegionShot: the page capture cut to a viewport rect
// (CSS pixels; the capture is in device pixels, cssW wide in CSS pixels),
// its long edge at most maxEdge, as PNG. nil for an empty or off-view rect.
func x3CropShot(shot image.Image, cssW float64, rect *bpPickRect, maxEdge int) []byte {
	if shot == nil || rect == nil || !(rect.Width > 0) || !(rect.Height > 0) {
		return nil
	}
	b := shot.Bounds()
	scale := 1.0
	if cssW > 0 {
		scale = float64(b.Dx()) / cssW
	}
	x := math.Max(0, math.Round(rect.X))
	y := math.Max(0, math.Round(rect.Y))
	w := math.Max(1, math.Round(rect.Width))
	h := math.Max(1, math.Round(rect.Height))
	r := image.Rect(int(math.Round(x*scale)), int(math.Round(y*scale)), int(math.Round((x+w)*scale)), int(math.Round((y+h)*scale))).Add(b.Min).Intersect(b)
	if r.Empty() {
		return nil
	}
	var out draw.Image = image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), shot, r.Min, draw.Src)
	if long := max(r.Dx(), r.Dy()); long > maxEdge {
		nw, nh := maxEdge, int(math.Round(float64(r.Dy())*float64(maxEdge)/float64(r.Dx())))
		if r.Dy() > r.Dx() {
			nw, nh = int(math.Round(float64(r.Dx())*float64(maxEdge)/float64(r.Dy()))), maxEdge
		}
		small := image.NewRGBA(image.Rect(0, 0, max(1, nw), max(1, nh)))
		xdraw.CatmullRom.Scale(small, small.Bounds(), out, out.Bounds(), draw.Src, nil)
		out = small
	}
	var buf bytes.Buffer
	if png.Encode(&buf, out) != nil {
		return nil
	}
	return buf.Bytes()
}

// x3ProvenanceJS is resolveCssProvenance over the CSSOM for
// window.__almaIabInspectPickedEls[i]: the author rules matching the
// element (through @media, @supports, @layer, @container and @import),
// in cascade order (specificity, then source order), each with its
// sheet's URL and, when the sheet's text is readable, the rule's line;
// inline <style> sheets are the document's, as CDP names them.
const x3ProvenanceJS = `(async (index) => {
  const el = (window.__almaIabInspectPickedEls || [])[index];
  if (!el || el.nodeType !== 1) return '';
  const strip = (s) => s.replace(/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'/g, '""');
  const splitTop = (s) => { const out = []; let d = 0, cur = ''; for (const ch of s) { if (ch === '(' || ch === '[') d++; else if (ch === ')' || ch === ']') d--; if (ch === ',' && d === 0) { out.push(cur); cur = ''; } else cur += ch; } if (cur.trim()) out.push(cur); return out; };
  const spec = (sel) => {
    let a = 0, b = 0, c = 0;
    let s = strip(sel);
    s = s.replace(/:where\((?:[^()]|\([^()]*\))*\)/g, '');
    s = s.replace(/:(?:is|not|has|matches)\(((?:[^()]|\([^()]*\))*)\)/g, (_, inner) => { let best = [0, 0, 0]; for (const p of splitTop(inner)) { const v = spec(p); if (v[0] > best[0] || (v[0] === best[0] && (v[1] > best[1] || (v[1] === best[1] && v[2] > best[2])))) best = v; } a += best[0]; b += best[1]; c += best[2]; return ' '; });
    s = s.replace(/\[[^\]]*\]/g, () => { b++; return ' '; });
    s = s.replace(/::[\w-]+(\([^)]*\))?/g, () => { c++; return ' '; });
    s = s.replace(/:[\w-]+(\([^)]*\))?/g, () => { b++; return ' '; });
    s = s.replace(/#[\w-]+/g, () => { a++; return ' '; });
    s = s.replace(/\.[\w-]+/g, () => { b++; return ' '; });
    for (const t of s.split(/[\s>+~|]+/)) if (/^[a-zA-Z][\w-]*$/.test(t)) c++;
    return [a, b, c];
  };
  const texts = new Map();
  const textOf = async (url) => { if (!url) return null; if (!texts.has(url)) texts.set(url, fetch(url, { cache: 'force-cache', credentials: 'include' }).then(r => r.ok ? r.text() : null).catch(() => null)); return texts.get(url); };
  const escRe = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const lineOf = (text, from, selector, nth) => {
    if (text == null) return undefined;
    const parts = selector.split(',').map(p => p.trim().split(/\s+/).map(escRe).join('\\s+'));
    let re; try { re = new RegExp(parts.join('\\s*,\\s*') + '\\s*\\{', 'g'); } catch { return undefined; }
    re.lastIndex = from; let m, k = 0;
    while ((m = re.exec(text))) {
      if (k++ !== nth) continue;
      let n = 1; for (let i = 0; i < m.index; i++) if (text.charCodeAt(i) === 10) n++;
      // The block as written (CDP's cssText is the source text; WebKit's
      // CSSOM spells shorthands out).
      let d = 1, i = re.lastIndex;
      for (; i < text.length && d > 0; i++) { const ch = text[i]; if (ch === '{') d++; else if (ch === '}') d--; }
      const body = d === 0 ? text.slice(re.lastIndex, i - 1).trim().replace(/\s+/g, ' ').slice(0, 500) : '';
      return { line: n, body };
    }
    return undefined;
  };
  const found = [];
  let order = 0;
  const walk = (rules, info) => {
    for (const r of Array.from(rules || [])) {
      if (r instanceof CSSStyleRule) {
        const seen = info.seen.get(r.selectorText) || 0; info.seen.set(r.selectorText, seen + 1);
        let best = null;
        for (const p of splitTop(r.selectorText)) { let ok = false; try { ok = el.matches(p); } catch {} if (ok) { const v = spec(p); if (!best || v[0] > best[0] || (v[0] === best[0] && (v[1] > best[1] || (v[1] === best[1] && v[2] > best[2])))) best = v; } }
        if (best) found.push({ rule: r, info, nth: seen, spec: best, order: order++ });
        if (r.cssRules && r.cssRules.length) walk(r.cssRules, info);
      } else if (r instanceof CSSMediaRule) {
        if (window.matchMedia(r.media.mediaText).matches) walk(r.cssRules, info);
      } else if (r instanceof CSSSupportsRule) {
        let ok = true; try { ok = CSS.supports(r.conditionText); } catch {} if (ok) walk(r.cssRules, info);
      } else if (r instanceof CSSImportRule) {
        if (r.styleSheet && (!r.media || !r.media.length || window.matchMedia(r.media.mediaText).matches)) sheet(r.styleSheet);
      } else if (r.cssRules && !(window.CSSKeyframesRule && r instanceof CSSKeyframesRule) && !(window.CSSFontFeatureValuesRule && r instanceof CSSFontFeatureValuesRule)) {
        walk(r.cssRules, info);
      }
    }
  };
  const sheet = (s) => {
    if (!s || s.disabled) return;
    if (s.media && s.media.length && !window.matchMedia(s.media.mediaText).matches) return;
    let rules; try { rules = s.cssRules; } catch { return; }
    const inline = !s.href && !!s.ownerNode;
    walk(rules, { href: s.href || (inline ? location.href : ''), inline, node: s.ownerNode, seen: new Map() });
  };
  for (const s of Array.from(document.styleSheets)) sheet(s);
  for (const s of Array.from(document.adoptedStyleSheets || [])) sheet(s);
  found.sort((x, y) => x.spec[0] - y.spec[0] || x.spec[1] - y.spec[1] || x.spec[2] - y.spec[2] || x.order - y.order);
  const rules = [];
  for (const f of found) {
    const cssText = String(f.rule.style ? f.rule.style.cssText : '').trim().replace(/\s+/g, ' ').slice(0, 500);
    if (!cssText) continue;
    rules.push({ f, selector: f.rule.selectorText || '', cssText });
  }
  const tail = rules.slice(-24);
  const out = [];
  for (let { f, selector, cssText } of tail) {
    let source;
    if (f.info.href) {
      const text = await textOf(f.info.href);
      let from = 0;
      if (f.info.inline && text != null && f.info.node) { const body = (f.info.node.textContent || '').slice(0, 200); const at = body ? text.indexOf(body) : -1; from = at < 0 ? 0 : at; }
      const at = (f.info.inline && from === 0) ? undefined : lineOf(text, from, selector, f.nth);
      source = f.info.href + (at ? ':' + at.line : '');
      if (at && at.body && !/[{}]/.test(at.body)) cssText = at.body;
    }
    out.push({ selector, source, cssText });
  }
  const inlineStyle = (el.getAttribute('style') || '').trim() || null;
  return JSON.stringify({ cssRules: out, inlineStyle });
})(__X3_INDEX__)`
