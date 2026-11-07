package app

import "testing"

func TestX3TermWords(t *testing.T) {
	// Where Chromium's dictionary splits Han text, or puts an emoji with
	// the word before it, the native screen keeps script runs.
	residual := map[string]bool{"中文字符": true, "中文字符 ": true, "🙂": true}
	for _, c := range x3ChromiumWords {
		rs := []rune(c.line)
		if len(rs) != len(c.mac) || len(rs) != len(c.win) {
			t.Fatalf("%q: %d runes, %d/%d measured", c.line, len(rs), len(c.mac), len(c.win))
		}
		for i := range rs {
			for _, w := range []struct {
				want     string
				trailing bool
			}{{c.mac[i], false}, {c.win[i], true}} {
				f, e := x3WordAtOn(rs, i, w.trailing)
				got := string(rs[f:e])
				if got != w.want && !residual[got] && !residual[string(rs[i])] {
					t.Errorf("%q at %d (%q, windows %v): got %q, Chromium %q", c.line, i, string(rs[i]), w.trailing, got, w.want)
				}
			}
		}
	}
	if f, e := hdtWordAt([]rune("cat README.md"), 5); f != 4 || e != 10 && e != 11 {
		t.Errorf("README.md: %d..%d", f, e)
	}
}
