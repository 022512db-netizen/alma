package app

// w1_mermaid.go: the artifact panel's Mermaid "Annotate & Edit" when the
// diagram is drawn by the web fallback (mermaid.js in a webview): the
// rendered <svg> is rasterized in the page as MermaidRenderer's
// rasterizeMermaidSvg, then opened in the annotate lightbox.

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w1MerRasterJS is rasterizeMermaidSvg: the svg at its own size (or its
// viewBox's), scaled min(2, 8192/max side), over the panel's background.
const w1MerRasterJS = `return await (async()=>{
const svg=document.querySelector('#d svg');if(!svg)return '';
const c=svg.cloneNode(true);
let w=parseFloat(c.getAttribute('width')||''),h=parseFloat(c.getAttribute('height')||'');
const pct=v=>(v||'').trim().endsWith('%');
const vb=(c.getAttribute('viewBox')||'').split(/[\s,]+/).map(Number);
if(!(w>0)||!(h>0)||pct(c.getAttribute('width'))||pct(c.getAttribute('height'))){
 if(vb.length===4&&vb[2]>0&&vb[3]>0){w=vb[2];h=vb[3]}else{const r=svg.getBoundingClientRect();w=r.width;h=r.height}}
if(!(w>0)||!(h>0))return '';
c.setAttribute('width',String(w));c.setAttribute('height',String(h));c.style.maxWidth='none';
if(!c.getAttribute('xmlns'))c.setAttribute('xmlns','http://www.w3.org/2000/svg');
const url=URL.createObjectURL(new Blob([new XMLSerializer().serializeToString(c)],{type:'image/svg+xml;charset=utf-8'}));
try{const img=await new Promise((ok,no)=>{const i=new Image();i.onload=()=>ok(i);i.onerror=()=>no(new Error('load'));i.src=url});
const s=Math.min(2,8192/Math.max(w,h));const cv=document.createElement('canvas');
cv.width=Math.max(1,Math.round(w*s));cv.height=Math.max(1,Math.round(h*s));
const g=cv.getContext('2d');g.fillStyle=BG;g.fillRect(0,0,cv.width,cv.height);g.drawImage(img,0,0,cv.width,cv.height);
return cv.toDataURL('image/png')}finally{URL.revokeObjectURL(url)}})()`

// w1CSSColor is c as a CSS rgba().
func w1CSSColor(c ui.Color) string {
	c = c.SRGB()
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", c.R, c.G, c.B, float32(c.A)/255)
}

// w1MerAnnotate is the panel's Annotate & Edit for either renderer: the
// native diagram rasterizes itself; the web fallback, once drawn, is
// rasterized in its page.
func (a *App) w1MerAnnotate(c *ui.Context, p *theme.Palette, s *apState, art *apArtifact, mc *apMermaidCache) {
	if !mc.web {
		a.azMerPanelAnnotate(c, p, mc.d, art.content)
		return
	}
	if !mc.ready || mc.err != "" {
		return
	}
	code := art.content
	label := i18n.T("chat.mermaidAnnotate.buttonTitle", "Annotate & Edit")
	if a.current == "" {
		// dock: a herdr chat has no Alma thread to post the redraw to —
		// shown dimmed with why, as polMerToolbar's (art_conv.go).
		if a.artHdMode() {
			_, why := a.artConv().supports(artActAnnotate)
			ui.Box(c.Key("az-mer-sep")).Size(1, 13).Margin(0, 1.625).Background(p.Border).Shrink(0)
			b := ui.ButtonBase(c.Key("az-mer-ann")).Size(22.75, 22.75).Radius(radiusMd).Label(label).
				Justify(ui.Center).AlignItems(ui.Center)
			b.Children(func() { ui.Icon(c, polWand2).Size(13, 13).TextColor(p.MutedForeground) })
			a.artUnsupported(b, why)
		}
		return
	}
	ui.Box(c.Key("az-mer-sep")).Size(1, 13).Margin(0, 1.625).Background(p.Border).Shrink(0)
	key := polMerHash(code)
	if a.pol().merBusy[key] {
		b := ui.ButtonBase(c.Key("az-mer-ann")).Size(22.75, 22.75).Radius(radiusMd).Label(label).Tooltip(label).Disabled(true).
			Justify(ui.Center).AlignItems(ui.Center).Opacity(0.5)
		b.Children(func() {
			ic := ui.Icon(c, polLoader2).Size(13, 13).TextColor(p.Foreground)
			ic.TransformOrigin(0.5, 0.5).Rotate(spinDeg(ic, "spin", time.Second))
		})
		return
	}
	if !apGhostBtn(c.Key("az-mer-ann"), p, polWand2, 22.75, 13, label, false) {
		return
	}
	w := s.webs[art.id+"|mermaid"]
	if w == nil {
		return
	}
	a.pol().merBusy[key] = true
	threadID := a.current
	js := strings.Replace(w1MerRasterJS, "BG", "'"+w1CSSColor(p.Background)+"'", 1)
	done := false
	finish := func(url string) {
		if done {
			return
		}
		done = true
		delete(a.pol().merBusy, key)
		if !strings.HasPrefix(url, "data:image/png") {
			return // the TSX only logs a failed rasterize
		}
		a.gwOpenLightboxAnnotate([]api.GwImage{{
			ID: "mermaid-" + key, MediaType: "image/png", Filename: "mermaid-diagram.png",
			ThreadID: threadID, URL: url, MermaidSource: code,
		}}, 0)
	}
	w.do(func(v *mygo.WebView) {
		go func() {
			r, err := v.Page().Eval(js)
			u, _ := r.(string)
			if err != nil {
				u = ""
			}
			a.update(func() { finish(u) })
		}()
	})
	// A page that never answers must not leave the button spinning.
	time.AfterFunc(15*time.Second, func() { a.update(func() { finish("") }) })
}
