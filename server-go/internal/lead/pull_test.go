package lead

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const pr12 = "https://github.com/acme/app/pull/12"

// pullFake is askFake whose threads open pull requests.
type pullFake struct {
	*askFake
	pmu      sync.Mutex
	pulls    map[string]*Pull
	down     bool
	landed   map[string]bool
	off      bool
	looks    []string
	says     map[string]string // by pane
	changed  int
	landings int
}

func (f *pullFake) Pull(_ context.Context, url string, _ int64) (*Pull, bool) {
	f.pmu.Lock()
	defer f.pmu.Unlock()
	f.looks = append(f.looks, url)
	if f.down {
		return nil, false
	}
	p := f.pulls[url]
	if p == nil {
		return nil, true
	}
	q := *p
	q.PR = jsonx.NewObject()
	q.PR.Set("number", q.Number)
	q.PR.Set("url", q.URL)
	q.PR.Set("state", q.State)
	q.PR.Set("checks", q.Checks)
	return &q, true
}

func (f *pullFake) CommitsLanded(_ context.Context, _ *Ref, shas []string, _ int64) bool {
	f.pmu.Lock()
	defer f.pmu.Unlock()
	f.landings++
	for _, x := range shas {
		if !f.landed[x] {
			return false
		}
	}
	return len(shas) > 0
}

func (f *pullFake) FixCI(context.Context) bool { return !f.off }

func (f *pullFake) HerdrMessages(_ context.Context, pane string, _ int) ([]Message, error) {
	f.pmu.Lock()
	defer f.pmu.Unlock()
	return []Message{{Role: "user", Text: "Fix it. See https://github.com/acme/app/pull/1"}, {Role: "assistant", Text: f.says[pane]}}, nil
}

func (f *pullFake) Herdr() Herdr { return pullHerdr{fakeHerdr{f.fake}, f} }

type pullHerdr struct {
	fakeHerdr
	p *pullFake
}

func (h pullHerdr) LastReply(_ context.Context, pane string) (*string, error) {
	h.p.pmu.Lock()
	defer h.p.pmu.Unlock()
	return strp(h.p.says[pane]), nil
}

func (f *pullFake) Changed([]string) {
	f.pmu.Lock()
	defer f.pmu.Unlock()
	f.changed++
}

func (f *pullFake) setPull(p *Pull) {
	f.pmu.Lock()
	defer f.pmu.Unlock()
	f.pulls[p.URL] = p
}

type pullRig struct {
	*rig
	f *pullFake
	t *testing.T
}

func newPullRig(t *testing.T) *pullRig {
	r := &pullRig{rig: newRig(t), t: t}
	r.now.Store(100 * 24 * 60 * 60_000)
	r.f = &pullFake{askFake: &askFake{fake: r.rig.f, asks: map[string]*Ask{}, next: map[string]*Ask{}}, pulls: map[string]*Pull{}, landed: map[string]bool{}, says: map[string]string{}}
	r.reopen()
	must(r.svc.StartLead(r.ctx, obj(t, `{"ref":"alma:lead1"}`)))
	return r
}

func (r *pullRig) reopen() {
	r.svc.Stop()
	r.svc = r.open(Options{Host: r.f})
	r.t.Cleanup(r.svc.Stop)
}

// spawn is a coding agent's pane, at work.
func (r *pullRig) spawn(title string) string {
	c := must(r.svc.Spawn(r.ctx, obj(r.t, `{"lead":"alma:lead1","agent":"claude","title":"`+title+`","brief":"Fix the login."}`)))
	pane := strings.TrimPrefix(str(at(c, "ref")), "herdr:")
	r.state(pane, "working")
	r.sweep(time.Second)
	return pane
}

func (r *pullRig) state(pane, status string) {
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	for i := range r.f.panes {
		if r.f.panes[i].ID == pane {
			r.f.panes[i].AgentStatus = status
		}
	}
}

// sweep lets d pass and runs one with its looks.
func (r *pullRig) sweep(d time.Duration) {
	r.now.Add(d.Milliseconds())
	r.svc.Sweep(r.ctx)
	r.svc.pullsWG.Wait()
}

// stops is a pane that worked and stopped with words, seen by the lead.
func (r *pullRig) stops(pane, says string) {
	r.f.pmu.Lock()
	r.f.says[pane] = says
	r.f.pmu.Unlock()
	r.state(pane, "working")
	r.sweep(5 * time.Minute)
	r.state(pane, "done")
	r.sweep(5 * time.Second)
	r.sweep(10 * time.Second)
}

func (r *pullRig) row(n int) *jsonx.Object {
	r.t.Helper()
	l := must(r.svc.Links(r.ctx, obj(r.t, `{"ref":"alma:lead1"}`)))
	for _, x := range l.Val("children").([]any) {
		if o := x.(*jsonx.Object); num(o.Val("n")) == float64(n) || o.Val("n") == n {
			return o
		}
	}
	r.t.Fatalf("no #%d in %s", n, js(l))
	return nil
}

func (r *pullRig) phase(n int, want string) {
	r.t.Helper()
	if got := str(r.row(n).Val("phase")); got != want {
		r.t.Fatalf("#%d phase %q, want %q: %s", n, got, want, js(r.row(n)))
	}
}

// fixes is the messages sent to pane about CI.
func (r *pullRig) fixes(pane string) (out []string) {
	for _, b := range r.f.starts() {
		if str(b.Val("pane")) == pane && strings.Contains(str(b.Val("text")), "CI checks are failing") {
			out = append(out, str(b.Val("text")))
		}
	}
	return out
}

func (r *pullRig) open12(checks string) *Pull {
	now := r.now.Load()
	p := &Pull{Number: 12, URL: pr12, Title: "Login", State: "OPEN", Checks: checks, ChecksOver: checks != "pending", Head: "aaa", Created: now}
	if checks == "failure" {
		p.FailedAt, p.Failed = now, []string{"unit"}
	}
	return p
}

func TestPullsSaid(t *testing.T) {
	folder := obj(t, `{"url":"https://git.acme.dev/acme/app/pull/7"}`)
	for _, c := range []struct {
		name   string
		msgs   []string
		folder *jsonx.Object
		want   []string
	}{
		{"none", []string{"Done, see #7."}, nil, nil},
		{"latest first", []string{"Opened https://github.com/a/b/pull/1", "And https://github.com/a/b/pull/2 (after https://github.com/a/b/pull/1/files)."}, nil,
			[]string{"https://github.com/a/b/pull/1", "https://github.com/a/b/pull/2"}},
		{"a host gh doesn't know", []string{"https://evil.example/a/b/pull/1"}, nil, nil},
		{"the folder's host", []string{"https://git.acme.dev/acme/app/pull/9"}, folder, []string{"https://git.acme.dev/acme/app/pull/9"}},
		{"by its number", []string{"Opened #7"}, folder, []string{"https://git.acme.dev/acme/app/pull/7"}},
		{"another number", []string{"Opened #71"}, folder, nil},
		{"a bracketed link", []string{"[#3](https://www.github.com/a/b/pull/3)"}, nil, []string{"https://github.com/a/b/pull/3"}},
	} {
		if got := pullsSaid(c.msgs, c.folder); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if got := shasSaid("Commit 9e1231c65e and 9e1231c65e; run 1234567, face, defaced, deadbee."); !reflect.DeepEqual(got, []string{"9e1231c65e"}) {
		t.Errorf("shas %v", got)
	}
}

func TestFixStep(t *testing.T) {
	const now, h = int64(1_000 * 60 * 60_000), int64(60 * 60_000)
	red := func(f func(*Pull)) *Pull {
		p := &Pull{State: "OPEN", Checks: "failure", ChecksOver: true, Head: "a", FailedAt: now - h}
		if f != nil {
			f(p)
		}
		return p
	}
	sent := pullRec{Tries: 1, Head: "a", SentAt: now - h/2}
	for _, c := range []struct {
		name    string
		r       pullRec
		p       *Pull
		stopped int64
		want    fixAct
	}{
		{"the first failure", pullRec{}, red(nil), 0, fixSend},
		{"a draft's too", pullRec{}, red(func(p *Pull) { p.Draft = true }), 0, fixSend},
		{"others still run", pullRec{}, red(func(p *Pull) { p.ChecksOver, p.FailedAt = false, now-60_000 }), 0, fixNone},
		{"one hangs", pullRec{}, red(func(p *Pull) { p.ChecksOver = false }), 0, fixSend},
		{"an old failure", pullRec{}, red(func(p *Pull) { p.FailedAt = now - 25*h }), 0, fixNone},
		{"merged", pullRec{}, red(func(p *Pull) { p.State = "MERGED" }), 0, fixNone},
		{"green", pullRec{}, red(func(p *Pull) { p.Checks = "success" }), 0, fixNone},
		{"green again", sent, red(func(p *Pull) { p.Checks = "success" }), 0, fixReset},
		{"nothing ran since, yet", sent, red(nil), 10_000, fixNone},
		{"nothing ran since", sent, red(nil), 60_000, fixGiveUp},
		{"a new commit fails", sent, red(func(p *Pull) { p.Head = "b" }), 0, fixSend},
		{"a new run fails", sent, red(func(p *Pull) { p.FailedAt = now - h/4 }), 0, fixSend},
		{"for the last time", pullRec{Tries: 3, Head: "a", SentAt: now - h}, red(func(p *Pull) { p.Head = "b" }), 0, fixGiveUp},
		{"it was given up", pullRec{Tries: 3, GaveUp: true}, red(nil), 60_000, fixNone},
		{"an earlier turn's", pullRec{Past: true}, red(nil), 0, fixNone},
	} {
		if got := fixStep(&c.r, c.p, now, c.stopped); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestAPullRequestIsFollowed(t *testing.T) {
	r := newPullRig(t)
	pane := r.spawn("Login")
	r.f.setPull(r.open12("pending"))
	r.stops(pane, "Opened "+pr12+". Checked: 4 passed.")
	r.phase(1, "review")
	expectAt(t, r.row(1), map[string]any{"state": "done", "pr.number": float64(12), "pr.checks": "pending"})
	expectAt(t, r.svc.All(r.ctx), map[string]any{"leads.0.childItems.0.phase": "review"})
	ts := r.f.turns()
	if len(ts) != 1 || !strings.Contains(ts[0].text, "PR #12 open, CI running ("+pr12+").") {
		t.Fatalf("told %+v", ts)
	}
	if c, _ := r.svc.ContextFor("lead1"); !strings.Contains(c, ", done, PR #12 open, CI running") || !strings.Contains(c, "Alma follows the pull requests") {
		t.Fatalf("context:\n%s", c)
	}
	// GitHub merges it once it can.
	p := r.open12("pending")
	p.AutoMerge = true
	r.f.setPull(p)
	r.sweep(time.Minute)
	r.phase(1, "merging")
	// Merged: settled, without a word to the lead, and not looked at again.
	p = r.open12("success")
	p.State = "MERGED"
	r.f.setPull(p)
	r.sweep(time.Minute)
	r.phase(1, "settled")
	n := len(r.f.looks)
	r.sweep(time.Hour)
	if len(r.f.looks) != n || len(r.f.turns()) != 1 {
		t.Fatalf("looks %d → %d, turns %d", n, len(r.f.looks), len(r.f.turns()))
	}
	// It outlives a restart.
	r.reopen()
	r.phase(1, "settled")
	// What it does next is something else.
	r.stops(pane, "Changed the colours too.")
	r.phase(1, "")
	if len(r.fixes(pane)) != 0 {
		t.Fatal("sent back for nothing")
	}
}

func TestADraftHasNoPhase(t *testing.T) {
	r := newPullRig(t)
	pane := r.spawn("Login")
	p := r.open12("success")
	p.Draft = true
	r.f.setPull(p)
	r.stops(pane, "Opened "+pr12)
	r.phase(1, "")
	expectAt(t, r.row(1), map[string]any{"pr.number": float64(12)})
}

func TestSomebodyElsesPullRequest(t *testing.T) {
	r := newPullRig(t)
	// Older than the thread that reviews it.
	old := r.open12("failure")
	old.Created -= 60 * 60_000
	r.f.setPull(old)
	pane := r.spawn("Review")
	r.f.pr = obj(t, `{"number":12,"url":"`+pr12+`"}`)
	r.stops(pane, "Reviewed "+pr12+": two notes.")
	r.phase(1, "")
	if o := r.row(1); o.Val("pr") != nil || len(r.fixes(pane)) != 0 {
		t.Fatalf("taken for its own: %s", js(o))
	}
	// One thread opened it, another speaks of it: the first is the owner,
	r.f.pr = nil
	const pr13 = "https://github.com/acme/app/pull/13"
	b, c := r.spawn("Build"), r.spawn("Watch")
	p := r.open12("success")
	p.URL, p.Number = pr13, 13
	r.f.setPull(p)
	r.stops(b, "Opened "+pr13)
	r.stops(c, "Read "+pr13)
	r.phase(2, "review")
	r.phase(3, "")
	// unless the other's folder is on its branch.
	r.f.pr = obj(t, `{"number":13,"url":"`+pr13+`"}`)
	r.stops(c, "Pushed to #13")
	r.phase(2, "")
	r.phase(3, "review")
}

func TestATakenOverPullRequest(t *testing.T) {
	r := newPullRig(t)
	old := r.open12("pending")
	old.Created -= 60 * 60_000
	r.f.setPull(old)
	r.f.pr = obj(t, `{"number":12,"url":"`+pr12+`"}`)
	r.f.says["w1:p50"] = "Pushed to #12"
	r.f.mu.Lock()
	r.f.panes = append(r.f.panes, Pane{ID: "w1:p50", Agent: "claude", AgentStatus: "working", TurnTitle: "Login"})
	r.f.mu.Unlock()
	must(r.svc.Attach(r.ctx, obj(t, `{"lead":"alma:lead1","child":"herdr:w1:p50"}`)))
	r.stops("w1:p50", "Pushed to #12")
	r.phase(1, "review")
}

func TestCommitsSettleAThread(t *testing.T) {
	r := newPullRig(t)
	pane := r.spawn("Login")
	r.stops(pane, "Committed 9e1231c65e on fix/login.")
	r.phase(1, "")
	r.f.pmu.Lock()
	r.f.landed["9e1231c65e"] = true
	r.f.pmu.Unlock()
	r.sweep(time.Minute)
	r.phase(1, "settled")
	n := r.f.landings
	r.sweep(time.Hour)
	if r.f.landings != n {
		t.Fatal("looked again at what is settled")
	}
}

func TestFailingCIGoesBack(t *testing.T) {
	r := newPullRig(t)
	pane := r.spawn("Login")
	r.f.setPull(r.open12("pending"))
	r.stops(pane, "Opened "+pr12)
	red := r.open12("failure")
	r.f.setPull(red)
	r.sweep(time.Minute)
	r.sweep(5 * time.Second)
	got := r.fixes(pane)
	if len(got) != 1 || !strings.Contains(got[0], "PR #12 ("+pr12+")") || !strings.Contains(got[0], "gh run view") {
		t.Fatalf("sent %q", got)
	}
	expectAt(t, r.row(1), map[string]any{"state": "working"})
	r.phase(1, "")
	// Not twice while it works.
	r.state(pane, "working")
	r.sweep(time.Minute)
	if n := len(r.fixes(pane)); n != 1 {
		t.Fatalf("sent %d times", n)
	}
	// A commit that fails too goes back again; one that passes starts afresh.
	red = r.open12("failure")
	red.Head = "bbb"
	r.f.setPull(red)
	r.stops(pane, "Pushed a fix.")
	r.sweep(5 * time.Second)
	if n := len(r.fixes(pane)); n != 2 {
		t.Fatalf("sent %d times", n)
	}
	if ts := r.f.turns(); !strings.Contains(ts[len(ts)-1].text, "Pushed a fix.") {
		t.Fatalf("the lead wasn't told first: %+v", ts)
	}
	ok := r.open12("success")
	ok.Head = "ccc"
	r.f.setPull(ok)
	r.stops(pane, "Pushed another.")
	r.sweep(5 * time.Second)
	r.phase(1, "review")
	if c := r.svc.leads["alma:lead1"].Children[0].Pulls[0]; c.Tries != 0 {
		t.Fatalf("tries %d after it passed", c.Tries)
	}
}

func TestFailingCIIsGivenUp(t *testing.T) {
	r := newPullRig(t)
	pane := r.spawn("Login")
	r.f.setPull(r.open12("failure"))
	r.stops(pane, "Opened "+pr12)
	r.sweep(5 * time.Second)
	if n := len(r.fixes(pane)); n != 1 {
		t.Fatalf("sent %d times", n)
	}
	// It stops, and nothing ran since.
	r.stops(pane, "The runner is out of disk: not from this change.")
	turns := len(r.f.turns())
	r.phase(1, "review")
	r.sweep(time.Minute)
	r.sweep(5 * time.Second)
	r.phase(1, "ci_failed")
	expectAt(t, r.svc.All(r.ctx), map[string]any{"leads.0.counts.needs_you": 1, "leads.0.counts.done": 0})
	ts := r.f.turns()
	if len(ts) != turns+1 || !strings.Contains(ts[turns].text, "still fails, after it was sent back once") || !strings.Contains(ts[turns].text, "Failing: unit.") {
		t.Fatalf("told %+v", ts[turns:])
	}
	// Once, a restart included.
	r.reopen()
	r.sweep(time.Minute)
	r.sweep(time.Minute)
	if len(r.f.turns()) != turns+1 || len(r.fixes(pane)) != 1 {
		t.Fatalf("again: turns %d, fixes %d", len(r.f.turns())-turns, len(r.fixes(pane)))
	}
	// Sent on by the lead, it is no longer what the user must see to.
	must(r.svc.Send(r.ctx, obj(t, `{"lead":"alma:lead1","child":"#1","text":"Run it again"}`)))
	r.phase(1, "")
	if c := r.svc.leads["alma:lead1"].Children[0].Pulls[0]; c.GaveUp || c.Tries != 1 {
		t.Fatalf("after a send: %+v", c)
	}
}

func TestFailingCIStaysWhereItIs(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(r *pullRig, pane string)
	}{
		{"switched off", func(r *pullRig, _ string) { r.f.off = true }},
		{"not led", func(r *pullRig, _ string) { must(r.svc.StopLead(r.ctx, obj(r.t, `{"ref":"alma:lead1"}`))) }},
		{"gh is down", func(r *pullRig, _ string) { r.f.down = true }},
		{"archived", func(r *pullRig, _ string) {
			must(r.svc.Archive(r.ctx, obj(r.t, `{"lead":"alma:lead1","child":"#1"}`)))
		}},
		{"stopped by hand", func(r *pullRig, _ string) {
			r.svc.lock()
			r.svc.setLive("herdr:"+r.svc.leads["alma:lead1"].Children[0].Ref[6:], "stopped", nil, "")
			r.svc.mu.Unlock()
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newPullRig(t)
			pane := r.spawn("Login")
			r.f.setPull(r.open12("pending"))
			r.stops(pane, "Opened "+pr12)
			c.set(r, pane)
			r.f.setPull(r.open12("failure"))
			for range 4 {
				r.now.Add(30_000)
				r.svc.followPulls()
				r.svc.pullsWG.Wait()
				r.svc.fixPulls(r.ctx)
			}
			if got := r.fixes(pane); len(got) != 0 {
				t.Fatalf("sent %q", got)
			}
		})
	}
}

// A send that fails is tried later and isn't counted.
func TestAFixThatIsNotTaken(t *testing.T) {
	r := newPullRig(t)
	id := "t9"
	r.f.fake.threads[id] = &fakeThread{title: "Login", state: "running"}
	must(r.svc.Attach(r.ctx, obj(t, `{"lead":"alma:lead1","child":"alma:t9"}`)))
	r.sweep(time.Second)
	r.f.setPull(r.open12("failure"))
	r.f.fake.mu.Lock()
	r.f.fake.threads[id].messages = []Message{{Role: "assistant", Text: "Opened " + pr12}}
	r.f.fake.mu.Unlock()
	r.f.setThread(id, "done", strp("Opened "+pr12))
	r.sweep(5 * time.Second)
	r.sweep(10 * time.Second)
	r.sweep(5 * time.Second)
	r.f.fake.mu.Lock()
	defer r.f.fake.mu.Unlock()
	if n := len(r.f.fake.sent); n != 1 || !strings.Contains(r.f.fake.sent[0].text, "CI checks are failing") {
		t.Fatalf("sent %+v", r.f.fake.sent)
	}
}
