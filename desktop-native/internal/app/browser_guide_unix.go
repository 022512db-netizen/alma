//go:build !windows

package app

import (
	"os/exec"
	"runtime"
)

// bgdInstalled reads bpCatalog, the browsers whose logins Alma can reuse.
func bgdInstalled(home string) []bgdBrowser {
	var l []bgdBrowser
	for _, e := range bpCatalog {
		b := bgdBrowser{ID: e.Source, Name: bgdName(e.App), Page: bgdPage(e.Source), run: e.App}
		if runtime.GOOS != "darwin" {
			b.run = ""
			for _, bin := range e.Bins {
				if p, err := exec.LookPath(bin); err == nil {
					b.run = p
					break
				}
			}
		}
		if b.run == "" || !bpInstalled(home, e.App) {
			continue
		}
		if root, ok := bpRoot(home, e); ok {
			b.used = bgdUsed(root)
		}
		l = append(l, b)
	}
	return l
}
