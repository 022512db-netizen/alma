package turns

// The tools whose execute has no side effects: attemptCompletion.ts and
// generativeUI.ts (widgetReadme, widgetRenderer, pieChart, barChart). The
// renderer draws widgets and charts from the call's input; the output is a
// constant, the result echoed, or widgetReadme's guidelines, copied from
// generativeUIGuidelines.ts into genui_guidelines.json (pinned by
// electron/tools/generativeUIGuidelines.go.test.ts).

import (
	_ "embed"
	"encoding/json"
	"sync"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

//go:embed genui_guidelines.json
var genUIGuidelinesJSON []byte

type genUIGuidelineSet struct {
	Core    string              `json:"core"`
	Order   []string            `json:"order"`
	Modules map[string][]string `json:"modules"`
}

var genUIGuidelines = sync.OnceValue(func() *genUIGuidelineSet {
	var g genUIGuidelineSet
	if err := json.Unmarshal(genUIGuidelinesJSON, &g); err != nil {
		panic("turns: genui_guidelines.json: " + err.Error())
	}
	return &g
})

// genUIModuleNames is AVAILABLE_MODULES, widgetReadme's enum.
func genUIModuleNames() []string { return genUIGuidelines().Order }

// genUIGuidelinesFor is getGuidelines(modules).
func genUIGuidelinesFor(modules []string) string {
	g := genUIGuidelines()
	content := g.Core
	seen := map[string]bool{}
	for _, m := range modules {
		for _, section := range g.Modules[m] {
			if !seen[section] {
				seen[section] = true
				content += "\n\n\n" + section
			}
		}
	}
	return content + "\n"
}

// genUIRun is the execute of the side-effect-free tools, on zod's output.
func genUIRun(kind string, in *jsjson.Object) (any, error) {
	out := jsjson.NewObject()
	switch kind {
	case "AttemptCompletion":
		r, _ := in.Get("result")
		out.Set("success", true)
		out.Set("result", r)
	case "widgetRenderer", "pieChart", "barChart":
		out.Set("rendered", true)
	case "widgetReadme":
		v, _ := in.Get("modules")
		list, ok := v.([]any)
		if !ok {
			return nil, errNativeFallback
		}
		mods := make([]string, len(list))
		for i, m := range list {
			if mods[i], ok = m.(string); !ok {
				return nil, errNativeFallback
			}
		}
		out.Set("guidelines", genUIGuidelinesFor(mods))
	default:
		return nil, errNativeFallback
	}
	return out, nil
}
