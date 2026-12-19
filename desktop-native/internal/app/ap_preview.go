package app

// The Files tab's previews of what is not text or an image (files/previews):
// PDF, video, audio and DOCX show in a web view fed by the panel's
// loopback server, under native toolbars and controls; spreadsheets,
// archives and presentations are native (ap_preview_office.go).

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// apPrev is the open file's preview state; a new path starts it over, and
// so does a new load of the same one (view is the file view's seq it was
// built for): opening the file again after closing it, or the watcher
// seeing it change, reads it from disk again. Kept by path alone, a Word
// file reopened from a chat link showed what it held the first time until
// a restart (Discord: Sloan).
type apPrev struct {
	key, ws, path, kind string
	seq                 int
	view                int
	web                 *apWeb
	loading             bool
	err                 string

	// pdf
	page, total int
	scale       float32
	// video, audio
	cur, dur       float64
	vol            float64
	volSet         bool
	playing, muted bool
	xl  *apXlsx
	zip *apZip
	ppt *apPpt
	// pptFit is PptxPreview's fitScale: the stage, less p-4, over the
	// virtual slide (0 until the stage has room).
	pptFit float32
}

// apPdfPages remembers the page each PDF was left on (alma:pdf-page).
var apPdfPages = map[string]int{}

func (a *App) apHasPreview(kind string) bool {
	switch kind {
	case artKindPDF, artKindDocx, artKindExcel, artKindPptx, artKindZip, artKindVideo, artKindAudio:
		return true
	}
	return false
}

// apPrevStale: pv is not the preview of the file view's current load.
func apPrevStale(pv *apPrev, s *artState) bool {
	v := &s.files.view
	return pv == nil || pv.ws != s.wsID || pv.path != v.path || pv.view != v.seq
}

// apFilePreview is FilePreview's switch over the binary types.
func (a *App) apFilePreview(c *ui.Context, p *theme.Palette, s *artState) {
	ps := a.apS()
	ps.pvDrawn = true
	v := &s.files.view
	pv := ps.pv
	if apPrevStale(pv, s) {
		key := s.wsID + "\x00" + v.path
		if pv != nil && pv.web != nil {
			pv.web.destroy()
			delete(ps.webs, "file|"+pv.key)
		}
		pv = &apPrev{key: key, ws: s.wsID, path: v.path, kind: v.kind, view: v.seq, loading: true, scale: 1, page: 1}
		ps.pv = pv
		a.apPrevLoad(ps, s, pv, p.Dark, apCSSHex(p.Background))
	}
	ui.Column(c.Key("ap-fp:" + v.kind)).Grow(1).FillWidth().MinHeight(0).Children(func() {
		switch v.kind {
		case artKindPDF:
			a.apPdfView(c, p, pv)
		case artKindVideo:
			a.apMediaView(c, p, pv, true)
		case artKindAudio:
			a.apMediaView(c, p, pv, false)
		case artKindDocx:
			a.apDocxView(c, p, pv)
		case artKindExcel:
			a.apXlsxView(c, p, pv)
		case artKindZip:
			a.apZipView(c, p, ps, pv)
		case artKindPptx:
			a.apPptView(c, p, pv)
		}
	})
}

// apPrevSweep drops the file preview once a frame went by without it. Its
// web view only hid when the preview's X closed it (or another file, tab or
// thread took its place), and a hidden page went on playing: a video kept
// talking after the X (Discord: Freedom). FilePreview unmounting took the
// <video> with it.
func (a *App) apPrevSweep() {
	ps := a.apS()
	if !ps.pvDrawn && ps.pv != nil {
		if ps.pv.web != nil {
			ps.pv.web.destroy()
			delete(ps.webs, "file|"+ps.pv.key)
		}
		ps.pv = nil
	}
	ps.pvDrawn = false
}

// apPrevLoad starts what the kind needs: the page, or the bytes.
func (a *App) apPrevLoad(ps *apState, s *artState, pv *apPrev, dark bool, bg string) {
	cl := s.cl(a) // a remote herdr pane's workspace is on its computer
	if cl == nil || s.wsID == "" {
		pv.loading = false
		return
	}
	src := c1ArtBinaryURL(cl, s.wsID, pv.path)
	switch pv.kind {
	case artKindPDF, artKindVideo, artKindAudio, artKindDocx:
		srv := a.apServe()
		if srv == nil {
			pv.loading, pv.err = false, "local server unavailable"
			return
		}
		if n := fxPdfPage(pv.key, pv.path); n > 0 { // fx_pdf.go: saved across runs
			pv.page = n
		}
		w := a.apWebGet(ps, "file|"+pv.key)
		pv.web = w
		w.onMsg = func(m string) { a.apPrevMsg(pv, m) }
		var doc string
		file := srv.fileURL(src)
		switch pv.kind {
		case artKindPDF:
			doc = apPdfDoc(srv.base, file, pv.page)
		case artKindVideo:
			doc = apVideoDoc(file)
		case artKindAudio:
			doc = apAudioDoc(file, dark)
		case artKindDocx:
			doc = apDocxDoc(srv.base, file, dark, bg)
		}
		w.loadURL(srv.pageURL(doc), time.Now())
		if pv.kind == artKindVideo || pv.kind == artKindAudio {
			pv.loading = false
		}
	case artKindExcel, artKindZip, artKindPptx:
		seq := pv.seq
		go func() {
			ctx, cancel := context.WithTimeout(artCtx(a), 60*time.Second)
			defer cancel()
			if pv.kind == artKindPptx {
				a.apPptLoad(ctx, cl, s.wsID, pv, seq)
				return
			}
			b, err := cl.ArtFetchBytes(ctx, src, 256<<20)
			var xl *apXlsx
			var z *apZip
			if err == nil {
				if pv.kind == artKindExcel {
					xl, err = azParseSheetFile(b)
				} else {
					z, err = apParseZip(b)
				}
			}
			a.update(func() {
				if pv.seq != seq {
					return
				}
				pv.loading = false
				if err != nil {
					pv.err = err.Error()
					return
				}
				pv.xl, pv.zip = xl, z
			})
		}()
	}
}

// apPrevMsg takes what a preview page posts.
func (a *App) apPrevMsg(pv *apPrev, m string) {
	switch {
	case w1PdfMsg(m): // w1_pdf.go: a PDF link to open
	case strings.HasPrefix(m, "err:"):
		pv.loading, pv.err = false, strings.TrimPrefix(m, "err:")
	case m == "ok":
		pv.loading = false
	case strings.HasPrefix(m, "pdf:n:"):
		f := strings.Split(strings.TrimPrefix(m, "pdf:n:"), ":")
		if len(f) == 2 {
			pv.page, _ = strconv.Atoi(f[0])
			pv.total, _ = strconv.Atoi(f[1])
			pv.loading = false
		}
	case strings.HasPrefix(m, "pdf:z:"):
		if z, err := strconv.ParseFloat(strings.TrimPrefix(m, "pdf:z:"), 32); err == nil {
			pv.scale = float32(z)
		}
	case strings.HasPrefix(m, "m:"):
		f := strings.Split(strings.TrimPrefix(m, "m:"), ":")
		if len(f) >= 4 {
			pv.cur, _ = strconv.ParseFloat(f[0], 64)
			pv.dur, _ = strconv.ParseFloat(f[1], 64)
			pv.playing, pv.muted = f[2] == "1", f[3] == "1"
			if len(f) >= 5 {
				if v, err := strconv.ParseFloat(f[4], 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
					pv.vol = min(1, max(0, v))
					pv.volSet = true
				}
			}
		}
	}
}

// apEval runs js on the loaded page.
func (w *apWeb) apEval(js string) {
	if w == nil || !w.loaded {
		return
	}
	w.do(func(v *mygo.WebView) { _, _ = v.Page().Eval(js) })
}

// apCenterSpin is the previews' size-8 Loader2 in the middle.
func apCenterSpin(c *ui.Context, p *theme.Palette, size float32) {
	ui.Column(c.Key("ap-fp-spin")).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ic := ui.Icon(c, apILoader2).Size(size, size).TextColor(p.MutedForeground)
		ic.TransformOrigin(0.5, 0.5).Rotate(spinDeg(ic, "spin", time.Second))
	})
}

// apCenterErr is "flex items-center justify-center h-full text-destructive".
func apCenterErr(c *ui.Context, p *theme.Palette, msg string) {
	ui.Column(c.Key("ap-fp-err")).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Padding(13).Children(func() {
		ui.Text(c, msg).FontSize(13).LineHeight(1.5).TextColor(p.Destructive).TextAlign(ui.Center)
	})
}

// --- PDF

func (a *App) apPdfView(c *ui.Context, p *theme.Palette, pv *apPrev) {
	if pv.err != "" {
		apCenterErr(c, p, "Failed to load PDF: "+pv.err)
		return
	}
	w := pv.web
	// flex items-center justify-between p-2 border-b border-border/50 gap-2
	ui.Row(c.Key("ap-pdf-bar")).Shrink(0).FillWidth().Clip().Padding(6.5).Gap(6.5).AlignItems(ui.Center).Justify(ui.SpaceBetween).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border.Alpha(0.5)).Children(func() {
		ui.Row(c.Key("nav")).Shrink(0).Gap(3.25).AlignItems(ui.Center).Children(func() {
			if apGhostBtn(c.Key("prev"), p, apIChevronLeft, 22.75, 13, i18n.T("common.previous", "Previous"), pv.page <= 1) {
				pv.page = max(1, pv.page-1)
			}
			total := "-"
			if pv.total > 0 {
				total = strconv.Itoa(pv.total)
			}
			ui.Text(c, strconv.Itoa(pv.page)+" / "+total).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
				MinWidth(80).TextAlign(ui.Center).Unselectable()
			if apGhostBtn(c.Key("next"), p, apIChevronRight, 22.75, 13, i18n.T("common.next", "Next"), pv.page >= pv.total) {
				pv.page = min(pv.total, pv.page+1)
			}
		})
		ui.Row(c.Key("zoom")).Shrink(0).Gap(3.25).AlignItems(ui.Center).Children(func() {
			if apGhostBtn(c.Key("zo"), p, apIZoomOut, 22.75, 11.375, i18n.T("infographic.zoomOut", "Zoom out"), false) {
				pv.scale = max(0.25, pv.scale-0.25)
			}
			ui.Text(c, strconv.Itoa(int(math.Round(float64(pv.scale*100))))+"%").FontSize(textXs).LineHeight(lhXs).
				TextColor(p.MutedForeground).Width(39).TextAlign(ui.Center).Unselectable()
			if apGhostBtn(c.Key("zi"), p, apIZoomIn, 22.75, 11.375, i18n.T("infographic.zoomIn", "Zoom in"), false) {
				pv.scale = min(5, pv.scale+0.25)
			}
			if apGhostBtn(c.Key("rs"), p, apIRotateCcw, 22.75, 11.375, i18n.T("infographic.resetView", "Reset view"), false) {
				pv.scale = 1
				w.apEval("apReset()")
			}
			ui.Row(c.Key("hint")).Shrink(0).Margin(0, 0, 0, 6.5).Gap(3.25).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, apIMove).Size(9.75, 9.75).TextColor(p.MutedForeground.Alpha(0.5))
				ui.Text(c, "Drag to pan").NoWrap().FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground.Alpha(0.5)).Unselectable()
			})
		})
	})
	if pv.total > 0 {
		apPdfPages[pv.key] = pv.page
		fxPdfPageSave(pv.key, pv.path, pv.page) // fx_pdf.go
		w.set("go", "apGo("+strconv.Itoa(pv.page)+","+strconv.FormatFloat(float64(pv.scale), 'f', -1, 32)+")")
	}
	ui.Box(c.Key("ap-pdf-body")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		w.build(c, p.Background)
		if pv.loading {
			ui.Column(c.Key("ld")).Absolute().Top(0).Left(0).Right(0).Bottom(0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				apCenterSpin(c, p, 26)
			})
		}
	})
}

const apPreviewHead = `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">`

// apCSSHex is c as #rrggbb.
func apCSSHex(c ui.Color) string {
	const h = "0123456789abcdef"
	return string([]byte{'#', h[c.R>>4], h[c.R&15], h[c.G>>4], h[c.G&15], h[c.B>>4], h[c.B&15]})
}

// apJSString is s as a JS string literal.
func apJSString(s string) string { return strconv.Quote(s) }

func apPdfDoc(base, file string, page int) string {
	return apPreviewHead + `<style>
html,body{margin:0;height:100%;overflow:hidden;background:transparent;user-select:none;cursor:grab}
body.g{cursor:grabbing}
#w{position:absolute;inset:0;display:flex;align-items:center;justify-content:center}
#p{transition:transform .1s}
canvas{display:block}
#pg{position:relative;background:#fff}
` + azPdfTextLayerCSS + w1PdfAnnotCSS + `
</style></head><body><div id="w"><div id="p"><div id="pg"><canvas id="c"></canvas><div class="textLayer" id="tl"></div></div></div></div>
<script type="module">
import * as pdfjs from '` + base + `/a/pdf.min.mjs';
pdfjs.GlobalWorkerOptions.workerSrc = '` + base + `/a/pdf.worker.min.mjs';
const post = t => { document.title = 'ap:' + t; };
let doc = null, page = ` + strconv.Itoa(page) + `, scale = 1, x = 0, y = 0, task = null, shown = '', drag = null;
// place: where the next page's render puts it, 1 its top, -1 its bottom.
let place = 1, last = 0, over = 0, overX = 0, pad = false, moved = false, held = false, quiet = 0;
let cv = document.getElementById('c');
const pp = document.getElementById('p'), box = document.getElementById('w');
const move = () => { pp.style.transform = 'translate(' + x + 'px, ' + y + 'px)'; };
// The pages this page turned to itself: Go hands each back through apGo,
// and an echo that lands after a later turn must not undo it.
const sent = [];
const told = p => { sent.push({ p, at: Date.now() }); post('pdf:n:' + p + ':' + doc.numPages); };
// room is how far the page reaches past the view on each side.
const room = () => ({ x: Math.max(0, (cv.offsetWidth - box.clientWidth) / 2), y: Math.max(0, (cv.offsetHeight - box.clientHeight) / 2) });
// pan moves v by d up to the edge at r, never pulling back a page dragged past it.
const pan = (v, d, r) => d > 0 ? Math.max(v - d, Math.min(v, -r)) : Math.min(v - d, Math.max(v, r));
const turn = d => {
  const p = page + d;
  if (!doc || p < 1 || p > doc.numPages) return false;
  page = p; place = d; told(p); render(); return true;
};` + w1PdfLinksJS + `
async function render() {
  if (!doc) return;
  const key = page + '@' + scale;
  if (key === shown) return;
  shown = key;
  const pg = await doc.getPage(page);
  const vp = pg.getViewport({ scale });
  const dpr = window.devicePixelRatio || 1;
  if (task) { try { task.cancel(); } catch (e) {} }
  const off = document.createElement('canvas');
  off.width = Math.floor(vp.width * dpr); off.height = Math.floor(vp.height * dpr);
  off.style.width = vp.width + 'px'; off.style.height = vp.height + 'px';
  const t = pg.render({ canvas: off, canvasContext: off.getContext('2d'), viewport: vp, transform: dpr !== 1 ? [dpr, 0, 0, dpr, 0, 0] : undefined });
  task = t;
  try { await t.promise; } catch (e) { return; }
  if (task !== t) return;
  off.id = 'c'; cv.replaceWith(off); cv = off;
  if (place) {
    x = 0; y = place > 0 ? room().y : -room().y; place = 0;
    pp.style.transition = 'none'; move(); void pp.offsetWidth; if (!drag) pp.style.transition = '';
  }
  // react-pdf's text layer: transparent, positioned spans over the canvas.
  const pe = document.getElementById('pg');
  pe.style.setProperty('--scale-round-x', '1px'); pe.style.setProperty('--scale-round-y', '1px');
  pe.style.setProperty('--scale-factor', '1'); pe.style.setProperty('--user-unit', String(scale));
  pe.style.setProperty('--total-scale-factor', 'calc(var(--scale-factor) * var(--user-unit))');
  const tl = document.createElement('div'); tl.className = 'textLayer'; tl.id = 'tl';
  document.getElementById('tl').replaceWith(tl);
  try {
    await new pdfjs.TextLayer({ container: tl, textContentSource: pg.streamTextContent({ includeMarkedContent: true }), viewport: vp }).render();
    const end = document.createElement('div'); end.className = 'endOfContent'; tl.append(end);
  } catch (e) {}` + w1PdfAnnotJS + `}
window.apGo = (p, s) => {
  const now = Date.now();
  while (sent.length && now - sent[0].at > 1000) sent.shift();
  const i = sent.findIndex(t => t.p === p);
  if (i >= 0) sent.splice(0, i + 1);
  else if (p !== page) { page = p; place = 1; }
  scale = s; render();
};
window.apReset = () => { x = 0; y = 0; move(); };
pdfjs.getDocument({ url: ` + apJSString(file) + ` }).promise.then(d => {
  doc = d; page = Math.min(Math.max(1, page), d.numPages);
  post('pdf:n:' + page + ':' + d.numPages); render();
}, e => post('err:' + ((e && e.message) || e)));
box.addEventListener('mousedown', e => {
  if (e.button !== 0 || e.target.closest('.annotationLayer a')) return; e.preventDefault();
  drag = { sx: e.clientX, sy: e.clientY, x, y }; pp.style.transition = 'none'; document.body.classList.add('g');
});
window.addEventListener('mousemove', e => { if (!drag) return; x = drag.x + e.clientX - drag.sx; y = drag.y + e.clientY - drag.sy; move(); });
window.addEventListener('mouseup', () => { if (!drag) return; drag = null; pp.style.transition = 'transform .1s'; document.body.classList.remove('g'); });
// The wheel scrolls the page and, past its end, turns to the next one, as
// a viewer showing one page at a time does. A wheel's notch turns at once;
// a touchpad swipe has to start at the edge, and turns one page however
// long it coasts. A sideways swipe past the page's sides turns it too, as
// a book does: left for the next page, right for the one before
// (Discord: doubl4door).
box.addEventListener('wheel', e => {
  if (e.ctrlKey || e.metaKey) return zoom(e);
  e.preventDefault();
  const k = e.deltaMode === 1 ? 40 : e.deltaMode === 2 ? box.clientHeight : 1;
  let dx = e.deltaX * k, dy = e.deltaY * k;
  if (e.shiftKey && !dx) { dx = dy; dy = 0; }
  const notch = e.deltaMode !== 0 || (!dx && Math.abs(dy) >= 50 && e.wheelDeltaY && e.wheelDeltaY % 120 === 0);
  const now = performance.now();
  if (now - last > 160) { pad = false; moved = false; held = false; }
  if (now - last > 400 || Math.sign(dy) !== Math.sign(over)) over = 0;
  if (now - last > 400 || Math.sign(dx) !== Math.sign(overX)) overX = 0;
  last = now;
  if (!notch) pad = true;
  clearTimeout(quiet);
  quiet = setTimeout(() => { if (!drag) pp.style.transition = ''; }, 200);
  if (pad) { pp.style.transition = 'none'; if (held) return; }
  const r = room();
  if (dx) {
    const nx = pan(x, dx, r.x), left = dx - (x - nx);
    if (Math.abs(x - nx) > 0.5) moved = true;
    x = nx;
    if (Math.abs(dx) > Math.abs(dy) && Math.abs(left) > 0.5 && !(pad && moved)) {
      overX += left;
      if (Math.abs(overX) >= 100) {
        const d = overX > 0 ? 1 : -1;
        overX = 0;
        // Either way the page shows from its top, as a book's does.
        if (turn(d)) { held = pad; place = 1; }
      }
    }
  }
  if (dy) {
    const ny = pan(y, dy, r.y), left = dy - (y - ny);
    if (Math.abs(y - ny) > 0.5) moved = true;
    y = ny;
    if (Math.abs(left) > 0.5 && !(pad && moved)) {
      over += left;
      if (Math.abs(over) >= (pad ? 100 : Math.min(100, Math.abs(dy) / 2))) {
        const d = over > 0 ? 1 : -1;
        over = 0;
        if (turn(d)) held = pad;
      }
    }
  }
  move();
}, { passive: false });
function zoom(e) {
  e.preventDefault();
  const r = box.getBoundingClientRect();
  const ns = Math.min(Math.max(scale + (-e.deltaY * 0.01) * scale, 0.25), 5), f = ns / scale;
  const ox = e.clientX - r.left - r.width / 2 - x, oy = e.clientY - r.top - r.height / 2 - y;
  x -= ox * (f - 1); y -= oy * (f - 1); move();
  scale = ns; post('pdf:z:' + ns); render();
}
</script></body></html>`
}

// --- video and audio

// apMediaPost is the script a media page reports its state with, and the
// commands it takes.
const apMediaPost = `
let lastVol = 1;
const post = () => { document.title = 'ap:m:' + m.currentTime.toFixed(2) + ':' + (isFinite(m.duration) ? m.duration : 0).toFixed(2) + ':' + (m.paused ? 0 : 1) + ':' + (m.muted ? 1 : 0) + ':' + (isFinite(m.volume) ? m.volume : 1).toFixed(2); };
['timeupdate', 'loadedmetadata', 'play', 'pause', 'ended', 'volumechange', 'seeked', 'durationchange'].forEach(n => m.addEventListener(n, post));
window.apCmd = (c, v) => {
  if (c === 'toggle') { if (m.paused) m.play(); else m.pause(); }
  else if (c === 'seek') { m.currentTime = v; post(); }
  else if (c === 'vol') {
    const nv = Math.max(0, Math.min(1, Number(v)));
    if (!isFinite(nv)) return;
    if (nv > 0) lastVol = nv;
    m.volume = nv;
    m.muted = nv === 0;
    post();
  }
  else if (c === 'mute') {
    if (m.muted || m.volume === 0) {
      m.muted = false;
      if (m.volume === 0) m.volume = lastVol > 0 ? lastVol : 1;
    } else {
      if (m.volume > 0) lastVol = m.volume;
      m.muted = true;
    }
    post();
  }
  else if (c === 'full') { if (m.requestFullscreen) m.requestFullscreen(); }
};`

// apVideoDoc is the side panel's video: its first frame and a play button
// in the middle until it plays, as the chat's inline player (cv_video.go),
// not a black box (Discord: NIZIX).
func apVideoDoc(file string) string {
	return apPreviewHead + `<style>
html,body{margin:0;height:100%;overflow:hidden;background:#000}
body{display:flex;align-items:center;justify-content:center}
video{max-width:100%;max-height:100%}
` + cvVidPlayCSS + `
</style></head><body><video id="m" playsinline preload="metadata" src=` + apJSString(cvVidFrameSrc(file)) + `></video>
` + cvVidPlayBtn + `
<script>
const m = document.getElementById('m');
m.addEventListener('error', () => { document.title = 'ap:err:Could not load video'; });` + apMediaPost + cvVidPlayJS + `
</script></body></html>`
}

func apAudioDoc(file string, dark bool) string {
	bg, fg, border, btnBg, btnHover := "#fafafa", "#1a1a1a", "#e5e5e5", "rgba(255,255,255,.8)", "rgba(255,255,255,.9)"
	if dark {
		bg, fg, border, btnBg, btnHover = "#1e1e1e", "#e5e5e5", "#3a3a3a", "rgba(26,26,26,.8)", "rgba(26,26,26,.9)"
	}
	d := "false"
	if dark {
		d = "true"
	}
	return apPreviewHead + `<style>
html{font-size:13px}
html,body{margin:0;height:100%;overflow:hidden;background:` + bg + `}
body{display:flex;align-items:center;justify-content:center;position:relative}
canvas{position:absolute;inset:0;width:100%;height:100%}
button{position:relative;z-index:10;width:4rem;height:4rem;border-radius:9999px;border:1px solid ` + border + `;background:` + btnBg + `;
  color:` + fg + `;display:flex;align-items:center;justify-content:center;cursor:pointer;padding:0;backdrop-filter:blur(4px);
  box-shadow:0 1px 2px rgba(0,0,0,.05);transition:background .15s}
button:hover{background:` + btnHover + `}
svg{width:1.75rem;height:1.75rem}
#pl{margin-left:.25rem}
</style></head><body><canvas id="c"></canvas>
<button id="b" aria-label="Play"></button>
<audio id="m" crossorigin="anonymous" preload="metadata" src=` + apJSString(file) + `></audio>
<script>
const dark = ` + d + `, m = document.getElementById('m'), cv = document.getElementById('c'), b = document.getElementById('b');
const icon = (body, id) => '<svg ' + (id ? 'id="' + id + '" ' : '') + 'xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' + body + '</svg>';
const PLAY = icon('<path d="M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z"></path>', 'pl');
const PAUSE = icon('<rect x="14" y="3" width="5" height="18" rx="1"></rect><rect x="5" y="3" width="5" height="18" rx="1"></rect>');
b.innerHTML = PLAY;
let ctx = null, an = null, raf = 0;
const size = () => { const r = document.body.getBoundingClientRect(); if (cv.width !== r.width || cv.height !== r.height) { cv.width = r.width; cv.height = r.height; } };
function idle() {
  size(); const g = cv.getContext('2d'); g.clearRect(0, 0, cv.width, cv.height);
  const n = 64, bw = cv.width / n - 2;
  g.fillStyle = dark ? 'rgba(152, 195, 121, 0.2)' : 'rgba(80, 161, 79, 0.2)';
  for (let i = 0; i < n; i++) {
    const h = 4 + (Math.sin((i / n) * Math.PI * 4) * 0.5 + 0.5) * 20, x = i * (bw + 2) + 2, y = (cv.height - h) / 2;
    g.beginPath(); g.roundRect(x, y, bw, h, 2); g.fill();
  }
}
function live() {
  size(); const g = cv.getContext('2d'), data = new Uint8Array(an.frequencyBinCount);
  an.getByteFrequencyData(data); g.clearRect(0, 0, cv.width, cv.height);
  const n = 64, bw = cv.width / n - 2, maxH = cv.height * 0.8;
  const c1 = dark ? 'rgba(152, 195, 121, 0.8)' : 'rgba(80, 161, 79, 0.8)', c2 = dark ? 'rgba(152, 195, 121, 0.3)' : 'rgba(80, 161, 79, 0.3)';
  for (let i = 0; i < n; i++) {
    const v = data[Math.floor((i / n) * data.length)] / 255, h = Math.max(4, v * maxH), x = i * (bw + 2) + 2, y = (cv.height - h) / 2;
    const gr = g.createLinearGradient(x, y, x, y + h); gr.addColorStop(0, c1); gr.addColorStop(0.5, c1); gr.addColorStop(1, c2);
    g.fillStyle = gr; g.beginPath(); g.roundRect(x, y, bw, h, 2); g.fill();
  }
  raf = requestAnimationFrame(live);
}
function setup() {
  if (ctx) return;
  try {
    ctx = new AudioContext(); an = ctx.createAnalyser(); an.fftSize = 256; an.smoothingTimeConstant = 0.8;
    const src = ctx.createMediaElementSource(m); src.connect(an); an.connect(ctx.destination);
  } catch (e) { ctx = null; an = null; }
}
m.addEventListener('play', () => { b.innerHTML = PAUSE; if (an) { if (ctx.state === 'suspended') ctx.resume(); cancelAnimationFrame(raf); live(); } });
m.addEventListener('pause', () => { b.innerHTML = PLAY; cancelAnimationFrame(raf); idle(); });
m.addEventListener('ended', () => { b.innerHTML = PLAY; cancelAnimationFrame(raf); idle(); });
m.addEventListener('error', () => { document.title = 'ap:err:Could not load audio'; });
b.addEventListener('click', () => { setup(); if (m.paused) m.play(); else m.pause(); });
window.addEventListener('resize', () => { if (m.paused) idle(); });
idle();` + apMediaPost + `
const cmd = window.apCmd; window.apCmd = (c, v) => { if (c === 'toggle') setup(); cmd(c, v); };
</script></body></html>`
}

// apFmtTime is formatTime: m:ss.
func apFmtTime(t float64) string {
	if t < 0 || math.IsNaN(t) || math.IsInf(t, 0) {
		t = 0
	}
	s := int(t)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// apMediaView is VideoPreview / AudioPreview: the page over the controls.
func (a *App) apMediaView(c *ui.Context, p *theme.Palette, pv *apPrev, video bool) {
	if pv.err != "" {
		what := "audio"
		if video {
			what = "video"
		}
		apCenterErr(c, p, "Failed to load "+what+": "+pv.err)
		return
	}
	w := pv.web
	bg := p.Muted.Alpha(0.3).Over(p.Background)
	if video {
		bg = ui.Hex("#000000")
	}
	ui.Column(c.Key("ap-media")).Grow(1).FillWidth().MinHeight(0).Background(bg).Children(func() {
		ui.Box(c.Key("view")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			w.build(c, bg)
		})
		// flex items-center gap-2 p-3 bg-background/90 border-t border-border
		ui.Row(c.Key("ctl")).Shrink(0).FillWidth().Padding(9.75).Gap(6.5).AlignItems(ui.Center).
			Background(p.Background.Alpha(0.9).Over(bg)).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
			icon := apIPlay
			if pv.playing {
				icon = apIPause
			}
			if apGhostBtn(c.Key("play"), p, icon, 26, 13, i18n.T("common.play", "Play"), false) {
				w.apEval("apCmd('toggle')")
			}
			ui.Text(c.Key("cur"), apFmtTime(pv.cur)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MinWidth(40).Unselectable()
			ui.Row(c.Key("seek")).Grow(1).MinWidth(0).AlignItems(ui.Center).Children(func() {
				hi := pv.dur
				if hi <= 0 {
					hi = 100
				}
				if v, ok := memSlider(c, p, pv.cur, 0, hi, 0.1); ok {
					pv.cur = v
					w.apEval("apCmd('seek'," + strconv.FormatFloat(v, 'f', 2, 64) + ")")
				}
			})
			ui.Text(c.Key("dur"), apFmtTime(pv.dur)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MinWidth(40).Unselectable()
			curVol := 1.0
			if pv.volSet {
				curVol = min(1, max(0, pv.vol))
			}
			effPct := math.Round(curVol * 100)
			if pv.muted {
				effPct = 0
			}
			volIcon := apIVolume2
			if pv.muted || effPct == 0 {
				volIcon = apIVolumeX
			}
			if apGhostBtn(c.Key("mute"), p, volIcon, 26, 13, i18n.T("common.mute", "Mute"), false) {
				w.apEval("apCmd('mute')")
			}
			ui.Row(c.Key("vol")).Width(60).Shrink(0).AlignItems(ui.Center).Children(func() {
				if v, ok := memSlider(c, p, effPct, 0, 100, 1); ok {
					frac := v / 100
					pv.vol = frac
					pv.volSet = true
					pv.muted = v <= 0
					w.apEval("apCmd('vol'," + strconv.FormatFloat(frac, 'f', 2, 64) + ")")
				}
			})
			ui.Text(c.Key("vol-pct"), fmt.Sprintf("%.0f%%", effPct)).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MinWidth(30).Shrink(0).Unselectable()
			if video && apGhostBtn(c.Key("full"), p, apIMaximize, 26, 13, i18n.T("common.fullscreen", "Fullscreen"), false) {
				w.apEval("apCmd('full')")
			}
		})
	})
}

// --- DOCX

// apDocxDoc is DocxPreview: no background of its own, so the page takes
// the panel's (bg).
func apDocxDoc(base, file string, dark bool, bg string) string {
	fg, border, th := "#1a1a1a", "#e0e0e0", "#f5f5f5"
	if dark {
		fg, border, th = "#e5e5e5", "#404040", "#2a2a2a"
	}
	return apPreviewHead + `<style>
html{font-size:13px}
html,body{margin:0;background:` + bg + `}
.docx-content{font-family:'Segoe UI',Tahoma,Geneva,Verdana,sans-serif;line-height:1.6;color:` + fg + `;padding:24px;max-width:800px;margin:0 auto}
.docx-content h1,.docx-content h2,.docx-content h3,.docx-content h4,.docx-content h5,.docx-content h6{margin-top:1.5em;margin-bottom:.5em}
.docx-content p{margin:.5em 0}
.docx-content table{border-collapse:collapse;width:100%;margin:16px 0}
.docx-content th,.docx-content td{border:1px solid ` + border + `;padding:8px 12px;text-align:left}
.docx-content th{background:` + th + `}
.docx-content img{max-width:100%;height:auto}
.docx-content ul,.docx-content ol{padding-left:2em;margin:.5em 0}
.docx-content li{margin:.25em 0}
</style><script src="` + base + `/a/mammoth.browser.min.js"></script></head><body><div class="docx-content" id="d"></div>
<script>
fetch(` + apJSString(file) + `).then(r => { if (!r.ok) throw new Error('Failed to fetch document'); return r.arrayBuffer(); })
  .then(b => mammoth.convertToHtml({ arrayBuffer: b }))
  .then(r => { document.getElementById('d').innerHTML = r.value; document.title = 'ap:ok'; })
  .catch(e => { document.title = 'ap:err:' + ((e && e.message) || e); });
</script></body></html>`
}

func (a *App) apDocxView(c *ui.Context, p *theme.Palette, pv *apPrev) {
	if pv.err != "" {
		apCenterErr(c, p, "Failed to load document: "+pv.err)
		return
	}
	bg := p.Background
	ui.Box(c.Key("ap-docx")).Grow(1).FillWidth().MinHeight(0).Children(func() {
		pv.web.build(c, bg)
		if pv.loading {
			ui.Column(c.Key("ld")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(bg).Children(func() {
				apCenterSpin(c, p, 26)
			})
		}
	})
}
