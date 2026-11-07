//go:build e2e

package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EChatviewTeam shoots the Team page (#/team) as the scratchpad's
// cvteam/ref.mjs shoots Electron: the landing (join, host), hosting with
// an empty #general, posts, row hover, reply, @ candidates, search,
// members hidden, the inline new channel and an archived channel.
func TestE2EChatviewTeam(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	req := func(method, path string, body any) map[string]any {
		t.Helper()
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		r, err := http.NewRequest(method, base+path, rd)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	// m2: a fresh localStorage, as the reference's new browser context
	// (members panel open, no pane left over from an earlier run).
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	oldLocal := cvLocalPath
	local := filepath.Join(t.TempDir(), "local.json")
	cvLocalPath = func() string { return local }
	defer func() { cvLocalPath = oldLocal }()
	// m2: seed as the reference's common.mjs: a provider and a default model
	// (so the composer's "Ask Alma" starts off, as for a member with a model).
	req("POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x",
		"baseURL": "http://127.0.0.1:9/v1", "enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	req("PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	rest := func() { tt.Move(640, 810) }
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Logf("skip click %q: %v", label, err)
		}
	}
	a.sidebarShown = true

	// Phase 0: the landing.
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		a.navigate("/team")
		p.until(t, "team status", 10*time.Second, tt, func() bool { return a.cvTeam().status != nil })
		st := a.cvTeam()
		st.tab = "join"
		settle(800 * time.Millisecond)
		rest()
		settle(300 * time.Millisecond)
		shot(t, tt, scheme+"-tm-1-landing")
		click("Host a team")
		settle(300 * time.Millisecond)
		rest()
		settle(300 * time.Millisecond)
		shot(t, tt, scheme+"-tm-1b-landing-host")
		st.tab = "join"
		a.navigate("")
		settle(300 * time.Millisecond)
	}

	// Seed as ref.mjs: host "Acme", posts in #general.
	req("POST", "/api/team/host/enable", map[string]any{"port": 23854, "name": "Acme", "email": "", "relay": false})
	for i := 0; i < 40; i++ {
		s := req("GET", "/api/team/status", nil)
		if h, _ := s["host"].(map[string]any); s["mode"] == "host" && h != nil && h["running"] == true {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	chs := req("GET", "/api/team/channels", nil)
	list, _ := chs["channels"].([]any)
	if len(list) == 0 {
		t.Fatalf("no channels: %v", chs)
	}
	general, _ := list[0].(map[string]any)["threadId"].(string)
	post := func(text string) {
		req("POST", "/api/team/channels/"+general+"/submit", map[string]any{"text": text, "askTeamAlma": false})
	}
	inTeam := func() {
		a.navigate("/team")
		p.until(t, "team view", 10*time.Second, tt, func() bool {
			st := a.cvTeam()
			return st.status != nil && st.status.Mode == "host" && len(st.channels) > 0 && st.members != nil && !st.loading
		})
		settle(1200 * time.Millisecond)
		rest()
		settle(300 * time.Millisecond)
	}

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		name := func(s string) string { return scheme + "-" + s }
		inTeam()
		if scheme == "light" {
			shot(t, tt, name("tm-2-empty"))
			post("Morning all — the deploy is green.")
			post("Shipping the release notes after lunch.\nPing me if anything is missing.")
			req("POST", "/api/threads/"+general+"/inject-test-message", map[string]any{"role": "assistant",
				"parts": []any{map[string]any{"type": "text", "text": "Here is a **summary** of the week:\n\n- Deploy is green\n- Release notes after lunch"}}})
			post("Thanks Alma!")
			a.navigate("")
			settle(300 * time.Millisecond)
			inTeam()
			p.until(t, "posts", 10*time.Second, tt, func() bool { return len(a.cvTeam().msgs) >= 4 })
			settle(600 * time.Millisecond)
		}
		shot(t, tt, name("tm-3-posts"))

		if r, ok := tt.Find("Shipping the release notes after lunch.\nPing me if anything is missing."); ok {
			tt.Move(r.X+40, r.Y+r.H/2)
			settle(400 * time.Millisecond)
			shot(t, tt, name("tm-4-hover"))
		}

		click("Reply")
		settle(200 * time.Millisecond)
		rest()
		settle(300 * time.Millisecond)
		shot(t, tt, name("tm-5-reply"))
		click("Cancel reply")
		settle(200 * time.Millisecond)

		st := a.cvTeam()
		st.composer.Focus()
		settle(100 * time.Millisecond)
		tt.Type("Hey @")
		settle(300 * time.Millisecond)
		rest()
		settle(100 * time.Millisecond)
		shot(t, tt, name("tm-6-mention"))
		tt.Key(0, ui.KeyEscape)
		st.draft, st.dismissedFor = "", nil
		settle(200 * time.Millisecond)

		st.searchText = "release"
		a.cvTeamSearch(st, "release")
		p.until(t, "search", 10*time.Second, tt, func() bool { return !st.searchBusy })
		settle(600 * time.Millisecond)
		rest()
		settle(200 * time.Millisecond)
		shot(t, tt, name("tm-8-search"))
		st.searchText, st.searchOn = "", false
		settle(400 * time.Millisecond)

		click("Hide members")
		settle(300 * time.Millisecond)
		rest()
		settle(200 * time.Millisecond)
		shot(t, tt, name("tm-9-members-hidden"))
		click("Show members")
		settle(300 * time.Millisecond)

		click("Add channel")
		settle(200 * time.Millisecond)
		tt.Type("design")
		rest()
		settle(300 * time.Millisecond)
		shot(t, tt, name("tm-10-add-channel"))
		tt.Key(0, ui.KeyEscape)
		settle(200 * time.Millisecond)

		a.cvTeamSetArchived(st, true)
		settle(800 * time.Millisecond)
		rest()
		settle(200 * time.Millisecond)
		shot(t, tt, name("tm-11-archived"))
		a.cvTeamSetArchived(st, false)
		settle(800 * time.Millisecond)

		// Images: an attachment in the composer, then (dark only, the last
		// pass, so the light pass's post does not show in the dark tm-3 the
		// reference shoots over the 4 seeded posts; m2) the post it makes,
		// and the lightbox over it.
		a.cvTeamAddFiles(st, []cvTeamFileIn{{name: "gradient.png", mediaType: "image/png", data: cvTeamTestPNG()}})
		p.until(t, "upload", 10*time.Second, tt, func() bool { _, up := st.cvTeamAttachState(); return !up })
		settle(400 * time.Millisecond)
		rest()
		settle(200 * time.Millisecond)
		shot(t, tt, name("tm-12-attach"))
		if scheme == "dark" {
			st.composer.Focus()
			settle(100 * time.Millisecond)
			tt.Type("Screenshot")
			tt.Key(0, ui.KeyEnter)
			p.until(t, "image post", 10*time.Second, tt, func() bool { return len(st.msgs) >= 5 && len(st.img.atts) == 0 })
		} else {
			st.img.atts = nil
		}
		settle(1200 * time.Millisecond)
		rest()
		settle(200 * time.Millisecond)
		shot(t, tt, name("tm-13-image-post"))
		for i := range st.msgs {
			if a.cvTeamOpenLightbox(st, &st.msgs[i], 0); st.img.lb.open {
				break
			}
		}
		settle(1000 * time.Millisecond)
		shot(t, tt, name("tm-14-lightbox"))
		tt.Key(0, ui.KeyEscape)
		settle(300 * time.Millisecond)

		// "Reply to this" over a dragged selection.
		if r, ok := tt.Find("Morning all — the deploy is green."); ok {
			tt.Press(r.X+1, r.Y+r.H/2)
			for i := 1; i <= 8; i++ {
				tt.Move(r.X+1+float32(i)*12, r.Y+r.H/2)
				settle(16 * time.Millisecond)
			}
			tt.Release(r.X+97, r.Y+r.H/2)
			tt.Frame()
			settle(300 * time.Millisecond)
			shot(t, tt, name("tm-15-selection"))
			click("Reply to this")
			settle(300 * time.Millisecond)
			rest()
			settle(200 * time.Millisecond)
			shot(t, tt, name("tm-16-quote-reply"))
			click("Cancel reply")
			settle(200 * time.Millisecond)
		} else {
			t.Logf("selection: text not found")
		}

		// The private pane beside the channel.
		th := req("POST", "/api/threads", map[string]any{"title": "Private notes"})
		if id, _ := th["id"].(string); id != "" {
			a.cvTeamOpenPane(st, id)
			settle(1200 * time.Millisecond)
			rest()
			settle(200 * time.Millisecond)
			shot(t, tt, name("tm-17-pane"))
			a.cvTeamClosePane(st)
			req("DELETE", "/api/threads/"+id, nil)
			settle(400 * time.Millisecond)
		} else {
			t.Logf("pane: no thread: %v", th)
		}
		a.navigate("")
		settle(300 * time.Millisecond)
	}
}

// cvTeamTestPNG is the gradient ref.mjs draws on a canvas.
func cvTeamTestPNG() []byte {
	const w, h = 240, 150
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m.SetNRGBA(x, y, color.NRGBA{uint8(40 + 180*x/w), uint8(90 + 120*y/h), 200, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
}
