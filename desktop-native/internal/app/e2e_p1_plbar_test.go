//go:build e2e

package app

import (
	"os"
	"strings"
)

// p1: e2e-each runs one test per process (-test.run ^Name$). Outside the
// plugin tests, drop the fixture plugins' status bar items so shots match
// the plugin-less Electron references.
func init() {
	run := ""
	for i, arg := range os.Args {
		if v, ok := strings.CutPrefix(arg, "-test.run="); ok {
			run = v
		} else if arg == "-test.run" && i+1 < len(os.Args) {
			run = os.Args[i+1]
		}
	}
	if run == "" || strings.Contains(run, "Pl") || strings.Contains(run, "QwNt") {
		return
	}
	p1PlBarFilter = func(items []qwPlStatusItem) []qwPlStatusItem {
		out := items[:0:0]
		for _, it := range items {
			if it.PluginID != "br-sample" && it.PluginID != "f2-sample" && it.PluginID != "plp-sample" {
				out = append(out, it)
			}
		}
		return out
	}
}
