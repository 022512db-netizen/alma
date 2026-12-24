//go:build e2e

package app

// Lead (docs/lead.md) against fixture answers for /api/lead/*: the strip
// over the composer, the panel, the banners and Hand off…, in an Alma chat
// (the real server through a proxy that answers the lead routes) and in a
// herdr chat (the fake herdr host, with a lead server beside it).

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// leadE2E is the fixture lead server: links by ref, the list of leads,
// the Hand off dialog's targets; archive and handoff are kept.
type leadE2E struct {
	mu       sync.Mutex
	links    map[string]map[string]any
	archived map[string]bool
	handoffs []map[string]any
	answers  []map[string]any
}

func leadE2EKid(ref, agent, title, state string, mins int, computer, reply string, open map[string]any) map[string]any {
	var pc, lr any
	if computer != "" {
		pc = map[string]any{"id": "ab12", "label": computer}
	}
	if reply != "" {
		lr = reply
	}
	kind := "herdr"
	if agent == "alma" {
		kind = "alma"
	}
	return map[string]any{"ref": ref, "n": 1, "agent": agent, "kind": kind, "computer": pc, "title": title, "origin": "spawn",
		"state": state, "lastReply": lr, "updatedAt": time.Now().Add(-time.Duration(mins) * time.Minute).UnixMilli(), "archived": false, "open": open}
}

// leadE2ELead is a lead at work: four threads (one needs the person), one
// archived.
func leadE2ELead(ref, title string, open map[string]any, notesOpen map[string]any) map[string]any {
	flaky := leadE2EKid("herdr:ab12/w1:p4", "claude", "Fix the flaky upload test", "needs_you", 3, "Mac mini",
		"It passes alone but fails in the full suite: two tests share the clock. Should I serialise the upload tests, or mock the clock?",
		map[string]any{"pane": "w1:p4", "computer": map[string]any{"id": "ab12", "label": "Mac mini"}})
	flaky["ask"] = map[string]any{"id": "q1", "source": "question", "title": "", "detail": "", "code": "", "questions": []map[string]any{{
		"header": "Tests", "question": "Should I serialise the upload tests, or mock the clock?", "multi": false, "custom": true,
		"options": []map[string]any{{"label": "Mock the clock (Recommended)", "description": "Each test gets its own time."},
			{"label": "Serialise them", "description": "Slower by about 40 seconds."}}}}}
	return map[string]any{
		"ref": ref,
		"lead": map[string]any{"ref": ref, "title": title, "active": true, "createdAt": time.Now().Add(-time.Hour).UnixMilli(), "open": open,
			"goal": "Ship 1.2 this week: release notes from the merged PRs, the flaky upload test fixed, dependencies bumped, fresh screenshots for the changelog."},
		"children": []map[string]any{
			leadE2EKid("alma:notes", "alma", "Release notes", "working", 1, "",
				"Drafting the highlights from the merged PRs — 14 of 22 summarised so far, grouping the fixes by area.", notesOpen),
			flaky,
			leadE2EKid("herdr:w1:p5", "codex", "Bump dependencies", "done", 12, "",
				"All 31 packages updated; go test ./... and pnpm test pass. Two majors held back: react-router 8 and vite 9.", map[string]any{"pane": "w1:p5"}),
			leadE2EKid("herdr:w1:p6", "pi", "Changelog screenshots", "starting", 0, "", "", map[string]any{"pane": "w1:p6"}),
			leadE2EKid("herdr:w1:p7", "claude", "Check the migration", "done", 50, "", "The 0.9 → 1.2 migration runs clean on the three sample databases.", map[string]any{"pane": "w1:p7"}),
		},
		"ledBy": nil, "handoffFrom": nil, "handoffTo": []any{},
	}
}

func newLeadE2E() *leadE2E {
	return &leadE2E{links: map[string]map[string]any{}, archived: map[string]bool{"herdr:w1:p7": true}}
}

// kid is a lead's thread; s.mu held.
func (s *leadE2E) kid(ref string) map[string]any {
	for _, l := range s.links {
		if kids, ok := l["children"].([]map[string]any); ok {
			for _, ch := range kids {
				if ch["ref"] == ref {
					return ch
				}
			}
		}
	}
	return nil
}

func (s *leadE2E) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		if r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch r.URL.Path {
		case "/api/lead/links":
			ref := r.URL.Query().Get("ref")
			l := s.links[ref]
			if l == nil {
				write(map[string]any{"etag": "none", "ref": ref, "lead": nil, "children": []any{}, "ledBy": nil, "handoffFrom": nil, "handoffTo": []any{}})
				return
			}
			out := map[string]any{}
			for k, v := range l {
				out[k] = v
			}
			if kids, ok := l["children"].([]map[string]any); ok {
				var cs []map[string]any
				for _, ch := range kids {
					c := map[string]any{}
					for k, v := range ch {
						c[k] = v
					}
					c["archived"] = s.archived[ch["ref"].(string)]
					cs = append(cs, c)
				}
				out["children"] = cs
			}
			out["etag"] = "e"
			write(out)
		case "/api/lead/all":
			var leads []map[string]any
			for ref, l := range s.links {
				li, _ := l["lead"].(map[string]any)
				if li == nil {
					continue
				}
				leads = append(leads, map[string]any{"ref": ref, "title": li["title"], "goal": li["goal"], "active": true, "open": li["open"],
					"counts": map[string]any{"total": 4, "working": 2, "needs_you": 1, "done": 1}})
			}
			write(map[string]any{"leads": leads})
		case "/api/lead/targets":
			write(map[string]any{
				"agents": []map[string]any{
					{"id": "alma", "label": "Alma", "installed": true}, {"id": "claude", "label": "Claude Code", "installed": true},
					{"id": "codex", "label": "Codex", "installed": true}, {"id": "pi", "label": "pi", "installed": true},
					{"id": "agy", "label": "agy", "installed": false},
				},
				"computers": []map[string]any{{"id": "ab12", "label": "Mac mini", "state": "online"}, {"id": "cd34", "label": "Studio", "state": "online"}},
				"cwd":       "/Users/me/src/alma", "projectId": nil, "defaultAgent": "claude",
			})
		case "/api/lead/detail":
			ch := s.kid(r.URL.Query().Get("child"))
			var pr any
			if ch["state"] == "needs_you" {
				pr = map[string]any{"number": 213, "url": "https://github.com/acme/app/pull/213", "title": "Give each upload test its own clock", "state": "OPEN",
					"draft": false, "branch": "fix/upload-clock", "base": "main", "checks": "failure", "mergeable": "MERGEABLE", "review": nil}
			}
			write(map[string]any{"child": ch, "says": ch["lastReply"], "pr": pr})
		case "/api/lead/answer":
			s.answers = append(s.answers, body)
			ch := s.kid(body["child"].(string))
			delete(ch, "ask")
			ch["state"] = "working"
			write(ch)
		case "/api/lead/archive":
			s.archived[body["child"].(string)] = body["archived"] == true
			write(map[string]any{"ref": body["child"], "archived": body["archived"]})
		case "/api/lead/handoff":
			s.handoffs = append(s.handoffs, body)
			write(map[string]any{"target": map[string]any{"ref": "herdr:w1:p9", "agent": "claude", "kind": "herdr", "computer": nil, "title": "Polish", "at": 1,
				"open": map[string]any{"pane": "w1:p9"}}, "child": nil})
		default:
			w.WriteHeader(http.StatusNotFound)
			write(map[string]any{"error": "no lead route " + r.URL.Path})
		}
	}
}

// leadE2EHandoff opens Hand off… for ref, waits for its choices, folds
// Advanced open and fills the note.
func leadE2EHandoff(t *testing.T, a *App, wait func(string, func() bool), note string) {
	t.Helper()
	h := &a.leadHub().handoff
	wait("the Hand off dialog", func() bool { return h.open && h.targets != nil })
	h.advanced, h.note = true, note
}

// leadE2EClickAt clicks (right clicks) the first s where ok.
func leadE2EClickAt(t *testing.T, tt *ui.Tester, s string, ok func(ui.Rect) bool, right bool) {
	t.Helper()
	for _, r := range tt.FindAll(s) {
		if ok(r) {
			if right {
				tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
			} else {
				tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			}
			return
		}
	}
	t.Fatalf("%q not found where wanted; texts: %s", s, strings.Join(tt.Texts(), " | "))
}

// TestE2ELeadAlma: an Alma lead chat (strip, panel, the card menu, the
// archived fold, the sidebar mark), a thread it leads (Led by, Continued
// from / in), and Hand off… from the sidebar's menu.
func TestE2ELeadAlma(t *testing.T) {
	w := w8Setup(t) // skips without ALMA_E2E_URL
	x := w.sbE2E
	x.a.Close()
	leadID, _ := x.req("POST", "/api/threads", map[string]any{"title": "Ship 1.2", "model": "fake:fake-1", "workspaceId": x.ids["wsA"]})["id"].(string)
	notesID, _ := x.req("POST", "/api/threads", map[string]any{"title": "Release notes", "model": "fake:fake-1", "workspaceId": x.ids["wsA"]})["id"].(string)
	x.req("PUT", "/api/settings", map[string]any{"toolModel": map[string]any{"model": "fake:fake-1"}})

	ls := newLeadE2E()
	lref, nref := leadAlmaRef(leadID), leadAlmaRef(notesID)
	ls.links[lref] = leadE2ELead(lref, "Ship 1.2", map[string]any{"threadId": leadID}, map[string]any{"threadId": notesID})
	kids := ls.links[lref]["children"].([]map[string]any)
	kids[0]["ref"] = nref
	ls.links[nref] = map[string]any{
		"ref": nref, "lead": nil, "children": []any{},
		"ledBy": map[string]any{"ref": lref, "title": "Ship 1.2", "goal": "", "active": true, "createdAt": 1, "open": map[string]any{"threadId": leadID}},
		"handoffFrom": map[string]any{"ref": "herdr:w2:p3", "agent": "codex", "kind": "herdr", "computer": nil, "title": "Collect the merged PRs", "at": 1,
			"open": map[string]any{"pane": "w2:p3"}},
		"handoffTo": []map[string]any{{"ref": "herdr:ab12/w1:p8", "agent": "claude", "kind": "herdr", "computer": map[string]any{"id": "ab12", "label": "Mac mini"},
			"title": "Polish the release notes", "at": 2, "open": map[string]any{"pane": "w1:p8", "computer": map[string]any{"id": "ab12", "label": "Mac mini"}}}},
	}
	lead := ls.handler()
	u, _ := url.Parse(x.base)
	rp := httputil.NewSingleHostReverseProxy(u)
	rp.FlushInterval = -1
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/lead/") {
			lead(rw, r)
			return
		}
		rp.ServeHTTP(rw, r)
	}))
	t.Cleanup(srv.Close)
	x.p = &pump{ch: make(chan func(), 4096)}
	x.a = New()
	x.a.post = x.p.post
	x.tt = ui.NewTester(x.a.View, 1280, 820)
	x.tt.SetScale(2)
	x.a.Connect(srv.URL)
	t.Cleanup(x.a.Close)
	x.p.until(t, "connect + threads", 20*time.Second, x.tt, func() bool {
		return x.a.connected && x.a.threadsReady && x.a.settingsTree != nil
	})
	x.tt.SetFocused(true)
	x.wait(1500 * time.Millisecond)
	a, tt := x.a, x.tt
	until := func(what string, cond func() bool) {
		x.p.until(t, what, 15*time.Second, tt, cond)
		x.wait(600 * time.Millisecond)
	}

	x.setMode("simple", nil)
	x.w8Open(leadID)
	a.send("Ship 1.2 this week — split it up.")
	x.sbmoUntil("the reply", func() bool {
		ts := a.states[leadID]
		return !a.generating[leadID] && ts != nil && ts.data != nil && len(ts.data.Messages) >= 2
	})

	// Light only: every frame here repaints the whole window (and blurs it
	// under the dialog), and TestE2ELeadHerdr covers dark.
	for _, scheme := range []string{"light"} {
		tt.SetDark(scheme == "dark")
		x.w8Open(leadID)
		until("the strip", func() bool { return tt.HasText("4 threads · 2 working") && tt.HasText("1 needs you") })
		tt.Move(700, 300)
		x.wait(400 * time.Millisecond)
		x.shot("lead-alma-strip-" + scheme)

		if err := tt.Click("4 threads · 2 working"); err != nil {
			t.Fatal(err)
		}
		until("the panel", func() bool { return tt.HasText("Lead mode") && tt.HasText("Fix the flaky upload test") })
		if !tt.HasText("Archived (1)") {
			t.Fatalf("no archived fold; texts: %s", strings.Join(tt.Texts(), " | "))
		}
		x.shot("lead-alma-panel-" + scheme)

		// The archived fold, and a card's menu.
		if err := tt.Click("Archived (1)"); err != nil {
			t.Fatal(err)
		}
		until("the archived card", func() bool { return tt.HasText("Check the migration") })
		if err := tt.RightClick("Bump dependencies"); err != nil {
			t.Fatal(err)
		}
		until("the card menu", func() bool { return tt.HasText("Archive") && tt.HasText("Open") })
		x.shot("lead-alma-panel-menu-" + scheme)
		tt.Key(0, ui.KeyEscape)
		x.wait(400 * time.Millisecond)
		if err := tt.Click("Archived (1)"); err != nil { // fold it again for the next scheme
			t.Fatal(err)
		}
		x.wait(300 * time.Millisecond)

		// A card shows its thread in the panel; Open there goes to its
		// chat: the banners.
		leadE2EClickAt(t, tt, "Release notes", func(r ui.Rect) bool { return r.X > 900 }, false) // the card, not the sidebar row
		until("the detail", func() bool { return a.leadHub().refs[lref].det.d != nil && !tt.HasText("Bump dependencies") })
		if a.current != leadID {
			t.Errorf("a card left the lead's chat")
		}
		leadE2EClickAt(t, tt, "Open", func(r ui.Rect) bool { return r.X > 900 && r.Y < 60 }, false)
		until("the banners", func() bool {
			return a.current == notesID && tt.HasText("Led by Ship 1.2") && tt.HasText("Continued from Collect the merged PRs")
		})
		if a.leadHub().panelRef != "" {
			t.Errorf("the panel stayed open on another chat")
		}
		tt.Move(700, 300)
		x.wait(400 * time.Millisecond)
		x.shot("lead-alma-banners-" + scheme)

		// Hand off… from the sidebar's menu.
		leadE2EClickAt(t, tt, "Release notes", func(r ui.Rect) bool { return r.X < 266 }, true) // the sidebar row
		until("the menu", func() bool { return tt.HasText("More") })
		if err := tt.Click("More"); err != nil { // Hand off… and Lead mode sit in the menu's More
			t.Fatal(err)
		}
		until("More", func() bool { return tt.HasText("Hand off…") && tt.HasText("Lead mode") })
		x.shot("lead-alma-menu-" + scheme)
		if err := tt.Click("Hand off…"); err != nil {
			t.Fatal(err)
		}
		// The dialog's backdrop blurs the whole window each frame: wait
		// on the pump, then only as long as the entrance takes.
		leadE2EHandoff(t, a, func(what string, cond func() bool) { x.p.until(t, what, 15*time.Second, tt, cond) },
			"The highlights are drafted; tighten the wording and add the screenshots once they land.")
		x.wait(300 * time.Millisecond)
		if !tt.HasText("Claude Code") || !tt.HasText("Mac mini") || !tt.HasText("Folder") {
			t.Fatalf("handoff choices; texts: %s", strings.Join(tt.Texts(), " | "))
		}
		x.shot("lead-alma-handoff-" + scheme)
		tt.Key(0, ui.KeyEscape)
		x.wait(250 * time.Millisecond)
		if a.leadHub().handoff.open {
			t.Errorf("Esc left the dialog open")
		}
	}
	// The sidebar's mark on the lead chat comes from /all.
	if _, ok := a.leadSummary(lref); !ok {
		t.Errorf("no lead summary for the sidebar mark")
	}
}

// TestE2ELeadHerdr: a herdr chat that leads threads and was continued
// from an Alma chat: banners and strip, the panel with Lead mode (it is a
// chat on this computer), Hand off… and Lead mode in the sidebar's menu.
func TestE2ELeadHerdr(t *testing.T) {
	t.Setenv("ALMA_E2E_URL", "") // the fake herdr host only
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		t.Run(scheme, func(t *testing.T) {
			ls := newLeadE2E()
			l := leadE2ELead("herdr:p1", "Ship 1.2", map[string]any{"pane": "p1"}, map[string]any{"threadId": "t-notes"})
			l["handoffFrom"] = map[string]any{"ref": "alma:t-plan", "agent": "alma", "kind": "alma", "computer": nil, "title": "Plan the 1.2 release", "at": 1,
				"open": map[string]any{"threadId": "t-plan"}}
			ls.links["herdr:p1"] = l
			srv := httptest.NewServer(ls.handler())
			t.Cleanup(srv.Close)
			hdcE2EDock, hdcE2EBar, hdcE2ELead = true, true, true
			t.Cleanup(func() { hdcE2EDock, hdcE2EBar, hdcE2ELead = false, false, false })
			e := hdcE2ESetup(t, dark)
			e.a.client = api.NewClient(srv.URL)
			tt := e.tt
			tt.Frame()
			e.until(t, "the strip", func() bool {
				return tt.HasText("4 threads · 2 working") && tt.HasText("Continued from Plan the 1.2 release")
			})
			tt.Move(640, 5)
			e.idle(900 * time.Millisecond)
			shot(t, tt, "lead-herdr-strip-"+scheme)

			if err := tt.Click("4 threads · 2 working"); err != nil {
				t.Fatal(err)
			}
			e.until(t, "the panel", func() bool { return tt.HasText("Fix the flaky upload test") && tt.HasText("Archived (1)") })
			if !tt.HasText("Lead mode") {
				t.Errorf("no Lead mode on a herdr chat's panel")
			}
			// In lead mode: the composer asks for the goal.
			if !tt.HasText("Describe the goal — the lead splits it into threads") {
				t.Errorf("no lead placeholder in the herdr composer")
			}
			// A card hovered: its ⋯.
			if r, ok := tt.Find("Bump dependencies"); ok {
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
			}
			e.idle(500 * time.Millisecond)
			shot(t, tt, "lead-herdr-panel-"+scheme)

			// The thread that waits, answered in the panel; Esc goes back.
			leadE2EClickAt(t, tt, "Fix the flaky upload test", func(r ui.Rect) bool { return r.X > 800 }, false)
			e.until(t, "the question", func() bool { return tt.HasText("Serialise them") && tt.HasText("#213") })
			tt.Move(640, 5)
			e.idle(500 * time.Millisecond)
			shot(t, tt, "lead-herdr-detail-"+scheme)
			if err := tt.Click("Serialise them"); err != nil {
				t.Fatal(err)
			}
			e.until(t, "the answer", func() bool { ls.mu.Lock(); defer ls.mu.Unlock(); return len(ls.answers) == 1 })
			e.until(t, "the thread at work", func() bool { return !tt.HasText("Serialise them") })
			e.idle(500 * time.Millisecond)
			shot(t, tt, "lead-herdr-answered-"+scheme)
			tt.Key(0, ui.KeyEscape)
			e.until(t, "the list again", func() bool { return tt.HasText("Bump dependencies") })
			e.idle(300 * time.Millisecond)
			tt.Key(0, ui.KeyEscape)
			e.idle(500 * time.Millisecond)
			if e.a.leadHub().panelRef != "" {
				t.Errorf("Esc left the panel open")
			}

			// Hand off… from the conversation's menu in the sidebar.
			var row ui.Rect
			for _, r := range tt.FindAll("claude") {
				if r.X < 266 && r.Y > 60 {
					row = r
					break
				}
			}
			if row.W > 0 {
				tt.RightClickAt(row.X+row.W/2, row.Y+row.H/2)
				e.idle(500 * time.Millisecond)
				if tt.Click("More") == nil {
					e.idle(500 * time.Millisecond)
				}
			}
			if tt.HasText("Hand off…") {
				if !tt.HasText("Lead mode") {
					t.Errorf("no Lead mode in the herdr chat's menu")
				}
				shot(t, tt, "lead-herdr-menu-"+scheme)
				if err := tt.Click("Hand off…"); err != nil {
					t.Fatal(err)
				}
			} else {
				t.Logf("no Hand off… in the row's menu (row %v); opening the dialog directly. texts: %s", row, strings.Join(tt.Texts(), " | "))
				tt.Key(0, ui.KeyEscape)
				e.a.leadHandoffOpen("herdr:p1")
			}
			leadE2EHandoff(t, e.a, func(what string, cond func() bool) { e.until(t, what, cond) },
				"The tests are green except the upload one; ask before serialising them.")
			e.idle(500 * time.Millisecond)
			shot(t, tt, "lead-herdr-handoff-"+scheme)

			// Hand off: the body the contract asks for. The footer's button
			// is the lowest "Hand off" (the title is the other).
			var btn ui.Rect
			for _, r := range tt.FindAll("Hand off") {
				if r.Y > btn.Y {
					btn = r
				}
			}
			tt.ClickAt(btn.X+btn.W/2, btn.Y+btn.H/2)
			e.until(t, "the handoff", func() bool { ls.mu.Lock(); defer ls.mu.Unlock(); return len(ls.handoffs) > 0 })
			ls.mu.Lock()
			b := ls.handoffs[0]
			ls.mu.Unlock()
			to, _ := b["to"].(map[string]any)
			if b["from"] != "herdr:p1" || to["agent"] != "claude" || to["cwd"] != "/Users/me/src/alma" || !strings.HasPrefix(b["note"].(string), "The tests") {
				t.Errorf("handoff body %v", b)
			}
		})
	}
}
