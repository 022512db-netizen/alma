package app

import (
	"math"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w7IconTitle is ProviderIconPicker's trigger text: "Default icon" with
// no icon, the brand's title for a known one, and the raw id for an id
// the brand list does not know (list.find(...)?.title ?? value).
func w7IconTitle(value, title string) string {
	if value == "" {
		return title
	}
	for _, m := range provBrandList {
		if m.id == value {
			return title
		}
	}
	return value
}

// w7SynthPresets are the presets applyDefaultsAndNormalize keeps.
var w7SynthPresets = map[string]bool{"classic": true, "ethereal": true, "digital": true, "retro": true, "off": true}

// w7NormalizeTree is settingsApiService.applyDefaultsAndNormalize's
// value fixes on a freshly loaded settings tree: normalizeUIFontSize
// (legacy "small"/"medium"/"large" are 12/14/16, any other string or a
// non-number the 13 default, a number clamped to 10..32) and an unknown
// chat.soundEffects.synthPreset reset to "classic".
func w7NormalizeTree(tree map[string]any) {
	if uiS, ok := tree["ui"].(map[string]any); ok {
		if raw, present := uiS["fontSize"]; present {
			size := float64(uiSFontSizeDefault)
			switch v := raw.(type) {
			case float64:
				if !math.IsNaN(v) && !math.IsInf(v, 0) {
					size = min(32, max(10, v))
				}
			case string:
				switch v {
				case "small":
					size = 12
				case "medium":
					size = 14
				case "large":
					size = 16
				}
			}
			uiS["fontSize"] = size
		}
	}
	if chat, ok := tree["chat"].(map[string]any); ok {
		if se, ok := chat["soundEffects"].(map[string]any); ok {
			if pr, _ := se["synthPreset"].(string); !w7SynthPresets[pr] {
				se["synthPreset"] = "classic"
			}
		}
	}
}

// w7DisabledSwitch is <Switch disabled={busy}>: drawn at opacity 50 and
// inert while disabled (disabled:opacity-50). The wrapper is always there
// so the thumb keeps its slide state across the busy flip.
func w7DisabledSwitch(c *ui.Context, p *theme.Palette, label string, on, disabled bool) bool {
	op := float32(1)
	if disabled {
		op = 0.5
	}
	clicked := false
	ui.Box(c).Shrink(0).Opacity(op).Children(func() {
		clicked = sSwitch(c, p, label, on)
	})
	return clicked && !disabled
}
