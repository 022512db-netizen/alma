package turns

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func historyJSON(t *testing.T, req *TurnHistoryRequest) string {
	t.Helper()
	msgs, err := ConvertHistory(req)
	if err != nil {
		t.Fatalf("ConvertHistory: %v", err)
	}
	b, err := json.Marshal(msgs)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func rawMsgs(t *testing.T, s string) []json.RawMessage {
	t.Helper()
	var out []json.RawMessage
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestConvertHistoryNormalizes(t *testing.T) {
	got := historyJSON(t, &TurnHistoryRequest{Messages: rawMsgs(t, `[
		{"id":"u","role":"user","parts":[{"type":"text","text":"hi"}]},
		{"id":"x","role":"assistant"},
		{"id":"a","role":"assistant","parts":[
			{"type":"text","text":"  "},
			{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":{"command":"ls"},"output":"ok"},
			{"type":"tool-Bash","toolCallId":"c1","state":"output-available","input":[1],"output":"dup"},
			{"type":"tool-Bash","toolCallId":"c2","state":"input-available","input":{"command":"sleep"}}
		]},
		{"id":"h","role":"assistant","parts":[{"type":"step-start"}]}
	]`)})
	for _, want := range []string{`"toolCallId":"c1_dup_1"`, `"input":{}`, `"toolCallId":"c2"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, `"text":"  "`) {
		t.Errorf("blank text kept: %s", got)
	}
}

func TestConvertHistoryReadImage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.png"), []byte("png!"), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs := rawMsgs(t, `[
		{"id":"u","role":"user","parts":[{"type":"text","text":"hi"}]},
		{"id":"a","role":"assistant","parts":[
			{"type":"tool-Read","toolCallId":"r1","state":"output-available","input":{},"output":{"content":"img","is_image":true,"mime_type":"image/png","image_cache_file":"a.png"}},
			{"type":"tool-Read","toolCallId":"r2","state":"output-available","input":{},"output":{"content":"bad","is_image":true,"mime_type":"image/png","image_base64":"a b"}}
		]}
	]`)
	yes, no := true, false
	got := historyJSON(t, &TurnHistoryRequest{Messages: msgs, ReadTools: []string{"Read"}, VisionInput: &yes, GalleryCacheDir: dir})
	if !strings.Contains(got, `"data":"cG5nIQ=="`) || !strings.Contains(got, "stored data is corrupted") {
		t.Errorf("vision: %s", got)
	}
	got = historyJSON(t, &TurnHistoryRequest{Messages: msgs, ReadTools: []string{"Read"}, VisionInput: &no, GalleryCacheDir: dir})
	if strings.Contains(got, "cG5nIQ==") || !strings.Contains(got, toolImageNoticeUnsupported) {
		t.Errorf("no vision: %s", got)
	}
}

func TestConvertHistoryFallbacks(t *testing.T) {
	for name, s := range map[string]string{
		"output_text":   `[{"id":"a","role":"assistant","parts":[{"type":"output_text","text":"x"}]}]`,
		"string input":  `[{"id":"a","role":"assistant","parts":[{"type":"tool-Bash","toolCallId":"c","state":"output-available","input":"{}","output":"o"}]}]`,
		"odd role":      `[{"id":"a","role":5,"parts":[]}]`,
		"read odd type": `[{"id":"a","role":"assistant","parts":[{"type":"tool-Read","toolCallId":"c","state":"output-available","input":{},"output":7}]}]`,
	} {
		_, err := ConvertHistory(&TurnHistoryRequest{Messages: rawMsgs(t, s), ReadTools: []string{"Read"}})
		if _, ok := err.(errHistoryFallback); !ok {
			t.Errorf("%s: err %v, want a fallback", name, err)
		}
	}
}

func TestHistoryChildEnv(t *testing.T) {
	if env := HistoryChildEnv(nil, "http://x"); len(env) != 1 || env[0] != HistoryEnv+"=http://x" {
		t.Fatalf("env %v", env)
	}
	t.Setenv("ALMA_NODE_TURN_HISTORY", "1")
	if env := HistoryChildEnv(nil, "http://x"); len(env) != 0 {
		t.Fatalf("kill switch env %v", env)
	}
}
