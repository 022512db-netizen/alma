package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func hdcTlItems(spec ...string) []herdr.ChatItem {
	var out []herdr.ChatItem
	for _, s := range spec {
		k := herdr.KindUser
		if s[0] == 'a' {
			k = herdr.KindAssistant
		}
		out = append(out, herdr.ChatItem{ID: s, Kind: k, Text: "text " + s})
	}
	return out
}

func hdcTlSrvOf(ids ...string) []herdr.ChatTurn {
	out := make([]herdr.ChatTurn, len(ids))
	for i, id := range ids {
		out[i] = herdr.ChatTurn{ID: id, Text: "text " + id}
	}
	return out
}

type hdcTlWant struct {
	id    string
	where int8
}

func hdcTlCheck(t *testing.T, tl *hdcTlSt, want []hdcTlWant) {
	t.Helper()
	if len(tl.ids) != len(want) || len(tl.turns) != len(want) || len(tl.where) != len(want) {
		t.Fatalf("turns %v (where %v); want %v", tl.ids, tl.where, want)
	}
	for i, w := range want {
		if tl.ids[i] != w.id || tl.where[i] != w.where {
			t.Fatalf("turn %d = %s/%d; want %s/%d (all %v %v)", i, tl.ids[i], tl.where[i], w.id, w.where, tl.ids, tl.where)
		}
		if tl.of[w.id] != i {
			t.Fatalf("of[%s] = %d; want %d", w.id, tl.of[w.id], i)
		}
	}
}

// The pages read are the end of the session: the messages before them
// come from the computer's list, a title alone, and the reply read at the
// top of the pages ends the turn before the first message read.
func TestHdcTlBuildServerTurnsBeforePagesRead(t *testing.T) {
	var tl hdcTlSt
	all := hdcTlItems("a3", "u4", "a4", "u5", "a5")
	hdcTlBuild(&tl, all, hdcTlSrvOf("u1", "u2", "u3", "u4", "u5"), nil)
	hdcTlCheck(t, &tl, []hdcTlWant{{"u1", hdcTlOlder}, {"u2", hdcTlOlder}, {"u3", hdcTlOlder}, {"u4", hdcTlRead}, {"u5", hdcTlRead}})
	if tl.turns[0].title != "text u1" || tl.turns[0].body != "" || tl.turns[0].msg != -1 {
		t.Fatalf("turn 0 = %+v; want the listed text as its title, no body", tl.turns[0])
	}
	if tl.turns[2].body != "text a3" || tl.of["a3"] != 2 {
		t.Fatalf("the reply read first is not u3's: %+v, of %d", tl.turns[2], tl.of["a3"])
	}
	if tl.leading || tl.top != 2 || tl.bottom != 4 {
		t.Fatalf("leading %v top %d bottom %d; want false 2 4", tl.leading, tl.top, tl.bottom)
	}
	if tl.turns[3].msg != 1 || tl.turns[3].title != "text u4" || tl.turns[3].body != "text a4" {
		t.Fatalf("turn read = %+v", tl.turns[3])
	}
}

// A message read that the list lacks goes right after the nearest one
// before it that the list has; one before any of them, before the first.
// What the list has past what is read is on its way.
func TestHdcTlBuildMergesUnlisted(t *testing.T) {
	var tl hdcTlSt
	all := hdcTlItems("uX", "u3", "a3", "uEcho", "u4", "uNew")
	hdcTlBuild(&tl, all, hdcTlSrvOf("u1", "u2", "u3", "u4", "u5"), hdcTlItems("uSend"))
	hdcTlCheck(t, &tl, []hdcTlWant{
		{"u1", hdcTlOlder}, {"u2", hdcTlOlder}, {"uX", hdcTlRead}, {"u3", hdcTlRead}, {"uEcho", hdcTlRead},
		{"u4", hdcTlRead}, {"uNew", hdcTlRead}, {"u5", hdcTlNewer}, {"sending:uSend", hdcTlSending},
	})
	if tl.top != 2 || tl.bottom != 8 {
		t.Fatalf("top %d bottom %d; want 2 8", tl.top, tl.bottom)
	}
	// Without the message on its way, the end is the last one read.
	hdcTlBuild(&tl, all, hdcTlSrvOf("u1", "u2", "u3", "u4", "u5"), nil)
	if tl.bottom != 6 {
		t.Fatalf("bottom %d; want 6 (u5 is not read yet)", tl.bottom)
	}
}

// A list with none of the messages read is another session's: the turns
// read stand alone, as with no list (an older computer).
func TestHdcTlBuildForeignListOrNone(t *testing.T) {
	all := hdcTlItems("a0", "u1", "a1", "u2")
	for _, srv := range [][]herdr.ChatTurn{nil, hdcTlSrvOf("x1", "x2", "x3")} {
		var tl hdcTlSt
		hdcTlBuild(&tl, all, srv, nil)
		hdcTlCheck(t, &tl, []hdcTlWant{{"a0", hdcTlRead}, {"u1", hdcTlRead}, {"u2", hdcTlRead}})
		if !tl.leading || tl.top != 0 || tl.bottom != 2 {
			t.Fatalf("leading %v top %d bottom %d", tl.leading, tl.top, tl.bottom)
		}
	}
	// The whole session read: the reply before the first message is turn 0,
	// as before.
	var tl hdcTlSt
	hdcTlBuild(&tl, all, hdcTlSrvOf("u1", "u2"), nil)
	hdcTlCheck(t, &tl, []hdcTlWant{{"a0", hdcTlRead}, {"u1", hdcTlRead}, {"u2", hdcTlRead}})
	if !tl.leading {
		t.Fatal("turn 0 is what came before the first message, and is not marked so")
	}
}

// hdcTlTurns builds again when the list comes in, and leaves it out once
// every page is read or for another history.
func TestHdcTlTurnsUsesListWhileOlderPages(t *testing.T) {
	ps := &hdcPaneSt{}
	all := hdcTlItems("u3", "a3", "u4")
	st := &herdr.ChatState{HasOlder: true, Generation: 2}
	if n := len(hdcTlTurns(ps, all, st)); n != 2 {
		t.Fatalf("%d turns before the list; want 2", n)
	}
	ps.tl.srv, ps.tl.srvGen = hdcTlSrvOf("u1", "u2", "u3", "u4"), 2
	ps.tl.srvVer++
	if n := len(hdcTlTurns(ps, all, st)); n != 4 {
		t.Fatalf("%d turns with the list; want 4", n)
	}
	if n := len(hdcTlTurns(ps, all, &herdr.ChatState{HasOlder: true, Generation: 3})); n != 2 {
		t.Fatalf("%d turns for another history; want 2", n)
	}
	if n := len(hdcTlTurns(ps, all, &herdr.ChatState{Generation: 2})); n != 2 {
		t.Fatalf("%d turns with every page read; want the 2 read", n)
	}
}

// hdcTlPagedHost serves a session of n turns (u<i>, a<i>) a page of size
// items at a time, as /api/herdr/chat does.
func hdcTlPagedHost(t *testing.T, n, size int) *httptest.Server {
	var items []string
	for i := 1; i <= n; i++ {
		items = append(items, fmt.Sprintf(`{"id":"u%d","kind":"user","text":"q%d"}`, i, i), fmt.Sprintf(`{"id":"a%d","kind":"assistant","text":"r%d"}`, i, i))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		end := len(items)
		if b := r.URL.Query().Get("before"); b != "" {
			end, _ = strconv.Atoi(b)
		}
		start := max(0, end-size)
		body := ""
		for i, it := range items[start:end] {
			if i > 0 {
				body += ","
			}
			body += it
		}
		fmt.Fprintf(w, `{"session_id":"s","page":{"start":%d,"end":%d,"items":[%s]}}`, start, end, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A click on a turn before the pages read reads back a page at a time
// until its message is in, and the jump then goes on as for any turn.
func TestHdcTlReachReadsBackToTheTurn(t *testing.T) {
	host := hdcTlPagedHost(t, 30, 10) // 60 items: the latest page holds u26..u30
	s := herdr.NewChatStore(herdr.NewChatBackend("local", host.URL), "p1")
	s.Start()
	defer s.Stop()
	waitFor := func(what string, ok func(herdr.ChatState) bool) herdr.ChatState {
		t.Helper()
		for i := 0; i < 500; i++ {
			if st := s.State(); ok(st) {
				return st
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", what)
		return herdr.ChatState{}
	}
	st := waitFor("the latest page", func(st herdr.ChatState) bool { return len(st.Items) > 0 })
	var srv []string
	for i := 1; i <= 30; i++ {
		srv = append(srv, fmt.Sprintf("u%d", i))
	}
	var tl hdcTlSt
	hdcTlBuild(&tl, st.Items, hdcTlSrvOf(srv...), nil)
	if len(tl.turns) != 30 || tl.where[6] != hdcTlOlder || tl.where[29] != hdcTlRead {
		t.Fatalf("%d turns, where %v", len(tl.turns), tl.where)
	}
	tl.jump, tl.pin = "u7", 7 // hdcTlGo(6)
	for frame := 0; ; frame++ {
		if frame > 2000 {
			t.Fatal("never reached u7")
		}
		st = s.State()
		hdcTlBuild(&tl, st.Items, hdcTlSrvOf(srv...), nil)
		if !hdcTlReach(&tl, &st, s.LoadOlder) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if tl.jump != "u7" || tl.pin != 7 {
		t.Fatalf("the jump was let go: jump %q pin %d", tl.jump, tl.pin)
	}
	if hdcItemIndex(st.Items, "u7") < 0 || tl.where[6] != hdcTlRead {
		t.Fatalf("u7 not read: %d items, where %v", len(st.Items), tl.where)
	}
	// The latest page starts at 50; u7 (item 12) is in the fourth before it.
	if tl.pages != 4 {
		t.Fatalf("read %d pages; want 4", tl.pages)
	}
}

// A turn the pages never bring in (no pages left, or past the cap) is
// let go rather than waited for.
func TestHdcTlReachLetsGo(t *testing.T) {
	tl := hdcTlSt{jump: "u1", pin: 1, of: map[string]int{"u1": 0}, where: []int8{hdcTlOlder}}
	if hdcTlReach(&tl, &herdr.ChatState{}, func() { t.Fatal("read with no pages left") }) || tl.jump != "" || tl.pin != 0 {
		t.Fatalf("with no pages left: jump %q pin %d", tl.jump, tl.pin)
	}
	tl = hdcTlSt{jump: "u1", pin: 1, pages: hdcTlMaxPages, of: map[string]int{"u1": 0}, where: []int8{hdcTlOlder}}
	if hdcTlReach(&tl, &herdr.ChatState{HasOlder: true}, func() { t.Fatal("read past the cap") }) || tl.jump != "" {
		t.Fatalf("past the cap: jump %q", tl.jump)
	}
	// While a page is on its way it waits, and reads no other.
	tl = hdcTlSt{jump: "u1", pin: 1, of: map[string]int{"u1": 0}, where: []int8{hdcTlOlder}}
	if !hdcTlReach(&tl, &herdr.ChatState{HasOlder: true, LoadingOlder: true}, func() { t.Fatal("read while one is on its way") }) {
		t.Fatal("does not wait for the page on its way")
	}
	// A turn read is the window's to reach.
	tl = hdcTlSt{jump: "u1", pin: 1, of: map[string]int{"u1": 0}, where: []int8{hdcTlRead}}
	if hdcTlReach(&tl, &herdr.ChatState{HasOlder: true}, func() { t.Fatal("read for a turn read") }) || tl.jump != "u1" {
		t.Fatal("a turn read is not left to the window")
	}
}
