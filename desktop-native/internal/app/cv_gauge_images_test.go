package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestCVContextImagesRefreshesUsage verifies that toggling an image out of
// context immediately refetches GET /context-usage and clears a stale
// overflow notice once usage drops below the usable window.
func TestCVContextImagesRefreshesUsage(t *testing.T) {
	var usageCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/threads/t1/context-images":
			_ = json.NewEncoder(w).Encode(api.ContextImages{
				Images: []api.ContextImage{
					{Key: "img-a", Excluded: true},
					{Key: "img-b", Excluded: false},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/threads/t1/context-usage":
			usageCalls.Add(1)
			_ = json.NewEncoder(w).Encode(api.ContextUsage{
				UsagePercent:  66.0,
				TotalTokens:   179518,
				ContextWindow: 272000,
				OutputReserve: 32000,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	updates := make(chan func(), 8)
	a := &App{
		ctx:          context.Background(),
		client:       api.NewClient(srv.URL),
		post:         func(fn func()) { updates <- fn },
		current:      "t1",
		defaultModel: "openai:gpt-5",
		ctxUsage: map[string]*api.ContextUsage{
			"t1": {UsagePercent: 101.0, TotalTokens: 273924, ContextWindow: 272000, OutputReserve: 32000},
		},
	}
	a.cv.overflowPending = true
	a.cv.imgsThread = "t1"
	a.cv.imgs = &api.ContextImages{
		Images: []api.ContextImage{
			{Key: "img-a", Excluded: false},
			{Key: "img-b", Excluded: false},
		},
	}

	a.cvImgsToggle("img-a")

	deadline := time.After(3 * time.Second)
	for a.ctxUsage["t1"].TotalTokens != 179518 {
		select {
		case fn := <-updates:
			fn()
		case <-deadline:
			t.Fatalf("timed out waiting for context usage refresh; calls=%d total=%d", usageCalls.Load(), a.ctxUsage["t1"].TotalTokens)
		}
	}
	if usageCalls.Load() != 1 {
		t.Fatalf("expected 1 context-usage refresh after PUT, got %d", usageCalls.Load())
	}
	if a.cv.overflowPending {
		t.Fatal("expected stale overflowPending to clear after refreshed usage dropped under usable window")
	}
}

// TestCVContextImageTooltipBelowThumbnail ensures hovering a thumbnail in the
// Context Usage popover opens its tooltip below the thumbnail rather than over
// the "Images in context" heading above it (Discord: tangcuyu).
func TestCVContextImageTooltipBelowThumbnail(t *testing.T) {
	a := New()
	a.current = "t1"
	a.cv.gaugeOpen = true
	a.cv.imgsThread = "t1"
	a.cv.imgs = &api.ContextImages{
		Images: []api.ContextImage{
			{Key: "img-1"},
			{Key: "img-2"},
			{Key: "img-3"},
			{Key: "img-4"},
		},
	}
	a.ctxUsage["t1"] = &api.ContextUsage{
		UsagePercent:  40,
		TotalTokens:   108800,
		ContextWindow: 272000,
	}

	tt := ui.NewTester(func(c *ui.Context) {
		p := a.palette(c)
		ui.Box(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			b := ui.ButtonBase(c).Size(60, 24).Label("Context Usage")
			a.cvGauge(c, p, b, a.ctxUsage["t1"])
		})
	}, 640, 480)

	// Settle popover opening animation.
	for range 20 {
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
	}

	header, ok := tt.Find("Images in context")
	if !ok {
		t.Fatal("missing Images in context header")
	}
	thumb, ok := tt.Find("Click to take it out of the context")
	if !ok {
		t.Fatal("missing context image thumbnail")
	}
	// Hover the leftmost thumbnail and advance so the tooltip appears.
	tt.Move(thumb.X+thumb.W/2, thumb.Y+thumb.H/2)
	for range 10 {
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
	}
	// Find the tooltip text box (distinct from the thumbnail button, which is
	// matched by Label; tooltip renders a shorter Text element with the same string).
	var tipBounds ui.Rect
	foundTip := false
	for _, r := range tt.FindAll("Click to take it out of the context") {
		if r.H < thumb.H {
			tipBounds = r
			foundTip = true
			break
		}
	}
	if !foundTip {
		t.Fatal("expected tooltip text node on thumbnail hover")
	}
	if tipBounds.Y < thumb.Y+thumb.H {
		t.Fatalf("tooltip overlaps above thumbnail: tipY=%v thumbBottom=%v headerY=%v",
			tipBounds.Y, thumb.Y+thumb.H, header.Y)
	}
	if tipBounds.Y < header.Y+header.H {
		t.Fatalf("tooltip overlaps Images in context header: tipY=%v headerBottom=%v",
			tipBounds.Y, header.Y+header.H)
	}
}
