package hooks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeHooks(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "hooks.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanAppReady(t *testing.T) {
	if rules, why := PlanAppReady(filepath.Join(t.TempDir(), "none.json")); rules != nil || why != "" {
		t.Fatalf("missing file: %v %q", rules, why)
	}
	ours := map[string]string{ // Go's; the rules' commands joined
		`{}`:                                    "",
		`{"hooks":null}`:                        "",
		`{"hooks":{}}`:                          "",
		`{"hooks":{"app.ready":null}}`:          "",
		`{"hooks":{"app.ready":[1,"x",[],{}]}}`: "",
		`{"hooks":{"app.ready":[{"hooks":[{"command":"a"}]}]}}`:                                                         "a",
		`{"hooks":{"app.ready":[{"hooks":[{"command":"a","enabled":false}]}]}}`:                                         "",
		`{"hooks":{"app.ready":[{"hooks":[{"command":"a","enabled":0},{"command":"b"}]}]}}`:                             "a,b",
		`{"hooks":{"app.ready":[{"matcher":"x","hooks":[{"command":"a"}]}]}}`:                                           "",
		`{"hooks":{"app.ready":[{"matcher":"^$","hooks":[{"command":"a"}]},{"matcher":"","hooks":[{"command":"b"}]}]}}`: "a|b",
		`{"hooks":{"app.ready":[{"matcher":"a|^","hooks":[{"command":"a"}]}]}}`:                                         "a",
		`{"hooks":{"app.ready":[{"matcher":0,"hooks":[{"command":"a"}]}]}}`:                                             "a",
		`{"hooks":{"app.ready":[{"hooks":[{"command":"a","timeout":5}]}],"tool.before":[{"hooks":[]}]}}`:                "a",
		`{"hooks":{"tool.before":"x","app.ready":[{"hooks":[{"command":"a"}]}]}}`:                                       "a",
	}
	for body, want := range ours {
		rules, why := PlanAppReady(writeHooks(t, body))
		if why != "" {
			t.Fatalf("%s: left to Node: %s", body, why)
		}
		var rs []string
		for _, r := range rules {
			var cs []string
			for _, c := range r {
				cs = append(cs, c.Command)
			}
			rs = append(rs, strings.Join(cs, ","))
		}
		if got := strings.Join(rs, "|"); got != want {
			t.Fatalf("%s: %q, want %q", body, got, want)
		}
	}
	nodes := []string{
		`{`,
		`[]`,
		`{"hooks":[]}`,
		`{"hooks":"x"}`,
		`{"hooks":{"tool.before":[null]}}`,
		`{"hooks":{"tool.before":[{"hooks":"x"}]}}`,
		`{"hooks":{"tool.before":[{"hooks":[null]}]}}`,
		`{"hooks":{"app.ready":[{"hooks":[1]}]}}`,
		`{"hooks":{"app.ready":[{"hooks":[{"command":1}]}]}}`,
		`{"hooks":{"app.ready":[{"hooks":[{}]}]}}`,
		`{"hooks":{"app.ready":[{"hooks":[{"command":"a","timeout":"5"}]}]}}`,
		`{"hooks":{"app.ready":[{"hooks":[{"command":"a","timeout":3000000000}]}]}}`,
		`{"hooks":{"app.ready":[{"matcher":true,"hooks":[{"command":"a"}]}]}}`,
		`{"hooks":{"app.ready":[{"matcher":"[a]","hooks":[{"command":"a"}]}]}}`,
		`{"hooks":{"app.ready":[{"matcher":"(?i)x","hooks":[{"command":"a"}]}]}}`,
		`{"hooks":{"app.ready":[{"matcher":"\\u0041","hooks":[{"command":"a"}]}]}}`,
		`{"hooks":{"app.ready":[{"matcher":"(","hooks":[{"command":"a"}]}]}}`,
		`{"hooks":{"app.ready":[{"hooks":[{"command":"\ud800"}]}]}}`,
	}
	for _, body := range nodes {
		if rules, why := PlanAppReady(writeHooks(t, body)); why == "" {
			t.Fatalf("%s: Go's (%v), want Node's", body, rules)
		}
	}
	// Timeouts: the default, a given one, none.
	rules, _ := PlanAppReady(writeHooks(t, `{"hooks":{"app.ready":[{"hooks":[{"command":"a"},{"command":"b","timeout":250},{"command":"c","timeout":0},{"command":"d","timeout":-1}]}]}}`))
	if len(rules) != 1 || rules[0][0].Timeout != 10*time.Second || rules[0][1].Timeout != 250*time.Millisecond || rules[0][2].Timeout != 0 || rules[0][3].Timeout != 0 {
		t.Fatalf("timeouts %+v", rules)
	}
}

func TestAppReadyInput(t *testing.T) {
	if got := string(AppReadyInput("1.2.3")); got != `{"hook":"app.ready","input":{"version":"1.2.3"},"matcher":""}` {
		t.Fatal(got)
	}
}

func TestThreadHookInputsAndPlanEvent(t *testing.T) {
	if got := string(ThreadCreatedInput("t1", "Hello", "openai:gpt-5")); got != `{"hook":"thread.created","input":{"threadId":"t1","title":"Hello","model":"openai:gpt-5"},"matcher":""}` {
		t.Fatalf("with model: %s", got)
	}
	if got := string(ThreadCreatedInput("t1", "", nil)); got != `{"hook":"thread.created","input":{"threadId":"t1","title":""},"matcher":""}` {
		t.Fatalf("without model: %s", got)
	}
	if got := string(ThreadDeletedInput("t1")); got != `{"hook":"thread.deleted","input":{"threadId":"t1"},"matcher":""}` {
		t.Fatalf("deleted: %s", got)
	}
	p := writeHooks(t, `{"hooks":{"thread.created":[{"hooks":[{"command":"echo created"}]}],"thread.deleted":[{"matcher":"^$","hooks":[{"command":"echo deleted"}]}]}}`)
	created, why := PlanEvent(p, "thread.created")
	if why != "" || len(created) != 1 || len(created[0]) != 1 || created[0][0].Command != "echo created" {
		t.Fatalf("thread.created plan: %+v why=%q", created, why)
	}
	deleted, why := PlanEvent(p, "thread.deleted")
	if why != "" || len(deleted) != 1 || len(deleted[0]) != 1 || deleted[0][0].Command != "echo deleted" {
		t.Fatalf("thread.deleted plan: %+v why=%q", deleted, why)
	}
	// An unplannable matcher on thread.created leaves it to Node.
	pBad := writeHooks(t, `{"hooks":{"thread.created":[{"matcher":"[a-z]","hooks":[{"command":"echo x"}]}]}}`)
	if _, why := PlanEvent(pBad, "thread.created"); why == "" {
		t.Fatal("expected JS-only matcher on thread.created to defer to Node")
	}
}

func TestLastDecision(t *testing.T) {
	for in, want := range map[string]string{
		"":                                    "",
		`{"decision":"block"}`:                "block",
		"{\"decision\":\"block\"}\n\n  \n":    "block",
		"{\"decision\":\"block\"}\nnot json":  "block",
		"{\"decision\":\"block\"}\n{\"x\":1}": "",
		"{\"decision\":\"block\"}\n[1]":       "",
		"{\"decision\":\"block\"}\n5":         "block",
		`{"decision":"deny"}`:                 "",
		"{\"decision\":\"allow\"}\r\n":        "allow",
	} {
		if got := lastDecision(in); got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestRunAppReady(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	in := filepath.Join(dir, "in")
	app := func(s string) Command {
		return Command{Command: "echo " + s + ` >>"$D/log"`, Timeout: 10 * time.Second}
	}
	rules := []Rule{
		{{Command: `cat >"$D/in"; echo "a $ALMA_HOOK $KEEP" >>"$D/log"`, Timeout: 10 * time.Second}, {Command: "exit 2"}, app("c")},
		{{Command: `echo '{"decision":"block"}'`}, app("e")},
		{{Command: "exit 3"}, {Command: "echo oops >&2; exit 1"}, app("g")},
		{app("h")},
	}
	var logged []string
	logf := func(f string, a ...any) { logged = append(logged, f) }
	RunAppReady(context.Background(), rules, AppReadyInput("9.9.9"), []string{"D=" + dir, "KEEP=k", "PATH=" + os.Getenv("PATH")}, logf)
	b, _ := os.ReadFile(log)
	if got := string(b); got != "a true k\ng\nh\n" {
		t.Fatalf("ran %q", got)
	}
	b, _ = os.ReadFile(in)
	if string(b) != `{"hook":"app.ready","input":{"version":"9.9.9"},"matcher":""}` {
		t.Fatalf("stdin %q", b)
	}
	if strings.Join(logged, ";") != "[Hooks] Command stderr: %s" {
		t.Fatalf("logged %q", logged)
	}
}

func TestRunAppReadyTimeout(t *testing.T) {
	env := []string{"PATH=" + os.Getenv("PATH")}
	for _, c := range []struct {
		cmd      string
		min, max time.Duration
	}{
		{"exec sleep 20", 150 * time.Millisecond, 3 * time.Second},               // SIGTERM
		{`trap "" TERM; exec sleep 20`, 600 * time.Millisecond, 4 * time.Second}, // then SIGKILL
	} {
		start := time.Now()
		res := execCommand(context.Background(), Command{Command: c.cmd, Timeout: 150 * time.Millisecond}, nil, env, func(string, ...any) {})
		if d := time.Since(start); d < c.min || d > c.max || res.exitCode != 1 {
			t.Fatalf("%s: %v, exit %d", c.cmd, d, res.exitCode)
		}
	}
	if res := execCommand(context.Background(), Command{Command: "exit 2"}, nil, env, func(string, ...any) {}); res.exitCode != 2 {
		t.Fatalf("exit %d", res.exitCode)
	}
}
