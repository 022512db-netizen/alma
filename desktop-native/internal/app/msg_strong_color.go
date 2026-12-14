package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Settings → User Interface → Advanced → Bold Text Color (ui.strongColor;
// Discord: WuSix): the ink of a reply's bold words, a hex colour. Unset,
// they keep the theme's foreground (msgProseTheme).
const msgStrongPath = "ui.strongColor"

// msgStrongColor reads ui.strongColor; ok is false when it is unset or
// not a hex colour.
func msgStrongColor(v any) (ui.Color, bool) {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	if !tcHexInputRe.MatchString(s) {
		return ui.Color{}, false
	}
	return ui.Hex(tcExpandHex(s)), true
}

// msgHex is c as #rrggbb, the picker's value for the theme's own ink.
func msgHex(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
