package theme

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The faces the Electron renderer loads from public/fonts (Ioskeley Mono
// converted from its woff2) and the avatar the home hero shows.
var (
	//go:embed assets/Slabo27px-Regular.ttf
	slabo []byte
	//go:embed assets/IoskeleyMono-Regular.ttf
	ioskeley []byte
	//go:embed assets/IoskeleyMono-Bold.ttf
	ioskeleyBold []byte
	//go:embed assets/alma-icon.png
	almaIcon []byte
	// JetBrains Mono as Nerd Fonts patched it, the faces iOS and Android
	// bundle for their terminals (prompt glyphs included).
	//go:embed assets/JetBrainsMonoNerdFontMono-Regular.ttf
	jetbrainsMono []byte
	//go:embed assets/JetBrainsMonoNerdFontMono-Bold.ttf
	jetbrainsMonoBold []byte
	// JetBrainsMonoLicense is its SIL Open Font License, shipped with it.
	//go:embed assets/JetBrainsMono-OFL.txt
	JetBrainsMonoLicense string
)

// Font families, as index.css names them.
const (
	FontSerif = "Slabo 27px"
	FontMono  = "Ioskeley Mono"
	// FontTerminal is a terminal face the app brings along, offered in
	// Settings → Terminal whether or not the system has it.
	FontTerminal = "JetBrains Mono"
)

// TerminalFonts are the families the app bundles for Settings → Terminal.
var TerminalFonts = []string{FontTerminal}

var fontsOnce sync.Once

// RegisterFonts makes the app's fonts available to Font(family).
func RegisterFonts() {
	fontsOnce.Do(func() {
		_ = ui.RegisterFont(slabo, FontSerif)
		_ = ui.RegisterFont(ioskeley, FontMono)
		_ = ui.RegisterFont(ioskeleyBold, FontMono)
		_ = ui.RegisterFont(jetbrainsMono, FontTerminal)
		_ = ui.RegisterFont(jetbrainsMonoBold, FontTerminal)
	})
}

var (
	iconOnce sync.Once
	iconBmp  ui.ImageSource
)

// AlmaIcon is the 512×512 app avatar (src/assets/alma-icon.png).
func AlmaIcon() ui.ImageSource {
	iconOnce.Do(func() { iconBmp, _ = ui.DecodeImage(almaIcon) })
	return iconBmp
}

//go:embed assets/openclaw.png
var openclaw []byte

var (
	openclawOnce sync.Once
	openclawBmp  *ui.Bitmap
)

// OpenClawIcon is src/assets/openclaw.png under CSS filter: grayscale(1)
// (OpenClawIcon.tsx): each pixel's sRGB luma, 0.2126/0.7152/0.0722.
func OpenClawIcon() *ui.Bitmap {
	openclawOnce.Do(func() {
		src, err := png.Decode(bytes.NewReader(openclaw))
		if err != nil {
			return
		}
		b := src.Bounds()
		out := image.NewNRGBA(b)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
				l := uint8(math.Round(0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)))
				out.SetNRGBA(x, y, color.NRGBA{l, l, l, c.A})
			}
		}
		openclawBmp = ui.NewBitmap(out)
	})
	return openclawBmp
}

//go:embed assets/appicon-default.png
var appIconDefault []byte

//go:embed assets/appicon-alt1.png
var appIconAlt1 []byte

var (
	appIconsOnce sync.Once
	appIcons     map[string]ui.ImageSource
)

// AppIcon is one of the app icons Settings → General → App Icon offers
// (public/AppIcons/alma.png, alma-alt1.png), by its settings key.
func AppIcon(key string) ui.ImageSource {
	appIconsOnce.Do(func() {
		appIcons = map[string]ui.ImageSource{}
		for k, b := range map[string][]byte{"default": appIconDefault, "alt1": appIconAlt1} {
			if img, err := ui.DecodeImage(b); err == nil {
				appIcons[k] = img
			}
		}
	})
	return appIcons[key]
}
