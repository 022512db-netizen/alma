package mygo

import "github.com/egoist/mygo/internal/platform"

// SetExtraScripts replaces the scripts the page's documents run at
// document start after its own (the bridge, the preferences and
// PageOptions.PreloadScript), in every frame: what an embedder keeps over
// navigations, such as emulation it set up. They run from the next
// document on; the current one is the caller's to tell (Eval). Nil or none
// removes them.
func (p *Page) SetExtraScripts(sources []string) {
	if p.w.content != nil {
		return
	}
	scripts := make([]platform.UserScript, 0, len(sources))
	for _, s := range sources {
		scripts = append(scripts, platform.UserScript{Source: s, AllFrames: true})
	}
	w := p.w
	w.do(func(n platform.Window) {
		w.extraScripts = scripts
		w.userScripts = w.pageScripts()
		n.SetUserScripts(w.userScripts)
	})
}
