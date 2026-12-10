package turns

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/provider"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// offloadedImageCount: imageOffload.test.ts's counts.
func TestOffloadedImageCount(t *testing.T) {
	for _, c := range []struct{ n, at, want int }{
		{0, 16, 0}, {1, 16, 0}, {15, 16, 0}, {16, 16, 8}, {20, 16, 8}, {23, 16, 8},
		{24, 16, 16}, {31, 16, 16}, {32, 16, 24},
		{0, 10, 0}, {9, 10, 0}, {10, 10, 5}, {15, 10, 10}, {20, 10, 15},
		{0, 0, 0}, {16, 0, 0}, {500, 0, 0},
	} {
		if got := offloadedImageCount(c.n, c.at); got != c.want {
			t.Errorf("offloadedImageCount(%d, %d) = %d, want %d", c.n, c.at, got, c.want)
		}
	}
	for n := 0; n < 200; n++ {
		if n-offloadedImageCount(n, 16) >= 16 || n-offloadedImageCount(n, 40) >= 40 {
			t.Fatalf("n=%d keeps too many", n)
		}
	}
}

func TestNodeBase64(t *testing.T) {
	for in, want := range map[string]string{
		"aGk=": "hi", "aGk": "hi", "a G k": "hi", "aGk=ignored": "hi", "aGVsbG8-_w": "hello\x3e\xff", "a": "", "": "",
	} {
		if got := string(nodeBase64(in)); got != want {
			t.Errorf("nodeBase64(%q) = %q, want %q", in, got, want)
		}
	}
}

// The oldest images go, user and tool arrays in message order: bytes saved
// under the attachments folder, a URL named, the rest kept.
func TestOffloadOldImages(t *testing.T) {
	dir := t.TempDir()
	png := []byte("\x89PNG fake")
	b64 := base64.StdEncoding.EncodeToString(png)
	u, _ := url.Parse("https://example.invalid/a.png")
	toolImg := func(id string) ai.ModelMessage {
		return ai.ModelMessage{Role: "tool", Parts: []ai.ModelPart{{Type: "tool-result", ToolCallID: id, Output: &provider.ToolResultOutput{Type: "content", Content: []provider.ToolResultContent{
			{Type: "text", Text: "Image"},
			{Type: "file", Data: provider.FileData{Type: "data", Data: b64}, MediaType: "image/png"},
		}}}}}
	}
	msgs := []ai.ModelMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "look"}, {Type: "image", Data: u}}},
		toolImg("r1"),
		{Role: "user", Parts: []ai.ModelPart{{Type: "file", Data: png, MediaType: "image"}}},
		toolImg("r2"),
	}
	orig := append([]ai.ModelMessage(nil), msgs...)
	out, why := offloadOldImages(msgs, dir, 4) // 4 images, batch 2: the oldest two go
	if why != "" {
		t.Fatal(why)
	}
	lead := "[" + offloadLead + ". "
	if got := out[1].Parts[1]; got.Type != "text" || got.Text != lead+"It is at https://example.invalid/a.png; open it again if you need to see it.]" {
		t.Errorf("url: %+v", got)
	}
	c := out[2].Parts[0].Output.Content
	if c[0].Text != "Image" || c[1].Type != "text" || !strings.HasPrefix(c[1].Text, lead+"It is saved at "+dir) {
		t.Fatalf("tool: %+v", c)
	}
	p := strings.TrimSuffix(strings.TrimPrefix(c[1].Text, lead+"It is saved at "), "; Read that file if you need to see it again.]")
	if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, png) || filepath.Dir(filepath.Dir(p)) != dir {
		t.Fatalf("saved %s: %q %v", p, b, err)
	}
	if out[3].Parts[0].Type != "file" || out[4].Parts[0].Output.Content[1].Type != "file" {
		t.Error("the newest images stay")
	}
	// The input is untouched.
	if msgs[1].Parts[1].Type != "image" || msgs[2].Parts[0].Output.Content[1].Type != "file" || len(msgs) != len(orig) {
		t.Error("input mutated")
	}
	// Under the threshold, or at 0: as is.
	if out, _ := offloadOldImages(msgs, dir, 5); &out[0] != &msgs[0] {
		t.Error("under the threshold: copied")
	}
	if out, _ := offloadOldImages(msgs, dir, 0); &out[0] != &msgs[0] {
		t.Error("at 0: copied")
	}
	// No source: the bare note.
	bare := []ai.ModelMessage{{Role: "user", Parts: []ai.ModelPart{{Type: "image"}, {Type: "image"}}}}
	if out, _ := offloadOldImages(bare, dir, 2); out[0].Parts[0].Text != "["+offloadLead+".]" || out[0].Parts[1].Type != "image" {
		t.Errorf("bare: %+v", out[0].Parts)
	}
}

// R4b in the runner: a vision history with Read images and the offload's
// inputs stays in Go; without them it goes to Node as before.
func TestApplyHistoryInGoImages(t *testing.T) {
	dir := t.TempDir()
	img := base64.StdEncoding.EncodeToString([]byte("\x89PNG fake"))
	var parts []string
	for i := range 4 {
		id := string(rune('a' + i))
		parts = append(parts, `{"type":"tool-Read","toolCallId":"`+id+`","state":"output-available","input":{"file_path":"/x/`+id+`.png"},"output":{"is_image":true,"image_base64":"`+img+`","mime_type":"image/png","content":"Image"}}`)
	}
	messages := `[{"id":"u","role":"user","parts":[{"type":"text","text":"see"}]},{"id":"a","role":"assistant","parts":[` + strings.Join(parts, ",") + `]},{"id":"u2","role":"user","parts":[{"type":"text","text":"again"}]}]`
	body := func(extra string) json.RawMessage {
		return json.RawMessage(`{"messages":` + messages + `,"readTools":["Read"],"visionInput":true,"galleryCacheDir":""` + extra + `}`)
	}
	at, _ := json.Marshal(dir)
	b := &fakeHistoryNodeBridge{out: json.RawMessage(`[{"role":"user","content":"node"}]`)}
	p := nodebridge.TurnPrepareResponse{TurnID: "t", HistoryInGo: body(`,"imageOffloadAt":4,"attachmentsDir":` + string(at))}
	if err := applyHistoryInGo(context.Background(), b, &p); err != nil {
		t.Fatal(err)
	}
	if b.calls != 0 || strings.Count(string(p.ModelMessages), offloadLead) != 2 || !strings.Contains(string(p.ModelMessages), "image/png") {
		t.Fatalf("node calls=%d messages=%s", b.calls, p.ModelMessages)
	}
	p = nodebridge.TurnPrepareResponse{TurnID: "t", HistoryInGo: body("")}
	if err := applyHistoryInGo(context.Background(), b, &p); err != nil || b.calls != 1 {
		t.Fatalf("no offload inputs: node calls=%d %v", b.calls, err)
	}
}
