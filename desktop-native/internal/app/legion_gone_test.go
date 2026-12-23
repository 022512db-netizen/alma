package app

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// lgGoneFixture is a Legion whose commander is the chat "cmd" and whose one
// member has the chat "m1"; the list holds m1 and a plain chat, and the
// commander too when listed.
func lgGoneFixture(a *App, listed bool) {
	a.threadsReady = true
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = []api.Thread{{ID: "m1", Title: "Bolt: part one", UpdatedAt: now}, {ID: "o1", Title: "Plain chat", UpdatedAt: now}}
	if listed {
		a.threads = append(a.threads, api.Thread{ID: "cmd", Title: "Old commander", UpdatedAt: now})
	}
	h := a.leadHub()
	h.all = map[string]api.LeadSummary{"alma:cmd": {
		Ref: "alma:cmd", Title: "Old commander", Children: []string{"alma:m1"},
		ChildItems: []api.LeadSummaryChild{{Ref: "alma:m1", N: 1, Agent: "alma", Kind: "alma", Title: "Bolt: part one", State: "done"}},
	}}
	h.legionOps = map[string]api.LegionOp{"alma:cmd": {
		ID: "op", Lead: "alma:cmd", State: "active", Task: "build",
		Members: []api.LegionMember{{Callsign: "bolt", Role: "eng", Agent: "alma", Ref: "alma:m1", State: "done"}},
	}}
	h.allVer++
}

// A deleted commander leaves no group behind: the member's chat is an
// ordinary row again (Discord: 毛丁).
func TestLegionGoneCommanderUngroups(t *testing.T) {
	a := New()
	lgGoneFixture(a, false)
	if a.lgNestTreeFor("alma:cmd", nil) == nil {
		t.Fatal("a commander that is only not listed must stay grouped")
	}
	a.goneThreads["cmd"] = true
	a.leadHub().allVer++
	if tree := a.lgNestTreeFor("alma:cmd", nil); tree != nil {
		t.Fatalf("a deleted commander still groups: %+v", tree)
	}
	if owners := a.hdsAlmaLegionOwners(herdr.Snapshot{}, herdr.LocalHostID); len(owners) != 0 {
		t.Fatalf("owners = %+v", owners)
	}
	flat := a.sbExpandTree([]int{0, 1}, true, true)
	if len(flat) != 2 || flat[0].kind != lgFlatThread || flat[1].kind != lgFlatThread {
		t.Fatalf("flat = %+v", flat)
	}
}

// Only the server's 404 says a chat is gone, and it is asked once.
func TestLegionGoneAsksTheServer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		gone   bool
	}{{"deleted", 404, true}, {"not listed", 200, false}, {"server trouble", 500, false}} {
		t.Run(tc.name, func(t *testing.T) {
			var asked atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/threads/cmd" {
					asked.Add(1)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				if tc.status == 200 {
					w.Write([]byte(`{"id":"cmd","title":"Old commander","messages":[]}`))
				} else {
					w.Write([]byte(`{"error":"Thread not found"}`))
				}
			}))
			t.Cleanup(srv.Close)
			ch := make(chan func(), 64)
			a := New()
			t.Cleanup(a.Close)
			a.client = api.NewClient(srv.URL)
			a.post = func(fn func()) { ch <- fn }
			lgGoneFixture(a, false)
			if a.lgNestTreeFor("alma:cmd", nil) == nil {
				t.Fatal("ungrouped before the server answered")
			}
			select {
			case fn := <-ch:
				fn()
			case <-time.After(10 * time.Second):
				t.Fatal("the server was not asked")
			}
			for range 3 {
				if got := a.lgNestTreeFor("alma:cmd", nil) == nil; got != tc.gone {
					t.Fatalf("gone = %v, want %v", got, tc.gone)
				}
			}
			if n := asked.Load(); n != 1 {
				t.Fatalf("asked %d times", n)
			}
		})
	}
}

func TestLegionPaneGone(t *testing.T) {
	st := func(online, connected, live bool, panes ...string) herdr.State {
		var s herdr.State
		s.HerdrOnline, s.Connected, s.Live = online, connected, live
		for _, id := range panes {
			s.Snapshot.Panes = append(s.Snapshot.Panes, herdr.Pane{ID: id})
		}
		return s
	}
	for _, tc := range []struct {
		name string
		st   herdr.State
		want bool
	}{
		{"there", st(true, true, true, "p1", "p2"), false},
		{"closed", st(true, true, true, "p2"), true},
		{"herdr off", st(false, true, true, "p2"), false},
		{"not connected", st(true, false, true, "p2"), false},
		{"an old snapshot", st(true, true, false, "p2"), false},
		{"nothing read yet", st(true, true, true), false},
	} {
		if got := lgPaneGone(tc.st, "p1"); got != tc.want {
			t.Errorf("%s: gone = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Herdr's sidebar gives a Legion's own chats a menu, so one no longer
// needed can be deleted there.
func TestLegionHerdrSidebarChatMenu(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	a, _ := liveApp()
	a.goneThreads = map[string]bool{}
	lgGoneFixture(a, true)
	tree := a.lgNestTreeFor("alma:cmd", nil)
	if tree == nil {
		t.Fatal("no tree")
	}
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		a.sbMotionTick(c)
		ui.Column(c).Width(300).FillHeight().Children(func() {
			a.hdsLegionAlmaCmdHeader(c, p, tree, true, "", 1)
			a.hdsLegionAlmaRow(c, p, lgNestSession{Ref: "alma:m1", ThreadID: "m1", Title: "Bolt: part one"})
		})
		a.threadMenu(c, p)
	}, 700, 600)
	frames := func() {
		for range 40 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	for _, row := range []struct{ title, id string }{{"Bolt: part one", "m1"}, {"Old commander", "cmd"}} {
		a.sb.menu, a.sb.delID = nil, ""
		frames()
		if err := tt.RightClick(row.title); err != nil {
			t.Fatal(err)
		}
		frames()
		if a.sb.menu == nil || a.sb.menu.threadID != row.id {
			t.Fatalf("%s: menu = %+v", row.title, a.sb.menu)
		}
		if _, ok := tt.Find("Rename"); ok {
			t.Errorf("%s: Rename needs a row in Alma's own list", row.title)
		}
		if err := tt.Click("Delete"); err != nil {
			t.Fatalf("%s: %v (%q)", row.title, err, tt.Texts())
		}
		frames()
		if a.sb.delID != row.id {
			t.Fatalf("%s: the confirm asks about %q", row.title, a.sb.delID)
		}
	}
}
