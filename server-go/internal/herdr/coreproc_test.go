package herdr

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestCoreProcGolden runs every case in testdata/coreproc-cases.json and
// compares each line to testdata/coreproc-golden.jsonl, which
// electron/herdr/coreproc.golden.test.ts writes from the TypeScript code
// (HERDR_GOLDEN_UPDATE=1).
func TestCoreProcGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/coreproc-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := doc.([]any)
	goldenRaw, err := os.ReadFile("testdata/coreproc-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	for i, c := range cases {
		o, _ := jsonx.AsObject(c)
		name, _ := o.Val("name").(string)
		line := jsonx.NewObject()
		line.Set("name", name)
		line.Set("out", runCoreProcCase(t, o))
		if got := jsonx.MarshalString(line); got != golden[i] {
			t.Errorf("%s:\n got %s\nwant %s", name, got, golden[i])
		}
	}
}

func procEntries(p *Processes) []any {
	out := []any{}
	for _, pid := range p.Order {
		out = append(out, []any{float64(pid), p.By[pid].JSON()})
	}
	return out
}

func strList(l []string) []any {
	out := make([]any, len(l))
	for i, s := range l {
		out[i] = s
	}
	return out
}

func runCoreProcCase(t *testing.T, c *jsonx.Object) any {
	str := func(k string) string { s, _ := c.Val(k).(string); return s }
	switch str("op") {
	case "parseEtime":
		if ms, ok := ParseEtime(str("raw")); ok {
			return ms
		}
		return nil
	case "parsePs":
		now, _ := c.Val("now").(float64)
		return procEntries(ParsePs(str("out"), now))
	case "windowsArgv":
		return strList(WindowsArgv(str("line")))
	case "parseWindowsProcesses":
		return procEntries(ParseWindowsProcesses(str("out")))
	case "isClaudeCommand":
		var argv []string
		if l, ok := c.Val("argv").([]any); ok {
			argv = strsOf(l)
		}
		return IsClaudeCommand(str("command"), argv)
	case "claudeArg":
		return nullStr(ClaudeArg(str("command"), str("flag")))
	case "isShell":
		return IsShellTerminal(objOf(c.Val("terminal")))
	case "rawKeys":
		var ac *bool
		if b, ok := c.Val("appCursor").(bool); ok {
			ac = &b
		}
		if s, ok := RawKeys(c.Val("keys"), ac); ok {
			return s
		}
		return nil
	case "appCursorKeys":
		return AppCursorKeys(str("redraw"))
	case "foldSameNamed":
		if out := FoldSameNamed(asList(c.Val("spaces"))); out != nil {
			return out
		}
		return nil
	}
	t.Fatalf("unknown op %s", str("op"))
	return nil
}
