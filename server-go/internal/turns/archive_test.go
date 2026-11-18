package turns

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestFinishArchive(t *testing.T) {
	var got []string
	owned := true
	r := &Runner{Archive: func() func(string) {
		if !owned {
			return nil
		}
		return func(id string) { got = append(got, id) }
	}}
	tr := &turn{r: r, p: &nodebridge.TurnPrepareResponse{ThreadID: "th1"}}
	ok := &nodebridge.TurnFinishResponse{OK: true}
	flagged := &nodebridge.TurnOutcome{ArchiveByGo: true}
	cases := []struct {
		name string
		o    *nodebridge.TurnOutcome
		resp *nodebridge.TurnFinishResponse
		err  error
		want int
	}{
		{"finished", flagged, ok, nil, 1},
		{"adopted by the retry shell", flagged, &nodebridge.TurnFinishResponse{OK: true, Adopted: true}, nil, 1},
		{"aborted: finalize did not run", flagged, &nodebridge.TurnFinishResponse{OK: true, Aborted: true}, nil, 0},
		{"finish failed", flagged, nil, errors.New("down"), 0},
		{"not flagged: Node reports it", &nodebridge.TurnOutcome{}, ok, nil, 0},
		{"no outcome", nil, ok, nil, 0},
	}
	for _, c := range cases {
		got = nil
		tr.finishArchive(c.o, c.resp, c.err)
		if len(got) != c.want || (c.want == 1 && got[0] != "th1") {
			t.Errorf("%s: archived %v, want %d of th1", c.name, got, c.want)
		}
	}
	if r.archiver() == nil {
		t.Fatal("owned archiver: want non-nil")
	}
	owned = false
	if r.archiver() != nil {
		t.Error("archiver group off: want nil (Node reports the turn)")
	}
	if (&Runner{}).archiver() != nil {
		t.Error("no Archive hook: want nil")
	}
}

func TestArchiveKillSwitch(t *testing.T) {
	r := &Runner{Archive: func() func(string) { return func(string) {} }}
	t.Setenv("ALMA_NODE_TURN_ARCHIVE", "1")
	if r.archiver() != nil {
		t.Error("ALMA_NODE_TURN_ARCHIVE=1: want nil")
	}
	t.Setenv("ALMA_NODE_TURN_ARCHIVE", "")
	if r.archiver() == nil {
		t.Error("kill switch off: want the archiver")
	}
}
