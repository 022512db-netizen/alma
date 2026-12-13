package app

// The herdr sidebar's small pieces: a computer's name and route line
// (HostRouteLine.tsx), the short time (time.ts), the status dot and the
// agent's mark (AgentMark.tsx).

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

var (
	//go:embed hds_assets/alma-icon.png
	hdsAlmaPNG []byte
	//go:embed hds_assets/herdr-icon.png
	hdsHerdrPNG []byte
	//go:embed hds_assets/codex.png
	hdsCodexPNG []byte
	//go:embed hds_assets/codex-mask.png
	hdsCodexMaskPNG []byte
	//go:embed hds_assets/agy.png
	hdsAgyPNG []byte
)

var (
	hdsBitmapsOnce sync.Once
	hdsAlmaBM      *ui.Bitmap
	hdsHerdrBM     *ui.Bitmap
	hdsCodexBM     *ui.Bitmap
	hdsAgyBM       *ui.Bitmap
	hdsCodexMask   image.Image
	hdsTintMu      sync.Mutex
	hdsTinted      = map[ui.Color]*ui.Bitmap{}
)

func hdsBitmaps() {
	hdsBitmapsOnce.Do(func() {
		hdsAlmaBM, _ = ui.DecodeBitmap(hdsAlmaPNG)
		hdsHerdrBM, _ = ui.DecodeBitmap(hdsHerdrPNG)
		hdsCodexBM, _ = ui.DecodeBitmap(hdsCodexPNG)
		hdsAgyBM, _ = ui.DecodeBitmap(hdsAgyPNG)
		hdsCodexMask, _ = png.Decode(bytes.NewReader(hdsCodexMaskPNG))
	})
}

// hdsAlmaIcon is the Alma segment's and an Alma chat row's portrait: the
// app icon Settings → General → App Icon picked (theme.AlmaIcon), else
// alma-icon.png. Before, both kept the default after a pick (Discord: Alex).
func hdsAlmaIcon() ui.ImageSource {
	if theme.AppIconKey() != "default" {
		if img := theme.AlmaIcon(); img != nil {
			return img
		}
	}
	return hdsBitmapSource(hdsAlmaBM)
}

// hdsBitmapSource is bm as an image source, nil when bm is: a nil
// *ui.Bitmap in the interface would not compare equal to nil.
func hdsBitmapSource(bm *ui.Bitmap) ui.ImageSource {
	if bm == nil {
		return nil
	}
	return bm
}

// hdsCodexTinted is codex's silhouette in col: the mask's alpha, as CSS
// mask-image paints bg-current through it.
func hdsCodexTinted(col ui.Color) *ui.Bitmap {
	hdsBitmaps()
	hdsTintMu.Lock()
	defer hdsTintMu.Unlock()
	if bm := hdsTinted[col]; bm != nil {
		return bm
	}
	if hdsCodexMask == nil {
		return nil
	}
	b := hdsCodexMask.Bounds()
	out := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, ma := hdsCodexMask.At(x, y).RGBA()
			out.SetNRGBA(x, y, color.NRGBA{R: col.R, G: col.G, B: col.B, A: uint8(uint32(col.A) * (ma >> 8) / 255)})
		}
	}
	bm := ui.NewBitmap(out)
	hdsTinted[col] = bm
	return bm
}

// The marks as SVG: Claude's spark (lobehub), pi's three blocks (pi.dev).
const hdsClaudePath = `M4.709 15.955l4.72-2.647.08-.23-.08-.128H9.2l-.79-.048-2.698-.073-2.339-.097-2.266-.122-.571-.121L0 11.784l.055-.352.48-.321.686.06 1.52.103 2.278.158 1.652.097 2.449.255h.389l.055-.157-.134-.098-.103-.097-2.358-1.596-2.552-1.688-1.336-.972-.724-.491-.364-.462-.158-1.008.656-.722.881.06.225.061.893.686 1.908 1.476 2.491 1.833.365.304.145-.103.019-.073-.164-.274-1.355-2.446-1.446-2.49-.644-1.032-.17-.619a2.97 2.97 0 01-.104-.729L6.283.134 6.696 0l.996.134.42.364.62 1.414 1.002 2.229 1.555 3.03.456.898.243.832.091.255h.158V9.01l.128-1.706.237-2.095.23-2.695.08-.76.376-.91.747-.492.584.28.48.685-.067.444-.286 1.851-.559 2.903-.364 1.942h.212l.243-.242.985-1.306 1.652-2.064.73-.82.85-.904.547-.431h1.033l.76 1.129-.34 1.166-1.064 1.347-.881 1.142-1.264 1.7-.79 1.36.073.11.188-.02 2.856-.606 1.543-.28 1.841-.315.833.388.091.395-.328.807-1.969.486-2.309.462-3.439.813-.042.03.049.061 1.549.146.662.036h1.622l3.02.225.79.522.474.638-.079.485-1.215.62-1.64-.389-3.829-.91-1.312-.329h-.182v.11l1.093 1.068 2.006 1.81 2.509 2.33.127.578-.322.455-.34-.049-2.205-1.657-.851-.747-1.926-1.62h-.128v.17l.444.649 2.345 3.521.122 1.08-.17.353-.608.213-.668-.122-1.374-1.925-1.415-2.167-1.143-1.943-.14.08-.674 7.254-.316.37-.729.28-.607-.461-.322-.747.322-1.476.389-1.924.315-1.53.286-1.9.17-.632-.012-.042-.14.018-1.434 1.967-2.18 2.945-1.726 1.845-.414.164-.717-.37.067-.662.401-.589 2.388-3.036 1.44-1.882.93-1.086-.006-.158h-.055L4.132 18.56l-1.13.146-.487-.456.061-.746.231-.243 1.908-1.312-.006.006z`

var (
	hdsClaudeSVG      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#D97757" d="` + hdsClaudePath + `"/></svg>`))
	hdsClaudeMutedSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="` + hdsClaudePath + `"/></svg>`))
	hdsPiPaths        = []string{
		`M165.29 165.29H517.36V400H400V282.65H165.29Z`,
		`M165.29 282.65H282.65V400H400V517.36H282.65V634.72H165.29Z`,
		`M517.36 400H634.72V634.72H517.36Z`,
	}
	// Antigravity's arch (lobehub); in colour it's the bitmap hdsAgyBM.
	hdsAgyMutedSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" fill-rule="evenodd" d="M21.751 22.607c1.34 1.005 3.35.335 1.508-1.508C17.73 15.74 18.904 1 12.037 1 5.17 1 6.342 15.74.815 21.1c-2.01 2.009.167 2.511 1.507 1.506 5.192-3.517 4.857-9.714 9.715-9.714 4.857 0 4.522 6.197 9.714 9.715z"/></svg>`))
	// Amp's three chevrons (lobehub), in its red or muted.
	hdsAmpSVG      = hdsAmp("#F34E3F")
	hdsAmpMutedSVG = hdsAmp("currentColor")
	// OpenCode's mark is one ink, so it takes the text's colour.
	hdsOpenCodeSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M16.8 4.8H7.2V19.2H16.8V4.8ZM21.6 24H2.4V0H21.6V24Z"/><path fill="currentColor" opacity="0.35" d="M16.8 19.2H7.2V9.6H16.8V19.2Z"/></svg>`))
	// Grok Build's mark (xAI's Grok, lobehub), one ink like OpenCode's.
	hdsGrokSVG     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M9.27 15.29l7.978-5.897c.391-.29.95-.177 1.137.272.98 2.369.542 5.215-1.41 7.169-1.951 1.954-4.667 2.382-7.149 1.406l-2.711 1.257c3.889 2.661 8.611 2.003 11.562-.953 2.341-2.344 3.066-5.539 2.388-8.42l.006.007c-.983-4.232.242-5.924 2.75-9.383.06-.082.12-.164.179-.248l-3.301 3.305v-.01L9.267 15.292M7.623 16.723c-2.792-2.67-2.31-6.801.071-9.184 1.761-1.763 4.647-2.483 7.166-1.425l2.705-1.25a7.808 7.808 0 00-1.829-1A8.975 8.975 0 005.984 5.83c-2.533 2.536-3.33 6.436-1.962 9.764 1.022 2.487-.653 4.246-2.34 6.022-.599.63-1.199 1.259-1.682 1.925l7.62-6.815"/></svg>`))
	hdsPiSVG       = hdsPi([]string{"#F09082", "#4D9ABF", "#F1BE58"})
	hdsPiMutedSVG  = hdsPi([]string{"currentColor", "currentColor", "currentColor"})
	// Devin's three hexagon links (lobehub), in its blues and green or muted.
	hdsDevinPaths = []string{
		`M2.033 9.867 l2.554 1.483 a.589 .589 0 0 0 .592 0 l2.554 -1.483 .01 -.008 a.608 .608 0 0 0 .11 -.084 l.013 -.015 a.631 .631 0 0 0 .076 -.1 c.003 -.005 .008 -.01 .01 -.016 a.558 .558 0 0 0 .052 -.125 l.007 -.028 a.611 .611 0 0 0 .019 -.14 V7.868 c0 -.572 .307 -1.105 .8 -1.392 a1.595 1.595 0 0 1 1.598 0 l1.277 .742 a.54 .54 0 0 0 .129 .053 l.028 .01 c.044 .01 .088 .015 .133 .016 h.006 l.013 -.002 a.587 .587 0 0 0 .27 -.074 l.011 -.004 2.554 -1.483 a.596 .596 0 0 0 .297 -.516 V2.253 a.595 .595 0 0 0 -.297 -.516 L12.293 .257 a.587 .587 0 0 0 -.591 0 L9.148 1.737 l-.01 .01 a.609 .609 0 0 0 -.109 .083 l-.014 .015 a.632 .632 0 0 0 -.076 .1 c-.003 .005 -.008 .01 -.01 .016 a.57 .57 0 0 0 -.052 .124 l-.007 .028 a.612 .612 0 0 0 -.018 .14 v1.483 c0 .572 -.307 1.105 -.8 1.393 a1.597 1.597 0 0 1 -1.599 0 l-1.276 -.742 a.603 .603 0 0 0 -.13 -.053 l-.028 -.008 a.658 .658 0 0 0 -.133 -.018 h-.02 a.57 .57 0 0 0 -.269 .074 c-.003 .002 -.008 .002 -.012 .005 L2.033 5.872 a.596 .596 0 0 0 -.297 .515 v2.966 c0 .213 .113 .41 .297 .515z`,
		`M15.943 10.607 a1.596 1.596 0 0 1 1.599 0 l1.276 .74 c.041 .025 .085 .04 .13 .055 l.028 .008 c.043 .01 .088 .016 .133 .018 h.005 c.005 0 .01 -.002 .014 -.003 a.474 .474 0 0 0 .122 -.016 l.021 -.005 a.616 .616 0 0 0 .126 -.052 c.004 -.002 .009 -.002 .013 -.005 l2.554 -1.482 a.597 .597 0 0 0 .297 -.516 V6.383 a.596 .596 0 0 0 -.297 -.515 l-2.552 -1.483 a.587 .587 0 0 0 -.592 0 l-2.553 1.482 -.011 .008 a.61 .61 0 0 0 -.108 .084 l-.014 .016 a.637 .637 0 0 0 -.076 .1 c-.003 .005 -.008 .01 -.01 .016 a.57 .57 0 0 0 -.052 .124 l-.007 .029 a.612 .612 0 0 0 -.018 .14 v1.482 c0 .572 -.307 1.105 -.8 1.393 a1.597 1.597 0 0 1 -1.599 0 l-1.276 -.742 a.584 .584 0 0 0 -.13 -.053 l-.028 -.008 a.62 .62 0 0 0 -.133 -.018 h-.02 a.587 .587 0 0 0 -.269 .074 l-.012 .004 L9.15 10 a.596 .596 0 0 0 -.296 .516 v2.966 c0 .212 .112 .409 .296 .515 l2.554 1.483 s.008 .002 .012 .005 c.04 .022 .082 .04 .126 .052 l.02 .004 a.57 .57 0 0 0 .123 .017 l.014 .002 h.006 c.054 0 .108 -.01 .16 -.025 a.587 .587 0 0 0 .13 -.054 l1.277 -.741 a1.597 1.597 0 0 1 2.398 1.392 v1.482 c0 .049 .007 .095 .019 .14 l.007 .028 a.619 .619 0 0 0 .051 .125 c.004 .006 .008 .01 .01 .016 a.6 .6 0 0 0 .076 .1 l.014 .015 c.033 .032 .069 .06 .108 .084 .004 .002 .006 .006 .011 .008 l2.554 1.483 a.59 .59 0 0 0 .593 0 l2.554 -1.483 a.597 .597 0 0 0 .296 -.516 v-2.965 a.595 .595 0 0 0 -.296 -.516 l-2.554 -1.483 s-.008 -.002 -.012 -.005 a.54 .54 0 0 0 -.126 -.051 c-.007 -.003 -.013 -.003 -.02 -.005 a.635 .635 0 0 0 -.125 -.017 h-.018 a.557 .557 0 0 0 -.16 .026 .588 .588 0 0 0 -.13 .053 l-1.276 .742 a1.595 1.595 0 0 1 -1.598 0 1.615 1.615 0 0 1 0 -2.785 l-.005 -.001z`,
		`M14.848 18.265 l-2.554 -1.482 -.012 -.005 a.526 .526 0 0 0 -.126 -.052 c-.007 -.002 -.014 -.002 -.02 -.005 a.64 .64 0 0 0 -.124 -.017 h-.02 a.56 .56 0 0 0 -.16 .026 .588 .588 0 0 0 -.13 .053 l-1.276 .742 a1.594 1.594 0 0 1 -1.598 0 c-.493 -.286 -.8 -.82 -.8 -1.393 V14.65 a.563 .563 0 0 0 -.018 -.14 l-.008 -.028 a.604 .604 0 0 0 -.051 -.124 l-.01 -.017 a.603 .603 0 0 0 -.076 -.1 l-.014 -.015 a.596 .596 0 0 0 -.109 -.084 c-.003 -.002 -.005 -.006 -.01 -.008 L5.178 12.65 a.587 .587 0 0 0 -.591 0 l-2.554 1.483 a.596 .596 0 0 0 -.297 .516 v2.965 c0 .213 .113 .41 .297 .516 l2.554 1.483 .012 .004 a.618 .618 0 0 0 .267 .074 l.016 .002 h.007 a.55 .55 0 0 0 .16 -.026 .584 .584 0 0 0 .129 -.053 l1.277 -.742 a1.597 1.597 0 0 1 2.398 1.393 v1.482 c0 .05 .007 .095 .019 .14 l.007 .028 c.013 .044 .03 .085 .051 .125 l.01 .016 c.022 .036 .047 .07 .076 .1 l.014 .015 c.032 .032 .069 .06 .109 .084 l.01 .008 2.554 1.483 a.587 .587 0 0 0 .593 0 l2.554 -1.483 a.596 .596 0 0 0 .296 -.515 v-2.966 a.596 .596 0 0 0 -.296 -.516 h-.002z`,
	}
	hdsDevinSVG      = hdsDevin([]string{"#3969CA", "#21C19A", "#0294DE"})
	hdsDevinMutedSVG = hdsDevin([]string{"currentColor", "currentColor", "currentColor"})
)

func hdsDevin(fills []string) *ui.SVG {
	s := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`
	for i, d := range hdsDevinPaths {
		s += `<path fill="` + fills[i] + `" d="` + d + `"/>`
	}
	return ui.MustParseSVG([]byte(s + `</svg>`))
}

func hdsAmp(fill string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g fill="` + fill + `"><path d="M15.087 23.18L12.03 24l-2.097-7.823-5.738 5.738-2.251-2.251 5.718-5.719-7.769-2.082.82-3.057 11.294 3.08 3.08 11.295z"/><path d="M19.505 18.762l-3.057.82-2.564-9.573-9.572-2.564.819-3.057 11.295 3.079 3.08 11.295z"/><path d="M23.893 14.374l-3.057.82-2.565-9.572L8.7 3.057 9.52 0l11.295 3.08 3.079 11.294z"/></g></svg>`))
}

func hdsPi(fills []string) *ui.SVG {
	s := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="165.29 165.29 469.43 469.43">`
	for i, d := range hdsPiPaths {
		s += `<path fill="` + fills[i] + `" d="` + d + `"/>`
	}
	return ui.MustParseSVG([]byte(s + `</svg>`))
}

// hdsAgentMark is AgentMark: small is the rows' 11px box, else 14; muted
// draws it in fg/.4. Anything but a known agent is an empty box of the
// same size.
func hdsAgentMark(c *ui.Context, p *theme.Palette, agent string, small, muted bool) ui.Element {
	box := float32(14)
	if small {
		box = 11
	}
	return hdsAgentMarkSized(c, p, agent, box, muted)
}

// hdsAgentMarkInk is the grey of a muted agent mark.
func hdsAgentMarkInk(p *theme.Palette) ui.Color { return p.Foreground.Alpha(0.4) }

func hdsAgentMarkSized(c *ui.Context, p *theme.Palette, agent string, box float32, muted bool) ui.Element {
	grey := hdsAgentMarkInk(p)
	const unit = 1 // one CSS px
	b := ui.Box(c).Size(box, box).Shrink(0).Justify(ui.Center).AlignItems(ui.Center)
	b.Children(func() {
		switch agent {
		case "claude":
			ic := hdsClaudeSVG
			if muted {
				ic = hdsClaudeMutedSVG
			}
			if muted {
				ui.Icon(c, ic).Size(box-unit, box-unit).TextColor(grey)
			} else {
				// Its own colors: Icon would tint it.
				ui.Image(c, ic).Size(box-unit, box-unit).Fit(ui.Contain)
			}
		case "codex":
			if muted {
				if bm := hdsCodexTinted(grey); bm != nil {
					ui.Image(c, bm).Size(box, box).Fit(ui.Contain)
				}
			} else {
				hdsBitmaps()
				if hdsCodexBM != nil {
					ui.Image(c, hdsCodexBM).Size(box, box).Fit(ui.Contain)
				}
			}
		case "pi", "omp":
			ic := hdsPiSVG
			if muted {
				ic = hdsPiMutedSVG
			}
			if muted {
				ui.Icon(c, ic).Size(box-2*unit, box-2*unit).TextColor(grey)
			} else {
				ui.Image(c, ic).Size(box-2*unit, box-2*unit).Fit(ui.Contain)
			}
		case "amp":
			if muted {
				ui.Icon(c, hdsAmpMutedSVG).Size(box-2*unit, box-2*unit).TextColor(grey)
			} else {
				ui.Image(c, hdsAmpSVG).Size(box-2*unit, box-2*unit).Fit(ui.Contain)
			}
		case "opencode":
			ink := p.Foreground
			if muted {
				ink = grey
			}
			ui.Icon(c, hdsOpenCodeSVG).Size(box-2*unit, box-2*unit).TextColor(ink)
		case "grok":
			ink := p.Foreground
			if muted {
				ink = grey
			}
			ui.Icon(c, hdsGrokSVG).Size(box-2*unit, box-2*unit).TextColor(ink)
		case "devin":
			if muted {
				ui.Icon(c, hdsDevinMutedSVG).Size(box-unit, box-unit).TextColor(grey)
			} else {
				ui.Image(c, hdsDevinSVG).Size(box-unit, box-unit).Fit(ui.Contain)
			}
		case "agy":
			if muted {
				ui.Icon(c, hdsAgyMutedSVG).Size(box-unit, box-unit).TextColor(grey)
			} else {
				hdsBitmaps()
				if hdsAgyBM != nil {
					ui.Image(c, hdsAgyBM).Size(box-unit, box-unit).Fit(ui.Contain)
				}
			}
		}
	})
	return b
}

// hdsHostName is useHostName: a remembered computer's label, else "This
// Mac" (this one).
func hdsHostName(h *herdr.Host) string {
	if h == nil || !h.Remote {
		if runtime.GOOS == "darwin" {
			return i18n.T("herdr.host.thisMac", "This Mac")
		}
		return i18n.T("herdr.host.thisComputer", "This computer")
	}
	return h.Label
}

// hdsRNetwork is lucide's network: a direct road over Tailscale.
var hdsRNetwork = lucideStroke(`<rect x="16" y="16" width="6" height="6" rx="1"></rect><rect x="2" y="16" width="6" height="6" rx="1"></rect><rect x="9" y="2" width="6" height="6" rx="1"></rect><path d="M5 16v-3a1 1 0 0 1 1-1h12a1 1 0 0 1 1 1v3"></path><path d="M12 12V8"></path>`, "2.2")

type hdsRouteLook struct {
	icon *ui.SVG
	text string
	spin bool
	tone string // "", "warn", "error"
}

// hdsLookOf is useRouteLook: nil for this computer.
func hdsLookOf(h *herdr.Host) *hdsRouteLook {
	if h == nil || !h.Remote {
		return nil
	}
	s := h.Status
	switch {
	case s == nil || s.State == herdr.TunnelIdle:
		return &hdsRouteLook{icon: hdsRWifiOff, text: i18n.T("herdr.route.notConnected", "Not connected")}
	case s.State == herdr.TunnelReady:
		if s.Route == "direct" && s.Tailnet {
			return &hdsRouteLook{icon: hdsRNetwork, text: i18n.T("herdr.route.tailscale", "Direct over Tailscale")}
		}
		if s.Route == "direct" {
			return &hdsRouteLook{icon: hdsRWifi, text: i18n.T("herdr.route.direct", "Local network")}
		}
		return &hdsRouteLook{icon: hdsRCloud, text: i18n.T("herdr.route.relay", "Via relay")}
	case s.State == herdr.TunnelConnecting:
		t := i18n.T("herdr.route.connecting", "Connecting…")
		if s.Route == "relay" {
			t = i18n.T("herdr.route.relayReconnecting", "Reconnecting · via relay")
		}
		return &hdsRouteLook{icon: hdsRLoader2, spin: true, tone: "warn", text: t}
	case s.Repair:
		return &hdsRouteLook{icon: hdsRKeyRound, tone: "error", text: i18n.T("herdr.route.pairAgain", "Pairing code changed · pair again")}
	}
	return &hdsRouteLook{icon: hdsRWifiOff, tone: "error", text: i18n.T("herdr.route.offline", "Offline")}
}

// hdsRouteLine is HostRouteLine: "Local network", "Via relay"… in 11px
// (8.94) under a computer's name.
func hdsRouteLine(c *ui.Context, p *theme.Palette, h *herdr.Host) {
	look := hdsLookOf(h)
	if look == nil {
		return
	}
	fg := p.MutedForeground
	switch look.tone {
	case "warn":
		fg = p.Foreground
	case "error":
		fg = p.Destructive.Alpha(0.8)
	}
	row := ui.Row(c).MinWidth(0).AlignItems(ui.Center).Gap(3.25)
	if h.Status != nil && h.Status.Error != "" {
		szTitleTip(c, p, row, h.Status.Error) // z6: title=, the system tooltip
	}
	row.Children(func() {
		ic := ui.Icon(c, look.icon).Size(11, 11).TextColor(fg).Shrink(0)
		if look.spin {
			ic.TransformOrigin(.5, .5).Rotate(spinDeg(ic, "spin", time.Second))
		}
		ui.Text(c, look.text).FontSize(11).LineHeight(14.0 / 11).TextColor(fg).MaxLines(1).Ellipsis("…").TextAlign(ui.Start).Shrink(1).MinWidth(0)
	})
}

// hdsShortTime is a row's time (hdsRowTime, as iOS's): the clock today,
// "Yesterday", the weekday within the week, the date before that. Times
// are Unix ms.
func hdsShortTime(t, now int64) string {
	return hdsRowTime(t, time.UnixMilli(now))
}

var (
	hdsOrange500  = ui.Hex("#bf927c")
	hdsEmerald500 = ui.Hex("#7ba791")
)

// hdsStatusDot is StatusDot: 7px (5.69), orange with a ping while
// blocked, emerald when done, fg/.4 while working.
var hdsPingEase = ui.CubicBezier(0, 0, .2, 1)

type d2PingStartKey struct{}

func hdsStatusDot(c *ui.Context, p *theme.Palette, status herdr.AgentStatus, id ...string) {
	col := p.Foreground.Alpha(0.4)
	switch status {
	case herdr.StatusBlocked:
		col = hdsOrange500
	case herdr.StatusDone:
		col = hdsEmerald500
	}
	const d = 7
	box := ui.Box(c).Size(d, d).Shrink(0)
	box.Children(func() {
		if status == herdr.StatusBlocked {
			// .herdr-blocked-ping: scale 1 → 2 while fading out over the
			// first three quarters of each second, 4 times, then it stays
			// scaled out and clear (forwards), leaving the still dot: an
			// agent can sit blocked for hours (origin 2cdc7e3e).
			ping := ui.Box(c).Absolute().Left(0).Top(0).Size(d, d).Radius(d/2).Background(col).TransformOrigin(.5, .5)
			v, on := d1BlockedPing(c, ping, id...) // d1_ambient.go: 4 pulses, then the still dot
			v = hdsPingEase(min(v/0.75, 1))
			sc := 1 + v
			ping.Scale(sc, sc).Opacity(0.4 * (1 - v) * boolf(on))
		}
		ui.Box(c).Size(d, d).Radius(d / 2).Background(col)
	})
}

// hdsHeadRouteIcon is the route icon before the computer's name in the
// sidebar head, drawn the same on the Alma side (rcHostBar) and the Herdr
// side (hdsHeader), so switching sides doesn't shift the name.
func hdsHeadRouteIcon(c *ui.Context, p *theme.Palette, h *herdr.Host) {
	look := hdsLookOf(h)
	if look == nil || look.icon == nil {
		return
	}
	fg := p.MutedForeground
	if look.tone == "error" {
		fg = p.Destructive.Alpha(0.8)
	}
	ui.Icon(c, look.icon).Size(12, 12).Shrink(0).TextColor(fg)
}
