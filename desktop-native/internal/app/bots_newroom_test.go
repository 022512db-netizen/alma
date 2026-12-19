package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func nrTestBots() []api.BotProfile {
	return []api.BotProfile{
		{ID: "alma", Slug: "alma", Name: "Alma", Color: "#7c6cf2", IsDefault: true, Enabled: true},
		{ID: "b-designer", Slug: "designer", Name: "Designer", Color: "#e0805a", Enabled: true},
		{ID: "b-pm", Slug: "pm", Name: "Product Manager", Color: "#3fa37a", Enabled: true},
		{ID: "b-off", Slug: "off", Name: "Sleeper", Color: "#888888", Enabled: false},
	}
}

// nrApp is an app whose sidebar shows three bots, talking to a fake
// alma-server that records the rooms created; its updates run when the
// test pumps them.
func nrApp(t *testing.T) (*App, *ui.Tester, func(cond func() bool), func() []map[string]any) {
	t.Helper()
	var mu sync.Mutex
	var created []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/rooms":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			created = append(created, body)
			mu.Unlock()
			title, _ := body["title"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"threadId": "room-1", "title": title, "mode": body["mode"], "maxConsecutiveTurns": 8,
				"members": []map[string]any{{"botId": "b-designer", "slug": "designer"}, {"botId": "b-pm", "slug": "pm"}},
			})
		case r.URL.Path == "/api/bots":
			_ = json.NewEncoder(w).Encode(map[string]any{"bots": nrTestBots(), "proposals": []any{}})
		case r.URL.Path == "/api/rooms":
			mu.Lock()
			n := len(created)
			mu.Unlock()
			rooms := []map[string]any{}
			if n > 0 {
				rooms = append(rooms, map[string]any{"threadId": "room-1", "title": "Designer + Product Manager", "mode": "lead", "members": []any{}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"rooms": rooms})
		case r.URL.Path == "/api/threads":
			now := time.Now().UTC().Format(time.RFC3339)
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "t1", "title": "Hello", "updatedAt": now}, {"id": "room-1", "title": "Designer + Product Manager", "updatedAt": now}})
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)

	a, _ := liveApp()
	posted := make(chan func(), 64)
	a.post = func(fn func()) { posted <- fn }
	a.client = api.NewClient(srv.URL)
	a.sidebarShown = true
	a.bots.bots = nrTestBots()
	a.bots.loaded = true
	a.settingsTree = map[string]any{"ui": map[string]any{sbBotsUIKey: map[string]any{"bots": true, "rooms": true}}}
	a.sbTouch()
	tt := ui.NewTester(a.View, 1100, 760)
	settle := func() {
		for i := 0; i < 30; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	settle()
	pump := func(cond func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !cond() {
			select {
			case fn := <-posted:
				fn()
				tt.Frame()
			case <-deadline:
				t.Fatal("timed out")
			}
		}
		settle()
	}
	got := func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), created...)
	}
	return a, tt, pump, got
}

// nrClickLast clicks the last element showing s: the popover's, drawn
// after the sidebar's row of the same name.
func nrClickLast(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	all := tt.FindAll(s)
	if len(all) == 0 {
		t.Fatalf("no %q: %v", s, tt.Texts())
	}
	r := all[len(all)-1]
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	for i := 0; i < 4; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
}

// A room needs two bots; left unnamed it is named after them; More's
// fields go in only when they are numbers.
func TestBotsNewRoomBody(t *testing.T) {
	a := New()
	a.bots.bots = nrTestBots()
	a.botsNewRoomOpen("bots", "b-designer")
	if got := a.bots.newRoom.members; len(got) != 1 || got[0] != "b-designer" {
		t.Fatalf("preselected %v", got)
	}
	if _, ok := a.botsNewRoomBody(); ok {
		t.Fatal("one bot can be created")
	}
	a.botsNewRoomToggle("b-off") // disabled bots don't count
	if _, ok := a.botsNewRoomBody(); ok {
		t.Fatal("a disabled bot made two")
	}
	a.botsNewRoomToggle("b-off")
	a.botsNewRoomToggle("b-pm")
	body, ok := a.botsNewRoomBody()
	if !ok {
		t.Fatal("two bots can't be created")
	}
	if body["title"] != "Designer + Product Manager" || body["mode"] != "lead" || body["maxConsecutiveTurns"] != 8 {
		t.Fatalf("body %v", body)
	}
	if _, ok := body["budgetUsd"]; ok {
		t.Fatalf("an empty budget went in: %v", body)
	}
	if ids := body["memberBotIds"].([]string); strings.Join(ids, ",") != "b-designer,b-pm" {
		t.Fatalf("members %v", ids)
	}
	a.bots.newRoom.title, a.bots.newRoom.mode = "  Launch Squad ", "roundtable"
	a.bots.newRoom.maxTurns, a.bots.newRoom.budget = "x", "2.5"
	body, _ = a.botsNewRoomBody()
	if body["title"] != "Launch Squad" || body["mode"] != "roundtable" || body["budgetUsd"] != 2.5 {
		t.Fatalf("body %v", body)
	}
	if _, ok := body["maxConsecutiveTurns"]; ok {
		t.Fatalf("a bad max turns went in: %v", body)
	}
	a.botsNewRoomToggle("b-designer")
	if got := a.bots.newRoom.members; len(got) != 1 || got[0] != "b-pm" {
		t.Fatalf("after unpicking %v", got)
	}
	// Rooms' + drops from Bots while there is no Rooms header.
	a.botsNewRoomOpen("rooms", "")
	if a.bots.newRoom.anchor != "bots" || len(a.bots.newRoom.members) != 0 || a.bots.newRoom.mode != "lead" {
		t.Fatalf("reopened %+v", a.bots.newRoom)
	}
}

// Bots' + opens New room under its header; two bots picked, Create room
// makes the room, opens its conversation and lists it under Rooms.
func TestSidebarNewRoomCreate(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a, tt, pump, created := nrApp(t)

	hdr, ok := tt.Find("Bots")
	if !ok {
		t.Fatalf("no Bots header: %v", tt.Texts())
	}
	if err := tt.Click("New room"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !a.bots.newRoom.open || a.bots.newRoom.anchor != "bots" {
		t.Fatalf("popover state %+v", a.bots.newRoom)
	}
	name, ok := tt.Find("Cancel")
	if !ok {
		t.Fatalf("no popover: %v", tt.Texts())
	}
	if name.Y <= hdr.Y {
		t.Fatalf("the popover (y %.1f) is not under the header (y %.1f)", name.Y, hdr.Y)
	}
	if tt.HasText("Sleeper") {
		t.Fatal("a disabled bot is offered")
	}
	if tt.HasText("Max turns") {
		t.Fatal("More is open at first")
	}

	nrClickLast(t, tt, "Designer")
	tt.Key(0, ui.KeyEnter) // one bot: Enter does nothing
	tt.Frame()
	if len(created()) != 0 {
		t.Fatal("a one-bot room was created")
	}
	nrClickLast(t, tt, "Product Manager")
	if !tt.HasText("Create room (2)") {
		t.Fatalf("no count on Create: %v", tt.Texts())
	}
	nrClickLast(t, tt, "Roundtable")
	if a.bots.newRoom.mode != "roundtable" {
		t.Fatalf("mode %q", a.bots.newRoom.mode)
	}
	nrClickLast(t, tt, "More")
	if !tt.HasText("Max turns") || !tt.HasText("Budget $") {
		t.Fatalf("More shows %v", tt.Texts())
	}

	if err := tt.Click("Create room (2)"); err != nil {
		t.Fatal(err)
	}
	pump(func() bool { return !a.bots.newRoom.open })
	got := created()
	if len(got) != 1 {
		t.Fatalf("%d rooms created", len(got))
	}
	b := got[0]
	if b["title"] != "Designer + Product Manager" || b["mode"] != "roundtable" || b["maxConsecutiveTurns"] != float64(8) {
		t.Fatalf("body %v", b)
	}
	if a.current != "room-1" {
		t.Fatalf("opened %q, not the room", a.current)
	}
	if _, ok := tt.Find("Rooms"); !ok {
		t.Fatalf("no Rooms group: %v", tt.Texts())
	}
	if len(tt.FindAll("Designer + Product Manager")) == 0 {
		t.Fatalf("no room row: %v", tt.Texts())
	}
	if dir := os.Getenv("ALMA_SIDEBAR_SHOTS"); dir != "" {
		tt.SetScale(2)
		tt.Frame()
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "newroom-created.png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A bot's "New room with @slug" opens New room with it picked; Escape
// closes it, as a press outside does.
func TestSidebarNewRoomFromBotMenu(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	a, tt, pump, created := nrApp(t)
	if err := tt.RightClick("Designer"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("New room with @designer"); err != nil {
		t.Fatalf("%v (menu %v)", err, tt.Menu())
	}
	for i := 0; i < 20; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if got := a.bots.newRoom.members; !a.bots.newRoom.open || len(got) != 1 || got[0] != "b-designer" {
		t.Fatalf("popover %+v", a.bots.newRoom)
	}
	if !tt.HasText("Create room (1)") {
		t.Fatalf("texts %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	for i := 0; i < 30; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if a.bots.newRoom.open || tt.HasText("Cancel") {
		t.Fatal("Escape left the popover open")
	}

	// Reopened, a press outside closes it too.
	a.botsNewRoomOpen("bots", "")
	for i := 0; i < 20; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Cancel") {
		t.Fatal("reopened popover not drawn")
	}
	tt.ClickAt(900, 600)
	tt.Frame()
	if a.bots.newRoom.open {
		t.Fatal("a press outside left it open")
	}
	if len(created()) != 0 {
		t.Fatal("closing created a room")
	}

	// With two bots picked, Enter creates the room, whatever was clicked
	// last.
	a.botsNewRoomOpen("bots", "b-designer")
	for i := 0; i < 20; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	nrClickLast(t, tt, "Product Manager")
	tt.Key(0, ui.KeyEnter)
	pump(func() bool { return !a.bots.newRoom.open })
	if got := created(); len(got) != 1 || got[0]["title"] != "Designer + Product Manager" || got[0]["mode"] != "lead" {
		t.Fatalf("Enter created %v", got)
	}
	if a.current != "room-1" {
		t.Fatalf("opened %q", a.current)
	}
}

// TestSidebarNewRoomShots writes the popover, light and dark, into
// $ALMA_SIDEBAR_SHOTS for design review; without it the test only draws.
func TestSidebarNewRoomShots(t *testing.T) {
	dir := os.Getenv("ALMA_SIDEBAR_SHOTS")
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)
	for _, th := range []string{"light", "dark"} {
		a, _ := liveApp()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) }))
		defer srv.Close()
		a.client = api.NewClient(srv.URL)
		a.post = func(func()) {}
		a.sidebarShown = true
		a.bots.bots = nrTestBots()
		a.bots.loaded = true
		a.settingsTree = map[string]any{"general": map[string]any{"theme": th}, "ui": map[string]any{sbBotsUIKey: map[string]any{"bots": true}}}
		a.themeSetting = th
		a.sbTouch()
		a.botsNewRoomOpen("bots", "b-designer")
		a.botsNewRoomToggle("b-pm")
		a.bots.newRoom.more = true
		tt := ui.NewTester(a.View, 1100, 720)
		tt.SetScale(2)
		tt.SetDark(th == "dark")
		for i := 0; i < 60; i++ {
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
		if !tt.HasText("Create room (2)") {
			t.Fatalf("%s: popover not drawn: %v", th, tt.Texts())
		}
		if dir == "" {
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "newroom-"+th+".png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
