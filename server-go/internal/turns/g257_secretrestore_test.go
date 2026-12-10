package turns

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func g257Alnum(n, seed int) string {
	const a = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteByte(a[(i*7+seed*13)%len(a)])
	}
	return b.String()
}

// g257Seed masks the fixture's two made-up values, as Node's generator did,
// so Go's store holds them.
func g257Seed(t *testing.T) []string {
	t.Helper()
	values := []string{"ghp_" + g257Alnum(36, 21), "Q9" + g257Alnum(22, 22)}
	for _, s := range []string{"TOKEN=" + values[0], `api_key: "` + values[1] + `"`} {
		if _, ok := redactSecretText(s); !ok {
			t.Fatalf("cannot mask %q", s)
		}
	}
	return values
}

// TestG257RestoreMatchesNode: restoreSecretRefs' output, for the references
// Go issued (testdata: Node's, the values written <V0>, <V1>).
func TestG257RestoreMatchesNode(t *testing.T) {
	values := g257Seed(t)
	raw, err := os.ReadFile("testdata/g257_restore.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][2]string
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		want := strings.NewReplacer("<V0>", values[0], "<V1>", values[1]).Replace(c[1])
		if got, ok := restoreSecretText(c[0]); !ok || got != want {
			t.Errorf("%d: ok %v\n got %q\nwant %q", i, ok, got, want)
		}
	}
	if _, ok := restoreSecretText("echo {{alma-secret:fedcba9876}}"); ok {
		t.Error("an id Go did not issue was taken as Go's")
	}
}

// TestG257NativeInput: which calls Go runs, and with what input.
func TestG257NativeInput(t *testing.T) {
	values := g257Seed(t)
	id := secretRefFor(values[0])
	tok := "{{alma-secret:" + id + "}}"
	in := jsjson.Obj("command", "echo "+tok)
	got, ok := nativeInputFor("Bash", in)
	if !ok || got.(*jsjson.Object).GetString("command") != "echo "+values[0] || in.GetString("command") != "echo "+tok {
		t.Fatalf("Bash: %v %v", ok, got)
	}
	// Node writes a Read's argument as it is.
	read := jsjson.Obj("file_path", "/x/"+tok)
	if got, ok := nativeInputFor("Read", read); !ok || got != read {
		t.Fatalf("Read: %v %v", ok, got)
	}
	for name, v := range map[string]*jsjson.Object{
		"unknown id": jsjson.Obj("command", "echo {{alma-secret:fedcba9876}} "+tok),
		"surrogate":  jsjson.Obj("command", "echo �"),
		"read fffd":  jsjson.Obj("file_path", "�"),
	} {
		tool := "Bash"
		if strings.HasPrefix(name, "read") {
			tool = "Read"
		}
		if _, ok := nativeInputFor(tool, v); ok {
			t.Errorf("%s: Go took it", name)
		}
	}
	t.Setenv("ALMA_NODE_SECRET_REDACT", "1")
	if _, ok := nativeInputFor("Bash", in); ok {
		t.Error("kill switch: Go took it")
	}
}

// TestG257NativeWriteRestores: Go's Write gets the value, the call's input
// keeps the token.
func TestG257NativeWriteRestores(t *testing.T) {
	values := g257Seed(t)
	tok := "{{alma-secret:" + secretRefFor(values[1]) + "}}"
	tr, _, root := newBashTestTurn(t)
	p := filepath.Join(root, "cfg.env")
	in := jsjson.Obj("file_path", p, "content", "KEY="+tok+"\n")
	def := nodebridge.TurnTool{Name: "Write", Native: &nodebridge.TurnNativeTool{Kind: "Write"}}
	_, handled, err := tr.execNative(def, in, ai.ToolExecutionOptions{ToolCallID: "w1"})
	if !handled || err != nil {
		t.Fatalf("handled %v err %v", handled, err)
	}
	if b, _ := os.ReadFile(p); string(b) != "KEY="+values[1]+"\n" {
		t.Fatalf("file %q", b)
	}
	if in.GetString("content") != "KEY="+tok+"\n" {
		t.Error("the call's input changed")
	}
	in2 := jsjson.Obj("file_path", p, "content", "KEY={{alma-secret:fedcba9876}}\n")
	if _, handled, _ := tr.execNative(def, in2, ai.ToolExecutionOptions{ToolCallID: "w2"}); handled {
		t.Error("an id only Node may hold ran in Go")
	}
}
