package app

// w1_pdf.go: PdfPreview's <Page renderAnnotationLayer>: pdf.js's annotation
// layer over the text layer, so a PDF's links work — an internal link turns
// the page, an external one opens in the browser (posted as "open:").

import (
	"strings"
)

// w1PdfAnnotCSS is react-pdf's AnnotationLayer.css, the parts links use.
const w1PdfAnnotCSS = `
.annotationLayer{position:absolute;top:0;left:0;pointer-events:none;transform-origin:0 0;z-index:3}
.annotationLayer section{position:absolute;text-align:initial;pointer-events:auto;box-sizing:border-box;transform-origin:0 0}
.annotationLayer .linkAnnotation>a,.annotationLayer .buttonWidgetAnnotation.pushButton>a{position:absolute;font-size:1em;top:0;left:0;width:100%;height:100%;cursor:pointer}
.annotationLayer .linkAnnotation>a:hover,.annotationLayer .buttonWidgetAnnotation.pushButton>a:hover{opacity:.2;background:#ff0;box-shadow:0 2px 10px #ff0}
.annotationLayer .popupAnnotation,.annotationLayer .popup{display:none}
`

// w1PdfLinksJS is the page's link service (react-pdf's LinkService): a
// destination turns the page, a URL is posted to open externally.
const w1PdfLinksJS = `
let w1n = 0;
const w1Open = u => { if (/^(https?:|mailto:)/i.test(u)) post('open:' + (++w1n) + ':' + u); };
const w1Turn = p => { if (!doc || !(p >= 1 && p <= doc.numPages)) return; x = 0; y = 0; move(); page = p; post('pdf:n:' + p + ':' + doc.numPages); render(); };
const w1Links = {
  eventBus: { on() {}, off() {}, dispatch() {} },
  externalLinkEnabled: true,
  addLinkAttributes(a, url) { a.href = url; a.target = '_blank'; a.rel = 'noopener noreferrer nofollow'; a.onclick = e => { e.preventDefault(); w1Open(url); return false; }; },
  getDestinationHash(d) { return typeof d === 'string' ? '#' + encodeURIComponent(d) : '#'; },
  getAnchorUrl(h) { return '#' + h; },
  async goToDestination(d) {
    try {
      const ex = typeof d === 'string' ? await doc.getDestination(d) : d;
      if (!Array.isArray(ex)) return;
      const r = ex[0];
      const i = r && typeof r === 'object' ? await doc.getPageIndex(r) : (Number.isInteger(r) ? r : -1);
      if (i >= 0) w1Turn(i + 1);
    } catch (e) {}
  },
  executeNamedAction(a) {
    if (a === 'NextPage') w1Turn(page + 1); else if (a === 'PrevPage') w1Turn(page - 1);
    else if (a === 'FirstPage') w1Turn(1); else if (a === 'LastPage') w1Turn(doc ? doc.numPages : 1);
  },
  executeSetOCGState() {},
};
`

// w1PdfAnnotJS renders the page's annotation layer (in render(), after the
// text layer; pg and vp are the page and its viewport).
const w1PdfAnnotJS = `
  try {
    const al = document.createElement('div'); al.className = 'annotationLayer'; al.id = 'al';
    const old = document.getElementById('al'); if (old) old.replaceWith(al); else pe.append(al);
    const avp = vp.clone({ dontFlip: true });
    await new pdfjs.AnnotationLayer({ div: al, page: pg, viewport: avp, linkService: w1Links, accessibilityManager: null,
      annotationCanvasMap: null, annotationEditorUIManager: null, structTreeLayer: null, annotationStorage: doc.annotationStorage })
      .render({ annotations: await pg.getAnnotations({ intent: 'display' }), linkService: w1Links, renderForms: false, imageResourcesPath: '' });
  } catch (e) {}
`

// w1PdfMsg takes the page's "open:<n>:<url>"; it reports whether m was one.
func w1PdfMsg(m string) bool {
	rest, ok := strings.CutPrefix(m, "open:")
	if !ok {
		return false
	}
	if _, u, ok := strings.Cut(rest, ":"); ok && u != "" {
		go openExternal(u)
	}
	return true
}
