package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// The Magpie card stacks its pieces sgStackY apart (user report
// 2026-12-08: an empty hint line under Base URL, and the Per-model API
// keys card's own sgStackY margins, left a band twice the stack's gap
// above and below that card). The two folded cards, API Proxy Endpoints
// and Per-model API keys, sit the same distance from what follows them,
// and Base URL's field ends as API Key's does.
func TestSettingsProvidersMagpieStack(t *testing.T) {
	prevLang := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prevLang)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.TrimSuffix(r.URL.Path, "/") == "/api/providers" {
			w.Write([]byte(`[{"id":"magpie","name":"Magpie","type":"custom","apiKey":"magpie-alma","baseURL":"` + magpieGatewayBaseURL + `","enabled":true,"models":["m-1"]}]`))
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a := New()
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	a.showSettings("providers", "")
	tt := ui.NewTester(a.SettingsView, 1080, 1400)
	tt.SetScale(2)
	a.sw.tab = "providers"
	defer a.Close()
	find := func(s string) ui.Rect {
		var best ui.Rect
		for _, r := range tt.FindAll(s) { // a folded card's header button, over its title
			if r.H > best.H {
				best = r
			}
		}
		return best
	}
	for i := 0; i < 400 && find("Per-model API keys").H == 0; i++ {
		a.provState().active = "magpie"
		time.Sleep(2 * time.Millisecond)
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
	}
	for i := 0; i < 40; i++ {
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
	}
	proxy, key := find(i18n.T("settings.providers.proxyEndpoints.title", "")), find("API Key")
	base, routes, models, fetch := find("Base URL"), find("Per-model API keys"), find("Models"), find("Fetch")
	for name, r := range map[string]ui.Rect{"proxy": proxy, "API Key": key, "Base URL": base, "Per-model": routes, "Models": models, "Fetch": fetch} {
		if r.H == 0 {
			t.Fatalf("%s not drawn; texts: %q", name, tt.Texts())
		}
	}
	near := func(a, b float32) bool { return a-b <= 1 && b-a <= 1 }
	// Models' row is as tall as its Fetch button, its title centred on it.
	if after, want := min(models.Y, fetch.Y)-(routes.Y+routes.H), key.Y-(proxy.Y+proxy.H); !near(after, want) {
		t.Errorf("Per-model API keys → Models is %.1f, want %.1f as API Proxy Endpoints → API Key", after, want)
	}
	if field, want := routes.Y-base.Y, base.Y-key.Y; !near(field, want) {
		t.Errorf("Base URL → Per-model API keys is %.1f, want %.1f as API Key → Base URL", field, want)
	}
}
