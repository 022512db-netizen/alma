package turns

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// TestG270ApplyMCPBinary: a replayed MCP result with an image (and an
// audio item) goes through getMCPToolSet's toModelOutput, the offload and
// the strip in Go; Node is never asked. Fixture data is fake base64.
func TestG270ApplyMCPBinary(t *testing.T) {
	out := `{"content":[{"type":"text","text":"shot"},{"type":"image","data":"` + g269PNG + `","mimeType":"image/png"},` +
		`{"type":"audio","data":"AA==","mimeType":"audio/wav"},{"type":"resource","resource":{"uri":"x://b","blob":"AA==","mimeType":"image/gif"}}]}`
	part := `{"type":"tool-srv__shot","toolCallId":"c1","state":"output-available","input":{},"output":` + out + `}`
	body := func(vision string) json.RawMessage {
		return json.RawMessage(`{"messages":` + g269Msgs(part) + `,"readTools":[],"mcpTools":["srv__shot"],"visionInput":` + vision +
			`,"galleryCacheDir":"","imageOffloadAt":100,"attachmentsDir":` + mustJSON(t, t.TempDir()) + `}`)
	}
	for _, c := range []struct {
		vision string
		image  bool
		notice string
	}{
		{"false", false, toolImageNoticeUnsupported},
		{"null", false, toolImageNoticeUnconfirmed},
		{"true", true, ""},
	} {
		b := &fakeHistoryNodeBridge{out: json.RawMessage(`[{"role":"user","content":"node"}]`)}
		p := nodebridge.TurnPrepareResponse{TurnID: "t", HistoryInGo: body(c.vision)}
		if err := applyHistoryInGo(context.Background(), b, &p); err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		got := string(p.ModelMessages)
		if b.calls != 0 || strings.Contains(got, "image/png") != c.image || strings.Contains(got, "image/gif") != c.image ||
			!strings.Contains(got, "audio/wav") || strings.Contains(got, `"filename":"x://b"`) != c.image || !strings.Contains(got, c.notice) {
			t.Errorf("%+v: node=%d %s", c, b.calls, got)
		}
	}
}
