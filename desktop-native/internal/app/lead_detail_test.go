package app

import (
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// leadDetailRig is a lead's panel over a server that answers
// /api/lead/{links,detail,answer} from one child row.
type leadDetailRig struct {
	t    *testing.T
	a    *App
	r    *leadRef
	tt   *ui.Tester
	post chan func()

	mu      sync.Mutex
	child   map[string]any
	says    any
	pr      any
	old     bool // no detail route
	refuse  int  // the status /answer fails with
	answers []map[string]any
}

const (
	leadDetailW = leadPanelW
	leadDetailH = 720
)

func leadDetailKid(title, agent, state, reply string, ask any) map[string]any {
	kid := map[string]any{"ref": "herdr:w1:p4", "n": 1, "agent": agent, "kind": "herdr", "computer": nil, "title": title, "origin": "spawn",
		"state": state, "lastReply": reply, "updatedAt": time.Now().Add(-3 * time.Minute).UnixMilli(), "archived": false, "open": map[string]any{"pane": "w1:p4"}}
	if ask != nil {
		kid["ask"] = ask
	}
	return kid
}

func newLeadDetailRig(t *testing.T, p *theme.Palette, dark bool, child map[string]any, says, pr any) *leadDetailRig {
	t.Helper()
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	g := &leadDetailRig{t: t, post: make(chan func(), 256), child: child, says: says, pr: pr}
	srv := httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(srv.Close)
	a := New()
	t.Cleanup(a.Close)
	a.client = api.NewClient(srv.URL)
	a.post = func(fn func()) { g.post <- fn }
	a.leadHub().setThreadSort(leadSortOldest)
	var kid api.LeadChild
	b, _ := json.Marshal(child)
	if err := json.Unmarshal(b, &kid); err != nil {
		t.Fatal(err)
	}
	other := "All 31 packages updated; the full suite passes."
	g.a = a
	g.r = &leadRef{ref: "alma:lead-1", links: &api.LeadLinks{Ref: "alma:lead-1",
		Lead: &api.LeadInfo{Ref: "alma:lead-1", Title: "Ship 1.2", Goal: "Ship 1.2 this week", Active: true},
		Children: []api.LeadChild{kid, {Ref: "alma:t9", N: 2, Agent: "alma", Kind: "alma", Title: "Bump dependencies", State: "done",
			LastReply: &other, UpdatedAt: time.Now().Add(-12 * time.Minute).UnixMilli(), Open: api.LeadOpen{ThreadID: "t9"}}}}}
	a.leadHub().refs[g.r.ref] = g.r
	g.tt = ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(p.Background).Children(func() { a.leadPanelBody(c, p, g.r) })
	}, leadDetailW, leadDetailH)
	g.tt.SetScale(2)
	g.tt.SetDark(dark)
	g.tt.SetFocused(true)
	g.frames(3)
	return g
}

func (g *leadDetailRig) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	write := func(status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case r.URL.Path == "/api/lead/detail" && !g.old:
		write(200, map[string]any{"child": g.child, "says": g.says, "pr": g.pr})
	case r.URL.Path == "/api/lead/answer" && !g.old:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.answers = append(g.answers, body)
		if g.refuse != 0 {
			write(g.refuse, map[string]any{"error": "The thread asks something else now"})
			return
		}
		next := map[string]any{}
		for k, v := range g.child {
			next[k] = v
		}
		delete(next, "ask")
		next["state"] = "working"
		g.child = next
		write(200, next)
	case r.URL.Path == "/api/threads/t1":
		write(200, map[string]any{"id": "t1", "title": "Fix the flaky upload test", "messages": []any{}})
	default:
		write(404, map[string]any{"error": "Route not found"})
	}
}

// frames runs what the server's answers posted, and n frames.
func (g *leadDetailRig) frames(n int) {
	for range n {
		for more := true; more; {
			select {
			case fn := <-g.post:
				fn()
			default:
				more = false
			}
		}
		g.tt.Advance(16 * time.Millisecond)
		g.tt.Frame()
	}
}

func (g *leadDetailRig) until(what string, cond func() bool) {
	g.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
		g.frames(1)
		if cond() {
			return
		}
	}
	g.t.Fatalf("no %s; texts: %s", what, strings.Join(g.tt.Texts(), " | "))
}

func (g *leadDetailRig) click(s string) {
	g.t.Helper()
	if err := g.tt.Click(s); err != nil {
		g.t.Fatalf("%v; texts: %s", err, strings.Join(g.tt.Texts(), " | "))
	}
	g.frames(1)
}

// open clicks the first thread's card and waits for its detail.
func (g *leadDetailRig) open() {
	g.t.Helper()
	g.click(g.child["title"].(string))
	g.until("detail", func() bool { return g.r.det.d != nil })
	g.frames(20) // the page is in
}

func (g *leadDetailRig) sent() []map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.answers)
}

func (g *leadDetailRig) shot(name string) {
	dir := os.Getenv("ALMA_LEAD_SHOT_DIR")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		g.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, g.tt.Image()); err != nil {
		g.t.Fatal(err)
	}
}

func leadAskQ(q string, multi, custom bool, opts ...map[string]any) map[string]any {
	return map[string]any{"header": "", "question": q, "multi": multi, "custom": custom, "options": opts}
}

func leadAskOpt(label, desc, kind string) map[string]any {
	o := map[string]any{"label": label, "description": desc}
	if kind != "" {
		o["kind"] = kind
	}
	return o
}

func leadAskFixture(source, title, detail, code string, qs ...map[string]any) map[string]any {
	return map[string]any{"id": "ask-" + source, "source": source, "title": title, "detail": detail, "code": code, "questions": qs}
}

var (
	leadAskFlaky = leadAskFixture("question", "", "", "", leadAskQ("Two upload tests share the clock and fail together. How should I fix them?", false, true,
		leadAskOpt("Mock the clock (Recommended)", "Each test gets its own time; the suite stays parallel.", ""),
		leadAskOpt("Run them one after another", "Slower by about 40 seconds.", "")))
	leadAskPush = leadAskFixture("approval", "Bash", "Push the fix to the branch of PR #213", "git push origin fix/upload-clock", leadAskQ("", false, false,
		leadAskOpt("Allow", "", "allow_once"), leadAskOpt("Allow in This Chat", "", "allow_always"), leadAskOpt("Deny", "", "deny")))
	leadAskMany = leadAskFixture("question", "", "", "", leadAskQ("Which platforms ship first?", true, false,
		leadAskOpt("macOS", "", ""), leadAskOpt("Windows", "", ""), leadAskOpt("Linux", "", "")),
		leadAskQ("When does it go out?", false, true, leadAskOpt("Today", "", ""), leadAskOpt("Monday", "After the weekend's checks.", "")))
	leadAskPlan = leadAskFixture("screen", "Would you like to proceed?", "", "", leadAskQ("", false, false,
		leadAskOpt("Yes, and auto-accept edits", "", ""), leadAskOpt("Yes, and manually approve edits", "", ""), leadAskOpt("Tell Claude what to change", "", "text")))
	leadDetailPR = map[string]any{"number": 213, "url": "https://github.com/acme/app/pull/213", "title": "Give each upload test its own clock", "state": "OPEN",
		"draft": false, "branch": "fix/upload-clock", "base": "main", "checks": "failure", "mergeable": "MERGEABLE"}
)

const leadDetailSays = "It passes alone but fails in the full suite.\n\n- `upload_test.go` and `retry_test.go` share one fake clock\n- the second test moves it while the first still waits\n\nBoth ways work; **mocking** keeps the suite fast."

// A card opens its thread in the panel: what it asks, answered there with
// one click; its PR; what it said. Back shows the list again.
func TestLeadDetailAnswersInPlace(t *testing.T) {
	i18n.SetLanguage("en")
	g := newLeadDetailRig(t, canvasPalette(theme.Light()), false,
		leadDetailKid("Fix the flaky upload test", "claude", "needs_you", "It passes alone but fails in the full suite.", leadAskFlaky), leadDetailSays, leadDetailPR)
	if !g.tt.HasText("Two upload tests share the clock and fail together. How should I fix them?") {
		t.Fatalf("the card does not show what it asks; texts: %s", strings.Join(g.tt.Texts(), " | "))
	}
	g.open()
	for _, s := range []string{"Mock the clock", "Recommended", "Run them one after another", "Slower by about 40 seconds.", "Give each upload test its own clock"} {
		if !g.tt.HasText(s) {
			t.Errorf("no %q; texts: %s", s, strings.Join(g.tt.Texts(), " | "))
		}
	}
	if g.tt.HasText("Bump dependencies") || g.tt.HasText("Submit") {
		t.Errorf("the list or a Submit shows with one question; texts: %s", strings.Join(g.tt.Texts(), " | "))
	}
	g.click("Run them one after another")
	g.until("answer", func() bool { return len(g.sent()) == 1 && g.r.det.busy == 0 })
	want := map[string]any{"lead": "alma:lead-1", "child": "herdr:w1:p4", "ask": "ask-question", "answers": []any{map[string]any{"selected": []any{2.0}}}}
	if got := g.sent()[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	g.frames(3)
	if g.tt.HasText("Mock the clock") || g.r.links.Children[0].State != "working" || g.r.links.Children[0].Ask != nil {
		t.Fatalf("the question is still there; row %+v", g.r.links.Children[0])
	}
	g.click("Back")
	g.frames(20)
	if !g.tt.HasText("Bump dependencies") || g.r.det.ref != "" {
		t.Fatalf("Back did not show the list; texts: %s", strings.Join(g.tt.Texts(), " | "))
	}
}

// Words of one's own: written, then Enter sends them alone.
func TestLeadDetailOwnWords(t *testing.T) {
	i18n.SetLanguage("en")
	for _, tc := range []struct {
		name string
		ask  map[string]any
	}{{"question", leadAskFlaky}, {"screen", leadAskPlan}} {
		t.Run(tc.name, func(t *testing.T) {
			g := newLeadDetailRig(t, canvasPalette(theme.Light()), false, leadDetailKid("Fix the flaky upload test", "claude", "needs_you", "", tc.ask), nil, nil)
			g.open()
			g.click("Type something")
			g.tt.Type("Split the file in two")
			g.frames(2)
			if !g.tt.HasText("Submit") {
				t.Fatalf("no Submit beside written words; texts: %s", strings.Join(g.tt.Texts(), " | "))
			}
			g.tt.Key(0, ui.KeyEnter)
			g.until("answer", func() bool { return len(g.sent()) == 1 })
			want := []any{map[string]any{"selected": []any{}, "text": "Split the file in two"}}
			if got := g.sent()[0]["answers"]; !reflect.DeepEqual(got, want) {
				t.Fatalf("sent %v, want %v", got, want)
			}
		})
	}
}

// Several questions wait for one Submit, which waits for every answer.
func TestLeadDetailSeveralQuestions(t *testing.T) {
	i18n.SetLanguage("en")
	g := newLeadDetailRig(t, canvasPalette(theme.Light()), false, leadDetailKid("Plan the release", "alma", "needs_you", "", leadAskMany), nil, nil)
	g.open()
	g.click("macOS")
	g.click("Linux")
	g.click("Submit") // the second question has no answer yet
	g.frames(5)
	if n := len(g.sent()); n != 0 {
		t.Fatalf("%d answers sent with a question open", n)
	}
	g.click("Today")
	g.click("Monday")
	g.click("Submit")
	g.until("answer", func() bool { return len(g.sent()) == 1 })
	want := []any{map[string]any{"selected": []any{1.0, 3.0}}, map[string]any{"selected": []any{2.0}}}
	if got := g.sent()[0]["answers"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

// An approval has the chat's own buttons; one that changed meanwhile says
// so and stays open.
func TestLeadDetailApproval(t *testing.T) {
	i18n.SetLanguage("en")
	g := newLeadDetailRig(t, canvasPalette(theme.Light()), false, leadDetailKid("Fix the flaky upload test", "alma", "needs_you", "", leadAskPush), nil, nil)
	g.refuse = http.StatusConflict
	g.open()
	if !g.tt.HasText("git push origin fix/upload-clock") {
		t.Fatalf("no command; texts: %s", strings.Join(g.tt.Texts(), " | "))
	}
	g.click("Deny")
	g.until("refusal", func() bool { return len(g.a.toasts) == 1 })
	if got := g.a.toasts[0].title; got != "The question has changed. Nothing was sent." {
		t.Errorf("said %q", got)
	}
	if !g.tt.HasText("Deny") {
		t.Errorf("the request left with nothing sent")
	}
	g.mu.Lock()
	g.refuse = 0
	g.mu.Unlock()
	g.click("Allow")
	g.until("answer", func() bool { return len(g.sent()) == 2 && g.r.det.busy == 0 })
	for i, want := range []float64{3, 1} {
		if got := g.sent()[i]["answers"]; !reflect.DeepEqual(got, []any{map[string]any{"selected": []any{want}}}) {
			t.Errorf("answer %d sent %v, want option %v", i, got, want)
		}
	}
}

// An Alma from before the detail opens the chat, as cards did.
func TestLeadDetailOlderServer(t *testing.T) {
	i18n.SetLanguage("en")
	g := newLeadDetailRig(t, canvasPalette(theme.Light()), false, leadDetailKid("Fix the flaky upload test", "alma", "needs_you", "", nil), nil, nil)
	g.old = true
	g.r.links.Children[0].Open = api.LeadOpen{ThreadID: "t1"}
	g.r.links.Children[1].Open = api.LeadOpen{ThreadID: "t1"}
	g.click("Fix the flaky upload test")
	g.until("the chat", func() bool { return g.a.current == "t1" })
	if g.r.det.ref != "" || g.a.leadHub().noDetail != g.a.client {
		t.Errorf("the detail stayed open (%q)", g.r.det.ref)
	}
	g.a.current = ""
	g.a.leadDetailOpen(g.r, g.r.links.Children[1])
	if g.a.current != "t1" || g.r.det.ref != "" {
		t.Errorf("the next card asked for a detail again")
	}
}

// Pictures of each kind of ask, light and dark (ALMA_LEAD_SHOT_DIR).
// The card has the pull request's number and why the thread waits; opened,
// the pull request's row does.
func TestLeadPullOnTheCard(t *testing.T) {
	i18n.SetLanguage("en")
	kid := leadPullKid("Fix the flaky upload test", 1, "done", "ci_failed", 213, "failure")
	g := newLeadDetailRig(t, canvasPalette(theme.Light()), false, kid, leadDetailSays, kid["pr"])
	g.frames(4)
	for _, s := range []string{"Needs you", "#213", "CI still fails"} {
		if !g.tt.HasText(s) {
			t.Errorf("the card lacks %q: %v", s, g.tt.Texts())
		}
	}
	g.open()
	n := 0
	for _, s := range g.tt.Texts() {
		if s == "#213" {
			n++
		}
	}
	if n != 1 || !g.tt.HasText("CI still fails") {
		t.Errorf("#213 is there %d times: %v", n, g.tt.Texts())
	}
}

func leadPullKid(title string, n int, state, phase string, pr int, checks string) map[string]any {
	kid := leadDetailKid(title, "claude", state, "It passes alone but fails in the full suite.", nil)
	kid["n"], kid["ref"] = n, "herdr:w1:p"+itoa(n)
	if phase != "" {
		kid["phase"] = phase
	}
	if pr > 0 {
		st := "OPEN"
		if phase == "settled" {
			st = "MERGED"
		}
		kid["pr"] = map[string]any{"number": pr, "url": "https://github.com/acme/app/pull/" + itoa(pr), "title": title, "state": st, "draft": false,
			"branch": "b", "base": "main", "checks": checks, "mergeable": "MERGEABLE", "review": nil}
	}
	return kid
}

// TestLeadPullShots draws a list with every place a thread's work can stand.
func TestLeadPullShots(t *testing.T) {
	if os.Getenv("ALMA_LEAD_SHOT_DIR") == "" {
		t.Skip("ALMA_LEAD_SHOT_DIR is not set")
	}
	defer i18n.SetLanguage("en")
	for _, sc := range []struct {
		name, lang string
		pal        *theme.Palette
		dark       bool
	}{{"light", "en", canvasPalette(theme.Light()), false}, {"dark", "zh", canvasPalette(theme.Dark()), true}} {
		t.Run(sc.name, func(t *testing.T) {
			i18n.SetLanguage(sc.lang)
			first := leadPullKid("Fix the flaky upload test", 1, "done", "ci_failed", 213, "failure")
			g := newLeadDetailRig(t, sc.pal, sc.dark, first, leadDetailSays, first["pr"])
			kids := []map[string]any{first,
				leadPullKid("Release notes", 2, "working", "", 219, "pending"),
				leadPullKid("Upload progress bar", 3, "done", "review", 214, "success"),
				leadPullKid("Dark mode for the docs", 4, "idle", "review", 215, "pending"),
				leadPullKid("Changelog screenshots", 5, "done", "", 0, ""),
				leadPullKid("Bump dependencies", 6, "done", "merging", 216, "success"),
				leadPullKid("Drop the old importer", 7, "done", "settled", 209, "success"),
			}
			b, _ := json.Marshal(kids)
			var out []api.LeadChild
			if err := json.Unmarshal(b, &out); err != nil {
				t.Fatal(err)
			}
			g.r.links.Children = out
			g.a.leadHub().setThreadSort(leadSortRunning)
			g.frames(20)
			g.shot("pull-list-" + sc.name)
			g.open()
			g.shot("pull-detail-" + sc.name)
		})
	}
}

func TestLeadDetailShots(t *testing.T) {
	if os.Getenv("ALMA_LEAD_SHOT_DIR") == "" {
		t.Skip("ALMA_LEAD_SHOT_DIR is not set")
	}
	defer i18n.SetLanguage("en")
	for _, sc := range []struct {
		name string
		pal  *theme.Palette
		dark bool
	}{{"light", canvasPalette(theme.Light()), false}, {"dark", canvasPalette(theme.Dark()), true}} {
		for _, tc := range []struct {
			name, lang, agent, state string
			ask                      any
			says, pr                 any
		}{
			{"question", "en", "claude", "needs_you", leadAskFlaky, leadDetailSays, leadDetailPR},
			{"approval", "zh", "alma", "needs_you", leadAskPush, leadDetailSays, leadDetailPR},
			{"several", "en", "alma", "needs_you", leadAskMany, nil, nil},
			{"screen", "zh", "claude", "needs_you", leadAskPlan, leadDetailSays, nil},
			{"working", "en", "codex", "working", nil, leadDetailSays, leadDetailPR},
			{"unread", "en", "pi", "needs_you", nil, "Press a key in the terminal to go on.", nil},
		} {
			t.Run(sc.name+"/"+tc.name, func(t *testing.T) {
				i18n.SetLanguage(tc.lang)
				g := newLeadDetailRig(t, sc.pal, sc.dark, leadDetailKid("Fix the flaky upload test", tc.agent, tc.state, "It passes alone but fails in the full suite.", tc.ask), tc.says, tc.pr)
				g.frames(20)
				if tc.name == "question" || tc.name == "approval" {
					g.shot("list-" + tc.name + "-" + sc.name)
				}
				g.open()
				if tc.name == "several" {
					g.click("macOS")
					g.click("Monday")
					g.frames(20)
				}
				g.shot("detail-" + tc.name + "-" + sc.name)
			})
		}
	}
}
