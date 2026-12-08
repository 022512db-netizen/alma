package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// The Providers page fills the window's height: its list and card end a
// page padding above the window's bottom, not a band of empty window
// below them (user report 2026-12-08: sgChromeH still counted the old
// title bar, so ~57pt stood empty under the cards).
func TestSettingsProvidersFillTheWindow(t *testing.T) {
	prevLang := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prevLang)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
	defer srv.Close()
	for _, h := range []int{740, 1100} {
		a := New()
		a.client = api.NewClient(srv.URL)
		a.settingsTree = map[string]any{}
		a.showSettings("providers", "")
		tt := ui.NewTester(a.SettingsView, 980, h)
		tt.SetScale(2)
		a.sw.tab = "providers"
		for i := 0; i < 60; i++ {
			time.Sleep(time.Millisecond)
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
		var bottom float32
		for _, b := range sgMeasure(tt).Boxes {
			bottom = max(bottom, b.bottom())
		}
		want := float32(h) - sgPagePadY
		if d := bottom - want; d > 1 || d < -1 {
			t.Errorf("height %d: the page ends at %.1f, want %.1f (a page padding above the window's bottom)", h, bottom, want)
		}
		a.Close()
	}
}
