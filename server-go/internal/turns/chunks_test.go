package turns

import (
	"iter"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

func chunkSeq(cs ...ai.UIMessageChunk) iter.Seq2[ai.UIMessageChunk, error] {
	return func(yield func(ai.UIMessageChunk, error) bool) {
		for _, c := range cs {
			if !yield(c, nil) {
				return
			}
		}
	}
}

func chunkTypes(src iter.Seq2[ai.UIMessageChunk, error]) []string {
	var out []string
	for c := range src {
		out = append(out, c.Type+":"+c.ID)
	}
	return out
}

func TestRepairUIMessageChunks(t *testing.T) {
	c := func(typ, id string) ai.UIMessageChunk { return ai.UIMessageChunk{Type: typ, ID: id} }
	cases := []struct {
		name string
		in   []ai.UIMessageChunk
		want []string
	}{
		{"well-formed passes through",
			[]ai.UIMessageChunk{c("start", ""), c("text-start", "a"), c("text-delta", "a"), c("text-end", "a"), c("finish", "")},
			[]string{"start:", "text-start:a", "text-delta:a", "text-end:a", "finish:"}},
		{"orphan delta opens the part",
			[]ai.UIMessageChunk{c("text-delta", "fc_1"), c("text-delta", "fc_1"), c("text-end", "fc_1")},
			[]string{"text-start:fc_1", "text-delta:fc_1", "text-delta:fc_1", "text-end:fc_1"}},
		{"orphan end is dropped",
			[]ai.UIMessageChunk{c("reasoning-end", "r"), c("text-start", "a"), c("text-end", "a"), c("text-end", "a")},
			[]string{"text-start:a", "text-end:a"}},
		{"step boundary forgets open parts",
			[]ai.UIMessageChunk{c("text-start", "a"), c("finish-step", ""), c("text-delta", "a"), c("reasoning-delta", "a")},
			[]string{"text-start:a", "finish-step:", "text-start:a", "text-delta:a", "reasoning-start:a", "reasoning-delta:a"}},
	}
	for _, tc := range cases {
		got := chunkTypes(repairUIMessageChunks(chunkSeq(tc.in...)))
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestStripUnpersistedResponseItemIDs(t *testing.T) {
	po := func(kv ...any) provider.ProviderOptions {
		return provider.ProviderOptions{"openai": jsjson.Obj(kv...)}
	}
	keys := statelessResponseProviderKeys(provider.ProviderOptions{
		"openai": jsjson.Obj("store", false), "other": jsjson.Obj("store", true), "x": nil,
	})
	if !reflect.DeepEqual(keys, []string{"openai"}) {
		t.Fatalf("keys %v", keys)
	}
	msgs := []ai.ModelMessage{
		{Role: "user", Parts: []ai.ModelPart{{Type: "text", Text: "hi", ProviderOptions: po("itemId", "u")}}},
		{Role: "assistant", Parts: []ai.ModelPart{
			{Type: "reasoning", Text: "r", ProviderOptions: po("itemId", "rs_1", "reasoningEncryptedContent", "e")},
			{Type: "text", Text: "a", ProviderOptions: po("itemId", "msg_1", "phase", "final")},
			{Type: "tool-call", ToolCallID: "c", ToolName: "x", ProviderOptions: po("itemId", "fc_1")},
			{Type: "custom", Kind: "openai.compaction", ProviderOptions: po("itemId", "cmp_1")},
		}},
	}
	before, _ := jsjson.Marshal(msgs)
	out := stripUnpersistedResponseItemIDs(msgs, keys)
	after, _ := jsjson.Marshal(msgs)
	if string(before) != string(after) {
		t.Fatal("input mutated")
	}
	a := out[1].Parts
	if !a[0].ProviderOptions["openai"].Has("itemId") || !a[3].ProviderOptions["openai"].Has("itemId") {
		t.Fatal("reasoning/compaction ids must stay")
	}
	if a[1].ProviderOptions["openai"].Has("itemId") || a[1].ProviderOptions["openai"].GetString("phase") != "final" || a[2].ProviderOptions["openai"].Has("itemId") {
		t.Fatalf("ids not stripped: %v", a)
	}
	if !out[0].Parts[0].ProviderOptions["openai"].Has("itemId") {
		t.Fatal("user message touched")
	}
	// Nothing to strip (or no stateless key): the same slice comes back.
	if again := stripUnpersistedResponseItemIDs(out, keys); &again[0] != &out[0] {
		t.Fatal("unchanged input should be returned as is")
	}
	if same := stripUnpersistedResponseItemIDs(msgs, nil); &same[0] != &msgs[0] {
		t.Fatal("no keys should return input")
	}
}

func TestTrackerUTF16(t *testing.T) {
	if utf16Len("a😀é") != 4 || utf16From("a😀é", 1) != "😀é" || utf16From("a😀é", 3) != "é" || utf16From("a😀é", 2) != "😀é" || utf16From("ab", 5) != "" {
		t.Fatal("utf16 helpers")
	}
	var tr tracker
	tr.init([]ai.UIMessagePart{{Type: "text", Text: "你好😀", State: "streaming"}})
	ds := tr.deltas("m", "t", []ai.UIMessagePart{{Type: "text", Text: "你好😀世界", State: "streaming"}})
	if len(ds) != 1 {
		t.Fatalf("deltas %v", ds)
	}
	b, _ := jsjson.Marshal(ds[0])
	if !strings.Contains(string(b), `"text":"世界"`) {
		t.Fatalf("delta %s", b)
	}
	// djb2 walks UTF-16 code units like charCodeAt: "😀" is 0xD83D 0xDE00.
	h := int32(5381)
	for _, c := range []int32{0xD83D, 0xDE00} {
		h = int32(uint32(h)*33) ^ c
	}
	if djb2([]byte("😀")) != int(uint32(h)) {
		t.Fatal("djb2 must hash UTF-16 units")
	}
}
