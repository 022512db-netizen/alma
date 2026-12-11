package app

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestBdProjectDecode(t *testing.T) {
	var out struct {
		Board bdBoard  `json:"board"`
		Cards []bdCard `json:"cards"`
	}
	raw := `{"board":{"id":"b_1","name":"App","issueRemote":{"provider":"github","host":"github.com","repo":"acme/app"},
		"projectSync":{"provider":"github","host":"github.com","owner":"acme","number":5,"title":"Roadmap","field":"Stage","map":{"doing":"Building"},"skip":["PVTI_9"]},
		"projectSyncError":"run gh auth refresh -s project"},
		"cards":[{"id":"c_1","boardId":"b_1","title":"A","item":{"id":"PVTI_1","status":"Todo","movedAt":"2026-12-11T10:00:00Z","sig":"x"}},
		{"id":"c_2","boardId":"b_1","title":"B"}]}`
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	ps := out.Board.ProjectSync
	if ps == nil || ps.Owner != "acme" || ps.Number != 5 || ps.Title != "Roadmap" || ps.Field != "Stage" || ps.Map["doing"] != "Building" || !reflect.DeepEqual(ps.Skip, []string{"PVTI_9"}) {
		t.Errorf("projectSync = %+v", ps)
	}
	if out.Board.ProjectSyncError == "" {
		t.Error("projectSyncError lost")
	}
	if it := out.Cards[0].Item; it == nil || it.ID != "PVTI_1" || it.Status != "Todo" || it.MovedAt == "" {
		t.Errorf("item = %+v", it)
	}
	if out.Cards[1].Item != nil {
		t.Errorf("a card outside the project has %+v", out.Cards[1].Item)
	}
}

func TestBdProjectBody(t *testing.T) {
	roadmap := bdProject{Owner: "acme", Number: 5, Title: "Roadmap"}
	board := bdProject{Owner: "team", Repo: "team/tool", Number: 2, Title: "Board"}
	linked := &bdProjectLink{Provider: "github", Owner: "acme", Number: 5, Title: "Roadmap"}
	list := []bdProject{roadmap, board}
	cases := []struct {
		name   string
		f      bdForm
		was    *bdProjectLink
		want   any
		sendIt bool
	}{
		{"off, was off", bdForm{projects: list}, nil, nil, false},
		{"linked", bdForm{proj: roadmap.key(), projects: list}, nil, map[string]any{"owner": "acme", "number": 5, "title": "Roadmap"}, true},
		{"a repo's board", bdForm{proj: board.key(), projects: list}, nil, map[string]any{"owner": "team", "repo": "team/tool", "number": 2, "title": "Board"}, true},
		{"unchanged", bdForm{proj: roadmap.key()}, linked, nil, false},
		{"unlinked", bdForm{projects: list}, linked, false, true},
		{"switched", bdForm{proj: board.key(), projects: list}, linked, map[string]any{"owner": "team", "repo": "team/tool", "number": 2, "title": "Board"}, true},
		{"not in the list", bdForm{proj: "x|y|1", projects: list}, nil, nil, false},
	}
	for _, c := range cases {
		v, ok := bdProjectBody(&c.f, c.was)
		if ok != c.sendIt || (ok && !reflect.DeepEqual(v, c.want)) {
			t.Errorf("%s: projectSync = %#v (sent %v), want %#v (sent %v)", c.name, v, ok, c.want, c.sendIt)
		}
	}
}

func TestBdProjectForm(t *testing.T) {
	f := bdForm{proj: "stale", projects: []bdProject{{Owner: "a", Number: 1}}, projLoaded: true, projErr: "x"}
	bdProjectForm(&f, nil)
	if f.proj != "" || f.projects != nil || f.projLoaded || f.projErr != "" {
		t.Errorf("off: %+v", f)
	}
	bdProjectForm(&f, &bdProjectLink{Owner: "acme", Number: 5})
	if f.proj != bdProjectKey("acme", "", 5) {
		t.Errorf("linked: proj = %q", f.proj)
	}
}

func TestBdProjectItems(t *testing.T) {
	values := func(items []tcSelItem) (vals, heads []string) {
		for _, it := range items {
			if it.header {
				heads = append(heads, it.label)
			} else {
				vals = append(vals, it.value)
			}
		}
		return
	}
	linked := &bdProjectLink{Owner: "acme", Number: 9, Title: "Old"}
	// loading: Off and the linked one, then the spinner line
	v, h := values(bdProjectItems(&bdForm{projLoading: true}, linked))
	if !reflect.DeepEqual(v, []string{bdProjectOff, linked.key()}) || len(h) != 1 {
		t.Errorf("loading: %v %v", v, h)
	}
	// loaded, empty: No projects
	v, h = values(bdProjectItems(&bdForm{projLoaded: true}, nil))
	if !reflect.DeepEqual(v, []string{bdProjectOff}) || len(h) != 1 {
		t.Errorf("empty: %v %v", v, h)
	}
	// loaded, the linked one in it: listed once, no extra line
	list := []bdProject{{Owner: "acme", Number: 9, Title: "Old"}, {Owner: "acme", Number: 3}}
	v, h = values(bdProjectItems(&bdForm{projLoaded: true, projects: list}, linked))
	if !reflect.DeepEqual(v, []string{bdProjectOff, linked.key(), bdProjectKey("acme", "", 3)}) || len(h) != 0 {
		t.Errorf("listed: %v %v", v, h)
	}
	// a failed list shows its error under the picker, not as a line in it
	v, h = values(bdProjectItems(&bdForm{projLoaded: true, projErr: "run gh auth refresh -s project"}, nil))
	if !reflect.DeepEqual(v, []string{bdProjectOff}) || len(h) != 0 {
		t.Errorf("failed: %v %v", v, h)
	}
}

func TestBdCanAddItem(t *testing.T) {
	a := &App{}
	st := &bdState{boards: []bdBoard{
		{ID: "b_1", ProjectSync: &bdProjectLink{Owner: "acme", Number: 5}},
		{ID: "b_2", IssueRemote: &bdIssueRepo{Provider: "github", Host: "github.com", Repo: "acme/app"}},
	}}
	if !a.bdCanAddItem(st, &bdCard{ID: "c_1", BoardID: "b_1"}) {
		t.Error("a card on a linked board can be added")
	}
	if a.bdCanAddItem(st, &bdCard{ID: "c_1", BoardID: "b_1", Item: &bdItem{ID: "PVTI_1"}}) {
		t.Error("a card already in the project is not added again")
	}
	if a.bdCanAddItem(st, &bdCard{ID: "c_2", BoardID: "b_2"}) {
		t.Error("a board with no project has nowhere to add it")
	}
}
