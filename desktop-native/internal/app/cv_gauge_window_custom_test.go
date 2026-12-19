package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The card's Custom chip opens as a field; "300K" and Enter store a 300K
// window as the model's override, and the chip row then shows it
// (Discord: xiaoyumuxi).
func TestCVWindowCustomField(t *testing.T) {
	var mu sync.Mutex
	var put string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/providers":
			_ = json.NewEncoder(w).Encode([]api.ProvConfig{{ID: "oa", Name: "OA", Type: "openai", Enabled: true,
				Models: []string{"gpt-5"}, AvailableModels: []map[string]any{{"id": "gpt-5"}}}})
		case r.Method == http.MethodPut && r.URL.Path == "/api/providers/oa/models":
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			put = string(b)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(api.ProvConfig{ID: "oa"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	updates := make(chan func(), 16)
	a := &App{ctx: context.Background(), client: api.NewClient(srv.URL), post: func(fn func()) { updates <- fn }, defaultModel: "oa:gpt-5"}
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().FillHeight().Background(p.Popover).Padding(12).Children(func() { a.cvWinRow(c, p) })
	}, 420, 80)
	tt.SetScale(2)
	drain := func(until func() bool) {
		end := time.Now().Add(3 * time.Second)
		for !until() {
			if time.Now().After(end) {
				t.Fatal("timed out")
			}
			select {
			case fn := <-updates:
				fn()
			default:
				time.Sleep(5 * time.Millisecond)
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	drain(func() bool { return a.cv.win.loaded && tt.HasText("Custom") })
	cvWinShot(t, tt, "cv-win-custom-1-chips")
	if err := tt.Click("Custom"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !a.cv.win.editing {
		t.Fatal("Custom did not open a field")
	}
	tt.Type("300K")
	tt.Frame()
	cvWinShot(t, tt, "cv-win-custom-2-typed")
	tt.Key(0, ui.KeyEnter)
	drain(func() bool {
		mu.Lock()
		defer mu.Unlock()
		return put != "" && !a.cv.win.busy
	})
	if !strings.Contains(put, `"contextWindow":300000`) {
		t.Fatalf("PUT %s", put)
	}
	drain(func() bool { return tt.HasText("300K") })
	cvWinShot(t, tt, "cv-win-custom-3-saved")
	if a.cv.win.editing || a.cv.win.override != 300_000 {
		t.Fatalf("after Enter: %+v", a.cv.win)
	}
}

// cvWinShot writes the frame to $ALMA_E2E_SHOTS when it is set.
func cvWinShot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("ALMA_E2E_SHOTS")
	if dir == "" {
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tt.Image()); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(dir+"/"+name+".png", buf.Bytes(), 0o644)
}
