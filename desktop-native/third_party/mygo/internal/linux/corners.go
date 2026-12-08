//go:build linux && (amd64 || arm64)

package linux

import (
	"encoding/json"
	"os"
	"os/exec"
	"time"
)

// Square corners on Linux: the corners are the window manager's, or GTK's
// for a window it decorates itself (useCSD). A style class takes GTK's
// rounding away; Hyprland, which rounds every window it tiles or floats
// (decoration:rounding), is asked through hyprctl to leave this one square.

const squareCSS = `window.mygo-square, window.mygo-square decoration, window.mygo-square decoration-overlay { border-radius: 0; }`

var squareStyled bool

// SetSquareCorners asks for square corners (on) or the desktop's own.
func (w *window) SetSquareCorners(on bool) {
	if w.closed || w.square == on {
		return
	}
	w.square = on
	if !squareStyled {
		provider := gtkCssProviderNew()
		gtkCssProviderLoadFromData(provider, cs(squareCSS), len(squareCSS), nil)
		gtkStyleContextAddProviderForScreen(gtkWidgetGetScreen(w.win), provider, 600) // GTK_STYLE_PROVIDER_PRIORITY_APPLICATION
		gObjectUnref(provider)
		squareStyled = true
	}
	style := gtkWidgetGetStyleContext(w.win)
	if on {
		gtkStyleContextAddClass(style, cs("mygo-square"))
	} else {
		gtkStyleContextRemoveClass(style, cs("mygo-square"))
	}

	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		go hyprRounding(w.Title(), on)
	}
}

// hyprClient is what hyprRounding reads of `hyprctl clients -j`.
type hyprClient struct {
	Address string `json:"address"`
	PID     int    `json:"pid"`
	Title   string `json:"title"`
}

// hyprRounding sets (square) or unsets Hyprland's rounding of this
// process's window titled title, or of its only window. A window asked for
// before it maps is not listed yet: it is looked for again for a few
// seconds.
func hyprRounding(title string, square bool) {
	val := "unset"
	if square {
		val = "0"
	}
	pid := os.Getpid()
	for range 12 {
		out, err := exec.Command("hyprctl", "clients", "-j").Output()
		if err != nil {
			return // no hyprctl
		}
		var clients []hyprClient
		if json.Unmarshal(out, &clients) == nil {
			var mine []hyprClient
			addr := ""
			for _, c := range clients {
				if c.PID == pid {
					mine = append(mine, c)
					if c.Title == title {
						addr = c.Address
					}
				}
			}
			if addr == "" && len(mine) == 1 {
				addr = mine[0].Address
			}
			if addr != "" {
				_ = exec.Command("hyprctl", "dispatch", "setprop", "address:"+addr, "rounding", val).Run()
				return
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
}
