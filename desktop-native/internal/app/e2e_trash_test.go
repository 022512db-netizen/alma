//go:build e2e

package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// trashE2EFake serves /api/trash/* in front of the real server: the list,
// Restore (the thread comes back as a real one, through the server) and
// Delete Now.
type trashE2EFake struct {
	mu     sync.Mutex
	base   string
	list   []api.TrashedThread
	purged []string
}

func (f *trashE2EFake) serve(w http.ResponseWriter, r *http.Request) bool {
	const pre = "/api/trash/threads"
	if !strings.HasPrefix(r.URL.Path, pre) {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	rest := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, pre), "/")
	id, action, _ := strings.Cut(rest, "/")
	at := slices.IndexFunc(f.list, func(t api.TrashedThread) bool { return t.ID == id })
	w.Header().Set("Content-Type", "application/json")
	switch {
	case rest == "" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{"threads": f.list})
	case at < 0:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"Thread not found in trash"}`))
	case action == "restore" && r.Method == http.MethodPost:
		th, err := api.NewClient(f.base).CreateThread(r.Context(), map[string]any{"title": f.list[at].Title})
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return true
		}
		f.list = slices.Delete(f.list, at, at+1)
		_ = json.NewEncoder(w).Encode(map[string]any{"thread": th})
	case action == "" && r.Method == http.MethodDelete:
		f.purged = append(f.purged, id)
		f.list = slices.Delete(f.list, at, at+1)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
	return true
}

func (f *trashE2EFake) ids() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, t := range f.list {
		out = append(out, t.ID)
	}
	return out
}

// TestE2ETrash: More → Recently Deleted lists the deleted chats with the
// days they have left; Restore puts one back in the sidebar, Delete Now
// (confirmed) purges one, and an empty list says so.
func TestE2ETrash(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	now := time.Now().UTC()
	fake := &trashE2EFake{base: base, list: []api.TrashedThread{
		{ID: "tr-1", Title: "Weekend trip to Kyoto", DeletedAt: now.Add(-time.Hour), ExpiresAt: now.Add(30*24*time.Hour - time.Hour), MessageCount: 12},
		{ID: "tr-2", Title: "Draft: quarterly product update for the whole team", DeletedAt: now.Add(-20 * 24 * time.Hour), ExpiresAt: now.Add(10 * 24 * time.Hour), MessageCount: 31},
		{ID: "tr-3", Title: "", DeletedAt: now.Add(-30*24*time.Hour + 5*time.Hour), ExpiresAt: now.Add(5 * time.Hour), MessageCount: 2},
	}}
	target, _ := url.Parse(base)
	rp := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fake.serve(w, r) {
			return
		}
		rp.ServeHTTP(w, r)
	}))
	defer srv.Close()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(srv.URL)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	for _, title := range []string{"Reading list for December", "Fix the flaky upload test", "Gift ideas"} {
		if _, err := a.client.CreateThread(a.ctx, map[string]any{"title": title}); err != nil {
			t.Fatal(err)
		}
	}
	p.until(t, "threads", 10*time.Second, tt, func() bool { return tt.HasText("Gift ideas") })
	settle := func(d time.Duration) {
		for ; d > 0; d -= 16 * time.Millisecond {
			for drained := false; !drained; {
				select {
				case fn := <-p.ch:
					fn()
				default:
					drained = true
				}
			}
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			time.Sleep(2 * time.Millisecond)
		}
	}
	click := func(label string, last bool) {
		t.Helper()
		rs := tt.FindAll(label)
		if len(rs) == 0 {
			t.Fatalf("no %q in %q", label, tt.Texts())
		}
		r := rs[0]
		if last {
			r = rs[len(rs)-1]
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.Move(x, y) // hover first, as a pointer would
		settle(120 * time.Millisecond)
		tt.ClickAt(x, y)
		settle(32 * time.Millisecond)
	}

	// More → Recently Deleted.
	a.pmOpen()
	settle(300 * time.Millisecond)
	shot(t, tt, "trash-more-menu")
	click("Recently Deleted", false)
	p.until(t, "list", 10*time.Second, tt, func() bool { return a.trash.loaded && tt.HasText("Weekend trip to Kyoto") })
	tt.Move(10, 810)
	settle(400 * time.Millisecond)
	for _, want := range []string{"30 days left", "10 days left", "1 day left", api.NewThreadTitle} {
		if !tt.HasText(want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		settle(100 * time.Millisecond)
		name := "light"
		if dark {
			name = "dark"
		}
		shot(t, tt, "trash-list-"+name)
	}
	tt.SetDark(false)

	// Restore: the thread is back in the sidebar, gone from the list.
	click("Restore", false)
	p.until(t, "restored", 10*time.Second, tt, func() bool {
		return !slices.Contains(fake.ids(), "tr-1") && !slices.ContainsFunc(a.trash.list, func(x api.TrashedThread) bool { return x.ID == "tr-1" }) &&
			slices.ContainsFunc(a.threads, func(x api.Thread) bool { return x.Title == "Weekend trip to Kyoto" })
	})

	// Delete Now asks first; Cancel keeps it, Delete purges it.
	click("Delete Now", false)
	settle(300 * time.Millisecond)
	if !tt.HasText("will be deleted for good") {
		t.Fatalf("no confirm (purge %q): %q", a.trash.purge.ID, tt.Texts())
	}
	shot(t, tt, "trash-confirm-light")
	click("Cancel", true)
	settle(300 * time.Millisecond)
	if len(fake.ids()) != 2 || tt.HasText("will be deleted for good") {
		t.Fatalf("cancel: %v %q", fake.ids(), tt.Texts())
	}
	click("Delete Now", false)
	settle(300 * time.Millisecond)
	click("Delete", true)
	p.until(t, "purged", 10*time.Second, tt, func() bool { return len(a.trash.list) == 1 && len(fake.ids()) == 1 })
	if fake.purged[0] != "tr-2" {
		t.Fatalf("purged %v", fake.purged)
	}
	settle(400 * time.Millisecond) // the confirm fades out
	click("Delete Now", false)
	settle(300 * time.Millisecond)
	click("Delete", true)
	p.until(t, "empty", 10*time.Second, tt, func() bool { return tt.HasText("No Recently Deleted Chats") })
	settle(300 * time.Millisecond)
	shot(t, tt, "trash-empty-light")

	// A thread deleted from the sidebar while its Undo is still offered
	// reaches the server when the list opens.
	click("Close", true)
	settle(400 * time.Millisecond)
	var gift string
	for _, x := range a.threads {
		if x.Title == "Gift ideas" {
			gift = x.ID
		}
	}
	a.deleteThread(gift)
	settle(100 * time.Millisecond)
	a.palRun("action:recently-deleted", "")
	gone := func() bool {
		ts, err := a.client.Threads(a.ctx, false)
		return err == nil && !slices.ContainsFunc(ts, func(x api.Thread) bool { return x.ID == gift })
	}
	p.until(t, "pending delete sent", 10*time.Second, tt, func() bool { return a.trash.loaded && !a.trash.loading && gone() })
	if len(a.ux7.groups) != 0 {
		t.Fatalf("pending deletes left: %d", len(a.ux7.groups))
	}
}

// TestE2ETrashReal runs Recently Deleted against the server's own routes
// (no stand-in): a deleted chat is listed with its 30 days, Restore puts
// it back on the server and in the sidebar, Delete Now removes it for good.
// E2E_SERVER=go sends the DELETE through server-go's delete.
func TestE2ETrashReal(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	const title = "Packing list for Hokkaido"
	th, err := a.client.CreateThread(a.ctx, map[string]any{"title": title})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.client.DeleteThread(a.ctx, th.ID); err != nil {
		t.Fatal(err)
	}
	listed := func() []api.TrashedThread {
		ts, err := a.client.TrashedThreads(a.ctx)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		return ts
	}
	if ts := listed(); !slices.ContainsFunc(ts, func(x api.TrashedThread) bool {
		return x.ID == th.ID && x.Title == title && x.DaysLeft(time.Now()) == 30
	}) {
		t.Fatalf("not in Recently Deleted: %+v", ts)
	}
	in := func(id string) bool {
		return slices.ContainsFunc(a.threads, func(x api.Thread) bool { return x.ID == id })
	}
	p.until(t, "gone from sidebar", 10*time.Second, tt, func() bool { return !in(th.ID) })

	a.palRun("action:recently-deleted", "")
	p.until(t, "list", 10*time.Second, tt, func() bool { return a.trash.loaded && tt.HasText(title) && tt.HasText("30 days left") })
	r := tt.FindAll("Restore")
	if len(r) == 0 {
		t.Fatalf("no Restore in %q", tt.Texts())
	}
	tt.ClickAt(r[0].X+r[0].W/2, r[0].Y+r[0].H/2)
	mine := func(ts []api.TrashedThread) bool {
		return slices.ContainsFunc(ts, func(x api.TrashedThread) bool { return x.ID == th.ID })
	}
	// Newest first: the Restore on top is this chat's (another test may have left entries).
	p.until(t, "restored", 10*time.Second, tt, func() bool { return in(th.ID) && !mine(a.trash.list) })
	if got, err := a.client.Thread(a.ctx, th.ID); err != nil || got.Title != title {
		t.Fatalf("restored thread: %v %+v", err, got)
	}
	if ts := listed(); mine(ts) {
		t.Fatalf("still listed: %+v", ts)
	}

	// Delete it again, then Delete Now: nothing left on the server.
	if err := a.client.DeleteThread(a.ctx, th.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.client.PurgeTrashedThread(a.ctx, th.ID); err != nil {
		t.Fatal(err)
	}
	if ts := listed(); mine(ts) {
		t.Fatalf("purged but listed: %+v", ts)
	}
	if _, err := a.client.Thread(a.ctx, th.ID); err == nil {
		t.Fatal("purged thread still served")
	}
	if _, err := a.client.RestoreThread(a.ctx, th.ID); err == nil {
		t.Fatal("restored a purged thread")
	}
}
