//go:build e2e

package app

import (
	"encoding/json"
	"testing"
)

// mmMerCases are the diagram types mm_mermaid_more.go draws.
var mmMerCases = []struct{ name, code string }{
	{"timeline", "timeline\n    title 产品发布时间线\n    section 2024\n      Q1 : 立项 : 调研\n      Q3 : 内测\n    section 2025\n      Q1 : 公测\n      Q4 : 正式发布 : 移动端上线\n    2026 : 国际化"},
	{"pie", "pie showData\n    title Key elements in Product X\n    \"Calcium\" : 42.96\n    \"Potassium\" : 50.05\n    \"Magnesium\" : 10.01\n    \"Iron\" :  5"},
	{"mindmap", "mindmap\n  root((mindmap))\n    Origins\n      Long history\n      Popularisation\n        British popular psychology author Tony Buzan\n    Research\n      On effectiveness<br/>and features\n      On Automatic creation\n        Uses\n            Creative techniques\n            Strategic planning\n    Tools\n      Pen and paper\n      Mermaid"},
}

// TestE2EMmMermaid shoots mmMerCases light and dark.
func TestE2EMmMermaid(t *testing.T) {
	var threads []any
	for _, scheme := range []string{"light", "dark"} {
		for _, k := range mmMerCases {
			threads = append(threads, polThread("mm-mer-"+k.name+"-"+scheme, "Mermaid "+k.name, [][2]string{{"Draw a " + k.name + ".", "```mermaid\n" + k.code + "\n```"}}))
		}
	}
	b, _ := json.Marshal(map[string]any{"threads": threads})
	for _, k := range mmMerCases {
		if _, ok := merParse(k.code, merPalette(paletteLight)); !ok {
			t.Errorf("%s did not parse", k.name)
		}
	}
	a, p, tt, _ := msgE2EStart(t, string(b))
	defer a.Close()
	for _, scheme := range []string{"light", "dark"} {
		polScheme(a, tt, scheme)
		for _, k := range mmMerCases {
			polOpen(t, a, p, tt, "mm-mer-"+k.name+"-"+scheme, 2)
			shot(t, tt, scheme+"-mm-"+k.name)
		}
	}
}
