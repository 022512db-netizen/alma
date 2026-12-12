package turns

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestStreamRowBytes(t *testing.T) {
	big := strings.Repeat("x", storedToolOutputMax)
	cases := []struct {
		name, in, want string // want "" = Node's stream op writes it
	}{
		{"text is JSON.stringify'd", `{"id":"m","role":"assistant","parts":[{"type":"text","text":"<b>& 😀","state":"streaming"}]}`,
			"{\"id\":\"m\",\"role\":\"assistant\",\"parts\":[{\"type\":\"text\",\"text\":\"<b>& 😀\",\"state\":\"streaming\"}]}"},
		{"small tool output", `{"id":"m","parts":[{"type":"tool-Bash","output":{"stdout":"ok"}}]}`,
			`{"id":"m","parts":[{"type":"tool-Bash","output":{"stdout":"ok"}}]}`},
		{"file part", `{"id":"m","parts":[{"type":"file","url":"data:image/png;base64,AA"}]}`, ""},
		{"tool image", `{"id":"m","parts":[{"type":"tool-Read","output":{"image_base64":"AA"}}]}`, ""},
		{"tool image cache", `{"id":"m","parts":[{"type":"dynamic-tool","output":{"image_cache_file":"a.png"}}]}`, ""},
		{"big tool output", `{"id":"m","parts":[{"type":"tool-Bash","output":"` + big + `"}]}`, ""},
		{"big computer-use output", `{"id":"m","parts":[{"type":"tool-computer-use__shot","output":"` + big + `"}]}`,
			`{"id":"m","parts":[{"type":"tool-computer-use__shot","output":"` + big + `"}]}`},
		{"big dynamic-tool output", `{"id":"m","parts":[{"type":"dynamic-tool","output":"` + big + `"}]}`,
			`{"id":"m","parts":[{"type":"dynamic-tool","output":"` + big + `"}]}`},
		{"negative zero", `{"id":"m","parts":[{"type":"tool-X","input":{"n":-0}}]}`, ""},
		{"negative zero float", `{"id":"m","parts":[{"type":"tool-X","input":{"n":[-0.0e1]}}]}`, ""},
		{"negative number", `{"id":"m","parts":[{"type":"tool-X","input":{"n":-0.5}}]}`, `{"id":"m","parts":[{"type":"tool-X","input":{"n":-0.5}}]}`},
		{"not JSON", `{"id":`, ""},
	}
	for _, c := range cases {
		got := string(streamRowBytes([]byte(c.in)))
		if got != c.want {
			t.Errorf("%s: got %.200q, want %.200q", c.name, got, c.want)
		}
	}
}

func TestStreamRowKillSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_ROW", "1")
	if streamRowInGo() {
		t.Fatal("ALMA_NODE_TURN_ROW=1 keeps the stream row in Node")
	}
	t.Setenv("ALMA_NODE_TURN_ROW", "")
	if !streamRowInGo() {
		t.Fatal("Go writes the stream row by default")
	}
}

// A Node-less turn has no Node to write a row with a big tool output: Go
// cuts it as truncateMessageForStorage does (Discord: flydreamu2).
func TestRowPlanNodeLessCutsBigOutput(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("x", storedToolOutputMax+10)
	body := []byte(`{"id":"m","role":"assistant","parts":[{"type":"tool-Read","state":"output-available","output":{"content":"` + big + `"}},{"type":"text","text":"after"}]}`)

	withNode := &turn{p: &nodebridge.TurnPrepareResponse{TurnID: "tu", ThreadID: "th"}}
	if got, _ := withNode.rowPlan(body); got != nil {
		t.Fatal("a turn Node holds still hands the big row to Node")
	}
	nodeLess := &turn{p: &nodebridge.TurnPrepareResponse{TurnID: "tu", ThreadID: "th", NodeLess: true,
		NativeTools: &nodebridge.TurnNativeTools{TurnMCPDirect: nodebridge.TurnMCPDirect{Overflow: true}}, OverflowDir: dir}}
	got, images := nodeLess.rowPlan(body)
	if got == nil || images {
		t.Fatalf("Node-less row not planned: %v", images)
	}
	s := string(got)
	if !strings.Contains(s, strings.Repeat("x", storedToolOutputMax)+"\\n\\n[TRUNCATED for storage: 50010 → 50000 chars; full output saved to ") ||
		strings.Contains(s, strings.Repeat("x", storedToolOutputMax+1)) || !strings.Contains(s, `"text":"after"`) {
		t.Errorf("cut row %.300q", s[len(s)-300:])
	}
	small := []byte(`{"id":"m","role":"assistant","parts":[{"type":"text","text":"hi"}]}`)
	if got, _ := nodeLess.rowPlan(small); string(got) != string(small) {
		t.Errorf("small row %q", got)
	}
}
