package skills

import (
	"fmt"
	"strings"
	"testing"
)

// benchSkillMd is a SKILL.md the size of an average one on a long-used
// computer (about 12 KB: frontmatter, then markdown with code blocks).
func benchSkillMd() string {
	var b strings.Builder
	b.WriteString("---\nname: release-flow\ndescription: Ships a release end to end; use when the user asks to release, tag or publish.\nallowed-tools: Bash, Read\nmetadata:\n  version: 3\n---\n\n# Release flow\n\n")
	for i := 0; b.Len() < 12_000; i++ {
		fmt.Fprintf(&b, "## Step %d\n\nRun `pnpm verify:release --version 0.4.%d` and check that every feed answers --- then go on.\n\n```sh\ngit tag v0.4.%d && git push origin v0.4.%d\n```\n\n", i, i, i, i)
	}
	return b.String()
}

func BenchmarkParseSkillMd(b *testing.B) {
	s := benchSkillMd()
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	for b.Loop() {
		if _, _, ok := parseSkillMd(s); !ok {
			b.Fatal("no parse")
		}
	}
}
