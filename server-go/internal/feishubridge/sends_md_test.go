package feishubridge

import (
	"strings"
	"testing"
)

// A reply's Markdown is a post Feishu / Lark render (Discord: closedai777).
func TestMdContent(t *testing.T) {
	c, ok := mdContent("## Plan\n- **one**\n```sh\n# not a heading\n```\n### Done ##")
	want := `{"zh_cn":{"content":[[{"tag":"md","text":"**Plan**\n- **one**\n` + "```" + `sh\n# not a heading\n` + "```" + `\n**Done**"}]]}}`
	if !ok || c != want {
		t.Fatalf("content:\n%s\nwant:\n%s", c, want)
	}
	if _, ok := mdContent(strings.Repeat("中", 10000)); ok {
		t.Fatal("30 KB of text fits no post")
	}
}
