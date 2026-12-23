package acpsession

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

const (
	agyMain = "71b76260-38c5-47a5-a944-3f23d43f22c7"
	agySubA = "19eaa759-606c-49e8-9cfb-78d88a73ea51"
	agySubB = "e1197961-021d-43c6-b012-c706436e4350"
)

type agyRig struct {
	t    *testing.T
	r    *updRig
	root string
	got  []string // what reached the stream, one line an update
}

func newAgyRig(t *testing.T) *agyRig {
	g := &agyRig{t: t, r: newUpdRig(t), root: t.TempDir()}
	g.r.s.agy = newAgySubagents(func(n *jsjson.Object) { g.agent(n) }, g.r.m.nest)
	g.r.s.agy.roots = func() []string { return []string{g.root} }
	t.Cleanup(func() { g.r.s.agy.EndTurn(false) })
	return g
}

// agent is the model's dispatch: the observer, then the stream.
func (g *agyRig) agent(n *jsjson.Object) {
	n = g.r.m.observeUpdate(g.r.s, g.r.h, n)
	if n == nil {
		return
	}
	u, _ := toPlain(n)["update"].(map[string]any)
	in, _ := json.Marshal(u["rawInput"])
	line := fmt.Sprintf("%s %s %s %s", u["sessionUpdate"], u["toolCallId"], u["title"], u["status"])
	if u["rawInput"] != nil {
		line += " " + string(in)
	}
	if u["rawOutput"] != nil {
		line += fmt.Sprintf(" > %v", u["rawOutput"])
	}
	if p := g.r.m.ToolParent(str(u["toolCallId"])); p != "" {
		line += " in " + p
	}
	g.got = append(g.got, line)
}

func (g *agyRig) say(update string) {
	g.agent(jobj(g.t, `{"sessionId":"`+agyMain+`","update":`+update+`}`))
}

// launch is what agy 1.6.3 sends for one subagent.
func (g *agyRig) launch(id, role, prompt string) {
	for _, u := range []string{`"tool_call"|"in_progress"`, `"tool_call_update"|"completed"`} {
		kind, status, _ := strings.Cut(u, "|")
		g.say(`{"sessionUpdate":` + kind + `,"toolCallId":"` + id + `","name":"invoke_subagent","status":` + status +
			`,"kind":"other","title":"Run invoke_subagent","rawInput":{"Prompt":"` + prompt + `","Role":"` + role + `","TypeName":"research"}}`)
	}
}

func (g *agyRig) write(path, text string) {
	g.t.Helper()
	p := filepath.Join(g.root, "brain", path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		g.t.Fatal(err)
	}
}

// opened is the files agy makes for a subagent as it starts.
func (g *agyRig) opened(conv, role, prompt string, at time.Time) string {
	g.write(agyMain+"/.system_generated/subagents/"+conv+".json",
		`{"conversationId":"`+conv+`","subagentDescriptor":{"typeName":"research","role":"`+role+`"},"state":"SUBAGENT_STATE_ALIVE","spawnStepIndex":3}`)
	first := `{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"` + at.UTC().Format(time.RFC3339) +
		`","content":"<SYSTEM_MESSAGE>\n[Message] sender=` + agyMain + ` content=` + prompt + `\n</SYSTEM_MESSAGE>"}` + "\n"
	g.write(conv+"/.system_generated/logs/transcript.jsonl", first)
	return first
}

func (g *agyRig) scan() bool {
	a := g.r.s.agy
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.scan()
}

func (g *agyRig) want(lines ...string) {
	g.t.Helper()
	if a, b := strings.Join(g.got, "\n"), strings.Join(lines, "\n"); a != b {
		g.t.Fatalf("the stream got\n%s\nwant\n%s", a, b)
	}
	g.got = nil
}

const (
	agyReads = `{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"cat a.txt\""}}]}` + "\n"
	agyRead  = `{"step_index":2,"type":"GENERIC","status":"DONE","content":"Created At: 2026-12-23T17:42:27+08:00\nCompleted At: 2026-12-23T17:42:27+08:00\nalpha"}` + "\n"
	agyTells = `{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"send_message","args":{"Message":"\"The word is alpha\"","Recipient":"\"` + agyMain + `\""}}]}` + "\n"
	agySent  = `{"step_index":4,"type":"GENERIC","status":"DONE","content":"Message sent."}` + "\n"
	agyEnds  = `{"step_index":5,"type":"PLANNER_RESPONSE","status":"DONE","content":"Reported findings to parent agent."}` + "\n"
)

// Kotori0629: agy's subagents never showed in the Subagents panel. Each is a
// Task that runs until the subagent has reported, its calls nested under it.
func TestAgySubagentsAreTasks(t *testing.T) {
	g := newAgyRig(t)
	g.launch("call_1", "File A Reader", "Read a.txt")
	g.launch("call_2", "File B Reader", "Read b.txt")
	g.want(`tool_call call_1 Task in_progress {"description":"File A Reader","prompt":"Read a.txt","subagent_type":"research"}`,
		`tool_call call_2 Task in_progress {"description":"File B Reader","prompt":"Read b.txt","subagent_type":"research"}`)

	if !g.scan() {
		t.Fatal("nothing runs before agy wrote anything")
	}
	first := g.opened(agySubA, "File A Reader", "Read a.txt", time.Now())
	g.opened(agySubB, "File B Reader", "Read b.txt", time.Now())
	log := agySubA + "/.system_generated/logs/transcript.jsonl"
	g.write(log, first+agyReads+agyRead[:20]) // a line half written
	g.scan()
	g.want(`tool_call call_1/1:0 Bash in_progress {"command":"cat a.txt"} in call_1`)

	g.write(log, first+agyReads+agyRead+agyTells+agySent)
	g.scan()
	g.scan()
	g.want(`tool_call_update call_1/1:0 Bash completed > alpha in call_1`)

	g.write(log, first+agyReads+agyRead+agyTells+agySent+agyEnds)
	if !g.scan() {
		t.Fatal("the other subagent still runs")
	}
	g.want(`tool_call_update call_1 Task completed > The word is alpha`)

	// The other never reported: it ends with the turn.
	g.r.s.agy.EndTurn(true)
	g.want(`tool_call_update call_2 Task completed`)
}

// The same request in a later turn is another subagent, not the earlier one.
func TestAgySubagentsLaterTurn(t *testing.T) {
	g := newAgyRig(t)
	g.opened(agySubA, "File A Reader", "Read a.txt", time.Now().Add(-time.Minute))
	g.launch("call_1", "File A Reader", "Read a.txt")
	g.scan()
	if f := g.r.s.agy.tasks[0].file; f != "" {
		t.Fatalf("took the earlier subagent's %s", f)
	}
	g.opened(agySubB, "File A Reader", "Read a.txt", time.Now())
	g.scan()
	if c := g.r.s.agy.tasks[0].conversation; c != agySubB {
		t.Fatalf("found %q", c)
	}
}

func TestAgySubagentsStopAndFailure(t *testing.T) {
	g := newAgyRig(t)
	g.say(`{"sessionUpdate":"tool_call","toolCallId":"call_1","name":"invoke_subagent","status":"in_progress","title":"Run invoke_subagent","rawInput":{"Subagents":"[{\"Role\":\"One\",\"Prompt\":\"p1\"},{\"Role\":\"Two\",\"Prompt\":\"p2\"}]"}}`)
	g.want(`tool_call call_1 Task in_progress {"description":"One","prompt":"p1"}`, `tool_call call_1/2 Task in_progress {"description":"Two","prompt":"p2"}`)
	g.say(`{"sessionUpdate":"tool_call_update","toolCallId":"call_1","status":"failed","rawOutput":"no quota"}`)
	g.want("tool_call_update call_1 Task failed > [map[content:map[text:no quota type:text] type:content]]", "tool_call_update call_1/2 Task failed > [map[content:map[text:no quota type:text] type:content]]")
	g.launch("call_2", "Three", "p3")
	g.got = nil
	g.r.s.agy.EndTurn(false) // Stop: the turn settles its open calls
	g.want()
	g.say(`{"sessionUpdate":"tool_call","toolCallId":"call_3","name":"run_command","status":"in_progress","title":"Run run_command","rawInput":{"CommandLine":"ls"}}`)
	g.want(`tool_call call_3 Run run_command in_progress {"CommandLine":"ls"}`)
}

// GuanM: an older agy sends the subagents' own calls on the main session.
func TestAgySubagentsForwarded(t *testing.T) {
	g := newAgyRig(t)
	call := func(id string) {
		g.say(`{"sessionUpdate":"tool_call","toolCallId":"` + id + `","title":"ls","status":"in_progress"}`)
	}
	call(agyMain + ":1")
	g.launch(agyMain+":2", "File A Reader", "Read a.txt")
	g.launch(agyMain+":3", "File B Reader", "Read b.txt")
	g.got = nil
	call(agySubB + ":1")
	call(agySubA + ":1")
	call(agySubB + ":2")
	call(agyMain + ":4")
	g.want("tool_call "+agySubB+":1 ls in_progress in "+agyMain+":2", "tool_call "+agySubA+":1 ls in_progress in "+agyMain+":3",
		"tool_call "+agySubB+":2 ls in_progress in "+agyMain+":2", "tool_call "+agyMain+":4 ls in_progress")
}
