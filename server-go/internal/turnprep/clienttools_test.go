package turnprep

import (
	"reflect"
	"testing"
)

func TestPickerlessSend(t *testing.T) {
	auto := []any{AutoTools}
	for _, c := range []struct {
		tools, mcp any
		want       bool
	}{
		{auto, nil, true},
		{auto, []any{}, true},
		{auto, []any{"gh"}, false},
		{[]any{AutoTools, "Bash"}, nil, false},
		{[]any{"Bash"}, nil, false},
		{AutoTools, nil, false},
		{auto, "x", false},
	} {
		if got := PickerlessSend(c.tools, c.mcp); got != c.want {
			t.Errorf("%v %v: %v", c.tools, c.mcp, got)
		}
	}
}

func TestResolveClientToolSelection(t *testing.T) {
	auto := []any{AutoTools}
	mcp := []ClientMCPTool{{ID: "gh__list", ServerName: "gh"}, {ID: "gh__get", ServerName: "gh"}, {ID: "fs__read", ServerName: "fs"}}
	check := func(name string, tools, en, thread, def any, wantT, wantM any, wantR string) {
		t.Helper()
		gt, gm, gr := ResolveClientToolSelection(tools, en, thread, def, mcp)
		if !reflect.DeepEqual(gt, wantT) || !reflect.DeepEqual(gm, wantM) || gr != wantR {
			t.Errorf("%s: %v %v %q, want %v %v %q", name, gt, gm, gr, wantT, wantM, wantR)
		}
	}
	check("own choice", []any{"Bash"}, nil, nil, "all", []any{"Bash"}, nil, "")
	check("thread list", auto, []any{}, []any{"Read", "fs__read", 3}, "all", []any{"Read", "fs__read"}, []any{"fs"}, "thread")
	check("thread auto", auto, nil, AutoTools, "none", auto, []any{"gh", "fs"}, "thread-auto")
	all := []any{}
	for _, k := range AllBuiltInToolKeys {
		all = append(all, k)
	}
	all = append(all, "gh__list", "gh__get", "fs__read")
	check("default all", auto, nil, nil, "all", all, []any{"gh", "fs"}, "default-all")
	check("default none", auto, nil, nil, "none", []any{}, []any{}, "default-none")
	check("default auto", auto, nil, nil, nil, auto, []any{"gh", "fs"}, "default-auto")
	gt, gm, gr := ResolveClientToolSelection(auto, nil, nil, "auto", nil)
	if !reflect.DeepEqual(gt, auto) || !reflect.DeepEqual(gm, []any{}) || gr != "default-auto" {
		t.Errorf("no MCP: %v %v %q", gt, gm, gr)
	}
}
