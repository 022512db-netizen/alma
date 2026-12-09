package turnprep

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG178ComposePersonalGate: personalGate rides with the tools Go runs.
func TestG178ComposePersonalGate(t *testing.T) {
	src := "cron"
	q := &Request{Native: &NativeInputs{PersonalGate: &nodebridge.TurnPersonalGate{Source: &src}}}
	c := newComposed()
	c.Not["nativeTools"] = "the workspace is Node's"
	composePersonalGate(q, c)
	if c.Owned["personalGate"] || c.Not["personalGate"] != "the workspace is Node's" || c.P.PersonalGate != nil {
		t.Fatalf("tools Node's: %q %+v", c.Not["personalGate"], c.P.PersonalGate)
	}

	c = newComposed("nativeTools")
	composePersonalGate(q, c)
	if !c.Owned["personalGate"] || c.P.PersonalGate == nil || *c.P.PersonalGate.Source != "cron" {
		t.Fatalf("owned: %+v", c.P.PersonalGate)
	}
	raw, _ := json.Marshal(c.P)
	if want := `"personalGate":{"source":"cron"}`; !json.Valid(raw) || !strings.Contains(string(raw), want) {
		t.Fatalf("turn_run = %s", raw)
	}

	// No agent of Go's: owned, and absent.
	c = newComposed("nativeTools")
	composePersonalGate(&Request{Native: &NativeInputs{}}, c)
	if !c.Owned["personalGate"] || c.P.PersonalGate != nil {
		t.Fatalf("no agent: %+v", c.P.PersonalGate)
	}
	// Node leaves it out when its agent is Node's: Go's is not compared then.
	if !composeGated["personalGate"] {
		t.Fatal("personalGate is not gated")
	}
}
