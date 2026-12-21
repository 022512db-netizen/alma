package api

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// partWhole is Part.UnmarshalJSON before partCompact: Raw kept the whole part.
func partWhole(t *testing.T, b []byte) Part {
	t.Helper()
	var f partFields
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return Part{
		Type: f.Type, Text: f.Text, State: f.State,
		ToolCallID: f.ToolCallID, ToolName: f.ToolName, Input: f.Input, Output: f.Output, ErrorText: f.ErrorText,
		MediaType: f.MediaType, URL: f.URL, Filename: f.Filename, Stream: f.Stream,
		Raw: append(json.RawMessage(nil), b...),
	}
}

func TestPartCompactSameAsWhole(t *testing.T) {
	long := strings.Repeat("line \"quoted\" \\ é 😀\n", 40)
	ls, _ := json.Marshal(long)
	big := `{"file_path":"/x","content":` + string(ls) + `}`
	cases := []string{
		`{"type":"text","text":` + string(ls) + `}`,
		`{"type":"text","text":` + string(ls) + `,"state":"done","providerMetadata":{"anthropic":{"signature":"s"}}}`,
		`{ "type" : "reasoning" , "text" : ` + string(ls) + ` , "reasoningDurationMs" : 1200 }`,
		`{"text":` + string(ls) + `,"type":"text","parentToolCallId":"c9"}`,
		`{"type":"text","text":` + string(ls) + `,"approvalDecision":{"action":"deny","reason":" no "}}`,
		`{"type":"tool-Read","toolCallId":"c1","state":"output-available","input":` + big + `,"output":` + string(ls) + `}`,
		`{"type":"tool-Read","toolCallId":"c1","state":"input-available","input":` + big + `,"output":null}`,
		`{"type":"tool-Bash","toolCallId":"c2","input":` + big + `,"streamingOutput":{"stdout":"a","stderr":""},"asyncAgentLaunched":true,"parentToolCallId":"p"}`,
		`{"type":"dynamic-tool","toolName":"mcp","toolCallId":"c3","input":{},"output":` + big + `,"errorText":"e"}`,
		`{"type":"tool-genui","toolCallId":"c4","args":` + big + `,"input":null}`,
		// text on a non-text part stays in Raw: MarshalJSON writes it from Raw only.
		`{"type":"data-note","text":` + string(ls) + `,"data":` + big + `}`,
		`{"type":"text","text":null,"input":` + big + `}`,
		`{"type":"text","text":"short"}`,
		`{"type":"tool-X","input":` + big + `,"Input":{"a":1}}`,
		`{"type":"text","Text":` + string(ls) + `}`,
		`{"type":"text","text":` + string(ls) + `,"text":"again"}`,
		"{\"type\":\"text\",\"text\":\"" + strings.Repeat("ab\xff", 100) + "\"}",
		"\n {\n\t\"type\": \"text\",\n\t\"text\": " + string(ls) + "\n}\n",
		`{"type":"text","te\u0078t":` + string(ls) + `,"n":12}`,
		`{"type":"tool-X","n":-1.5e3,"b":false,"z":null,"input":[1,{"x":"]}\"{["},true,` + string(ls) + `],"output":{"a":[[],{}],"s":"}"},"t":true}`,
		`{"type":"reasoning","text":` + string(ls) + `,"providerMetadata":{"k":["{",{"\"":"}"}]},"ok":true}`,
	}
	for _, c := range cases {
		partCheckSame(t, []byte(c))
	}
}

func TestPartCompactShares(t *testing.T) {
	long, _ := json.Marshal(strings.Repeat("x", 2000))
	b := []byte(`{"type":"tool-Read","input":{"p":` + string(long) + `},"output":` + string(long) + `}`)
	var p Part
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Raw) != len(b) {
		t.Fatalf("Raw %d bytes, want %d", len(p.Raw), len(b))
	}
	// Input and output live inside Raw, capped so an append cannot write into it.
	for _, v := range []json.RawMessage{p.Input, p.Output} {
		if cap(v) != len(v) {
			t.Fatalf("value not capped: len %d cap %d", len(v), cap(v))
		}
		inside := false
		for i := range p.Raw {
			inside = inside || &p.Raw[i] == &v[0]
		}
		if !inside {
			t.Fatal("value is a copy, not a slice of Raw")
		}
	}
	before := string(p.Raw)
	_ = append(p.Input, '!')
	if string(p.Raw) != before {
		t.Fatal("append to Input wrote into Raw")
	}
	var tp Part
	tb := []byte(`{"type":"text","state":"done","text":` + string(long) + `}`)
	if err := json.Unmarshal(tb, &tp); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(tp.Raw, []byte(`"text":`)) || len(tp.Raw) > 40 {
		t.Fatalf("text part Raw still holds the text: %s", tp.Raw)
	}
}

// partCheckSame checks that the compact decode of b reads as the whole one.
func partCheckSame(t *testing.T, b []byte) {
	t.Helper()
	c := string(b)
	want := partWhole(t, b)
	var got Part
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("%.60s: %v", c, err)
	}
	if got.Type != want.Type || got.Text != want.Text || got.State != want.State || got.ToolCallID != want.ToolCallID ||
		got.ToolName != want.ToolName || !bytes.Equal(got.Input, want.Input) || !bytes.Equal(got.Output, want.Output) ||
		got.ErrorText != want.ErrorText || (got.Stream == nil) != (want.Stream == nil) {
		t.Errorf("%.60s: fields differ", c)
	}
	gj, err1 := json.Marshal(got)
	wj, err2 := json.Marshal(want)
	if err1 != nil || err2 != nil || !bytes.Equal(gj, wj) {
		t.Errorf("%.60s: marshal differs\n got %s\nwant %s", c, gj, wj)
	}
	// Every other top-level field reads the same from Raw.
	var gm, wm map[string]json.RawMessage
	_ = json.Unmarshal(got.Raw, &gm)
	_ = json.Unmarshal(want.Raw, &wm)
	for k, v := range wm {
		if k == "text" && (got.Type == "text" || got.Type == "reasoning") {
			continue
		}
		if !bytes.Equal(gm[k], v) {
			t.Errorf("%.60s: Raw[%q] = %s, want %s", c, k, gm[k], v)
		}
	}
	if len(gm) > len(wm) {
		t.Errorf("%.60s: Raw grew keys", c)
	}
	// Merge round-trips the same way.
	up := map[string]json.RawMessage{"state": json.RawMessage(`"output-error"`), "errorText": json.RawMessage(`"x"`)}
	if e1, e2 := got.Merge(up), want.Merge(up); (e1 == nil) != (e2 == nil) {
		t.Fatalf("%.60s: merge errors %v, want %v", c, e1, e2)
	} else if e1 != nil {
		return
	}
	gj, _ = json.Marshal(got)
	wj, _ = json.Marshal(want)
	if !bytes.Equal(gj, wj) {
		t.Errorf("%.60s: merge differs\n got %s\nwant %s", c, gj, wj)
	}
}

// FuzzPartCompact: any part object reads the same compact as whole.
func FuzzPartCompact(f *testing.F) {
	f.Add(`{"type":"text","text":"` + strings.Repeat("x", 300) + `"}`)
	f.Add(`{"type":"tool-X","input":{"a":["}",1]},"output":"` + strings.Repeat("y", 300) + `"}`)
	f.Fuzz(func(t *testing.T, s string) {
		var p Part
		if json.Unmarshal([]byte(s), &p) != nil {
			return
		}
		partCheckSame(t, []byte(s))
	})
}
