package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func bodyObj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		t.Fatalf("not an object: %s", s)
	}
	return o
}

func TestPromptBodiesMatchNodeFrame(t *testing.T) {
	path := "/w/p"
	msgs := []*jsonx.Object{
		bodyObj(t, `{"id":"u1","role":"user","parts":[{"type":"text","text":"hi"},{"type":"file","url":"x"}]}`),
		bodyObj(t, `{"id":"a1","role":"assistant","parts":[{"type":"reasoning","text":"r"},{"type":"text"}]}`),
		bodyObj(t, `{"id":"a2","role":"assistant"}`),
	}
	in := BodyInputs{
		ThreadID: "t1", NowMs: float64(1700000000123), Workspace: &WorkspaceInputs{Path: &path},
		CrewCatalog: nil, Messages: msgs, Activity: true,
		Sections: map[string]bool{"prompt": true, "project": true, "refs": true, "history": true},
	}
	b := PromptBodies(EnteredSend{Model: "p1:gpt-5:mini", Effort: "high"}, in)
	// Node's frame for the same send (JSON.stringify of the section bodies).
	node := map[string]string{
		"prompt":  `{"threadId":"t1","workspacePath":"/w/p","workspaceHostId":"","nowMs":1700000000123,"crewCatalog":null,"shell":null,"headless":false,"acp":false}`,
		"project": `{"threadId":"t1"}`,
		"refs":    `{"threadId":"t1","messages":[{"role":"user","parts":[{"type":"text","text":"hi"}]},{"role":"assistant","parts":[{"type":"text"}]},{"role":"assistant","parts":null}]}`,
		"history": `{"retryOfMessageId":null,"source":null,"ephemeralContext":null,"quickChat":false,"activityRecorder":true,"providerId":"p1","modelId":"gpt-5:mini","model":"p1:gpt-5:mini","reasoningEffort":"high","userMessage":true,"fastMode":null}`,
	}
	for k, want := range node {
		if o := CompareBody("t1", k, b[k], bodyObj(t, want)); !o.Agrees {
			t.Errorf("%s: %+v", k, o)
		}
	}
	if o := CompareBody("t1", "channel", b["channel"], nil); o.Agrees || o.Diff != "" || o.Why != "" {
		t.Errorf("channel: %+v", o)
	}
	if o := CompareBody("t1", "channel", b["channel"], bodyObj(t, `{"source":"discord"}`)); o.Agrees || o.Diff == "" {
		t.Errorf("channel present in Node only: %+v", o)
	}
	// A different body is a mismatch, never adopted.
	if o := CompareBody("t1", "prompt", b["prompt"], bodyObj(t, `{"threadId":"t1","workspacePath":"","workspaceHostId":"","nowMs":1700000000123,"crewCatalog":null,"shell":null,"headless":false,"acp":false}`)); o.Agrees {
		t.Errorf("prompt with another workspace agrees: %+v", o)
	}
}

func TestPromptBodiesNotBuilt(t *testing.T) {
	sec := map[string]bool{"prompt": true, "refs": true, "history": true}
	b := PromptBodies(EnteredSend{Model: "plugin:x:y:z"}, BodyInputs{ThreadID: "t", Windows: true, Workspace: &WorkspaceInputs{}, Sections: sec, MessagesWhy: "no thread"})
	for _, k := range []string{"prompt", "refs", "history"} {
		if b[k].Why == "" {
			t.Errorf("%s built: %+v", k, b[k])
		}
	}
	if !b["project"].Absent {
		t.Errorf("project without its route: %+v", b["project"])
	}
	b = PromptBodies(EnteredSend{Model: "p:m"}, BodyInputs{ThreadID: "t", PromptWhy: "no settings", Workspace: &WorkspaceInputs{}, Sections: sec})
	if b["prompt"].Why != "no settings" {
		t.Errorf("prompt: %+v", b["prompt"])
	}
}

func TestPromptBodiesBorrowEphemeral(t *testing.T) {
	b := PromptBodies(EnteredSend{Model: "p:m"}, BodyInputs{ThreadID: "t", Activity: false, Ephemeral: "[How to talk here] x", Sections: map[string]bool{"history": true}})
	want := `{"retryOfMessageId":null,"source":null,"ephemeralContext":"[How to talk here] x","quickChat":false,"activityRecorder":false,"providerId":"p","modelId":"m","model":"p:m","reasoningEffort":null,"userMessage":true,"fastMode":null}`
	if o := CompareBody("t", "history", b["history"], bodyObj(t, want)); !o.Agrees {
		t.Errorf("history: %+v", o)
	}
}

// G26: a retry the idle driver took names its row and has no user message.
func TestPromptBodiesRetryHistory(t *testing.T) {
	b := PromptBodies(EnteredSend{Model: "p:m", RetryOf: "t--a1", NoUser: true}, BodyInputs{ThreadID: "t", Activity: false, Sections: map[string]bool{"history": true}})
	want := `{"retryOfMessageId":"t--a1","source":null,"ephemeralContext":null,"quickChat":false,"activityRecorder":false,"providerId":"p","modelId":"m","model":"p:m","reasoningEffort":null,"userMessage":false,"fastMode":null}`
	if o := CompareBody("t", "history", b["history"], bodyObj(t, want)); !o.Agrees {
		t.Errorf("history: %+v", o)
	}
}
