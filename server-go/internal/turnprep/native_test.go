package turnprep

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turntools"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestBuildNativeLocal(t *testing.T) {
	src := "desktop"
	node := &nodebridge.TurnNativeTools{
		Bash:   &nodebridge.TurnNativeBash{Shell: "/bin/bash", ShellArgs: []string{"-c"}, Env: map[string]string{"A": "1"}, ScratchDir: "/s"},
		Skills: &nodebridge.TurnNativeSkills{List: []nodebridge.TurnNativeSkill{}, Available: []string{}},
	}
	in := NativeInputs{
		Getenv: envOf(map[string]string{"ALMA_GO_BRIDGE_SECRET": "x", "ALMA_GO_TOOL_APPROVAL_URL": "u", "ALMA_GO_QUESTIONS_URL": "q", "ALMA_HEADLESS": "1"}),
		GOOS:   "darwin", Allowed: true, Source: &src, Root: "/w", Hashline: true, Engine: "bing", DefaultRoot: "/d",
	}
	cfg, borrowed := BuildNative(in, node)
	got := string(nativeJSON(cfg))
	want := `{"root":"/w","timeoutMs":300000,"longTimeoutMs":14400000,"maxTimeoutMs":1800000,"overflow":true,` +
		`"bash":{"shell":"/bin/bash","shellArgs":["-c"],"env":{"A":"1"},"scratchDir":"/s"},` +
		`"web":{"userAgent":"` + toolBrowserUserAgent + `","engine":"bing"},` +
		`"skills":{"list":[],"available":[]},"slashCommand":{"defaultRoot":"/d"},"askUserQuestion":{"source":"desktop"},` +
		`"bashGate":{"source":"desktop"},"hashline":{},"presentation":{},"presentationValidate":{},"runScript":{"source":"desktop"}}`
	if got != want {
		t.Fatalf("config\n got %s\nwant %s", got, want)
	}
	if len(borrowed) != 2 || borrowed[0] != "skills" || borrowed[1] != "bash" {
		t.Fatalf("borrowed %v", borrowed)
	}
	if !NativeAllowed("EditHashline", cfg, true, "darwin") || NativeAllowed("Skill", &nodebridge.TurnNativeTools{Root: "/w"}, false, "darwin") {
		t.Fatal("allowed")
	}
	if NativeAllowed("BrowserOpen", cfg, true, "windows") || !NativeAllowed("Skill", cfg, true, "windows") || !NativeAllowed("Bash", cfg, true, "windows") || !NativeAllowed("WebFetch", cfg, true, "windows") ||
		!NativeAllowed("run_script", cfg, true, "windows") {
		t.Fatal("windows kinds")
	}
	// G301: the browsers run in Go on Windows too.
	br := &nodebridge.TurnNativeTools{Browser: &struct{}{}, ChromeRelay: &struct{}{}}
	if !NativeAllowed("BrowserScreenshot", br, false, "windows") || !NativeAllowed("ChromeRelayUpload", br, false, "windows") ||
		NativeKindOnPlatform("NotATool", "windows") {
		t.Fatal("windows browsers")
	}
	tags := NativeTags([]nodebridge.TurnTool{{Name: "Edit"}, {Name: "a__b"}, {Name: "Recall"}, {Name: "Read"}}, cfg, true, "darwin")
	if got := string(tagsJSON(tags, []nodebridge.TurnTool{{Name: "Edit"}, {Name: "a__b"}, {Name: "Recall"}, {Name: "Read"}})); got != `[["Edit",{"kind":"EditHashline","safetyMode":"exact"}],["a__b",null],["Recall",null],["Read",{"kind":"Read","safetyMode":"exact"}]]` {
		t.Fatalf("tags %s", got)
	}
}

func TestBuildNativeOffAndRemote(t *testing.T) {
	if c, _ := BuildNative(NativeInputs{Getenv: envOf(map[string]string{"ALMA_GO_NATIVE_TOOLS": "0"}), Allowed: true}, nil); c != nil {
		t.Fatal("off")
	}
	if c, _ := BuildNative(NativeInputs{Getenv: envOf(nil), Allowed: false}, nil); c != nil {
		t.Fatal("not allowed")
	}
	remote := &nodebridge.TurnNativeRemote{Root: "/r", HostID: "h", Kinds: []string{"Read"}}
	c, b := BuildNative(NativeInputs{Getenv: envOf(nil), Allowed: true, Root: "/r", HostID: "h"}, &nodebridge.TurnNativeTools{Remote: remote})
	if c.Root != "" || c.Remote != remote || c.Slash != nil || len(b) != 1 {
		t.Fatalf("remote %+v %v", c, b)
	}
	if !NativeAllowed("Read", c, false, "linux") || NativeAllowed("Grep", c, false, "linux") {
		t.Fatal("remote kinds")
	}
}

// The kinds are tagNativeTool's union in electron/tools/nativeTool.ts (less
// EditHashline, which Edit carries in hashline mode).
func TestNativeKindsMatchNode(t *testing.T) {
	src, err := os.ReadFile("../../../electron/tools/nativeTool.ts")
	if err != nil {
		t.Skip("no electron tree:", err)
	}
	s := string(src)
	start := strings.Index(s, "export function tagNativeTool")
	end := strings.Index(s[start:], "): T {")
	node := map[string]bool{}
	for _, m := range regexp.MustCompile(`\| '([A-Za-z_]+)'`).FindAllStringSubmatch(s[start:start+end], -1) {
		if m[1] != "EditHashline" {
			node[m[1]] = true
		}
	}
	if len(node) != len(nativeKinds) {
		t.Fatalf("node %d kinds, go %d", len(node), len(nativeKinds))
	}
	for k := range node {
		if !nativeKinds[k] {
			t.Fatalf("kind %s missing in Go", k)
		}
	}
}

func TestBuildNativeToolSearch(t *testing.T) {
	env := map[string]string{"ALMA_GO_BRIDGE_SECRET": "x", "ALMA_GO_MCP_URL": "m"}
	nodeTS := &nodebridge.TurnNativeToolSearch{Builtin: []string{"node"}}
	in := NativeInputs{Getenv: envOf(env), GOOS: "darwin", Allowed: true, Catalog: []string{"Read", "ToolSearch", "mcp__x__y", "Bash"}}
	cfg, borrowed := BuildNative(in, &nodebridge.TurnNativeTools{ToolSearch: nodeTS})
	if got, _ := json.Marshal(&nodebridge.TurnNativeToolSearch{Builtin: []string{}, Plugin: cfg.ToolSearch.Plugin}); string(got) != `{"builtin":[],"plugin":[]}` {
		t.Fatalf("toolSearch %s", got)
	}
	for _, b := range borrowed {
		if b == "toolSearch" {
			t.Fatal("borrowed toolSearch")
		}
	}
	// builtInTools order, whatever the catalog's order; ToolSearch left out.
	var want []string
	for _, n := range turntoolsNames() {
		if n == "Read" || n == "Bash" {
			want = append(want, n)
		}
	}
	if strings.Join(cfg.ToolSearch.Builtin, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v want %v", cfg.ToolSearch.Builtin, want)
	}
	// Without Go's MCP: none, as Node sends none.
	delete(env, "ALMA_GO_MCP_URL")
	if cfg, _ := BuildNative(in, nil); cfg.ToolSearch != nil {
		t.Fatal("toolSearch without Go's MCP")
	}
	env["ALMA_GO_MCP_URL"] = "m"
	// The kill switch (and no catalog) borrows Node's block.
	t.Setenv("ALMA_NODE_GEN_NATIVE_TOOLSEARCH", "1")
	if cfg, b := BuildNative(in, &nodebridge.TurnNativeTools{ToolSearch: nodeTS}); cfg.ToolSearch != nodeTS || len(b) != 1 || b[0] != "toolSearch" {
		t.Fatalf("kill %+v %v", cfg.ToolSearch, b)
	}
	t.Setenv("ALMA_NODE_GEN_NATIVE_TOOLSEARCH", "")
	in.Catalog = nil
	if cfg, _ := BuildNative(in, &nodebridge.TurnNativeTools{ToolSearch: nodeTS}); cfg.ToolSearch != nodeTS {
		t.Fatal("no catalog")
	}
}

func turntoolsNames() []string { return turntools.BuiltinNames() }
