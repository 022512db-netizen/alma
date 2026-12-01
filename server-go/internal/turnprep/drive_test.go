package turnprep

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestDriveVerdict(t *testing.T) {
	full := func() *Request {
		q := &Request{Entered: &nodebridge.TurnEnteredFacts{}}
		for _, f := range []string{"analyses", "prompt", "tools", "prompt"} {
			q.Drive.Frame(f)
		}
		q.Drive.Note(Outcome{Part: "body prompt", Agrees: true})
		q.Drive.Note(Outcome{Part: "body refs"}) // neither has it
		return q
	}
	agree := []Outcome{{Part: "messages", Agrees: true}}
	if ok, why := DriveVerdict(full(), agree); !ok || why != nil {
		t.Fatalf("full: %v %v", ok, why)
	}
	if got := full().Drive.Frames; !reflect.DeepEqual(got, []string{"analyses", "prompt", "tools"}) {
		t.Fatalf("frames %v", got)
	}

	q := full()
	q.Entered = nil
	q.Drive.Frames = []string{"prompt"}
	q.Drive.Note(Outcome{Part: "body skills", Why: "off"})
	q.Drive.Note(Outcome{Part: "body tools-guide", Diff: "at 3"})
	_, why := DriveVerdict(q, []Outcome{{Part: "tail", Why: "quick chat"}, {Part: "messages", Diff: "x"}, {Part: "stream", Agrees: true}})
	want := []string{"not a send Go entered", "analyses sections not built", "tools sections not built",
		"body skills: off", "body tools-guide: mismatch", "turn_run tail: quick chat", "turn_run messages: mismatch"}
	if !reflect.DeepEqual(why, want) {
		t.Fatalf("why\n got %q\nwant %q", why, want)
	}
	if q.Drive.Sections != 4 {
		t.Fatalf("sections %d", q.Drive.Sections)
	}

	if _, why := DriveVerdict(full(), nil); !reflect.DeepEqual(why, []string{"turn_run not composed"}) {
		t.Fatalf("not composed: %q", why)
	}
	if _, why := DriveVerdict(nil, agree); !reflect.DeepEqual(why, []string{"no build"}) {
		t.Fatalf("nil: %q", why)
	}
}
