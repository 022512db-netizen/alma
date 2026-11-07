package app

// azPdfTextLayerCSS is react-pdf's TextLayer.css over pdf.js 5's
// textLayer rules (pdf_viewer.css): transparent, absolutely placed spans
// over the page canvas, so the page's text can be selected and copied
// (⌘A ⌘C, as PdfPreview: its container's mousedown preventDefault keeps
// a drag panning rather than selecting). The page body is user-select:
// none; the layer opts back in.
const azPdfTextLayerCSS = `.textLayer{position:absolute;text-align:initial;inset:0;overflow:clip;opacity:1;line-height:1;text-size-adjust:none;
  forced-color-adjust:none;transform-origin:0 0;caret-color:CanvasText;z-index:0;user-select:text;-webkit-user-select:text}
.textLayer :is(span,br){color:transparent;position:absolute;white-space:pre;cursor:text;transform-origin:0% 0%}
.textLayer > :not(.markedContent),.textLayer .markedContent span:not(.markedContent){z-index:1}
.textLayer span.markedContent{top:0;height:0}
.textLayer span[role="img"]{user-select:none;cursor:default}
.textLayer ::selection{background:rgba(0 0 255 / 0.25);background:color-mix(in srgb, AccentColor, transparent 75%)}
.textLayer br::selection{background:transparent}
.textLayer .endOfContent{display:block;position:absolute;inset:100% 0 0;z-index:0;cursor:default;user-select:none}
.textLayer.selecting .endOfContent{top:0}`
