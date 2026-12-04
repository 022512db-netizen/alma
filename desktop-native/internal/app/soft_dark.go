package app

// themeSoftDark is general.theme's Soft Dark: the dark appearance drawn in
// theme.SoftDark, a step lighter than Dark for long reading. It sits
// between Light and Dark in Settings → Theme.
const themeSoftDark = "soft-dark"

// themeForced is the appearance a theme setting forces: dark for Dark and
// Soft Dark, light for Light; forced is false for System.
func themeForced(v string) (dark, forced bool) {
	switch v {
	case "dark", themeSoftDark:
		return true, true
	case "light":
		return false, true
	}
	return false, false
}

// themeSetDarkBase points paletteDark (and uiDark) at Soft Dark or Dark.
func themeSetDarkBase(soft bool) {
	if soft {
		paletteDark, uiDark = paletteSoftDark, uiSoftDark
		return
	}
	paletteDark, uiDark = paletteHardDark, uiHardDark
}

// siUiSunMoon is Lucide's sun-moon: Soft Dark, between Light's sun and
// Dark's moon.
var siUiSunMoon = lucideStroke(`<path d="M12 2v2"></path><path d="M14.837 16.385a6 6 0 1 1-7.223-7.222c.624-.147.97.66.715 1.248a4 4 0 0 0 5.26 5.259c.589-.255 1.396.09 1.248.715"></path><path d="M16 12a4 4 0 0 0-4-4"></path><path d="m19 5-1.256 1.256"></path><path d="M20 12h2"></path>`, "2")
