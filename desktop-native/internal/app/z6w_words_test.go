package app

import (
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
)

// z6wText is the text between two [row, rune] places, rows joined by
// "\n" (empty rows have no line box in Chromium, so they add none).
func z6wText(rows [][]rune, from, to [2]int) string {
	if from[0] == to[0] {
		return string(rows[from[0]][from[1]:to[1]])
	}
	parts := []string{string(rows[from[0]][from[1]:])}
	for r := from[0] + 1; r < to[0]; r++ {
		if len(rows[r]) > 0 {
			parts = append(parts, string(rows[r]))
		}
	}
	if to[0] < len(rows) {
		parts = append(parts, string(rows[to[0]][:to[1]]))
	}
	return strings.Join(parts, "\n")
}

// TestZ6WChromiumWords: every rune of every probe row, double-clicked on
// its left (30%) and right (70%) half, takes the text Chromium 151 took
// (testdata/z6w_words_{mac,win}.json; Linux matched macOS;
// z6w_words_nfkc_mac.json is text ICU NFKC-normalizes for the CJ
// dictionary: halfwidth katakana, Kangxi radicals, compatibility
// ideographs).
func TestZ6WChromiumWords(t *testing.T) {
	for _, os_ := range []string{"mac", "win", "nfkc_mac"} {
		raw, err := os.ReadFile("testdata/z6w_words_" + os_ + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var d struct {
			Lines []string
			Sel   [][][2]*string
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatal(err)
		}
		rows := make([][]rune, len(d.Lines))
		for i, l := range d.Lines {
			rows[i] = []rune(l)
		}
		bad := 0
		for li, sel := range d.Sel {
			for ci, sides := range sel {
				for side, want := range sides {
					if want == nil {
						continue
					}
					f, e := z6wWordSpan(rows, li, ci, side == 1, os_ == "win")
					if got := z6wText(rows, f, e); got != *want {
						bad++
						t.Errorf("%s %q rune %d %q side %d: got %q, Chromium %q", os_, d.Lines[li], ci, string(rows[li][ci]), side, got, *want)
					}
				}
			}
		}
		if bad > 0 {
			t.Logf("%s: %d mismatches", os_, bad)
		}
	}
}

// TestZ6WX3Words: x3's earlier probe (left-half clicks) has no residuals
// left.
func TestZ6WX3Words(t *testing.T) {
	for _, c := range x3ChromiumWords {
		rs := []rune(c.line)
		for i := range rs {
			for k, want := range []string{c.mac[i], c.win[i]} {
				f, e := z6wWordSpan([][]rune{rs}, 0, i, false, k == 1)
				if got := string(rs[f[1]:e[1]]); got != want {
					t.Errorf("%q at %d (windows %v): got %q, Chromium %q", c.line, i, k == 1, got, want)
				}
			}
		}
	}
}

func TestZ6WCJBreaks(t *testing.T) {
	for in, want := range map[string]string{
		"中华人民共和国成立了":   "中华|人民|共和国|成立|了",
		"私は東京に住んでいます":  "私|は|東京|に|住|んで|い|ます",
		"はじめまして":       "はじめまして",
		"ファイルが見つかりません": "ファイル|が|見|つ|か|り|ま|せん",
		"ｶﾀｶﾅ":         "ｶﾀｶﾅ",
		"上海市长江大桥":      "上海市|长江|大|桥",
		"数据库连接失败":      "数据|库|连接|失败",
		"東京スカイツリー":     "東京|スカイ|ツリー",
		"文件不存在或者已经被删除": "文件|不存在|或者|已经|被|删除",
		"人工智能技术的发展":    "人工|智能|技术|的|发展",
		"今天天气很好":       "今天|天气|很好",
		"々々々":          "々|々|々",
		"コンピュータを使う":    "コンピュータ|を|使う",
		"テスト駆動開発":      "テスト|駆動|開発",
		"パーティーを楽しむ":    "パーティー|を|楽しむ",
		"よろしくお願いします":   "よろしく|お願い|し|ます",
		"我喜欢吃苹果":       "我|喜欢|吃|苹果",
		"エラーが発生しました":   "エラー|が|発生|しま|した",
	} {
		rs := []rune(in)
		var parts []string
		last := 0
		for _, b := range append(z6wCJBreaks(rs), len(rs)) {
			parts = append(parts, string(rs[last:b]))
			last = b
		}
		if got := strings.Join(parts, "|"); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func BenchmarkZ6WCJBreaks(b *testing.B) {
	rs := []rune("はじめまして、よろしくお願いします中华人民共和国成立了文件不存在或者已经被删除")
	z6wLoadDict()
	b.ReportAllocs()
	for b.Loop() {
		z6wSegments(rs)
	}
}

// TestZ6WScreenDoubleClick: the screen's double click goes through
// z6wWordSpan with the pointer's half of the rune and the rows above.
func TestZ6WScreenDoubleClick(t *testing.T) {
	const cw, lh = 10, 20
	mk := func(s string) *hdtRow {
		rw := &hdtRow{text: []rune(s)}
		for i := 0; i <= len(rw.text); i++ {
			rw.xs = append(rw.xs, float32(i*cw))
		}
		return rw
	}
	st := &hdtScreenState{rows: []*hdtRow{mk("hello world"), mk("🙂 中文字符")}, metrics: hdtMetrics{lh: lh}, top: hdtPadTop}
	y := func(r int) float32 { return hdtPadTop + float32(r)*lh + lh/2 }
	x := func(i int, f float32) float32 { return hdtPadX + (float32(i)+f)*cw }
	for _, c := range []struct {
		row, i int
		f      float32
		want   string
	}{
		{0, 1, 0.3, "hello"},
		{0, 4, 0.7, " "},
		{0, 10, 0.7, "\n"},
		{1, 3, 0.3, "中文"},
		{1, 3, 0.7, "字符"},
		{1, 0, 0.3, "world\n🙂"},
	} {
		st.selectAt(x(c.i, c.f), y(c.row), 2)
		rows := [][]rune{st.rows[0].text, st.rows[1].text}
		got := z6wText(rows, st.selFrom, st.selTo)
		if runtime.GOOS == "windows" && (c.want == "hello" || c.want == "world\n🙂") {
			c.want += " " // Windows takes the white space after a word
		}
		if got != c.want {
			t.Errorf("row %d rune %d at %.1f: %q, want %q", c.row, c.i, c.f, got, c.want)
		}
	}
}

// TestZ6SelTextChromium: a drag over origin's rows copies what Chromium
// 151 copied (z6-out/copy/probe.cjs, mac.json): empty rows collapse into
// one line break, trailing spaces stay; a triple click takes its row's
// line break (triple.cjs).
func TestZ6SelTextChromium(t *testing.T) {
	mk := func(ls ...string) []*hdtRow {
		rows := make([]*hdtRow, len(ls))
		for i, l := range ls {
			rows[i] = &hdtRow{text: []rune(l)}
		}
		return rows
	}
	for _, c := range []struct {
		rows   []string
		a, z   [2]int
		chrome string
	}{
		{[]string{"abc", "", "def"}, [2]int{0, 1}, [2]int{2, 2}, "bc\nde"},
		{[]string{"abc", "", "", "def"}, [2]int{0, 1}, [2]int{3, 2}, "bc\nde"},
		{[]string{"abc", "", "def"}, [2]int{0, 3}, [2]int{2, 0}, "\n"},
		{[]string{"abc", ""}, [2]int{0, 1}, [2]int{1, 0}, "bc\n"},
		{[]string{"", "abc"}, [2]int{0, 0}, [2]int{1, 2}, "\nab"},
		{[]string{"ab  ", "cd"}, [2]int{0, 0}, [2]int{1, 1}, "ab  \nc"},
		{[]string{"abc", "def"}, [2]int{0, 1}, [2]int{1, 2}, "bc\nde"},
		{[]string{"abc", "", "def"}, [2]int{0, 1}, [2]int{2, 3}, "bc\ndef"},
		{[]string{"abc", "", "", "def"}, [2]int{0, 1}, [2]int{2, 0}, "bc\n"},
		{[]string{"abc", "", "def"}, [2]int{1, 0}, [2]int{2, 2}, "\nde"},
		{[]string{"abc", " ", "def"}, [2]int{0, 1}, [2]int{2, 2}, "bc\n \nde"},
		{[]string{"ab", "cd", "ef"}, [2]int{0, 1}, [2]int{2, 1}, "b\ncd\ne"},
		{[]string{"abc", "", "def", ""}, [2]int{0, 1}, [2]int{3, 0}, "bc\ndef\n"},
		{[]string{"abc", "", "", "def"}, [2]int{0, 3}, [2]int{3, 3}, "\ndef"},
		{[]string{"abc", "", "", "def", ""}, [2]int{1, 0}, [2]int{4, 0}, "\ndef\n"},
		{[]string{"a", "", "", ""}, [2]int{0, 0}, [2]int{3, 0}, "a\n"},
		{[]string{"", "", "x"}, [2]int{0, 0}, [2]int{2, 1}, "\nx"},
	} {
		if got := z6SelText(mk(c.rows...), c.a[0], c.a[1], c.z[0], c.z[1]); got != c.chrome {
			t.Errorf("%q %v-%v: got %q, Chromium %q", c.rows, c.a, c.z, got, c.chrome)
		}
	}
	for _, c := range []struct {
		rows   []string
		row    int
		chrome string
	}{
		{[]string{"abc", "def", "ghi"}, 1, "def\n"},
		{[]string{"abc", "def"}, 1, "def"},
		{[]string{"abc", "", "def"}, 1, "\n"},
		{[]string{"abc", "", "def"}, 0, "abc\n"},
		{[]string{"ab  ", "def"}, 0, "ab  \n"},
	} {
		st := &hdtScreenState{rows: mk(c.rows...)}
		f, e := st.selSpan([2]int{c.row, 1}, hdtSelLines)
		if got := z6SelText(st.rows, f[0], f[1], e[0], e[1]); got != c.chrome {
			t.Errorf("triple click %q row %d: got %q, Chromium %q", c.rows, c.row, got, c.chrome)
		}
	}
}
