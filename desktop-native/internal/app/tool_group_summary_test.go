package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func TestWorkpcActivityWithoutDescription(t *testing.T) {
	var m api.Message
	pt := api.Part{Type: "tool-执行 RAW_COMMAND", State: "output-available", Input: json.RawMessage(`{"ServerName":"workpc","ToolName":"workpc_run_command","Arguments":{"command":"RAW_COMMAND","machine":"mac"}}`)}
	m.Message.Parts = []api.Part{pt}
	g := msgGroup{phases: []msgPhase{{kind: msgPhaseKind(&pt), items: []int{0}}}}
	verb, object := msgPhaseLabel(&m, &g.phases[0], false, 0)
	if got := msgActivityDescription(&m, &g); got == "" || got != verb+" "+object || g.phases[0].kind != "running" {
		t.Fatalf("unexpected fallback: %q", got)
	}
}

func TestWorkpcActivityMatchesNative(t *testing.T) {
	const desc = "核对模型解析"
	for _, pair := range []struct {
		op, native, args, want string
	}{
		{"run_command", "Bash", `{"command":"RAW_COMMAND","description":"核对模型解析"}`, `{"command":"RAW_COMMAND","description":"核对模型解析"}`},
		{"read_file", "Read", `{"path":"model.ts"}`, `{"file_path":"model.ts"}`},
		{"write_file", "Write", `{"path":"model.ts","content":"ok"}`, `{"file_path":"model.ts","content":"ok"}`},
		{"edit_file", "Edit", `{"path":"model.ts","target":"a","replacement":"b"}`, `{"file_path":"model.ts","old_string":"a","new_string":"b"}`},
		{"grep", "Grep", `{"pattern":"acp"}`, `{"pattern":"acp"}`},
		{"find_files", "Glob", `{"pattern":"*.go"}`, `{"pattern":"*.go"}`},
		{"list_dir", "LS", `{"path":"src"}`, `{"file_path":"src"}`},
	} {
		body := `{"ServerName":"workpc","ToolName":"workpc_` + pair.op + `","Arguments":` + pair.args + `}`
		for _, state := range []string{"input-available", "approval-requested", "output-available", "output-error"} {
			native := api.Part{Type: "tool-" + pair.native, Input: json.RawMessage(pair.want), State: state}
			for _, pt := range []api.Part{
				{Type: "tool-执行 RAW_COMMAND", Input: json.RawMessage(body), State: state},
				{Type: "dynamic-tool", ToolName: "ACP", Input: json.RawMessage(`{"args":` + body + `}`), State: state},
			} {
				if msgPhaseKind(&pt) != msgPhaseKind(&native) || msgRowFor(&pt) != msgRowFor(&native) {
					t.Fatalf("%s %s: %+v vs %+v", pair.op, state, msgRowFor(&pt), msgRowFor(&native))
				}
				if pair.native == "Bash" {
					var m api.Message
					m.Message.Parts = []api.Part{{Type: "text", Text: "before"}, pt, {Type: "text", Text: "after"}}
					g := msgGroup{phases: []msgPhase{{kind: "running", items: []int{1}}}}
					if got := msgActivityDescription(&m, &g); got != desc {
						t.Fatalf("activity description = %q", got)
					}
					g.phases[0].items = []int{1, 1}
					if msgActivityDescription(&m, &g) != "" {
						t.Fatal("a single description cannot represent multiple calls")
					}
				}
			}
		}
	}
}

func TestHdcStepKindAndReadableFallback(t *testing.T) {
	i18n.SetLanguage("en")
	if got := hdcStepKind("mcp_tools_bash"); got != "command" {
		t.Fatalf("mcp_tools_bash = %q", got)
	}
	if got := hdcStepKind("mcp_tools_read"); got != "read" {
		t.Fatalf("mcp_tools_read = %q", got)
	}
	if got := hdcStepKind("default_api:edit_file"); got != "edit" {
		t.Fatalf("default_api:edit_file = %q", got)
	}
	if got := hdcStepKind("grep_search"); got != "search" {
		t.Fatalf("grep_search = %q", got)
	}
	if got := hdcStepKind("read_url_content"); got != "web" {
		t.Fatalf("read_url_content = %q", got)
	}

	// Single unclassified tool uses its summary instead of "1 other step".
	if got := hdcStepsSummary([]*herdr.ToolCall{{Name: "mcp_tools_codemode", Summary: "Inspect step grouping"}}); got != "Inspect step grouping" {
		t.Fatalf("single summary fallback = %q", got)
	}
	// Multiple calls to the same unclassified tool name collapse cleanly.
	if got := hdcStepsSummary([]*herdr.ToolCall{
		{Name: "mcp_tools_codemode"},
		{Name: "mcp_tools_codemode"},
		{Name: "mcp_tools_codemode"},
	}); got != "Codemode ×3" {
		t.Fatalf("same-tool fallback = %q", got)
	}
}

func TestTgsBatchFetchAndWSEvents(t *testing.T) {
	i18n.SetLanguage("zh")
	t.Cleanup(func() { i18n.SetLanguage("en") })

	var herdrCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/herdr/step-summaries":
			herdrCalls.Add(1)
			var body struct {
				Groups []struct {
					SegmentKey string `json:"segment_key"`
				} `json:"groups"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sums := map[string]api.ToolGroupSummaryText{}
			for _, g := range body.Groups {
				sums[g.SegmentKey] = api.ToolGroupSummaryText{
					En: "Inspect git log and build files",
					Zh: "检查提交记录并核对构建文件",
					Ja: "履歴とビルド設定を確認",
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"summaries": sums, "pending": []string{}})
		case "/api/tool-group-summary/batch":
			var body struct {
				Segments []struct {
					SegmentKey string `json:"segmentKey"`
				} `json:"segments"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sums := map[string]api.ToolGroupSummaryText{}
			for _, s := range body.Segments {
				sums[s.SegmentKey] = api.ToolGroupSummaryText{
					En: "Read schema and run unit tests",
					Zh: "阅读数据库结构并运行单元测试",
					Ja: "スキーマを読みテストを実行",
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"summaries": sums, "pending": []string{}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	a := &App{ctx: context.Background(), client: api.NewClient(srv.URL)}
	sel := &hdcSel{HostID: "local", Backend: herdr.NewChatBackend("local", srv.URL), Pane: herdr.ChatPane{ID: "p1", SessionID: "s1"}}
	items := []herdr.ChatItem{
		{ID: "k1", Kind: herdr.KindThinking, Text: "Checking build"},
		{ID: "t1", Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: "agy:1:0", Name: "mcp_tools_codemode", Summary: "Inspect", Done: true}},
	}
	// Unsettled group never triggers an HTTP request.
	if got := a.tgsHerdrFor(sel, items, false); got != "" {
		t.Fatalf("unsettled returned %q", got)
	}
	// Settled group triggers one debounced batch fetch and caches the result.
	_ = a.tgsHerdrFor(sel, items, true)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got := a.tgsHerdrFor(sel, items, true); got == "检查提交记录并核对构建文件" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := a.tgsHerdrFor(sel, items, true); got != "检查提交记录并核对构建文件" {
		t.Fatalf("herdr cached summary = %q", got)
	}
	if herdrCalls.Load() != 1 {
		t.Fatalf("herdrCalls = %d, want 1", herdrCalls.Load())
	}

	// Alma Chat segment resolves via batch and updates via WS event.
	msg := &api.Message{
		ID:       "m1",
		ThreadID: "th1",
		Message: api.UIMessage{
			Role: "assistant",
			Parts: []api.Part{
				{Type: "tool-Read", ToolCallID: "tc1", State: "output-available"},
				{Type: "tool-Bash", ToolCallID: "tc2", State: "output-available"},
			},
		},
	}
	grp := &msgGroup{kind: msgGroupActivity, phases: []msgPhase{{kind: "exploring", items: []int{0}}, {kind: "running", items: []int{1}}}}
	_ = a.tgsAlmaFor(msg, grp, true)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got := a.tgsAlmaFor(msg, grp, true); got == "阅读数据库结构并运行单元测试" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := a.tgsAlmaFor(msg, grp, true); got != "阅读数据库结构并运行单元测试" {
		t.Fatalf("alma cached summary = %q", got)
	}

	// WS event updates cache immediately.
	wsKey := tgsSegmentKey("alma", []string{"tc9"})
	if got := tgsSegmentKey("alma", []string{"call-1", "call-2"}); got != "alma:2ed1c6d10b2a82e1" {
		t.Fatalf("unexpected desktop alma vector: %q", got)
	}
	if got := tgsSegmentKey("herdr", []string{"agy:1:0", "agy:2:0"}); got != "herdr:e43acf8b7131a4a5" {
		t.Fatalf("unexpected desktop herdr vector: %q", got)
	}
	a.tgsOnAlmaEvent(json.RawMessage(`{"segmentKey":"` + wsKey + `","summaries":{"en":"Live update","zh":"实时推送摘要","ja":"ライブ更新"}}`))
	msg2 := &api.Message{ID: "m2", ThreadID: "th1", Message: api.UIMessage{Parts: []api.Part{{Type: "tool-Bash", ToolCallID: "tc9"}}}}
	grp2 := &msgGroup{kind: msgGroupActivity, phases: []msgPhase{{kind: "running", items: []int{0}}}}
	if got := a.tgsAlmaFor(msg2, grp2, true); got != "实时推送摘要" {
		t.Fatalf("ws summary = %q", got)
	}
}
