package turns

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/provider"
)

func thinkView(deltas []string) []string {
	src := func(yield func(provider.StreamPart) bool) {
		parts := []provider.StreamPart{{Type: provider.StreamTextStart, ID: "t"}}
		for _, d := range deltas {
			parts = append(parts, provider.StreamPart{Type: provider.StreamTextDelta, ID: "t", Delta: d})
		}
		parts = append(parts, provider.StreamPart{Type: provider.StreamTextEnd, ID: "t"}, provider.StreamPart{Type: provider.StreamFinish})
		for _, p := range parts {
			if !yield(p) {
				return
			}
		}
	}
	var out []string
	for p := range thinkStream(src) {
		switch p.Type {
		case provider.StreamTextDelta, provider.StreamReasoningDelta:
			k := "text"
			if p.Type == provider.StreamReasoningDelta {
				k = "reasoning"
			}
			if n := len(out); n > 0 && strings.HasPrefix(out[n-1], k+":"+p.ID+":") {
				out[n-1] += p.Delta
			} else {
				out = append(out, k+":"+p.ID+":"+p.Delta)
			}
		case provider.StreamFinish:
		default:
			out = append(out, p.Type+":"+p.ID)
		}
	}
	return out
}

func chunks(s string, n int) []string {
	rs := []rune(s)
	var out []string
	for i := 0; i < len(rs); i += n {
		out = append(out, string(rs[i:min(i+n, len(rs))]))
	}
	return out
}

// TestThinkStream mirrors electron/think-tags.test.ts (Discord: xiaoyumuxi).
func TestThinkStream(t *testing.T) {
	cases := []struct {
		name   string
		deltas []string
		want   []string
	}{
		{"a <thinking> opening a line", chunks("好的。\n<thinking>**Reproducing FIFO timeout**</thinking>刚定位到两个包超时", 3), []string{
			"text-start:t", "text:t:好的。\n", "text-end:t",
			"reasoning-start:t-think-0", "reasoning:t-think-0:**Reproducing FIFO timeout**", "reasoning-end:t-think-0",
			"text-start:t-t1", "text:t-t1:刚定位到两个包超时", "text-end:t-t1",
		}},
		{"<think> at the very start", []string{"<thi", "nk>plan</th", "ink>\n\nanswer"}, []string{
			"reasoning-start:t-think-0", "reasoning:t-think-0:plan", "reasoning-end:t-think-0",
			"text-start:t-t1", "text:t-t1:answer", "text-end:t-t1",
		}},
		{"a tag mentioned inside a line", []string{"Use `<think>` tags, e.g. a <thinking> block."}, []string{
			"text-start:t", "text:t:Use `<think>` tags, e.g. a <thinking> block.", "text-end:t",
		}},
		{"a line that only starts like a tag", []string{"a\n<th", "ead>x"}, []string{"text-start:t", "text:t:a\n<thead>x", "text-end:t"}},
		{"an unclosed tag", []string{"<thinking>still going"}, []string{
			"reasoning-start:t-think-0", "reasoning:t-think-0:still going", "reasoning-end:t-think-0",
		}},
		{"no tags", []string{"hello ", "world"}, []string{"text-start:t", "text:t:hello world", "text-end:t"}},
	}
	for _, c := range cases {
		if got := thinkView(c.deltas); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestSplitThinkText(t *testing.T) {
	got := splitThinkText("<think>a</think>\nb\n<thinking>c</thinking>d")
	want := []thinkPiece{{"reasoning", "a"}, {"text", "b\n"}, {"reasoning", "c"}, {"text", "d"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	s := newThinkSplitter()
	if got := s.push("<thinking>ab</thi"); !reflect.DeepEqual(got, []thinkPiece{{kind: "open"}, {"reasoning", "ab"}}) {
		t.Fatalf("held: %+v", got)
	}
	if got := s.push("nking>c"); !reflect.DeepEqual(got, []thinkPiece{{kind: "close"}, {"text", "c"}}) {
		t.Fatalf("closed: %+v", got)
	}
}

// TestThinkTagsMirrorsNode: the Node half still takes the same tags.
func TestThinkTagsMirrorsNode(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "think-tags.ts"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{"['<thinking>', '</thinking>'],", "['<think>', '</think>'],", "this.buf.slice(j + this.close.length).replace(/^\\n+/, '')"} {
		if !strings.Contains(src, want) {
			t.Errorf("electron/think-tags.ts lost %q", want)
		}
	}
}
