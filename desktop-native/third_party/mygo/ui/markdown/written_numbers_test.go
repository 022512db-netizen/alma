package markdown

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// WrittenNumbers (alma patch): 1. 3. 5. keeps 1, 3, 5, outside markers and
// inside ones alike; without it the list counts up from its first number.
func TestWrittenNumbers(t *testing.T) {
	src := "1. A\n3. C\n5. E\n"
	for _, inside := range []bool{false, true} {
		for _, written := range []bool{false, true} {
			th := DefaultTheme(ui.LightTheme())
			th.InsideMarkers, th.WrittenNumbers = inside, written
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Width(400).Children(func() { View(c, src, &Options{Theme: th}) })
			}, 400, 300)
			tt.Frame()
			all := strings.Join(tt.Texts(), "|")
			has5 := strings.Contains(all, "5.")
			has2 := strings.Contains(all, "2.")
			if written && (!has5 || has2) || !written && (has5 || !has2) {
				t.Errorf("inside=%v written=%v: %q", inside, written, all)
			}
		}
	}
}
