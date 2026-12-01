package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Right-clicking a chat opens it in another window: a whole App on the
// same server, whose hosts (browser, herdr, updates…) stay with the
// first window, and which closes with it (Discord: Kayphoon).
func TestOpenChatInNewWindow(t *testing.T) {
	fxWithLang(t, "en")
	now := time.Now().UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/threads/t2":
			w.Write([]byte(`{"id":"t2","title":"Second chat","messages":[{"id":"m1","threadId":"t2","message":{"id":"m1","role":"user","parts":[{"type":"text","text":"hello from the second window"}]}}]}`))
		case r.URL.Path == "/api/threads":
			w.Write([]byte(`[{"id":"t1","title":"Hello","updatedAt":"` + now + `"},{"id":"t2","title":"Second chat","updatedAt":"` + now + `"}]`))
		case strings.HasPrefix(r.URL.Path, "/api/threads"):
			w.Write([]byte(`[]`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	old := nwNewWindow
	nwNewWindow = nil
	defer func() { nwNewWindow = old }()

	a, _ := liveApp()
	a.sidebarShown = true
	a.threads = append(a.threads, api.Thread{ID: "t2", Title: "Second chat", UpdatedAt: now})
	a.client = api.NewClient(srv.URL)
	a.settingsTree = map[string]any{}
	tt := ui.NewTester(a.View, 1200, 760)
	frames := func(tt *ui.Tester, d time.Duration) {
		for end := tt.Now().Add(d); tt.Now().Before(end); {
			time.Sleep(2 * time.Millisecond)
			tt.Advance(20 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(tt, 300*time.Millisecond)
	if err := tt.RightClick("Second chat"); err != nil {
		t.Fatalf("no Second chat in the sidebar: %v; %q", err, tt.Texts())
	}
	frames(tt, 300*time.Millisecond)
	if err := tt.Click("Open in New Window"); err != nil {
		t.Fatalf("no Open in New Window in the menu: %v; %q", err, tt.Texts())
	}
	frames(tt, 100*time.Millisecond)
	if len(a.nw.kids) != 1 {
		t.Fatalf("%d windows opened, want 1", len(a.nw.kids))
	}
	var k *App
	for k = range a.nw.kids {
	}
	if k.nw.parent != a || !k.nwExtra() || a.nwExtra() {
		t.Fatalf("the new window's App is not the first one's kid")
	}
	if a.current != "t1" {
		t.Fatalf("the first window left its chat for %q", a.current)
	}
	if k.current != "t2" {
		t.Fatalf("the new window is on %q, want t2", k.current)
	}
	if k.hds.reg != nil {
		t.Fatalf("the new window started herdr of its own")
	}
	kt := ui.NewTester(k.View, 1200, 760)
	deadline := time.Now().Add(3 * time.Second)
	for {
		frames(kt, 100*time.Millisecond)
		if _, ok := kt.Find("hello from the second window"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the new window does not show t2: %q", kt.Texts())
		}
	}

	// Quick Chat and another computer's Alma side don't open one.
	q := New()
	q.qw.quick = true
	q.client = a.client
	q.nwOpen("t1")
	rk := New()
	rk.rc.parent = a
	rk.client = a.client
	rk.nwOpen("t1")
	if len(q.nw.kids)+len(rk.nw.kids)+len(a.nw.kids) != 1 {
		t.Fatalf("a window opened from Quick Chat or a remote side")
	}

	a.Close()
	if len(a.nw.kids) != 0 {
		t.Fatalf("the other window outlived the first")
	}
	if k.ctx.Err() == nil {
		t.Fatalf("the other window's App was not closed")
	}
}
