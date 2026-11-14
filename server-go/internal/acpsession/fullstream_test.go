package acpsession

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// testdata/acp_stream_golden.json is processACPFullStream (server.ts) run by
// node over testdata/acp_stream_cases.json, with the same session-manager
// lookups and side-channel results stubbed in.

type streamCase struct {
	Name          string                       `json:"name"`
	Parts         []json.RawMessage            `json:"parts"`
	SideChannel   map[string]SideChannelResult `json:"sideChannel"`
	Parents       map[string]string            `json:"parents"`
	Async         []string                     `json:"async"`
	TaskSessions  map[string]string            `json:"taskSessions"`
	SubagentReads map[string][][]SubagentBlock `json:"subagentReads"`
}

func (r *SideChannelResult) UnmarshalJSON(b []byte) error {
	var v struct {
		Output  any  `json:"output"`
		IsError bool `json:"isError"`
	}
	err := json.Unmarshal(b, &v)
	r.Output, r.IsError = v.Output, v.IsError
	return err
}

type scriptedReader struct {
	reads [][]SubagentBlock
	n     int
}

func (r *scriptedReader) ReadBlocks() []SubagentBlock {
	defer func() { r.n++ }()
	if r.n < len(r.reads) {
		return r.reads[r.n]
	}
	return nil
}

func streamPartOf(t *testing.T, raw json.RawMessage) ai.StreamPart {
	var m struct {
		Type, ID, Text, Delta, ToolName, ToolCallID string
		ProviderExecuted                            *bool
		File                                        *ai.GeneratedFile
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	obj := jsonObj(t, raw)
	p := ai.StreamPart{Type: m.Type, ID: m.ID, Text: m.Text, Delta: m.Delta, ToolName: m.ToolName, ToolCallID: m.ToolCallID,
		ProviderExecuted: m.ProviderExecuted, File: m.File}
	if v, ok := obj.Get("input"); ok {
		p.Input = v
	}
	if v, ok := obj.Get("output"); ok {
		p.Output = v
	}
	if v, ok := obj.Get("error"); ok {
		p.Error = v
	}
	return p
}

func jsonObj(t *testing.T, raw []byte) *jsjson.Object {
	v, err := jsjson.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsjson.Object)
}

func normalize(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestProcessFullStreamGolden(t *testing.T) {
	var cases []streamCase
	var golden []struct {
		Name    string `json:"name"`
		Yields  []any  `json:"yields"`
		OnError int    `json:"onError"`
		Error   *string
	}
	for f, dst := range map[string]any{"testdata/acp_stream_cases.json": &cases, "testdata/acp_stream_golden.json": &golden} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, dst); err != nil {
			t.Fatal(f, err)
		}
	}
	if len(cases) != len(golden) {
		t.Fatal("golden is stale")
	}
	for i, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			side := NewSideChannel()
			for k, v := range c.SideChannel {
				side.Record(k, v)
			}
			readers := map[string]*scriptedReader{}
			onErr := 0
			d := StreamDeps{
				ToolParent:    func(id string) string { return c.Parents[id] },
				IsAsyncLaunch: func(id string) bool { return slices.Contains(c.Async, id) },
				TaskSession:   func(id string) string { return c.TaskSessions[id] },
				SideChannel:   side,
				SubagentReader: func(_, tid string) interface{ ReadBlocks() []SubagentBlock } {
					r := &scriptedReader{reads: c.SubagentReads[tid]}
					readers[tid] = r
					return r
				},
				OnError: func(error) { onErr++ },
			}
			stream := func(yield func(ai.StreamPart) bool) {
				for _, raw := range c.Parts {
					if !yield(streamPartOf(t, raw)) {
						return
					}
				}
			}
			var yields []any
			err := ProcessFullStream(stream, d, func(m ai.UIMessage) bool {
				yields = append(yields, normalize(t, map[string]any{"role": m.Role, "parts": m.Parts}))
				return true
			})
			g := golden[i]
			if g.Name != c.Name {
				t.Fatal("golden order")
			}
			if len(yields) != len(g.Yields) {
				t.Fatalf("%d yields, want %d", len(yields), len(g.Yields))
			}
			for j := range yields {
				if !reflect.DeepEqual(yields[j], g.Yields[j]) {
					a, _ := json.Marshal(yields[j])
					b, _ := json.Marshal(g.Yields[j])
					t.Fatalf("yield %d:\n got %s\nwant %s", j, a, b)
				}
			}
			if onErr != g.OnError {
				t.Fatalf("onError %d, want %d", onErr, g.OnError)
			}
			if (err == nil) != (g.Error == nil) || err != nil && err.Error() != *g.Error {
				t.Fatalf("err %v, want %v", err, g.Error)
			}
		})
	}
}

func TestSideChannelAndSettle(t *testing.T) {
	c := NewSideChannel()
	c.Record("a", SideChannelResult{Output: "x"})
	if r, ok := c.Get("a_dup_3"); !ok || r.Output != "x" {
		t.Fatal("dup base")
	}
	for i := range maxSideChannelResults + 5 {
		c.Record(string(rune('A'+i%26))+jsjson.FormatNumber(float64(i)), SideChannelResult{})
	}
	if _, ok := c.Get("a"); ok || len(c.m) != maxSideChannelResults {
		t.Fatal("not bounded")
	}
	if s := SettleUnfinishedToolPart("output-available", "o", nil); s.State != "output-available" || s.Output != "o" {
		t.Fatal(s)
	}
	if s := SettleUnfinishedToolPart("input-available", "kept", nil); s.State != "output-available" || s.Output != "kept" {
		t.Fatal(s)
	}
	if s := SettleUnfinishedToolPart("input-available", "", nil); s.State != "output-error" || s.ErrorText != NoToolResultRecorded || s.Output != nil {
		t.Fatal(s)
	}
	if s := SettleUnfinishedToolPart("input-streaming", nil, &SideChannelResult{Output: "bad", IsError: true}); s.ErrorText != "bad" {
		t.Fatal(s)
	}
	if s := SettleUnfinishedToolPart("input-streaming", nil, &SideChannelResult{}); s.State != "output-available" || s.Output != "" {
		t.Fatal(s)
	}
}
