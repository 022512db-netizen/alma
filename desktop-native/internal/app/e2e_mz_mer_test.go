//go:build e2e

package app

import (
	"encoding/json"
	"testing"
)

// mzMerCases are the mermaid diagrams of merref.mjs: an ER diagram, a
// state diagram with a composite state and notes, an xychart.
var mzMerCases = []struct{ name, code string }{
	{"er", "erDiagram\n    CUSTOMER ||--o{ ORDER : places\n    ORDER ||--|{ LINE_ITEM : contains\n    PRODUCT ||--o{ LINE_ITEM : \"ordered in\"\n    CUSTOMER {\n        string name\n        string email PK\n    }\n    ORDER {\n        int id PK\n        date created\n    }"},
	{"comp", "stateDiagram-v2\n    [*] --> Idle\n    Idle --> Active: start\n    state Active {\n        [*] --> Loading\n        Loading --> Ready: ok\n        Ready --> Loading: refresh\n    }\n    Active --> Done: finish\n    note right of Idle: waits for input\n    note left of Done\n        all work saved\n    end note\n    Done --> [*]"},
	{"xy", "xychart-beta\n    title \"Monthly sales\"\n    x-axis [jan, feb, mar, apr, may, jun]\n    y-axis \"Revenue\" 0 --> 100\n    bar [52, 60, 75, 68, 82, 90]\n    line [40, 55, 62, 70, 74, 88]"},
}

// TestE2EMzMermaid shoots mzMerCases light and dark.
func TestE2EMzMermaid(t *testing.T) {
	var threads []any
	for _, scheme := range []string{"light", "dark"} {
		for _, k := range mzMerCases {
			threads = append(threads, polThread("mz-mer-"+k.name+"-"+scheme, "Mermaid "+k.name, [][2]string{{"Draw a " + k.name + " diagram.", "```mermaid\n" + k.code + "\n```"}}))
		}
	}
	b, _ := json.Marshal(map[string]any{"threads": threads})
	for _, k := range mzMerCases {
		if _, ok := merParse(k.code, merPalette(paletteLight)); !ok {
			t.Errorf("%s did not parse", k.name)
		}
	}
	a, p, tt, _ := msgE2EStart(t, string(b))
	defer a.Close()
	for _, scheme := range []string{"light", "dark"} {
		polScheme(a, tt, scheme)
		for _, k := range mzMerCases {
			polOpen(t, a, p, tt, "mz-mer-"+k.name+"-"+scheme, 2)
			shot(t, tt, scheme+"-mer-"+k.name)
		}
	}
}
