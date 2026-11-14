//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// TestCtTtsSplitB56 posts a corpus to POST /api/tts/speech/split (B56):
// markdown stripping (code, tables, headings, lists, quotes, links,
// emphasis), line anchors at \r and U+2028, Unicode spaces in URLs and
// ranges, acronyms, dashes and interpuncts, emoji, brackets, long zh/en
// chunks, and the 400s. Node, Go, go-proxy and TURNS share one golden.
func TestCtTtsSplitB56(t *testing.T) {
	c := newClient(t)
	c.hdr.Set("Content-Type", "application/json")
	corpus := []string{
		"",
		"   ",
		"Hello world. How are you? I'm fine!",
		"你好世界。今天天气很好！你呢？",
		"# Title\n\nSome **bold** and *italic* and `code` text.",
		"```js\nconsole.log(1)\n```\nAfter code.",
		"| a | b |\n|---|---|\n| 1 | 2 |\nAfter table.",
		"- item one\n- item two\n1. first\n2. second",
		"> quoted line\n> another\nplain",
		"See [the docs](https://example.com/a?b=c) and ![img](x.png).",
		"Visit https://example.com/path now.",
		"Visit https://example.com/ path now.",
		"Pages 10-20 and 3–5 and 1 - 2.",
		"Use the API and CLI tools via HTTP and JSON.",
		"Wait — really? Yes – no — maybe.",
		"张三·李四·王五",
		"Emoji 😀 test 🎉 done.",
		"Brackets (a) [b] {c} 「d」 【e】 (f).",
		"line one\rline two\r# heading\rafter",
		"line one # heading - item",
		"para one\n\n\npara two\n\npara three",
		"~~struck~~ __under__ ***both***",
		"<div>html</div> tag &amp; entity",
		"Mixed 中文 and English sentences. 这里是第二句。And a third!",
		strings.Repeat("这是一个很长的中文句子，没有句号", 20),
		strings.Repeat("This is a long English clause, with commas ", 20),
		strings.Repeat("word ", 300),
		"Dr. Smith went to Washington. He said: \"Hi.\" Then left...",
		"1. 2. 3.",
		"...!!!???",
		"Tab\tseparated\tvalues　ideographic space",
		"Footnote[^1] and math $x^2$ and $$y$$.",
		"* * *\n---\n___\nafter rules",
		"#hashtag not heading\n#  real heading",
		"`` nested `tick` ``",
		"áccent combining and ﬁ ligature",
	}
	var lines []string
	for i, text := range corpus {
		// route: POST /api/tts/speech/split
		r := c.post("/api/tts/speech/split", map[string]any{"text": text}).Want(200)
		lines = append(lines, fmt.Sprintf("%d %s", i, r.Body))
	}
	for _, raw := range []string{`{}`, `{"text":null}`, `{"text":5}`, `{"text":["a"]}`, ``} {
		r := c.post("/api/tts/speech/split", []byte(raw))
		lines = append(lines, fmt.Sprintf("raw %q %d %s", raw, r.Status, r.Body))
	}
	var extra map[string]any
	r := c.post("/api/tts/speech/split", map[string]any{"text": "One. Two.", "lang": "zh", "x": 1}).Want(200)
	json.Unmarshal(r.Body, &extra)
	lines = append(lines, fmt.Sprintf("extra %v", extra))
	goldenCompare(t, "tts_split_b56.golden", lines)
}
