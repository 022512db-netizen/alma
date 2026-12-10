package turns

import (
	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

// G269: a replayed BrowserScreenshot / ChromeRelayScreenshot result is
// converted by the tools' own toModelOutput (browser.ts, chromeRelay.ts),
// which Go already has for the live call. Kill switch
// ALMA_NODE_HISTORY_SHOTS=1 (turnprep's historyShotsInGo).

// shotModelOutput is the toModelOutput of a replayed screenshot tool under
// the turn's visionInput; an output Go would not render as Node does (a
// number, a boolean, an array, or an object whose fields JS would
// stringify otherwise) is Node's conversion.
func shotModelOutput(name string, vision *bool) func(ai.ToModelOutputOptions) (provider.ToolResultOutput, error) {
	return func(o ai.ToModelOutputOptions) (provider.ToolResultOutput, error) {
		switch out := o.Output.(type) {
		case nil, string:
		case *jsjson.Object:
			if out == nil {
				break
			}
			if why := shotOutputOdd(out); why != "" {
				return provider.ToolResultOutput{}, errHistoryFallback("a replayed " + name + " result " + why)
			}
		default:
			if !jsjson.IsUndefined(o.Output) {
				return provider.ToolResultOutput{}, errHistoryFallback("a replayed " + name + " result that is not an object")
			}
		}
		if name == "ChromeRelayScreenshot" {
			return chromeRelayScreenshotModelOutput(o.Output), nil
		}
		return browserScreenshotModelOutput(o.Output, vision), nil
	}
}

// shotOutputOdd names a field of a screenshot result whose JS reading Go
// does not mirror: a truthy non-string image or error, or a caption field
// that is an object or an array (String() of it).
func shotOutputOdd(o *jsjson.Object) string {
	for _, k := range []string{"image_base64", "error"} {
		v, _ := o.Get(k)
		if _, ok := v.(string); !ok && jsTruthy(v) {
			return "with a non-string " + k
		}
	}
	for _, k := range []string{"width", "height", "title", "url", "full_image_path"} {
		v, _ := o.Get(k)
		switch v.(type) {
		case *jsjson.Object, []any:
			return "with an object " + k
		}
	}
	return ""
}
