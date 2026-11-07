package app

import (
	"github.com/egoist/mygo"
)

// wxGalHeaderH is GalleryWindow's HEADER_HEIGHT: the content (and the
// loading / empty / error states, calc(100vh - 73px)) starts 73px down,
// below the fixed header, which is shorter (py-4 around a text-lg title,
// about 50px): the band between scrolls under nothing but the page.
const wxGalHeaderH = 73

// wxGalHeadH is the gallery header's laid-out height, from the last frame.
var wxGalHeadH float32

// wxGalTopGap is the space between the header's bottom and the content.
func wxGalTopGap() float32 {
	if wxGalHeadH <= 0 {
		return 0
	}
	return max(0, wxGalHeaderH-wxGalHeadH)
}

// wxRoundedGw gives the gallery and lightbox windows the macOS shell of
// Electron's: a transparent window whose page is rounded-[26px], with the
// Liquid Glass layer (cornerRadius 26) behind it. The page paints an
// opaque bg-background (bg-black/95 in the lightbox) over the glass, so
// what shows is the window cut to 26px continuous corners; mygo rounds a
// frameless macOS window (still titled, buttons hidden, as here).
func wxRoundedGw(o mygo.WindowOptions) mygo.WindowOptions {
	if gwMac() {
		o.Frameless = true
		o.CornerRadius = n1MacWindowRadius() // n1: c1aaeb42 (was 26)
	}
	return o
}
