package herdr

import "testing"

func TestPlainInline(t *testing.T) {
	for in, want := range map[string]string{
		"顺手把 **TestFlight 的审核备注**更新进去":                         "顺手把 TestFlight 的审核备注更新进去",
		"update the [README](https://x.dev/r) and *bump* the __version__": "update the README and bump the version",
		"drop ~~1.0~~ and run `go test`":                                  "drop 1.0 and run go test",
		"rename snake_case_name, 2 * 3 * 4":                               "rename snake_case_name, 2 * 3 * 4",
	} {
		if got := PlainInline(in); got != want {
			t.Errorf("PlainInline(%q) = %q, want %q", in, got, want)
		}
	}
	screen := "\u276f \x1b[2m把 **README** 更新一下\x1b[0m\n"
	if got := ClaudeSuggestion(screen); got != "把 README 更新一下" {
		t.Errorf("ClaudeSuggestion = %q", got)
	}
}
