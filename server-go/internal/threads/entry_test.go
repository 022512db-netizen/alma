package threads

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G7 4.3 step 1: every fallback the claim reads off a frame, and the one
// send Go may enter.
func TestEntryFallback(t *testing.T) {
	no, yes := false, true
	rows := map[string]string{"p": "openai", "a": "acp"}
	provider := func(id string) (string, bool, error) {
		if id == "bad" {
			return "", false, errors.New("locked")
		}
		typ, ok := rows[id]
		return typ, ok, nil
	}
	base := entryInputs{decision: genreg.DecisionTurn, plugins: &no, provider: provider}
	const send = `{"type":"generate_response","data":{"threadId":"t","model":"p:m","userMessage":{"id":"u"}`
	for _, c := range []struct {
		name, msg string
		in        func(entryInputs) entryInputs
		want      string
	}{
		{"go", send + `}}`, nil, ""},
		{"auto tools", send + `,"toolKeys":["__auto__","Bash"]}}`, nil, ""},
		{"stop", `{"type":"stop_generation","data":{"threadId":"t"}}`, nil, "not a generate_response"},
		{"retry", send + `,"retryOfMessageId":"a1"}}`, nil, "retry fold"},
		{"edit", send + `,"replaceMessageId":"u0"}}`, nil, "retry fold"},
		{"regenerate", send + `,"regenerate":true}}`, nil, "retry fold"},
		{"fold", send + `}}`, func(i entryInputs) entryInputs { i.decision = genreg.DecisionFold; return i }, "steer"},
		{"resume", `{"type":"generate_response","data":{"threadId":"t","model":"p:m","userMessage":null}}`, nil, "no user message"},
		{"channel", send + `,"source":"telegram"}}`, nil, "source"},
		{"quick chat", send + `,"fromQuickChat":true}}`, nil, "QuickChat"},
		{"hand tools", send + `,"toolKeys":["Bash"]}}`, nil, "tools picked by hand"},
		{"ephemeral", send + `,"ephemeralModel":true}}`, nil, "ephemeral turn"},
		{"no model", `{"type":"generate_response","data":{"threadId":"t","userMessage":{"id":"u"}}}`, nil, "no model"},
		{"no gate", send + `}}`, func(i entryInputs) entryInputs { i.plugins = nil; return i }, "no plugin gate"},
		{"plugins", send + `}}`, func(i entryInputs) entryInputs { i.plugins = &yes; return i }, "plugins may take part"},
		{"held", send + `}}`, func(i entryInputs) entryInputs { i.held = true; return i }, "Node-held thread"},
		{"live", send + `}}`, func(i entryInputs) entryInputs { i.live = true; return i }, "Go turn still live"},
		{"metadata", send + `,"userMessageMetadata":{"replyTo":{"id":"m"}}}}`, nil, "message metadata"},
		{"empty metadata", send + `,"userMessageMetadata":null}}`, nil, ""},
		{"bare model", `{"type":"generate_response","data":{"threadId":"t","model":"m","userMessage":{"id":"u"}}}`, nil, "no provider in model"},
		{"no row", `{"type":"generate_response","data":{"threadId":"t","model":"x:m","userMessage":{"id":"u"}}}`, nil, "no provider row"},
		{"row unread", `{"type":"generate_response","data":{"threadId":"t","model":"bad:m","userMessage":{"id":"u"}}}`, nil, "provider row unread"},
		{"acp", `{"type":"generate_response","data":{"threadId":"t","model":"a:m","userMessage":{"id":"u"}}}`, nil, "ACP provider"},
	} {
		in := base
		if c.in != nil {
			in = c.in(in)
		}
		if got := entryFallback([]byte(c.msg), in); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestEntryClaimOffByDefault(t *testing.T) {
	t.Setenv("ALMA_GO_TURN_ENTRY_CLAIM", "")
	if EntryClaimEnabled() {
		t.Fatal("the claim is on with no switch")
	}
	t.Setenv("ALMA_GO_TURN_ENTRY_CLAIM", "1")
	if !EntryClaimEnabled() {
		t.Fatal("the switch does not turn the claim on")
	}
	t.Setenv("ALMA_NODE_GEN_TURN_ENTRY", "1")
	if EntryClaimEnabled() {
		t.Fatal("the G6 kill switch does not turn the claim off")
	}
}

// G7 4.3 step 2: the user_save frame Go's entry hands S4a is the one
// prepareTurn's goUserSave sends for the same send.
func TestEntryUserSave(t *testing.T) {
	cl := claimRef{ID: "c1", ThreadID: "t"}
	for _, c := range []struct{ name, msg, want, why string }{
		{"send", `{"type":"generate_response","data":{"threadId":"t","userMessage":{"id":"x","role":"user","parts":[{"type":"text","text":"hi","n":1.50}]}}}`,
			`{"type":"__alma_go","op":"user_save","reqId":"ec1","threadId":"t","message":"{\"id\":\"user-42\",\"role\":\"user\",\"parts\":[{\"type\":\"text\",\"text\":\"hi\",\"n\":1.5}]}","metadata":"{\"source\":\"app\",\"sentAtTimeZone\":\"unknown\"}","userParticipation":true}`, ""},
		{"cron text", `{"type":"generate_response","data":{"userMessage":{"role":"user","parts":[{"type":"file"},{"type":"text","text":"[System Event - CronJob \"x\""}]}}}`,
			`{"type":"__alma_go","op":"user_save","reqId":"ec1","threadId":"t","message":"{\"id\":\"user-42\",\"role\":\"user\",\"parts\":[{\"type\":\"file\"},{\"type\":\"text\",\"text\":\"[System Event - CronJob \\\"x\\\"\"}]}","metadata":"{\"source\":\"app\",\"sentAtTimeZone\":\"unknown\"}","userParticipation":false}`, ""},
		{"assistant", `{"type":"generate_response","data":{"userMessage":{"role":"assistant","parts":[]}}}`, "", "role"},
		{"no parts", `{"type":"generate_response","data":{"userMessage":{"role":"user"}}}`, "", "parts"},
		{"no message", `{"type":"generate_response","data":{}}`, "", "frame"},
	} {
		in, why := entryUserSave([]byte(c.msg), cl, 42)
		if why != c.why {
			t.Errorf("%s: why %q, want %q", c.name, why, c.why)
			continue
		}
		if in == nil {
			continue
		}
		if got := string(jsonx.Marshal(in)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
