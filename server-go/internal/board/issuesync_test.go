package board

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// fakeGh is gh as GitHub answers it: open and closed issues, and every
// call made (board.test.ts, "a board syncing its issues").
type fakeGh struct {
	mu        sync.Mutex
	issues    map[int]*ghIssue
	calls     []cliCall
	fail      *CLIResult
	failClose *CLIResult
}

type ghIssue struct {
	title, body string
	open        bool
}

func newFakeGh() *fakeGh { return &fakeGh{issues: map[int]*ghIssue{}} }

func (g *fakeGh) json(n int) map[string]any {
	i := g.issues[n]
	state := "CLOSED"
	if i.open {
		state = "OPEN"
	}
	return map[string]any{"number": n, "title": i.title, "body": i.body, "url": "https://github.com/acme/app/issues/" + strconv.Itoa(n), "state": state}
}

func ghOK(v any) CLIResult {
	if s, ok := v.(string); ok {
		return CLIResult{Stdout: s}
	}
	raw, _ := json.Marshal(v)
	return CLIResult{Stdout: string(raw)}
}

func (g *fakeGh) run(_ context.Context, cmd string, args []string, _ string) CLIResult {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, append(cliCall{cmd}, args...))
	if g.fail != nil {
		return *g.fail
	}
	argOf := func(flag string) string {
		if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	switch args[1] {
	case "list":
		label := argOf("--label")
		var ns []int
		for n, i := range g.issues {
			if i.open && (label == "" || strings.Contains(i.title, label)) {
				ns = append(ns, n)
			}
		}
		sort.Sort(sort.Reverse(sort.IntSlice(ns)))
		out := []any{}
		for _, n := range ns {
			out = append(out, g.json(n))
		}
		return ghOK(out)
	case "view":
		n, _ := strconv.Atoi(args[2])
		if g.issues[n] == nil {
			return CLIResult{Code: 1, Stderr: "GraphQL: Could not resolve to an issue"}
		}
		return ghOK(g.json(n))
	case "close":
		if g.failClose != nil {
			return *g.failClose
		}
		n, _ := strconv.Atoi(args[2])
		if !g.issues[n].open {
			return CLIResult{Stderr: "! already closed"}
		}
		g.issues[n].open = false
		return ghOK("")
	case "create":
		n := 0
		for k := range g.issues {
			n = max(n, k)
		}
		n++
		g.issues[n] = &ghIssue{title: argOf("--title"), body: argOf("--body"), open: true}
		return ghOK("https://github.com/acme/app/issues/" + strconv.Itoa(n) + "\n")
	}
	return CLIResult{Code: 1, Stderr: "unknown " + strings.Join(args, " ")}
}

func (g *fakeGh) open(n int, title, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.issues[n] = &ghIssue{title: title, body: body, open: true}
}

func (g *fakeGh) setOpen(n int, open bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.issues[n].open = open
}

func (g *fakeGh) failWith(r *CLIResult) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fail = r
}

func (g *fakeGh) failCloseWith(r *CLIResult) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failClose = r
}

func (g *fakeGh) callsOf(verb string) []cliCall {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []cliCall
	for _, c := range g.calls {
		if len(c) > 2 && c[2] == verb {
			out = append(out, c)
		}
	}
	return out
}

type issueRig struct {
	*projRig
	gh *fakeGh
}

func newIssueRig(t *testing.T) *issueRig {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(root, "app")
	gitRepo(t, proj, "[remote \"origin\"]\n\turl = git@github.com:acme/app.git\n")
	file := filepath.Join(root, "userData", "boards.json")
	gh := newFakeGh()
	r := newRig(t, Options{File: file, RunCLI: gh.run})
	return &issueRig{projRig: &projRig{rig: r, root: root, proj: proj, file: file}, gh: gh}
}

func (p *issueRig) sync(board string) *jsonx.Object {
	p.t.Helper()
	b, err := p.svc.SyncIssues(board)
	if err != nil {
		p.t.Fatal(err)
	}
	p.svc.Wait()
	return b
}

func (p *issueRig) boardOf(id string) *jsonx.Object {
	p.t.Helper()
	p.svc.Wait()
	g, err := p.svc.Get(id)
	if err != nil {
		p.t.Fatal(err)
	}
	b, _ := jsonx.AsObject(g.Val("board"))
	return b
}

func (p *issueRig) later(d time.Duration) {
	p.clock.set(p.clock.Now().Add(d))
}

func issueOf(c *jsonx.Object) *jsonx.Object {
	o, _ := jsonx.AsObject(c.Val("issue"))
	return o
}

func issueNumber(c *jsonx.Object) int {
	if i := issueOf(c); i != nil {
		return int(numOf(i, "number"))
	}
	return 0
}

func ghKey(n int) string { return "github.com/acme/app#" + strconv.Itoa(n) }

func TestIssuesImportShareAndEdit(t *testing.T) {
	p := newIssueRig(t)
	p.gh.open(1, "Fix login", "Safari")
	p.gh.open(2, "Dark mode", "")
	b := p.create("name", "Ship", "cwd", p.proj, "project", true, "parallel", 0, "issues", true)
	id := str(b, "id")
	repo := `{"provider":"github","host":"github.com","repo":"acme/app"}`
	eq(t, jsonx.MarshalString(b.Val("issues")), repo)
	eq(t, jsonx.MarshalString(b.Val("issueRemote")), repo)
	p.sync("Ship")
	cards := p.cards(id)
	var got []string
	for _, c := range cards {
		got = append(got, strings.Join([]string{str(c, "id"), str(c, "title"), str(c, "body"), str(c, "column"), strconv.Itoa(issueNumber(c))}, "|"))
	}
	eqList(t, got,
		IssueCardID(id, ghKey(1))+"|Fix login|Safari|todo|1",
		IssueCardID(id, ghKey(2))+"|Dark mode||todo|2",
	)
	eqCall(t, p.gh.calls[0], "gh", "issue", "list", "--repo", "acme/app", "--state", "open", "--limit", "100", "--json", "number,title,body,url,state")

	// The project file keeps the sync and each card's issue.
	entry := entries(p.read())[0]
	eq(t, jsonx.MarshalString(entry.Val("issues")), `{"host":"github.com","provider":"github","repo":"acme/app"}`)
	var ref *jsonx.Object
	for _, c := range entryCards(entry) {
		if issueNumber(c) == 1 {
			ref = issueOf(c)
		}
	}
	eqList(t, ref.Keys(), "host", "number", "provider", "repo", "sig", "url")
	eq(t, str(ref, "url"), "https://github.com/acme/app/issues/1")

	// A teammate's computer reads them back, and its sync makes no second card.
	p.herdr.spaces = []Workspace{{ID: "w7", Label: "app", Folder: p.proj}}
	other := New(Options{File: filepath.Join(p.root, "other", "boards.json"), Host: func() Host { return p.herdr }, RunCLI: p.gh.run})
	refs := func(list []*jsonx.Object) []string {
		var out []string
		for _, c := range list {
			out = append(out, str(c, "id")+"|"+strconv.Itoa(issueNumber(c))+"|"+str(issueOf(c), "sig"))
		}
		return out
	}
	eqList(t, refs(getCards(t, other, "Ship")), refs(cards)...)
	if _, err := other.SyncIssues("Ship"); err != nil {
		t.Fatal(err)
	}
	other.Wait()
	eq(t, len(getCards(t, other, "Ship")), 2)

	// An edit there comes in; a card edited here keeps its edit.
	p.update(str(cards[1], "id"), "title", "Dark mode, mine")
	p.gh.open(1, "Fix login on Safari", "Safari 18")
	p.gh.open(2, "Dark mode everywhere", "")
	p.gh.open(3, "New one", "")
	p.sync("Ship")
	got = nil
	for _, c := range p.cards(id) {
		got = append(got, str(c, "title")+"|"+str(c, "body"))
	}
	eqList(t, got, "Fix login on Safari|Safari 18", "Dark mode, mine|", "New one|")

	// Two computers linked #3 to cards of their own: one stays.
	p.edit(func(root *jsonx.Object) {
		e := entries(root)[0]
		list, _ := e.Val("cards").([]any)
		for _, x := range list {
			c, _ := jsonx.AsObject(x)
			if issueNumber(c) == 3 {
				cp := c.Clone()
				cp.Set("id", "c_000000")
				list = append(list, cp)
				break
			}
		}
		e.Set("cards", list)
	})
	threes := func() []string {
		var out []string
		for _, c := range p.cards(id) {
			if issueNumber(c) == 3 {
				out = append(out, str(c, "id"))
			}
		}
		return out
	}
	eq(t, len(threes()), 2)
	p.sync("Ship")
	eqList(t, threes(), "c_000000")
}

func TestIssuesClosedAndReopened(t *testing.T) {
	p := newIssueRig(t)
	p.gh.open(4, "Close me", "")
	b := p.create("name", "Close", "cwd", p.proj, "project", true, "parallel", 0, "issues", true)
	bid := str(b, "id")
	p.sync(bid)
	id := IssueCardID(bid, ghKey(4))
	p.gh.setOpen(4, false)
	p.sync(bid)
	c := p.card(id)
	eq(t, str(c, "column"), "done")
	eq(t, issueOf(c).Val("closed"), any(true))
	viewed := false
	for _, call := range p.gh.callsOf("view") {
		viewed = viewed || call[3] == "4"
	}
	eq(t, viewed, true)
	eq(t, len(p.gh.callsOf("close")), 0)
	eq(t, issueOf(entryCards(entries(p.read())[0])[0]).Val("closed"), any(true))
	p.gh.open(4, "Close me", "")
	p.sync(bid)
	c = p.card(id)
	eq(t, str(c, "column"), "todo")
	eq(t, issueOf(c).Has("closed"), false)
}

func TestIssuesClosedWhenDone(t *testing.T) {
	p := newIssueRig(t)
	p.gh.open(5, "Ship it", "")
	p.gh.open(6, "Keep open", "")
	b := p.create("name", "Done", "cwd", p.proj, "parallel", 0, "issues", true)
	bid := str(b, "id")
	p.sync(bid)
	five := IssueCardID(bid, ghKey(5))
	p.update(five, "column", "done")
	closes := p.gh.callsOf("close")
	eq(t, len(closes), 1)
	eqCall(t, closes[0], "gh", "issue", "close", "5", "--repo", "acme/app", "--comment", `Done in Alma (board "Done").`)
	eq(t, issueOf(p.card(five)).Val("closed"), any(true))
	eq(t, p.gh.issues[5].open, false)

	if _, err := p.svc.UpdateBoard(bid, in("issues", in("close", false))); err != nil {
		t.Fatal(err)
	}
	p.svc.Wait()
	eq(t, jsonx.MarshalString(p.boardOf(bid).Val("issues")), `{"provider":"github","host":"github.com","repo":"acme/app","close":false}`)
	six := IssueCardID(bid, ghKey(6))
	p.update(six, "column", "done")
	eq(t, len(p.gh.callsOf("close")), 1)

	// A close that fails says so on the card, and the next sync tries again.
	p.gh.failCloseWith(&CLIResult{Code: 1, Stderr: "HTTP 403: Resource not accessible"})
	if _, err := p.svc.UpdateBoard(bid, in("issues", in("close", true))); err != nil {
		t.Fatal(err)
	}
	p.sync(bid)
	if e := str(p.card(six), "error"); !strings.Contains(e, "`gh issue close` failed: HTTP 403") {
		t.Fatal(e)
	}
	p.gh.failCloseWith(nil)
	p.later(10 * time.Minute)
	p.svc.Sweep()
	p.svc.Wait()
	c := p.card(six)
	eq(t, issueOf(c).Val("closed"), any(true))
	eq(t, c.Has("error"), false)
}

func TestIssuesErrorsSayWhatToRun(t *testing.T) {
	p := newIssueRig(t)
	b := p.create("name", "Err", "cwd", p.proj, "parallel", 0, "issues", true)
	bid := str(b, "id")
	p.svc.Wait()
	p.gh.failWith(&CLIResult{Code: -1, Missing: true})
	p.sync(bid)
	eq(t, str(p.boardOf(bid), "issuesError"), "GitHub CLI `gh` is not installed: get it from https://cli.github.com, then run `gh auth login`")
	p.gh.failWith(&CLIResult{Code: 4, Stderr: "To get started with GitHub CLI, please run:  gh auth login"})
	p.later(IssueSyncTime)
	p.svc.Sweep()
	p.svc.Wait()
	eq(t, str(p.boardOf(bid), "issuesError"), "`gh` is not logged in to github.com: run `gh auth login --hostname github.com`")
	// The error is this computer's: not in the project's file.
	if _, err := os.Stat(p.projFile()); err == nil {
		t.Fatal("a project file was written")
	}
	p.gh.failWith(nil)
	p.sync(bid)
	eq(t, p.boardOf(bid).Has("issuesError"), false)
}

func TestIssuesSyncOnTheTick(t *testing.T) {
	p := newIssueRig(t)
	b := p.create("name", "Tick", "cwd", p.proj, "parallel", 0, "issues", in("label", "alma"))
	bid := str(b, "id")
	p.svc.Wait()
	lists := func() int { return len(p.gh.callsOf("list")) }
	eq(t, lists(), 1)
	first := p.gh.calls[0]
	eqCall(t, first[len(first)-2:], "--label", "alma")
	p.svc.Sweep()
	p.svc.Wait()
	eq(t, lists(), 1)
	p.gh.open(7, "alma: tick", "")
	p.later(IssueSyncTime)
	p.svc.Sweep()
	p.svc.Wait()
	eq(t, lists(), 2)
	eqList(t, titlesIn(p.cards(bid), ""), "alma: tick")
}

func TestIssuesSkipDeletedAndCreate(t *testing.T) {
	p := newIssueRig(t)
	p.gh.open(8, "Not for us", "")
	b := p.create("name", "Skip", "cwd", p.proj, "project", true, "parallel", 0, "issues", true)
	bid := str(b, "id")
	p.sync(bid)
	if err := p.svc.DeleteCard(IssueCardID(bid, ghKey(8))); err != nil {
		t.Fatal(err)
	}
	p.sync(bid)
	eq(t, len(p.cards(bid)), 0)
	is, _ := jsonx.AsObject(entries(p.read())[0].Val("issues"))
	eq(t, jsonx.MarshalString(is.Val("skip")), `[8]`)

	card, _ := p.add(bid, "title", "From Alma", "body", "Details")
	res, err := p.svc.CreateIssue(str(card, "id"))
	if err != nil {
		t.Fatal(err)
	}
	linked, _ := jsonx.AsObject(res.Val("card"))
	ref := issueOf(linked)
	eq(t, str(ref, "provider"), "github")
	eq(t, numOf(ref, "number"), 9)
	eq(t, str(ref, "url"), "https://github.com/acme/app/issues/9")
	if i := p.gh.issues[9]; !reflect.DeepEqual(*i, ghIssue{title: "From Alma", body: "Details", open: true}) {
		t.Fatal(*i)
	}
	_, err = p.svc.CreateIssue(str(card, "id"))
	wantErr(t, err, `already issue #9`)
	p.sync(bid)
	eqList(t, titlesIn(p.cards(bid), ""), "From Alma")
}

func TestIssuesNeedARemote(t *testing.T) {
	p := newIssueRig(t)
	bare := filepath.Join(p.root, "bare")
	if err := os.Mkdir(bare, 0o777); err != nil {
		t.Fatal(err)
	}
	_, err := p.svc.CreateBoard(in("name", "Bare", "cwd", bare, "issues", true))
	wantErr(t, err, `no GitHub or Gitea remote`)
	b := p.create("name", "Bare", "cwd", bare)
	eq(t, b.Has("issueRemote"), false)
	_, err = p.svc.UpdateBoard(str(b, "id"), in("issues", "yes"))
	wantErr(t, err, `true, false`)
	eq(t, p.create("name", "Off", "cwd", p.proj, "issues", true).Has("issues"), true)
	off, err := p.svc.UpdateBoard("Off", in("issues", false))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, off.Has("issues"), false)
	p.svc.Wait()
}
