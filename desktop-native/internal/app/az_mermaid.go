package app

// Mermaid alignment with beautiful-mermaid (the renderer Electron uses for
// both the inline block and the artifact panel): edge labels sit in their
// own layer as ELK's inline label dummies do (elk.edgeLabels.inline), in a
// bordered box (renderEdgeLabel: padding 8, rx 2, fill bg, 1px
// inner-stroke), and the diagram zooms by wheel and pinch (useZoomPan).

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// azMerLabelPad is renderEdgeLabel's padding.
const azMerLabelPad = 8

// azMerKind is a translated diagram's renderer, from its boxes: "class"
// (renderClassDiagram), "entity" (renderErDiagram) or "" (flowchart and
// state, renderEdgeLabel).
func azMerKind(n *merNode) string {
	if n != nil && n.pol != nil && (n.pol.kind == "class" || n.pol.kind == "entity") {
		return n.pol.kind
	}
	return ""
}

// azMerEdgeStyle is the renderer kind an edge's label is drawn in.
func azMerEdgeStyle(e *merEdge) string {
	if k := azMerKind(e.from); k != "" {
		return k
	}
	return azMerKind(e.to)
}

// azMerSplitLabels gives every labelled forward edge a label node in a
// layer of its own between its ends, as ELK's label dummies do: A→B
// becomes A→[label]→B, the label node drawn as the edge's label. Flowchart
// and state labels are padded 8 (renderEdgeLabel); class and ER labels
// are sized as their ELK labels, text + 8 × text + 6. Back edges keep
// their label on the edge. A class/ER edge's end markers go one to each
// half.
func azMerSplitLabels(f *merFlow) {
	has := false
	for _, e := range f.edges {
		if e.hasLabel && e.from != e.to {
			has = true
			break
		}
	}
	if !has {
		return
	}
	merLayers(f)
	var out []*merEdge
	for _, e := range f.edges {
		if !e.hasLabel || e.from == e.to || e.to.layer <= e.from.layer {
			out = append(out, e)
			continue
		}
		kind := azMerEdgeStyle(e)
		d := &merNode{id: "\x00azlabel", shape: "azlabel", text: e.label, defined: true}
		d.w, d.h = e.label.w+2*azMerLabelPad, e.label.h+2*azMerLabelPad
		if kind != "" {
			d.shape = "azlabel-" + kind
			d.w, d.h = e.label.w+8, e.label.h+6
		}
		f.list = append(f.list, d)
		in := *e
		in.to, in.head, in.hasLabel = d, false, false
		on := *e
		on.from, on.tail, on.hasLabel = d, false, false
		if e.pol != nil {
			pi, po := *e.pol, *e.pol
			pi.endMark, pi.hasEnd = "", false
			po.startMark, po.hasStart = "", false
			in.pol, on.pol = &pi, &po
		}
		out = append(out, &in, &on)
	}
	f.edges = out
	for _, n := range f.list {
		n.layer = 0
	}
}

// azMerLabelNode draws a label node of azMerSplitLabels; false for any
// other node.
func azMerLabelNode(p *ui.Painter, cx, cy float32, n *merNode, col merColors) bool {
	switch n.shape {
	case "azlabel":
		azMerDrawLabel(p, cx, cy, n.text, "", col)
	case "azlabel-class":
		azMerDrawLabel(p, cx, cy, n.text, "class", col)
	case "azlabel-entity":
		azMerDrawLabel(p, cx, cy, n.text, "entity", col)
	default:
		return false
	}
	return true
}

// azMerDrawLabel draws an edge label centered on (cx, cy). style "" is
// renderEdgeLabel (padding 8, rx 2, bg fill, 1px inner stroke), "entity"
// renderRelationshipLabel (text + 8 × text + 6, 0.5px stroke) and
// "class" renderRelationshipLabels (bare muted text 8px above).
func azMerDrawLabel(p *ui.Painter, cx, cy float32, t merText, style string, col merColors) {
	bw, bh, sw := t.w+2*azMerLabelPad, t.h+2*azMerLabelPad, float32(1)
	switch style {
	case "class":
		t.draw(p, cx, cy-8, col.muted)
		return
	case "entity":
		bw, bh, sw = t.w+8, t.h+6, 0.5
	}
	r := ui.Rect{X: cx - bw/2, Y: cy - bh/2, W: bw, H: bh}
	p.Fill(r, col.bg, 2)
	p.Stroke(r, col.bg.Mix(col.fg, 0.12), 2, sw)
	t.draw(p, cx, cy, col.muted)
}

// azZoomInput zooms *zoom by the wheel (±step a notch, as useZoomPan's
// onWheel) and by pinching (by the pinch's factor, as its touch
// handler), within minZ–maxZ. needMod gates the wheel behind Ctrl/Cmd
// (requireModifierForWheel: the inline block, so a bare wheel still
// scrolls the chat).
func azZoomInput(el ui.Element, zoom *float32, minZ, maxZ, step float32, needMod bool) {
	el.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputScroll:
			if ev.DY == 0 || needMod && ev.Mods&(ui.Ctrl|ui.Super) == 0 {
				return false
			}
			d := step
			if ev.DY > 0 {
				d = -step
			}
			*zoom = min(maxZ, max(minZ, *zoom+d))
			return true
		case ui.InputZoom:
			if ev.Scale <= 0 {
				return false
			}
			*zoom = min(maxZ, max(minZ, *zoom*ev.Scale))
			return true
		}
		return false
	})
}

// azMerFitW is the inline diagram's width at rest: its own, or less so
// that it is at most 68vh tall ([&_svg]:max-h-[68vh]).
func azMerFitW(c *ui.Context, d *merDiagram) float32 {
	_, wh := c.Size()
	if maxH := wh * 0.68; d.h > maxH && maxH > 0 {
		return d.w * maxH / d.h
	}
	return d.w
}

// azMerPanelAnnotate is MermaidRenderer's Annotate & Edit: a divider and
// a size-7 Wand2 button (a spinner while it rasterizes), shown when the
// panel belongs to a thread. It shares the inline block's flow
// (polMerAnnotate: rasterize, open the lightbox annotator tagged with
// the diagram source). The web-view fallback has no native diagram to
// rasterize, so the button is left out there.
func (a *App) azMerPanelAnnotate(c *ui.Context, p *theme.Palette, d *merDiagram, code string) {
	if a.current == "" || d == nil {
		return
	}
	// mx-0.5 h-4 w-px bg-border
	ui.Box(c.Key("az-mer-sep")).Size(1, 13).Margin(0, 1.625).Background(p.Border).Shrink(0)
	label := i18n.T("chat.mermaidAnnotate.buttonTitle", "Annotate & Edit")
	if a.pol().merBusy[polMerHash(code)] {
		b := ui.ButtonBase(c.Key("az-mer-ann")).Size(22.75, 22.75).Radius(radiusMd).Label(label).Tooltip(label).Disabled(true).
			Justify(ui.Center).AlignItems(ui.Center).Opacity(0.5)
		b.Children(func() {
			ic := ui.Icon(c, polLoader2).Size(13, 13).TextColor(p.Foreground)
			ic.TransformOrigin(0.5, 0.5).Rotate(ic.Loop("spin", time.Second, ui.Linear) * 360)
		})
		return
	}
	if apGhostBtn(c.Key("az-mer-ann"), p, polWand2, 22.75, 13, label, false) {
		a.polMerAnnotate(d, code, p.Background)
	}
}
