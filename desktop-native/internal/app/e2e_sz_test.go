//go:build e2e

package app

import (
	"encoding/base64"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2ESzEmoji shoots the emoji-picker-react clone in both places it
// opens: the project card's icon popover and the prompt app editor's.
func TestE2ESzEmoji(t *testing.T) {
	a, tt, p, ws := pjE2ESetup(t)
	base := os.Getenv("ALMA_E2E_URL")
	qwPaSeed(t, base)
	// The same "Orbit thread" ref.mjs seeds, so the thread: kind has a match.
	if resp, err := http.Post(base+"/api/threads", "application/json", strings.NewReader(`{"title":"Orbit thread","model":"fake:fake-1","workspaceId":"`+ws+`"}`)); err == nil {
		resp.Body.Close()
	}
	adv := func(d time.Duration) { tt.Frame(); tt.Advance(d) }
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		sh := func(n string) { shot(t, tt, scheme+"-"+n) }
		a.pjOpenProjectCard(ws)
		p.until(t, "card", 10*time.Second, tt, func() bool { return a.pj().card.data != nil })
		pjSettle(p, t, tt, 300*time.Millisecond)
		st := &a.pj().card
		st.szRes.open = true
		p.until(t, "resume picker", 30*time.Second /* o3 server: /api/refs/kinds takes ~7s cold */, tt, func() bool { s := st.szRes.s; return s != nil && len(s.kinds) > 0 && !s.loading })
		pjSettle(p, t, tt, 1500*time.Millisecond)
		sh("card-5-resume")
		st.newRes = "thread:"
		pjSettle(p, t, tt, 1500*time.Millisecond)
		sh("card-6-resume-kind")
		st.newRes, st.szRes.open = "", false
		pjSettle(p, t, tt, 400*time.Millisecond)
		st.ident.pop, st.ident.view, st.ident.emojiF = true, "", false
		pjSettle(p, t, tt, 300*time.Millisecond)
		sh("card-2-icon")
		st.ident.emoji.scroll.Y = 900
		adv(300 * time.Millisecond)
		sh("card-2b-icon-scrolled")
		st.ident.emoji.Q = "cat"
		st.ident.emoji.scroll.Y = 0
		adv(300 * time.Millisecond)
		sh("card-2c-icon-search")
		st.ident.view, st.ident.appsQ, st.ident.appsF = "apps", "", false
		p.until(t, "installed apps", 10*time.Second, tt, func() bool { return st.ident.appsSt == 2 })
		// The headless server lists no apps: the same fixture as ref.mjs.
		png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEUlEQVR4nGNwav2CFTEMLQkAGc1uwRO7N3AAAAAASUVORK5CYII=")
		src, _ := ui.DecodeImage(png)
		st.ident.apps, st.ident.appsOK = nil, true
		st.ident.appIcon, st.ident.appReq = map[string]ui.ImageSource{}, map[string]bool{}
		for _, n := range []string{"Calculator", "Calendar", "Notes", "Safari", "Terminal", "Visual Studio Code", "Xcode", "Music", "Photos", "Preview", "Reminders", "System Settings", "TextEdit", "Weather"} {
			path := "/Applications/" + n + ".app"
			st.ident.apps = append(st.ident.apps, api.PjInstalledApp{Name: n, Path: path})
			st.ident.appIcon[path], st.ident.appReq[path] = src, true
		}
		pjSettle(p, t, tt, 500*time.Millisecond)
		sh("card-3-apps")
		st.ident.view, st.ident.siteF, st.ident.site = "site", false, ""
		adv(300 * time.Millisecond)
		sh("card-4-site")
		st.ident.view, st.ident.emojiF = "", false
		adv(300 * time.Millisecond)
		st.ident.pop = false
		adv(400 * time.Millisecond)
		a.pjCardClose()
		adv(600 * time.Millisecond)

		s := a.qwPa()
		p.until(t, "apps", 10*time.Second, tt, func() bool { return len(a.cmp.models) > 0 })
		a.qwPaOpenManager()
		p.until(t, "apps", 10*time.Second, tt, func() bool { return s.loaded && len(s.apps) > 0 })
		s.mgrOpen = false
		cp := s.apps[0]
		for _, ap := range s.apps {
			if ap.Name == "Translator" {
				cp = ap
			}
		}
		a.qwPaOpenEditor(&cp)
		tt.Move(5, 5)
		adv(900 * time.Millisecond)
		sh("pa-editor")
		s.ed.emojiOpen = true
		s.ed.emojiSt.reset()
		adv(600 * time.Millisecond)
		sh("pa-emoji")
		if r, ok := tt.Find("grinning"); ok {
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			adv(400 * time.Millisecond)
			sh("pa-emoji-hover")
		} else {
			t.Errorf("%s: no grinning cell", scheme)
		}
		tt.Move(5, 5)
		s.ed.emojiOpen = false
		adv(400 * time.Millisecond)
		a.qwPaCloseEditor()
		s.mgrOpen = false
		adv(600 * time.Millisecond)

		// The crystal dock, empty (ref.mjs "dock").
		a.pj().dock.open = true
		a.pjDockLoad()
		p.until(t, "dock", 10*time.Second, tt, func() bool { return a.pj().dock.data != nil })
		pjSettle(p, t, tt, 500*time.Millisecond)
		sh("pj-dock") // p1: "dock" paired with h3's simulator-dock ref; ref = p1-out/ref-pj (pjdock-ref.mjs)
		a.pj().dock.open = false
		adv(400 * time.Millisecond)
	}
}
