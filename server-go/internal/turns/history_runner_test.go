package turns

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

type fakeHistoryNodeBridge struct {
	Bridge
	calls int
	out   json.RawMessage
}

func (f *fakeHistoryNodeBridge) TurnHistoryNode(_ context.Context, req nodebridge.TurnHistoryNodeRequest) (*nodebridge.TurnHistoryNodeResponse, error) {
	f.calls++
	return &nodebridge.TurnHistoryNodeResponse{ModelMessages: f.out}, nil
}

func historyBody(messages string) json.RawMessage {
	return json.RawMessage(`{"messages":` + messages + `,"readTools":[],"visionInput":null,"galleryCacheDir":""}`)
}

// TestApplyHistoryInGo: a history Go converts exactly becomes the turn's
// model messages, serialized as ServeHistory serializes them; a fallback
// history and one with an image are converted by Node.
func TestApplyHistoryInGo(t *testing.T) {
	const plain = `[{"id":"u","role":"user","parts":[{"type":"text","text":"hi"}]},{"id":"a","role":"assistant","parts":[{"type":"text","text":"hello"}]},{"id":"u2","role":"user","parts":[{"type":"text","text":"again"}]}]`
	b := &fakeHistoryNodeBridge{out: json.RawMessage(`[{"role":"user","content":"node"}]`)}
	p := nodebridge.TurnPrepareResponse{TurnID: "t", HistoryInGo: historyBody(plain)}
	if err := applyHistoryInGo(context.Background(), b, &p); err != nil {
		t.Fatal(err)
	}
	var req TurnHistoryRequest
	if err := json.Unmarshal(historyBody(plain), &req); err != nil {
		t.Fatal(err)
	}
	msgs, err := ConvertHistory(&req)
	if err != nil {
		t.Fatal(err)
	}
	want, err := jsjson.Marshal(msgs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(p.ModelMessages, want) {
		t.Errorf("modelMessages\n got %s\nwant %s", p.ModelMessages, want)
	}
	if p.HistoryModelCount == nil || *p.HistoryModelCount != 3 || p.HistoryInGo != nil || b.calls != 0 {
		t.Errorf("count=%v left=%t node calls=%d", p.HistoryModelCount, p.HistoryInGo != nil, b.calls)
	}

	for name, messages := range map[string]string{
		"fallback": `[{"id":"a","role":"assistant","parts":[{"type":"tool-Bash","toolCallId":"c","state":"output-available","input":"{}","output":"o"}]}]`,
		"image":    `[{"id":"u","role":"user","parts":[{"type":"text","text":"see"},{"type":"file","mediaType":"image/png","url":"data:image/png;base64,aGk="}]}]`,
	} {
		b := &fakeHistoryNodeBridge{out: json.RawMessage(`[{"role":"user","content":"node"}]`)}
		p := nodebridge.TurnPrepareResponse{TurnID: "t", HistoryInGo: historyBody(messages)}
		if err := applyHistoryInGo(context.Background(), b, &p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if b.calls != 1 || string(p.ModelMessages) != `[{"role":"user","content":"node"}]` || p.HistoryModelCount == nil || *p.HistoryModelCount != 1 {
			t.Errorf("%s: node calls=%d messages=%s", name, b.calls, p.ModelMessages)
		}
	}

	p = nodebridge.TurnPrepareResponse{TurnID: "t", HistoryInGo: json.RawMessage(`[1]`)}
	if err := applyHistoryInGo(context.Background(), b, &p); err == nil {
		t.Error("a bad body was applied")
	}
}

func TestHistoryInRunnerChildEnv(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_TURN_HISTORY", "")
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	t.Setenv("ALMA_NODE_GEN_REGISTRY", "")
	t.Setenv("ALMA_NODE_TURN_HISTORY_IMAGES", "")
	t.Setenv("ALMA_NODE_TURN_HISTORY_FILES", "")
	env := HistoryInRunnerChildEnv([]string{"A=1", HistoryInRunnerEnv + "=0", HistoryImagesEnv + "=0", HistoryFilesEnv + "=0"}, true)
	if len(env) != 4 || env[1] != HistoryInRunnerEnv+"=1" || env[2] != HistoryImagesEnv+"=1" || env[3] != HistoryFilesEnv+"=1" {
		t.Errorf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_HISTORY_FILES", "1")
	if env := HistoryInRunnerChildEnv([]string{"A=1"}, true); len(env) != 3 || env[2] != HistoryImagesEnv+"=1" {
		t.Errorf("G247 off: %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_HISTORY_FILES", "")
	t.Setenv("ALMA_NODE_TURN_HISTORY_IMAGES", "1")
	if env := HistoryInRunnerChildEnv([]string{"A=1"}, true); len(env) != 2 || env[1] != HistoryInRunnerEnv+"=1" {
		t.Errorf("R4b off: %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_HISTORY_IMAGES", "")
	if env := HistoryInRunnerChildEnv([]string{"A=1"}, false); len(env) != 1 {
		t.Errorf("not go turns: %v", env)
	}
	t.Setenv("ALMA_NODE_GEN_TURN_HISTORY", "1")
	if env := HistoryInRunnerChildEnv([]string{"A=1"}, true); len(env) != 1 {
		t.Errorf("kill switch: %v", env)
	}
}
