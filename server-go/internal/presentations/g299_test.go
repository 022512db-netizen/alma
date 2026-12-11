package presentations

import (
	"runtime"
	"testing"
)

// G299: which outputPath spellings Go relativizes as Node does.
func TestG299AbsOutput(t *testing.T) {
	cases := map[string]bool{"/w/d.pptx": true, "d.pptx": false}
	if runtime.GOOS == "windows" {
		cases = map[string]bool{`C:\w\d.pptx`: true, `c:/w/d.pptx`: true, `\\srv\share\d.pptx`: true,
			`\w\d.pptx`: false, "/w/d.pptx": false, `C:d.pptx`: false, `\\?\C:\w\d.pptx`: false, "d.pptx": false}
	}
	for p, want := range cases {
		if got := absOutput(p); got != want {
			t.Errorf("absOutput(%q) = %v", p, got)
		}
	}
}
