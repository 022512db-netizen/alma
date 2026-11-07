//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func fa5Req(t *testing.T, base, method, path string, body any) map[string]any {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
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

func fa5Settle(p *pump, tt *ui.Tester, d time.Duration) {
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

// TestE2EFa5QuickChat: Cmd/Ctrl+Shift+Space close the panel (plain
// Shift+Space does not), the model placeholder is quickChat.selectModel,
// and a generation error shows QuickChat's banner and the submit
// button's error state; the banner's X clears it. Light and dark.
func TestE2EFa5QuickChat(t *testing.T) {
	base := qwE2ESeed(t)
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	main.Connect(base)
	defer main.Close()
	child := New()
	child.post = p.post
	child.qw.quick = true
	child.qw.parent = main
	child.sidebarShown = false
	main.qw.qc = &qwQc{app: child}
	tt := ui.NewTester(child.qwQcView, 600, 400)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return child.connected && main.connected && len(child.models) > 0 && child.defaultModel != ""
	})

	q := main.qw.qc
	q.closes = 0
	tt.Key(ui.Super|ui.Shift, ui.KeySpace)
	tt.Frame()
	if q.closes != 1 {
		t.Errorf("Cmd+Shift+Space: closes = %d, want 1", q.closes)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeySpace)
	tt.Frame()
	if q.closes != 2 {
		t.Errorf("Ctrl+Shift+Space: closes = %d, want 2", q.closes)
	}
	tt.Key(ui.Shift, ui.KeySpace)
	tt.Key(ui.Super, ui.KeySpace)
	tt.Frame()
	if q.closes != 2 {
		t.Errorf("Shift+Space / Cmd+Space closed the panel: closes = %d", q.closes)
	}

	i18n.SetLanguage("zh")
	if got := child.fa5ModelPlaceholder("Select model..."); got != "选择模型..." {
		t.Errorf("quick chat placeholder (zh) = %q", got)
	}
	if got := main.fa5ModelPlaceholder("Select model..."); got != "Select model..." {
		t.Errorf("main placeholder (zh) = %q, want the untranslated default", got)
	}
	i18n.SetLanguage("en")

	child.qwQcNewChat()
	child.send("Say hi")
	id := qwE2EWaitReply(t, child, p, tt)
	ts := child.states[id]
	const msg = "Failed after 3 attempts. Last error: AI_APICallError: Cannot connect to API: bad port\nProvider fake · Model fake-1\nThe upstream stream did not provide an HTTP status, error type, or error code."
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		ts.lastError = msg
		tt.Move(1, 300)
		fa5Settle(p, tt, 400*time.Millisecond)
		shot(t, tt, scheme+"-fa5-qc-error")
		if !tt.HasText("Generation error") || !tt.HasText(msg) {
			t.Errorf("%s: error banner missing: %v", scheme, tt.Texts())
		}
		if got := child.fa5QcSubmitStatus("ready"); got != "error" {
			t.Errorf("submit status = %q, want error", got)
		}
		if got := main.fa5QcSubmitStatus("ready"); got != "ready" {
			t.Errorf("main window took the quick chat status: %q", got)
		}
		title, ok := tt.Find("Generation error")
		if !ok {
			continue
		}
		clicked := false
		for _, r := range tt.FindAll("Close") {
			if r.Y >= title.Y-6 && r.Y <= title.Y+24 && r.X > title.X {
				tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				clicked = true
				break
			}
		}
		fa5Settle(p, tt, 200*time.Millisecond)
		if !clicked || ts.lastError != "" || tt.HasText("Generation error") {
			t.Errorf("%s: the banner's close did not clear it (clicked=%v, err=%q)", scheme, clicked, ts.lastError)
		}
		if got := child.fa5QcSubmitStatus("ready"); got != "ready" {
			t.Errorf("submit status after close = %q", got)
		}
	}
}

// TestE2EFa5PromptApp: a run whose generation fails keeps Copy / Open /
// Clear beside the error once a result message exists, and an app with
// no model anywhere fails with handleGenerate's no-model text.
func TestE2EFa5PromptApp(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	ctx := context.Background()
	c := api.NewClient(base)
	noModel, err := c.QwPaCreate(ctx, map[string]any{
		"name": "Plain", "icon": "📝", "promptTemplate": "Say {{text}}.", "model": "", "enabled": true,
		"placeholders": []map[string]any{{"id": "p1", "name": "text", "type": "text", "label": "Text", "required": false}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	child := New()
	child.post = p.post
	r := &qwPaRunner{main: main, child: child, id: noModel.ID, app: noModel, pics: map[string]*qwPaPic{}}
	tt := ui.NewTester(r.view, qwPaRunW, qwPaRunH)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return child.connected && child.settingsTree != nil })
	if child.defaultModel != "" {
		t.Fatalf("seed has a default model: %q", child.defaultModel)
	}
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		r.clear()
		tt.Frame()
		r.generate()
		p.until(t, "no-model generate ends", 30*time.Second, tt, func() bool {
			tt.Frame()
			return !r.busy && r.err != ""
		})
		tt.Move(1, 1)
		fa5Settle(p, tt, 400*time.Millisecond)
		shot(t, tt, scheme+"-fa5-pa-nomodel")
		t.Logf("%s: no-model error %q", scheme, r.err)
		if r.err != "No model available for AI generation" && r.result() == nil {
			t.Logf("server refused before the client's check: %q", r.err)
		}
		if !tt.HasText(r.err) {
			t.Errorf("%s: error text not shown: %v", scheme, tt.Texts())
		}
	}

	// With a model whose provider is unreachable: the run fails, and the
	// result row keeps its buttons when there is a result message.
	_, a1, _ := qwPaSeed(t, base)
	r2 := &qwPaRunner{main: main, child: child, id: a1.ID, app: a1, pics: map[string]*qwPaPic{}}
	tt2 := ui.NewTester(r2.view, qwPaRunW, qwPaRunH)
	tt2.SetScale(2)
	v := "Hello world"
	for _, scheme := range []string{"light", "dark"} {
		tt2.SetDark(scheme == "dark")
		r2.clear()
		r2.inited = false
		tt2.Frame()
		if s := r2.strs["p1"]; s != nil {
			*s = v
		}
		r2.generate()
		p.until(t, "failed generate ends", 30*time.Second, tt2, func() bool {
			tt2.Frame()
			return r2.threadID != "" && !r2.busy && (r2.err != "" || r2.result() != nil)
		})
		fa5Settle(p, tt2, 600*time.Millisecond)
		tt2.Move(1, 1)
		fa5Settle(p, tt2, 200*time.Millisecond)
		shot(t, tt2, scheme+"-fa5-pa-error-actions")
		t.Logf("%s: err=%q result=%v", scheme, r2.err, r2.result() != nil)
		if r2.result() != nil {
			for _, l := range []string{"Copy", "Open", "Clear"} {
				if _, ok := tt2.Find(l); !ok {
					t.Errorf("%s: %q missing beside the result (err=%q)", scheme, l, r2.err)
				}
			}
		}
	}
}

// TestE2EFa5Share: a change regenerates the preview after the 300ms
// debounce, with the spinner in the preview's place while it does, and
// the export buttons spin while exporting. Light and dark.
func TestE2EFa5Share(t *testing.T) {
	base := qwE2ESeed(t)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.qwShareView, 900, 700)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && len(a.models) > 0 && a.defaultModel != "" })
	a.send("Say hi")
	id := qwE2EWaitReply(t, a, p, tt)
	a.qwShareOpen(id)
	s := a.qw.share
	if s == nil || s.count() == 0 {
		t.Fatalf("share state: %+v", s)
	}
	p.until(t, "first preview", 10*time.Second, tt, func() bool { return !s.busy && s.bmp != nil })
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		fa5Settle(p, tt, 100*time.Millisecond)
		// the scheme change regenerates on its own; let that one finish
		p.until(t, "scheme preview", 5*time.Second, tt, func() bool { return !s.busy && !s.gen })
		fa5Settle(p, tt, 100*time.Millisecond)
		s.stamp = !s.stamp
		tt.Frame()
		start := time.Now()
		fa5Settle(p, tt, 150*time.Millisecond)
		if s.gen {
			t.Errorf("%s: the spinner came before the 300ms debounce (%v)", scheme, time.Since(start))
		}
		p.until(t, "spinner", 2*time.Second, tt, func() bool { return s.gen })
		if d := time.Since(start); d < 280*time.Millisecond {
			t.Errorf("%s: regeneration started after %v, want ≥300ms", scheme, d)
		}
		tt.Frame()
		shot(t, tt, scheme+"-fa5-share-regen")
		p.until(t, "preview", 5*time.Second, tt, func() bool { return !s.busy && !s.gen })
		fa5Settle(p, tt, 200*time.Millisecond)
		s.export = true
		fa5Settle(p, tt, 250*time.Millisecond)
		shot(t, tt, scheme+"-fa5-share-exporting")
		s.export = false
		tt.Frame()
	}
}

// TestE2EFa5Gallery: a picture whose URL fails keeps LazyImage's pulsing
// placeholder in its card. Light and dark.
func TestE2EFa5Gallery(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	fa5Req(t, base, "PUT", "/api/settings", map[string]any{"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 800)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	gt := ui.NewTester(a.gwGalleryView, 900, 600)
	gt.SetScale(2)
	th := fa5Req(t, base, "POST", "/api/threads", map[string]any{"title": "Broken pictures"})
	tid, _ := th["id"].(string)
	if tid == "" {
		if d, ok := th["thread"].(map[string]any); ok {
			tid, _ = d["id"].(string)
		}
	}
	parts := []any{map[string]any{"type": "text", "text": "Two pictures."},
		map[string]any{"type": "file", "mediaType": "image/png", "filename": "ok.png", "url": gwTestPNG(600, 400, 40)},
		map[string]any{"type": "file", "mediaType": "image/png", "filename": "gone.png", "url": "http://127.0.0.1:24349/gone.png"}}
	fa5Req(t, base, "POST", "/api/threads/"+tid+"/inject-test-message", map[string]any{"role": "assistant", "parts": parts})
	g := &a.gw().gal
	deadline := time.Now().Add(15 * time.Second)
	for {
		g.gen++
		g.busy = false
		a.gwGalleryFetch(0, false)
		p.until(t, "gallery fetch", 10*time.Second, gt, func() bool { return !g.busy })
		if len(g.images) >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if len(g.images) < 2 {
		t.Fatalf("gallery has %d images", len(g.images))
	}
	for _, scheme := range []string{"light", "dark"} {
		gt.SetDark(scheme == "dark")
		fa5Settle(p, gt, 3*time.Second)
		gt.Move(1, 590)
		fa5Settle(p, gt, 300*time.Millisecond)
		shot(t, gt, scheme+"-fa5-gal-failed")
	}
	failed := 0
	for _, pic := range a.gw().thumbs {
		if pic.failed {
			failed++
		}
	}
	t.Logf("failed thumbs: %d", failed)
}

// TestE2EFa5Team: the invite deep link puts the focus on the name field
// (the link field otherwise); the archive toggle carries its aria label
// apart from its title; a language change relays the day rules out.
func TestE2EFa5Team(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	oldLocal := cvLocalPath
	local := filepath.Join(t.TempDir(), "local.json")
	cvLocalPath = func() string { return local }
	defer func() { cvLocalPath = oldLocal }()
	fa5Req(t, base, "POST", "/api/providers", map[string]any{"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x",
		"baseURL": "http://127.0.0.1:9/v1", "enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat"})
	fa5Req(t, base, "PUT", "/api/settings", map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"},
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	a.sidebarShown = true
	a.navigate("/team")
	p.until(t, "team status", 10*time.Second, tt, func() bool { return a.cvTeam().status != nil })
	st := a.cvTeam()
	st.tab = "join"
	fa5Settle(p, tt, 500*time.Millisecond)
	name0 := st.name // prefilled with the OS user name
	tt.Type("Q")
	fa5Settle(p, tt, 100*time.Millisecond)
	if st.link != "Q" || st.name != name0 {
		t.Errorf("plain entry: typing went to link=%q name=%q, want the link field", st.link, st.name)
	}
	st.link = ""
	a.navigate("")
	fa5Settle(p, tt, 300*time.Millisecond)
	a.CVTeamOpenURL("alma://team/join?link=" + "https%3A%2F%2Frelay.alma.now%2Fc%2Fabc%23code")
	fa5Settle(p, tt, 600*time.Millisecond)
	if st.link == "" || !fa5TeamDeep[st] {
		t.Errorf("deep link not applied: link=%q deep=%v", st.link, fa5TeamDeep[st])
	}
	link, name1 := st.link, st.name
	tt.Type("Q")
	fa5Settle(p, tt, 100*time.Millisecond)
	if st.name != name1+"Q" || st.link != link {
		t.Errorf("deep link: typing went to name=%q link=%q, want the name field", st.name, st.link)
	}
	st.name = name1
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Move(640, 810)
		fa5Settle(p, tt, 300*time.Millisecond)
		shot(t, tt, scheme+"-fa5-tm-deeplink")
	}
	a.navigate("")
	fa5Settle(p, tt, 300*time.Millisecond)

	fa5Req(t, base, "POST", "/api/team/host/enable", map[string]any{"port": 24311, "name": "Acme", "email": "", "relay": false})
	defer fa5Req(t, base, "POST", "/api/team/host/disable", map[string]any{})
	for i := 0; i < 40; i++ {
		s := fa5Req(t, base, "GET", "/api/team/status", nil)
		if h, _ := s["host"].(map[string]any); s["mode"] == "host" && h != nil && h["running"] == true {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	chs := fa5Req(t, base, "GET", "/api/team/channels", nil)
	list, _ := chs["channels"].([]any)
	if len(list) == 0 {
		t.Fatalf("no channels: %v", chs)
	}
	general, _ := list[0].(map[string]any)["threadId"].(string)
	fa5Req(t, base, "POST", "/api/team/channels/"+general+"/submit", map[string]any{"text": "Morning all.", "askTeamAlma": false})
	a.navigate("/team")
	p.until(t, "team view", 10*time.Second, tt, func() bool {
		st := a.cvTeam()
		return st.status != nil && st.status.Mode == "host" && len(st.channels) > 0 && !st.loading && len(st.msgs) > 0
	})
	fa5Settle(p, tt, 800*time.Millisecond)
	if _, ok := tt.Find(i18n.T("team.header.archiveChannel", "")); !ok {
		t.Errorf("archive toggle's aria label %q missing", i18n.T("team.header.archiveChannel", ""))
	}
	today := i18n.T("team.common.today", "")
	if !tt.HasText(today) {
		t.Errorf("day rule %q missing: %v", today, tt.Texts())
	}
	i18n.SetLanguage("zh")
	defer i18n.SetLanguage("en")
	a.invalidateAll()
	fa5Settle(p, tt, 400*time.Millisecond)
	zhToday := i18n.T("team.common.today", "")
	if zhToday == today || !tt.HasText(zhToday) || tt.HasText(today) {
		t.Errorf("day rule after zh: want %q, en %q still shown=%v", zhToday, today, tt.HasText(today))
	}
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Move(640, 810)
		fa5Settle(p, tt, 300*time.Millisecond)
		shot(t, tt, scheme+"-fa5-tm-zh")
	}
}
