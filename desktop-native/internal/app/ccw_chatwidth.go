package app

// Settings → User Interface → Chat Width (ui.chatWidth): on a wide window
// the messages and the composer stand in one centred column of at most
// this width instead of running from edge to edge, so a reply's lines and
// the user's bubbles stay within one glance (Discord: zkliang). No setting
// is "standard", a reading column whose reply text runs ~730pt, as in AMP
// and T3 Code; "full" is the old edge-to-edge layout.

// ccwWidths is each choice's column width: the list's content box, rows'
// own gutters inside it.
var ccwWidths = map[string]float32{
	"narrow":   700,
	"standard": 820, // a reply's text runs ~735pt
	"wide":     1040,
}

// ccwDefault is the choice with no setting.
const ccwDefault = "standard"

// ccwChoice is the chosen width's name: a stored one, else ccwDefault.
func ccwChoice(v any) string {
	if s, _ := v.(string); s == "full" {
		return s
	} else if _, ok := ccwWidths[s]; ok {
		return s
	}
	return ccwDefault
}

// ccwMaxW is the chosen column width, 0 for full.
func (a *App) ccwMaxW() float32 {
	if a.qwQuickChat() {
		return 0
	}
	return ccwWidths[ccwChoice(a.polSetting("ui", "chatWidth"))]
}

// ccwExtra is what to add to a pane of width w's left and right padding
// (l and r, the rail's clearance among them) so that its content is a
// column of maxW centred in the pane; nothing when it already fits.
func ccwExtra(w, maxW, l, r float32) (el, er float32) {
	if maxW <= 0 || w <= 0 || w-l-r <= maxW {
		return 0, 0
	}
	side := (w - maxW) / 2
	el, er = max(side-l, 0), max(side-r, 0)
	// a rail clearance wider than the margin leaves the column narrower
	// than maxW on that side only; it still keeps its centre near the pane's
	return el, er
}
