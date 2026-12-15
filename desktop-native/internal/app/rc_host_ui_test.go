package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A remote chat's sidebar keeps its project order and open sections on
// its host: it reads the host's settings.ui, and a change sends the host
// only the key that changed, never this computer's ui laid over the
// host's (issue: the order and expand state of a remote computer's
// projects weren't kept).
func TestRcSidebarUIIsTheHosts(t *testing.T) {
	puts := make(chan map[string]any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/api/settings" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			puts <- body
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()

	r := New()
	localUI := map[string]any{
		"projectSidebarOrder":    []any{"l1", "l2"},
		"projectSidebarSections": map[string]any{"l1": true},
		"sidebarWidth":           float64(280),
		"artifactsDockWidth":     float64(500),
	}
	r.settingsTree = map[string]any{"ui": localUI}

	k := New()
	k.rc.parent = r
	k.rc.host = "h1"
	k.settingsTree = r.settingsTree
	k.client = api.NewClient(srv.URL)

	// Before the host's settings are in, the sidebar has no order of its
	// own, and not this computer's either.
	if o := k.sbProjOrder(); len(o) != 0 {
		t.Fatalf("order before load = %v, want none", o)
	}

	k.rcApplyHostUI(map[string]any{
		"projectSidebarOrder":    []any{"h2", "h1"},
		"projectThreadSort":      "manual",
		"projectSidebarSections": map[string]any{"h2": true, "h1": false},
		"sidebarWidth":           float64(400),
	})
	if o := k.sbProjOrder(); !reflect.DeepEqual(o, []string{"h2", "h1"}) {
		t.Fatalf("order = %v, want the host's", o)
	}
	if got := k.z9SortMode(); got != z9SortManual {
		t.Fatalf("sort = %q, want %q", got, z9SortManual)
	}
	if got := r.z9SortMode(); got != z9SortRecent {
		t.Fatalf("local sort = %q, want %q", got, z9SortRecent)
	}
	if !k.sb.projCollapsed["h2"] || k.sb.projCollapsed["h1"] {
		t.Fatalf("collapsed = %v, want the host's", k.sb.projCollapsed)
	}
	if k.sb.width == 400 {
		t.Fatal("the host's sidebar width was taken; the width is the window's")
	}

	k.w8ProjSave([]string{"h1", "h2"})
	select {
	case body := <-puts:
		want := map[string]any{"ui": map[string]any{"projectSidebarOrder": []any{"h1", "h2"}}}
		if !reflect.DeepEqual(body, want) {
			t.Fatalf("saved %v, want only the order", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the order was not saved to the host")
	}
	if o := k.sbProjOrder(); !reflect.DeepEqual(o, []string{"h1", "h2"}) {
		t.Fatalf("order after save = %v", o)
	}

	k.sb.projCollapsed["h1"] = true
	k.sbSaveCollapsed()
	select {
	case body := <-puts:
		u, _ := body["ui"].(map[string]any)
		if len(u) != 1 || !reflect.DeepEqual(u["projectSidebarSections"], map[string]any{"h1": true, "h2": true}) {
			t.Fatalf("saved %v, want only the host's sections", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the sections were not saved to the host")
	}

	// This computer's ui is untouched.
	if !reflect.DeepEqual(localUI["projectSidebarOrder"], []any{"l1", "l2"}) ||
		!reflect.DeepEqual(localUI["projectSidebarSections"], map[string]any{"l1": true}) {
		t.Fatalf("local ui changed: %v", localUI)
	}
	if o := r.sbProjOrder(); !reflect.DeepEqual(o, []string{"l1", "l2"}) {
		t.Fatalf("local order = %v", o)
	}
}
