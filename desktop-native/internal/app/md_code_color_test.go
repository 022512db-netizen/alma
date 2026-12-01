package app

import (
	"testing"
)

// A Markdown file's code blocks in the Files preview are coloured, by the
// fence's language name as people write it (```typescript, ```shell).
func TestMdPreviewCodeColored(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, lang := range []string{"typescript", "python", "shell", "go"} {
			if artFenceLang(lang) == nil {
				t.Fatalf("no language for %q", lang)
			}
		}
		const code = "const answer: number = 42 // the answer\nfunction greet(name: string) {\n  return `hi ${name}`\n}"
		lines := artTokenize(artFenceLang("typescript"), code)
		roles := map[artRole]bool{}
		for _, l := range lines {
			for _, r := range l {
				roles[r.role] = true
			}
		}
		for _, r := range []artRole{artRKeyword, artRString, artRComment, artRNumber} {
			if !roles[r] {
				t.Fatalf("typescript has no %v tokens: %v", r, roles)
			}
		}
		if c := artGithubColor(artRKeyword, dark); c == artGithubColor(artRText, dark) {
			t.Fatal("keywords drawn as plain text")
		}
		md := "# Notes\n\n```typescript\n" + code + "\n```\n\n```shell\n# build it\nexport GOOS=linux && go build -o out ./cmd/x\n```\n\n```python\ndef add(a, b):\n    \"\"\"Sum.\"\"\"\n    return a + b  # 2\n```\n"
		_, tt := mdDock(md)
		tt.SetDark(dark)
		mdSettle(tt)
		name := "md-code-light"
		if dark {
			name = "md-code-dark"
		}
		mdShot(t, tt, name)
	}
}
