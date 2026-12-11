package app

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestBdIssuesBody(t *testing.T) {
	no := false
	cases := []struct {
		name   string
		f      bdForm
		was    *bdIssues
		want   any
		sendIt bool
	}{
		{"off, was off", bdForm{}, nil, nil, false},
		{"turned on", bdForm{issues: true, closeIssues: true}, nil, map[string]any{"label": "", "close": true}, true},
		{"turned on with a label", bdForm{issues: true, issueLabel: " alma ", closeIssues: true}, nil, map[string]any{"label": "alma", "close": true}, true},
		{"turned off", bdForm{}, &bdIssues{}, false, true},
		{"unchanged", bdForm{issues: true, issueLabel: "alma", closeIssues: true}, &bdIssues{Label: "alma"}, nil, false},
		{"unchanged, not closing", bdForm{issues: true}, &bdIssues{Close: &no}, nil, false},
		{"label changed", bdForm{issues: true, issueLabel: "bug", closeIssues: true}, &bdIssues{Label: "alma"}, map[string]any{"label": "bug", "close": true}, true},
		{"close turned off", bdForm{issues: true, closeIssues: false}, &bdIssues{}, map[string]any{"label": "", "close": false}, true},
	}
	for _, c := range cases {
		v, ok := bdIssuesBody(&c.f, c.was)
		if ok != c.sendIt || (ok && !reflect.DeepEqual(v, c.want)) {
			t.Errorf("%s: issues = %#v (sent %v), want %#v (sent %v)", c.name, v, ok, c.want, c.sendIt)
		}
	}
}

func TestBdIssuesForm(t *testing.T) {
	no := false
	var f bdForm
	bdIssuesForm(&f, nil)
	if f.issues || !f.closeIssues {
		t.Errorf("off: %+v", f)
	}
	bdIssuesForm(&f, &bdIssues{Label: "alma", Close: &no})
	if !f.issues || f.issueLabel != "alma" || f.closeIssues {
		t.Errorf("on: %+v", f)
	}
}

// The server's board and card, as GET /api/boards/:id answers them.
func TestBdIssuesDecode(t *testing.T) {
	var out struct {
		Board bdBoard  `json:"board"`
		Cards []bdCard `json:"cards"`
	}
	raw := `{"board":{"id":"b_1","name":"App","counts":{"todo":1},
		"issues":{"provider":"github","host":"github.com","repo":"acme/app","label":"alma","close":false,"skip":[3]},
		"issueRemote":{"provider":"github","host":"github.com","repo":"acme/app"},
		"issuesError":"gh is not logged in to github.com: run gh auth login --hostname github.com"},
		"cards":[{"id":"c_ozq7eq","boardId":"b_1","title":"Fix login","column":"todo",
		"issue":{"provider":"github","host":"github.com","repo":"acme/app","number":12,"url":"https://github.com/acme/app/issues/12","sig":"de04b9376a804ca7","closed":true}},
		{"id":"c_2","boardId":"b_1","title":"Local"}]}`
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	b := out.Board
	if b.Issues == nil || b.Issues.Repo != "acme/app" || b.Issues.Label != "alma" || b.Issues.Close == nil || *b.Issues.Close || !reflect.DeepEqual(b.Issues.Skip, []int{3}) {
		t.Errorf("issues = %+v", b.Issues)
	}
	if b.IssueRemote == nil || b.IssueRemote.Provider != "github" || b.IssuesError == "" {
		t.Errorf("issueRemote = %+v, issuesError = %q", b.IssueRemote, b.IssuesError)
	}
	is := out.Cards[0].Issue
	if is == nil || is.Number != 12 || !is.Closed || is.Host != "github.com" || is.URL == "" {
		t.Errorf("issue = %+v", is)
	}
	if out.Cards[1].Issue != nil {
		t.Errorf("a card without an issue has %+v", out.Cards[1].Issue)
	}
}

func TestBdCanCreateIssue(t *testing.T) {
	a := &App{}
	st := &bdState{boards: []bdBoard{
		{ID: "b_1", IssueRemote: &bdIssueRepo{Provider: "gitea", Host: "git.example.com", Repo: "team/tool"}},
		{ID: "b_2"},
	}}
	if !a.bdCanCreateIssue(st, &bdCard{ID: "c_1", BoardID: "b_1"}) {
		t.Error("a card on a board with a remote can open an issue")
	}
	if a.bdCanCreateIssue(st, &bdCard{ID: "c_1", BoardID: "b_1", Issue: &bdIssue{Number: 1}}) {
		t.Error("a card with an issue opens no second one")
	}
	if a.bdCanCreateIssue(st, &bdCard{ID: "c_2", BoardID: "b_2"}) {
		t.Error("a board with no remote has nowhere to open it")
	}
}
