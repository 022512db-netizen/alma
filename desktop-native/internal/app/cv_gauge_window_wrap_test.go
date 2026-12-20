package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// With a stored custom window the row holds six chips; at the card's own
// width they wrap inside it instead of running past its edge, and so does
// the opened Custom field (Discord: fan).
func TestCVWindowRowWraps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/api/providers" {
			_ = json.NewEncoder(w).Encode([]api.ProvConfig{{ID: "oa", Name: "OA", Type: "openai", Enabled: true,
				Models: []string{"gpt-5"}, AvailableModels: []map[string]any{{"id": "gpt-5",
					"capabilityOverrides": map[string]any{"contextWindow": 10_000_000}}}}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	updates := make(chan func(), 16)
	a := &App{ctx: context.Background(), client: api.NewClient(srv.URL), post: func(fn func()) { updates <- fn }, defaultModel: "oa:gpt-5"}
	p := theme.Light()
	const pad = 11.375
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(cvGaugeW).FillHeight().Background(p.Popover).Padding(0, pad, 0, pad).Children(func() { a.cvWinRow(c, p) })
	}, 400, 120)
	end := time.Now().Add(3 * time.Second)
	for !(a.cv.win.loaded && tt.HasText("Custom")) {
		if time.Now().After(end) {
			t.Fatal("timed out")
		}
		select {
		case fn := <-updates:
			fn()
		default:
			time.Sleep(5 * time.Millisecond)
		}
		tt.Frame()
	}
	inside := func(stage string, labels ...string) {
		t.Helper()
		for _, s := range labels {
			r, ok := tt.Find(s)
			if !ok {
				t.Fatalf("%s: %q not shown", stage, s)
			}
			if r.X+r.W > cvGaugeW-pad+0.5 {
				t.Fatalf("%s: %q ends at %.1f, past the card's %.1f", stage, s, r.X+r.W, cvGaugeW-pad)
			}
		}
	}
	inside("chips", "Auto", "200K", "400K", "1M", "10M", "Custom")
	cvWinShot(t, tt, "cv-win-wrap-1-chips")
	if err := tt.Click("Custom"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !a.cv.win.editing {
		t.Fatal("Custom did not open a field")
	}
	inside("field", "Auto", "10M")
	if r, ok := tt.Find("10M"); ok {
		in, _ := tt.Find("e.g. 300K")
		if in.W > 0 && in.X+in.W > cvGaugeW-pad+0.5 {
			t.Fatalf("the field ends at %.1f, past the card's %.1f (10M at %+v)", in.X+in.W, cvGaugeW-pad, r)
		}
	}
	cvWinShot(t, tt, "cv-win-wrap-2-field")
}
