package app

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// ux_termname: a numbered terminal reads its name in the app's language
// (after T3Code #38565). Sessions are named "Terminal 3" when they open,
// and that name is kept as it is; what a tab, its label and the grid's
// accessible name show is "终端 3" or "ターミナル 3". A name that is not
// the default (one a user or program gave) shows as it is.
func artTermName(name string) string {
	n, ok := strings.CutPrefix(name, "Terminal ")
	if !ok || n == "" || strings.TrimLeft(n, "0123456789") != "" {
		return name
	}
	return i18n.T("artifactsUi.tabTerminal", "Terminal") + " " + n
}
