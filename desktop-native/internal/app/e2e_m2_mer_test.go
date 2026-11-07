//go:build e2e

package app

import (
	"encoding/json"
	"os"
	"testing"
)

// m2MerCases are testdata/m2_mer_cases.json: [name, code] pairs, shared
// with the Electron reference script (wt/m2-out/mer/m2-mer-ref.mjs).
func m2MerCases(t *testing.T) [][2]string {
	t.Helper()
	b, err := os.ReadFile("testdata/m2_mer_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cs [][2]string
	if err := json.Unmarshal(b, &cs); err != nil {
		t.Fatal(err)
	}
	return cs
}

// TestE2EM2Mermaid shoots every m2MerCases diagram, light and dark, for
// the pixel diff against the Electron reference.
func TestE2EM2Mermaid(t *testing.T) {
	cs := m2MerCases(t)
	var threads []any
	for _, scheme := range []string{"light", "dark"} {
		for _, k := range cs {
			threads = append(threads, polThread("m2-mer-"+k[0]+"-"+scheme, "Mermaid "+k[0], [][2]string{{"Draw " + k[0] + ".", "```mermaid\n" + k[1] + "\n```"}}))
		}
	}
	b, _ := json.Marshal(map[string]any{"threads": threads})
	a, p, tt, _ := msgE2EStart(t, string(b))
	defer a.Close()
	tt.SetSize(1280, 800) // the Electron references' viewport: the chat scrolls the same
	for _, scheme := range []string{"light", "dark"} {
		polScheme(a, tt, scheme)
		for _, k := range cs {
			polOpen(t, a, p, tt, "m2-mer-"+k[0]+"-"+scheme, 2)
			m2BmSettle(t, tt)
			shot(t, tt, "m2-"+scheme+"-"+k[0])
		}
	}
}
